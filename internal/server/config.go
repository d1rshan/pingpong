package server

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"time"

	"pingpong/internal/shared/protocol"
)

type Config struct {
	Host             string
	Port             int
	LogLevel         string
	MaxRoomNameLen   int
	MaxNicknameLen   int
	MaxMessageLen    int
	OutboundQueueLen int
	ReadTimeout      time.Duration
	WriteTimeout     time.Duration
}

func DefaultConfig() Config {
	limits := protocol.DefaultLimits()
	return Config{
		Host:             "127.0.0.1",
		Port:             8080,
		LogLevel:         "info",
		MaxRoomNameLen:   limits.MaxRoomNameLen,
		MaxNicknameLen:   limits.MaxNicknameLen,
		MaxMessageLen:    limits.MaxMessageLen,
		OutboundQueueLen: 64,
		ReadTimeout:      60 * time.Second,
		WriteTimeout:     10 * time.Second,
	}
}

func ParseConfig() Config {
	cfg := DefaultConfig()
	flag.StringVar(&cfg.Host, "host", envOr("CHAT_HOST", cfg.Host), "server host")
	flag.IntVar(&cfg.Port, "port", envIntOr("CHAT_PORT", cfg.Port), "server port")
	flag.StringVar(&cfg.LogLevel, "log-level", envOr("CHAT_LOG_LEVEL", cfg.LogLevel), "log level")
	flag.IntVar(&cfg.MaxRoomNameLen, "max-room-name-len", envIntOr("CHAT_MAX_ROOM_NAME_LEN", cfg.MaxRoomNameLen), "max room name length")
	flag.IntVar(&cfg.MaxNicknameLen, "max-nickname-len", envIntOr("CHAT_MAX_NICKNAME_LEN", cfg.MaxNicknameLen), "max nickname length")
	flag.IntVar(&cfg.MaxMessageLen, "max-message-len", envIntOr("CHAT_MAX_MESSAGE_LEN", cfg.MaxMessageLen), "max message length")
	flag.IntVar(&cfg.OutboundQueueLen, "outbound-queue-len", envIntOr("CHAT_OUTBOUND_QUEUE_LEN", cfg.OutboundQueueLen), "outbound queue length per client")
	flag.DurationVar(&cfg.ReadTimeout, "read-timeout", envDurationOr("CHAT_READ_TIMEOUT", cfg.ReadTimeout), "read timeout")
	flag.DurationVar(&cfg.WriteTimeout, "write-timeout", envDurationOr("CHAT_WRITE_TIMEOUT", cfg.WriteTimeout), "write timeout")
	flag.Parse()
	return cfg
}

func (c Config) Addr() string {
	return fmt.Sprintf("%s:%d", c.Host, c.Port)
}

func (c Config) Limits() protocol.Limits {
	return protocol.Limits{
		MaxRoomNameLen: c.MaxRoomNameLen,
		MaxNicknameLen: c.MaxNicknameLen,
		MaxMessageLen:  c.MaxMessageLen,
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envIntOr(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func envDurationOr(key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}
