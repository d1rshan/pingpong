package protocol

import "testing"

func TestValidateNickname(t *testing.T) {
	limits := DefaultLimits()
	if err := ValidateNickname("", limits); err == nil {
		t.Fatalf("expected error for empty nickname")
	}
	if err := ValidateNickname("good_name", limits); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := ValidateNickname("bad name", limits); err == nil {
		t.Fatalf("expected error for invalid nickname")
	}
}

func TestValidateRoom(t *testing.T) {
	limits := DefaultLimits()
	if err := ValidateRoom("main", limits); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := ValidateRoom("x/y", limits); err == nil {
		t.Fatalf("expected invalid room error")
	}
}

func TestValidateIncoming(t *testing.T) {
	limits := DefaultLimits()
	if err := ValidateIncoming(Envelope{Type: TypeChat, Body: "hi"}, limits); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := ValidateIncoming(Envelope{Type: "wat"}, limits); err == nil {
		t.Fatalf("expected unknown type error")
	}
	if err := ValidateIncoming(Envelope{Type: TypeSwitchRoom, Room: ""}, limits); err == nil {
		t.Fatalf("expected missing room error")
	}
	if err := ValidateIncoming(Envelope{Type: TypeNick, Sender: "alice"}, limits); err == nil {
		t.Fatalf("expected nickname change to be rejected")
	}
}
