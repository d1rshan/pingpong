package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"pingpong/internal/server"
)

func main() {
	cfg := server.ParseConfig()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := server.Run(ctx, cfg); err != nil {
		log.Fatalf("server exited with error: %v", err)
	}
}
