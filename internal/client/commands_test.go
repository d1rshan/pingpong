package client

import (
	"testing"

	"pingpong/internal/shared/protocol"
)

func TestParseCommand(t *testing.T) {
	cases := []struct {
		in        string
		kind      CommandKind
		arg       string
		valid     bool
		errorHint string
	}{
		{in: "/join room1", kind: CommandJoin, arg: "room1", valid: true},
		{in: "/join", kind: CommandJoin, valid: false, errorHint: "usage: /join <room>"},
		{in: "/rooms", kind: CommandRooms, valid: true},
		{in: "/nick alice", kind: CommandNick, valid: false, errorHint: "nickname is fixed for this session; reconnect to change"},
		{in: "/help", kind: CommandHelp, valid: true},
		{in: "/quit", kind: CommandQuit, valid: true},
		{in: "/invalid", kind: CommandUnknown, valid: false, errorHint: "unknown command; try /help"},
	}

	for _, tc := range cases {
		got := ParseCommand(tc.in)
		if got.Kind != tc.kind || got.Arg != tc.arg || got.IsValid != tc.valid || got.ErrorHint != tc.errorHint {
			t.Fatalf("ParseCommand(%q) = %#v", tc.in, got)
		}
	}
}

func TestSuggestCommands(t *testing.T) {
	suggestions := SuggestCommands("/n")
	if len(suggestions) != 0 {
		t.Fatalf("unexpected suggestions: %#v", suggestions)
	}

	none := SuggestCommands("hello")
	if len(none) != 0 {
		t.Fatalf("expected no suggestions, got %#v", none)
	}
}

func TestApplyEnvelopeChat(t *testing.T) {
	cfg := DefaultConfig()
	m := NewModel(cfg, &SocketClient{})
	m.applyEnvelope(protocol.Envelope{Type: protocol.TypeChat, Room: cfg.Room, Sender: "alice", Body: "hello"})

	lines := m.messages[cfg.Room]
	if len(lines) != 1 {
		t.Fatalf("expected 1 line, got %d", len(lines))
	}
	if lines[0].Sender != "alice" || lines[0].Body != "hello" {
		t.Fatalf("unexpected line: %#v", lines[0])
	}
	if lines[0].Kind != messageKindChat {
		t.Fatalf("expected chat kind, got %s", lines[0].Kind)
	}
}

func TestApplyEnvelopeErrorSetsStatus(t *testing.T) {
	cfg := DefaultConfig()
	m := NewModel(cfg, &SocketClient{})
	m.applyEnvelope(protocol.Envelope{Type: protocol.TypeError, Body: "bad input"})

	if m.status.Level != statusError {
		t.Fatalf("expected status error, got %s", m.status.Level)
	}
	if m.status.Text != "bad input" {
		t.Fatalf("unexpected status text: %q", m.status.Text)
	}
}
