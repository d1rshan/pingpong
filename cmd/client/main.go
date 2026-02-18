package main

import (
	"log"

	"pingpong/internal/client"
)

func main() {
	cfg := client.ParseConfig()
	if err := client.Run(cfg); err != nil {
		log.Fatalf("client exited with error: %v", err)
	}
}
