# ADR 0004: Ephemeral presence in Valkey with TTL

## Context

Users want to know whether a contact is currently online without hammering PostgreSQL on every WebSocket connect, disconnect, or heartbeat.

## Options

1. **Store `online` / `last_seen` in PostgreSQL.** Causes high write amplification on reconnect storms.
2. **In-memory per chat instance.** `chat-1` would not know that Bob is connected to `chat-2`.
3. **Valkey key per user with TTL.** While a user has an active WebSocket on any instance, that instance sets `presence:<user>` in Valkey with a 30-second TTL and refreshes it periodically (and deletes it on clean disconnect, or lets it expire on crash).

## Decision

Option 3. Presence is shared across all chat instances via Valkey and self-heals on instance crash via TTL expiration.

## Cost

- When Valkey is down, presence queries return `503` (degraded) rather than stale or misleading data.
