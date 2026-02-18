package client

import (
	"errors"
	"sync"

	"github.com/gorilla/websocket"

	"pingpong/internal/shared/protocol"
)

type wsEvent struct {
	Envelope protocol.Envelope
	Err      error
}

type SocketClient struct {
	mu   sync.Mutex
	conn *websocket.Conn
}

func (c *SocketClient) Connect(url string) error {
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.conn = conn
	c.mu.Unlock()
	return nil
}

func (c *SocketClient) Send(env protocol.Envelope) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return errors.New("not connected")
	}
	return c.conn.WriteJSON(env)
}

func (c *SocketClient) ReadLoop(events chan<- wsEvent) {
	for {
		c.mu.Lock()
		conn := c.conn
		c.mu.Unlock()
		if conn == nil {
			events <- wsEvent{Err: errors.New("connection closed")}
			close(events)
			return
		}

		var env protocol.Envelope
		if err := conn.ReadJSON(&env); err != nil {
			events <- wsEvent{Err: err}
			close(events)
			return
		}
		events <- wsEvent{Envelope: env}
	}
}

func (c *SocketClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return nil
	}
	err := c.conn.Close()
	c.conn = nil
	return err
}
