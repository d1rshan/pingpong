package integration

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"pingpong/internal/server"
	"pingpong/internal/shared/protocol"
)

func TestFanoutInSameRoom(t *testing.T) {
	cfg := server.DefaultConfig()
	hub := server.NewHub(cfg.Limits(), cfg.OutboundQueueLen)
	baseURL, shutdown := newTestServer(t, server.NewMux(hub, cfg))
	defer shutdown()

	c1 := mustConnect(t, baseURL, "alice", "general")
	defer c1.Close()
	c2 := mustConnect(t, baseURL, "bob", "general")
	defer c2.Close()

	_ = drainInitial(c1)
	_ = drainInitial(c2)

	if err := c1.WriteJSON(protocol.Envelope{Type: protocol.TypeChat, Body: "hello"}); err != nil {
		t.Fatalf("write chat: %v", err)
	}

	if _, err := readUntilType(c1, protocol.TypeChat); err != nil {
		t.Fatalf("c1 did not receive chat: %v", err)
	}
	if env, err := readUntilType(c2, protocol.TypeChat); err != nil {
		t.Fatalf("c2 did not receive chat: %v", err)
	} else if env.Body != "hello" {
		t.Fatalf("unexpected body: %q", env.Body)
	}
}

func TestRoomIsolation(t *testing.T) {
	cfg := server.DefaultConfig()
	hub := server.NewHub(cfg.Limits(), cfg.OutboundQueueLen)
	baseURL, shutdown := newTestServer(t, server.NewMux(hub, cfg))
	defer shutdown()

	c1 := mustConnect(t, baseURL, "alice", "general")
	defer c1.Close()
	c2 := mustConnect(t, baseURL, "bob", "random")
	defer c2.Close()

	_ = drainInitial(c1)
	_ = drainInitial(c2)

	if err := c1.WriteJSON(protocol.Envelope{Type: protocol.TypeChat, Body: "hello general"}); err != nil {
		t.Fatalf("write chat: %v", err)
	}

	if _, err := readUntilType(c1, protocol.TypeChat); err != nil {
		t.Fatalf("sender did not receive echo chat: %v", err)
	}

	_ = c2.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	var env protocol.Envelope
	err := c2.ReadJSON(&env)
	if err == nil && env.Type == protocol.TypeChat {
		t.Fatalf("unexpected cross-room chat: %#v", env)
	}
}

func TestNicknameChangeRejected(t *testing.T) {
	cfg := server.DefaultConfig()
	hub := server.NewHub(cfg.Limits(), cfg.OutboundQueueLen)
	baseURL, shutdown := newTestServer(t, server.NewMux(hub, cfg))
	defer shutdown()

	c := mustConnect(t, baseURL, "alice", "general")
	defer c.Close()

	_ = drainInitial(c)

	if err := c.WriteJSON(protocol.Envelope{Type: protocol.TypeNick, Sender: "bob"}); err != nil {
		t.Fatalf("write nick change: %v", err)
	}
	if env, err := readUntilType(c, protocol.TypeError); err != nil {
		t.Fatalf("expected error response for nick change: %v", err)
	} else if !strings.Contains(env.Body, "nickname changes are disabled") {
		t.Fatalf("unexpected error body: %q", env.Body)
	}

	if err := c.WriteJSON(protocol.Envelope{Type: protocol.TypeChat, Body: "still alice"}); err != nil {
		t.Fatalf("write chat: %v", err)
	}
	if env, err := readUntilType(c, protocol.TypeChat); err != nil {
		t.Fatalf("expected chat echo: %v", err)
	} else if env.Sender != "alice" {
		t.Fatalf("expected sender to remain alice, got %q", env.Sender)
	}
}

func mustConnect(t *testing.T, baseURL, nick, room string) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(baseURL, "http") + "/ws?nick=" + nick + "&room=" + room
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	return conn
}

func readUntilType(conn *websocket.Conn, typ string) (protocol.Envelope, error) {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
		var env protocol.Envelope
		if err := conn.ReadJSON(&env); err != nil {
			continue
		}
		if env.Type == typ {
			return env, nil
		}
	}
	return protocol.Envelope{}, errors.New("timed out waiting for expected message type")
}

func drainInitial(conn *websocket.Conn) error {
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
		var env protocol.Envelope
		if err := conn.ReadJSON(&env); err != nil {
			return nil
		}
	}
	return nil
}

func newTestServer(t *testing.T, handler *http.ServeMux) (string, func()) {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Skipf("skipping integration test; cannot listen in current env: %v", err)
	}
	srv := &http.Server{Handler: handler}
	go func() {
		_ = srv.Serve(l)
	}()
	baseURL := fmt.Sprintf("http://%s", l.Addr().String())
	return baseURL, func() {
		_ = srv.Close()
	}
}
