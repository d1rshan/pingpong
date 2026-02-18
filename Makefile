.PHONY: build test run-server run-client fmt

build:
	go build ./...

test:
	go test ./...

run-server:
	go run ./cmd/server

run-client:
	go run ./cmd/client

fmt:
	gofmt -w ./cmd ./internal ./tests
