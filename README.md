# PingPong Chat

Realtime terminal chat app using Go, Bubble Tea, and WebSocket.

## Requirements

- Go 1.22+ (or compatible recent version)

## Run

Start server:

```bash
make run-server
```

Start one or more clients in separate terminals:

```bash
make run-client
```

Useful client flags:

```bash
go run ./cmd/client --nick alice --room general --host 127.0.0.1 --port 8080
```

On startup, the TUI shows a pre-join screen to choose nickname and room before connecting.

## Commands

- `/join <room>` switch to a room (creates if needed)
- `/rooms` request room list from server
- `/help` show command help
- `/quit` quit client

Room switching is primarily done from the Rooms pane (`Up/Down` + `Enter`).

## Server Config

Server supports flags and env vars:

- `--host` / `CHAT_HOST`
- `--port` / `CHAT_PORT`
- `--max-room-name-len` / `CHAT_MAX_ROOM_NAME_LEN`
- `--max-nickname-len` / `CHAT_MAX_NICKNAME_LEN`
- `--max-message-len` / `CHAT_MAX_MESSAGE_LEN`
- `--outbound-queue-len` / `CHAT_OUTBOUND_QUEUE_LEN`
- `--read-timeout` / `CHAT_READ_TIMEOUT`
- `--write-timeout` / `CHAT_WRITE_TIMEOUT`

## Scope and Limitations (v1)

- In-memory state only (no persistence)
- Nickname-only identity (no auth)
- At-most-once delivery
- Plain local transport (no TLS)
