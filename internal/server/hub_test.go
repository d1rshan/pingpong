package server

import (
	"testing"

	"pingpong/internal/shared/protocol"
)

func TestHubBroadcastAndSwitchRoom(t *testing.T) {
	h := NewHub(protocol.DefaultLimits(), 4)

	c1 := h.NewClient(nil, "alice")
	c2 := h.NewClient(nil, "bob")
	if err := h.AddClient(c1, "general"); err != nil {
		t.Fatalf("add c1: %v", err)
	}
	if err := h.AddClient(c2, "general"); err != nil {
		t.Fatalf("add c2: %v", err)
	}

	if err := h.BroadcastChat(c1, "hello"); err != nil {
		t.Fatalf("broadcast: %v", err)
	}

	if !drainContainsType(c1.Send, protocol.TypeChat) {
		t.Fatalf("expected chat in c1 queue")
	}
	if !drainContainsType(c2.Send, protocol.TypeChat) {
		t.Fatalf("expected chat in c2 queue")
	}

	if err := h.SwitchRoom(c2, "random"); err != nil {
		t.Fatalf("switch room: %v", err)
	}
	if c2.Room != "random" {
		t.Fatalf("expected room random, got %s", c2.Room)
	}
}

func TestHubDropsSlowConsumer(t *testing.T) {
	h := NewHub(protocol.DefaultLimits(), 1)
	c := h.NewClient(nil, "slow")
	if err := h.AddClient(c, "general"); err != nil {
		t.Fatalf("add client: %v", err)
	}

	// Fill queue and do not drain.
	_ = h.BroadcastChat(c, "msg1")
	_ = h.BroadcastChat(c, "msg2")
	_ = h.BroadcastChat(c, "msg3")

	if containsClient(h, c) {
		t.Fatalf("expected slow client to be removed")
	}
}

func drainContainsType(ch <-chan protocol.Envelope, typ string) bool {
	found := false
	for {
		select {
		case env, ok := <-ch:
			if !ok {
				return found
			}
			if env.Type == typ {
				found = true
			}
		default:
			return found
		}
	}
}

func containsClient(h *Hub, c *Client) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.clients[c]
	return ok
}
