package server

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/gorilla/websocket"

	"pingpong/internal/shared/protocol"
)

type Client struct {
	Conn *websocket.Conn
	Send chan protocol.Envelope

	Nick string
	Room string
}

type Hub struct {
	mu               sync.Mutex
	rooms            map[string]map[*Client]struct{}
	clients          map[*Client]struct{}
	limits           protocol.Limits
	outboundQueueLen int
	msgCounter       atomic.Uint64
}

func NewHub(limits protocol.Limits, outboundQueueLen int) *Hub {
	if outboundQueueLen < 1 {
		outboundQueueLen = 1
	}
	return &Hub{
		rooms:            make(map[string]map[*Client]struct{}),
		clients:          make(map[*Client]struct{}),
		limits:           limits,
		outboundQueueLen: outboundQueueLen,
	}
}

func (h *Hub) NewClient(conn *websocket.Conn, nick string) *Client {
	return &Client{
		Conn: conn,
		Send: make(chan protocol.Envelope, h.outboundQueueLen),
		Nick: nick,
	}
}

func (h *Hub) AddClient(c *Client, room string) error {
	if err := protocol.ValidateNickname(c.Nick, h.limits); err != nil {
		return err
	}
	if err := protocol.ValidateRoom(room, h.limits); err != nil {
		return err
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	h.clients[c] = struct{}{}
	c.Room = room
	h.addRoomMemberLocked(room, c)
	h.broadcastSystemLocked(room, fmt.Sprintf("%s joined", c.Nick))
	h.sendRoomsLocked(c)
	return nil
}

func (h *Hub) RemoveClient(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.removeClientLocked(c)
}

func (h *Hub) SwitchRoom(c *Client, newRoom string) error {
	if err := protocol.ValidateRoom(newRoom, h.limits); err != nil {
		return err
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if _, ok := h.clients[c]; !ok {
		return nil
	}

	if c.Room == newRoom {
		return nil
	}

	oldRoom := c.Room
	h.removeRoomMemberLocked(oldRoom, c)
	h.broadcastSystemLocked(oldRoom, fmt.Sprintf("%s left", c.Nick))

	c.Room = newRoom
	h.addRoomMemberLocked(newRoom, c)
	h.broadcastSystemLocked(newRoom, fmt.Sprintf("%s joined", c.Nick))
	h.sendRoomsLocked(c)
	return nil
}

func (h *Hub) ChangeNick(c *Client, newNick string) error {
	if err := protocol.ValidateNickname(newNick, h.limits); err != nil {
		return err
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if _, ok := h.clients[c]; !ok {
		return nil
	}
	old := c.Nick
	c.Nick = newNick
	h.broadcastSystemLocked(c.Room, fmt.Sprintf("%s is now %s", old, newNick))
	return nil
}

func (h *Hub) BroadcastChat(c *Client, body string) error {
	if err := protocol.ValidateMessage(body, h.limits); err != nil {
		return err
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if _, ok := h.clients[c]; !ok {
		return nil
	}
	env := protocol.Envelope{
		Type:   protocol.TypeChat,
		Room:   c.Room,
		Sender: c.Nick,
		Body:   body,
		TS:     protocol.NewTimestamp(),
		MsgID:  h.nextMsgID(),
	}
	h.broadcastToRoomLocked(c.Room, env)
	return nil
}

func (h *Hub) SendRooms(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sendRoomsLocked(c)
}

func (h *Hub) SendError(c *Client, msg string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sendToClientLocked(c, protocol.Envelope{
		Type:   protocol.TypeError,
		Body:   msg,
		TS:     protocol.NewTimestamp(),
		MsgID:  h.nextMsgID(),
		Sender: "system",
	})
}

func (h *Hub) RoomNames() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	set := make(map[string]struct{}, len(h.rooms))
	for room := range h.rooms {
		set[room] = struct{}{}
	}
	return protocol.SortedRoomNames(set)
}

func (h *Hub) addRoomMemberLocked(room string, c *Client) {
	members, ok := h.rooms[room]
	if !ok {
		members = make(map[*Client]struct{})
		h.rooms[room] = members
	}
	members[c] = struct{}{}
}

func (h *Hub) removeRoomMemberLocked(room string, c *Client) {
	members, ok := h.rooms[room]
	if !ok {
		return
	}
	delete(members, c)
	if len(members) == 0 {
		delete(h.rooms, room)
	}
}

func (h *Hub) removeClientLocked(c *Client) {
	if _, ok := h.clients[c]; !ok {
		return
	}
	delete(h.clients, c)
	if c.Room != "" {
		h.removeRoomMemberLocked(c.Room, c)
		h.broadcastSystemLocked(c.Room, fmt.Sprintf("%s left", c.Nick))
	}
	close(c.Send)
}

func (h *Hub) sendRoomsLocked(c *Client) {
	rooms := make([]string, 0, len(h.rooms))
	for room := range h.rooms {
		rooms = append(rooms, room)
	}
	env := protocol.Envelope{
		Type:  protocol.TypeRooms,
		Room:  c.Room,
		TS:    protocol.NewTimestamp(),
		MsgID: h.nextMsgID(),
		Meta: map[string]any{
			"rooms": protocol.SortedRoomNames(sliceToSet(rooms)),
		},
	}
	h.sendToClientLocked(c, env)
}

func (h *Hub) broadcastSystemLocked(room, body string) {
	env := protocol.Envelope{
		Type:   protocol.TypeSystem,
		Room:   room,
		Sender: "system",
		Body:   body,
		TS:     protocol.NewTimestamp(),
		MsgID:  h.nextMsgID(),
	}
	h.broadcastToRoomLocked(room, env)
}

func (h *Hub) broadcastToRoomLocked(room string, env protocol.Envelope) {
	members, ok := h.rooms[room]
	if !ok {
		return
	}
	for c := range members {
		h.sendToClientLocked(c, env)
	}
}

func (h *Hub) sendToClientLocked(c *Client, env protocol.Envelope) {
	select {
	case c.Send <- env:
	default:
		h.removeClientLocked(c)
	}
}

func (h *Hub) nextMsgID() string {
	v := h.msgCounter.Add(1)
	return fmt.Sprintf("m-%d", v)
}

func sliceToSet(s []string) map[string]struct{} {
	set := make(map[string]struct{}, len(s))
	for _, v := range s {
		set[v] = struct{}{}
	}
	return set
}
