package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	TypeChat       = "chat"
	TypeJoin       = "join"
	TypeLeave      = "leave"
	TypeSystem     = "system"
	TypeError      = "error"
	TypeRooms      = "rooms"
	TypeSwitchRoom = "switch_room"
	TypeNick       = "nick"
)

const (
	DefaultMaxRoomNameLen = 32
	DefaultMaxNicknameLen = 24
	DefaultMaxMessageLen  = 500
)

var (
	nicknamePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	roomPattern     = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
)

type Envelope struct {
	Type   string         `json:"type"`
	Room   string         `json:"room,omitempty"`
	Sender string         `json:"sender,omitempty"`
	Body   string         `json:"body,omitempty"`
	TS     string         `json:"ts,omitempty"`
	MsgID  string         `json:"msg_id,omitempty"`
	Meta   map[string]any `json:"meta,omitempty"`
}

type Limits struct {
	MaxRoomNameLen int
	MaxNicknameLen int
	MaxMessageLen  int
}

func DefaultLimits() Limits {
	return Limits{
		MaxRoomNameLen: DefaultMaxRoomNameLen,
		MaxNicknameLen: DefaultMaxNicknameLen,
		MaxMessageLen:  DefaultMaxMessageLen,
	}
}

func IsKnownType(t string) bool {
	switch t {
	case TypeChat, TypeJoin, TypeLeave, TypeSystem, TypeError, TypeRooms, TypeSwitchRoom, TypeNick:
		return true
	default:
		return false
	}
}

func ValidateNickname(nick string, limits Limits) error {
	nick = strings.TrimSpace(nick)
	if nick == "" {
		return errors.New("nickname is required")
	}
	if len(nick) > limits.MaxNicknameLen {
		return fmt.Errorf("nickname too long (max=%d)", limits.MaxNicknameLen)
	}
	if !nicknamePattern.MatchString(nick) {
		return errors.New("nickname must match [a-zA-Z0-9_-]+")
	}
	return nil
}

func ValidateRoom(room string, limits Limits) error {
	room = strings.TrimSpace(room)
	if room == "" {
		return errors.New("room is required")
	}
	if len(room) > limits.MaxRoomNameLen {
		return fmt.Errorf("room too long (max=%d)", limits.MaxRoomNameLen)
	}
	if !roomPattern.MatchString(room) {
		return errors.New("room must match [a-zA-Z0-9_-]+")
	}
	return nil
}

func ValidateMessage(body string, limits Limits) error {
	body = strings.TrimSpace(body)
	if body == "" {
		return errors.New("message body is required")
	}
	if len(body) > limits.MaxMessageLen {
		return fmt.Errorf("message too long (max=%d)", limits.MaxMessageLen)
	}
	return nil
}

func ValidateIncoming(env Envelope, limits Limits) error {
	if !IsKnownType(env.Type) {
		return fmt.Errorf("unknown type %q", env.Type)
	}

	switch env.Type {
	case TypeChat:
		if err := ValidateMessage(env.Body, limits); err != nil {
			return err
		}
	case TypeSwitchRoom:
		if err := ValidateRoom(env.Room, limits); err != nil {
			return err
		}
	case TypeNick:
		if err := ValidateNickname(env.Sender, limits); err != nil {
			return err
		}
	case TypeRooms:
		// request/response; no required fields
	}

	return nil
}

func MustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func DecodeEnvelope(data []byte) (Envelope, error) {
	var env Envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return Envelope{}, err
	}
	return env, nil
}

func NewTimestamp() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func SortedRoomNames(m map[string]struct{}) []string {
	rooms := make([]string, 0, len(m))
	for r := range m {
		rooms = append(rooms, r)
	}
	sort.Strings(rooms)
	return rooms
}
