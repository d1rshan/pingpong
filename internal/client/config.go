package client

import (
	"flag"
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	ServerHost string
	ServerPort int
	Nickname   string
	Room       string
}

func DefaultConfig() Config {
	return Config{
		ServerHost: "127.0.0.1",
		ServerPort: 8080,
		Nickname:   "guest",
		Room:       "general",
	}
}

func ParseConfig() Config {
	cfg := DefaultConfig()
	flag.StringVar(&cfg.ServerHost, "host", envOr("CHAT_SERVER_HOST", cfg.ServerHost), "server host")
	flag.IntVar(&cfg.ServerPort, "port", envIntOr("CHAT_SERVER_PORT", cfg.ServerPort), "server port")
	flag.StringVar(&cfg.Nickname, "nick", envOr("CHAT_NICK", cfg.Nickname), "nickname")
	flag.StringVar(&cfg.Room, "room", envOr("CHAT_ROOM", cfg.Room), "initial room")
	flag.Parse()
	return cfg
}

func (c Config) WSURL() string {
	return fmt.Sprintf("ws://%s:%d/ws?nick=%s&room=%s", c.ServerHost, c.ServerPort, c.Nickname, c.Room)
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
