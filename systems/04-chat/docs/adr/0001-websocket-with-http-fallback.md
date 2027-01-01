# ADR 0001: WebSocket for real-time delivery with HTTP for durable history

## Context

Clients need low-latency bidirectional delivery for incoming messages and receipts, while also needing reliable pagination, offline catch-up, and easy inspection from scripts and tests.

## Options

1. **WebSocket-only** for all operations (send, history, conversations). Harder to cache, paginate, and test from standard HTTP tooling.
2. **HTTP polling only**. Simple, but wastes bandwidth and adds polling delay (hundreds of milliseconds to seconds) to every message.
3. **WebSocket for real-time push + HTTP REST for durable operations and catch-up.** Clients maintain a WebSocket (`/ws?user=<id>`) for real-time events (`message`, `ack`, `presence`) and can send messages over either WebSocket or `POST /api/messages`. History and catch-up use `GET /api/conversations/{id}/messages?after_seq=N`.

## Decision

Option 3. We implement a minimal RFC 6455 WebSocket server in Go's standard library (`net/http` hijack + framing) alongside standard JSON REST endpoints.

## Cost

- We maintain both a WebSocket connection registry and HTTP handlers, though both call the exact same `SendMessage` core function.
- Pure-stdlib RFC 6455 framing supports text frames, ping/pong, and clean close without adding external WebSocket dependencies, while remaining easy to swap later.
