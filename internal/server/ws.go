package server

import (
	"log"
	"net/http"
	"time"

	"github.com/gorilla/websocket"

	"pingpong/internal/shared/protocol"
)

func NewMux(hub *Hub, cfg Config) *http.ServeMux {
	mux := http.NewServeMux()
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}

	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		handleWS(hub, cfg, upgrader, w, r)
	})

	return mux
}

func handleWS(hub *Hub, cfg Config, upgrader websocket.Upgrader, w http.ResponseWriter, r *http.Request) {
	nick := r.URL.Query().Get("nick")
	room := r.URL.Query().Get("room")
	if room == "" {
		room = "general"
	}

	limits := cfg.Limits()
	if err := protocol.ValidateNickname(nick, limits); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := protocol.ValidateRoom(room, limits); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("upgrade failed: %v", err)
		return
	}

	client := hub.NewClient(conn, nick)
	if err := hub.AddClient(client, room); err != nil {
		_ = conn.Close()
		return
	}

	go writePump(hub, cfg, client)
	readPump(hub, cfg, client)
}

func readPump(hub *Hub, cfg Config, c *Client) {
	defer func() {
		hub.RemoveClient(c)
		_ = c.Conn.Close()
	}()

	_ = c.Conn.SetReadDeadline(time.Now().Add(cfg.ReadTimeout))
	c.Conn.SetPongHandler(func(string) error {
		return c.Conn.SetReadDeadline(time.Now().Add(cfg.ReadTimeout))
	})

	for {
		_, data, err := c.Conn.ReadMessage()
		if err != nil {
			return
		}

		env, err := protocol.DecodeEnvelope(data)
		if err != nil {
			hub.SendError(c, "invalid JSON payload")
			continue
		}
		if err := protocol.ValidateIncoming(env, cfg.Limits()); err != nil {
			hub.SendError(c, err.Error())
			continue
		}

		switch env.Type {
		case protocol.TypeChat:
			if err := hub.BroadcastChat(c, env.Body); err != nil {
				hub.SendError(c, err.Error())
			}
		case protocol.TypeSwitchRoom:
			if err := hub.SwitchRoom(c, env.Room); err != nil {
				hub.SendError(c, err.Error())
			}
		case protocol.TypeRooms:
			hub.SendRooms(c)
		case protocol.TypeNick:
			if err := hub.ChangeNick(c, env.Sender); err != nil {
				hub.SendError(c, err.Error())
			}
		default:
			hub.SendError(c, "unsupported message type")
		}
	}
}

func writePump(_ *Hub, cfg Config, c *Client) {
	ticker := time.NewTicker((cfg.ReadTimeout * 9) / 10)
	defer func() {
		ticker.Stop()
		_ = c.Conn.Close()
	}()

	for {
		select {
		case env, ok := <-c.Send:
			if !ok {
				_ = c.Conn.WriteControl(websocket.CloseMessage, []byte{}, time.Now().Add(cfg.WriteTimeout))
				return
			}
			if err := c.Conn.SetWriteDeadline(time.Now().Add(cfg.WriteTimeout)); err != nil {
				return
			}
			if err := c.Conn.WriteJSON(env); err != nil {
				return
			}
		case <-ticker.C:
			if err := c.Conn.SetWriteDeadline(time.Now().Add(cfg.WriteTimeout)); err != nil {
				return
			}
			if err := c.Conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
