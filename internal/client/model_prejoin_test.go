package client

import "testing"

func TestSubmitPreJoinValidation(t *testing.T) {
	cfg := DefaultConfig()
	m := NewModel(cfg, &SocketClient{})

	m.prejoinNick = "bad name"
	m.prejoinRoom = "general"
	cmd := m.submitPreJoin()

	if cmd != nil {
		t.Fatalf("expected no connect cmd on invalid input")
	}
	if m.phase != phasePreJoin {
		t.Fatalf("expected prejoin phase, got %s", m.phase)
	}
	if m.prejoinError == "" {
		t.Fatalf("expected validation error")
	}
}

func TestSubmitPreJoinTransitionsToChat(t *testing.T) {
	cfg := DefaultConfig()
	m := NewModel(cfg, &SocketClient{})

	m.prejoinNick = "alice"
	m.prejoinRoom = "general"
	cmd := m.submitPreJoin()

	if cmd == nil {
		t.Fatalf("expected connect cmd")
	}
	if m.phase != phaseChat {
		t.Fatalf("expected chat phase, got %s", m.phase)
	}
	if m.nick != "alice" || m.currentRoom != "general" {
		t.Fatalf("unexpected session identity: nick=%q room=%q", m.nick, m.currentRoom)
	}
}

func TestRoomCursorWrap(t *testing.T) {
	cfg := DefaultConfig()
	m := NewModel(cfg, &SocketClient{})
	m.rooms = []string{"general", "random", "team"}
	m.roomCursor = 0

	m.moveRoomCursor(-1)
	if m.roomCursor != 2 {
		t.Fatalf("expected wrapped cursor at 2, got %d", m.roomCursor)
	}

	m.moveRoomCursor(1)
	if m.roomCursor != 0 {
		t.Fatalf("expected cursor at 0, got %d", m.roomCursor)
	}
}
