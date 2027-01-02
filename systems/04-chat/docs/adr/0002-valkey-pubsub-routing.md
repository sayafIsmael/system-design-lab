# ADR 0002: Valkey Pub/Sub for cross-instance message routing

## Context

Traefik load-balances WebSocket connections across `chat-1` and `chat-2`. When Alice (on `chat-1`) sends a message to Bob (on `chat-2`), `chat-1` does not hold Bob's TCP socket.

## Options

1. **Sticky sessions only.** Does not solve the problem: Alice and Bob are still different users on different connections.
2. **Direct instance-to-instance RPC mesh.** Requires service discovery and membership tracking between chat nodes.
3. **Valkey Pub/Sub.** Each chat instance subscribes to `chat:events` (or per-user channels) on Valkey. After persisting a message to PostgreSQL, the handling instance publishes the event to Valkey; every instance delivers it to any matching local WebSocket connections.

## Decision

Option 3. `chat-1` and `chat-2` stay completely stateless with respect to routing: they only track their own local WebSocket connections and subscribe to Valkey Pub/Sub.

## Cost

- Valkey Pub/Sub is at-most-once and does not buffer for offline or disconnected instances. That is acceptable because PostgreSQL is the durable source of truth and clients catch up via `after_seq` on reconnect.
- If Valkey is down, cross-instance push pauses while local delivery and PostgreSQL persistence continue.
