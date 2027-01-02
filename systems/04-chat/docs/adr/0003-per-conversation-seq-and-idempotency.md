# ADR 0003: Per-conversation sequence numbers and idempotent writes

## Context

Two users in the same conversation can send messages concurrently to `chat-1` and `chat-2`. Clients can also retry a timed-out `POST /api/messages`.

## Options

1. **UUIDs + wall-clock timestamps.** Clocks skew across instances and two messages in the same millisecond have no total order.
2. **Global sequence.** Creates a single global contention point across unrelated conversations.
3. **Per-conversation `seq` + `client_msg_id` unique constraint.** Inside a single PostgreSQL transaction, we check for an existing `(conversation_id, sender_id, client_msg_id)` row; if absent, we atomically increment `conversations.last_seq` (`UPDATE conversations SET last_seq = last_seq + 1 ... RETURNING last_seq`) and insert the message with that `seq`.

## Decision

Option 3. Every conversation has its own gap-free, strictly ordered `seq` (`1, 2, 3, ...`), and retries with the same `clientMsgId` return the original message with `200 OK` (or `201 Created` on first write) without duplicating it.

## Cost

- Concurrent writes to the *same* conversation serialize on that conversation's row lock in PostgreSQL for a fraction of a millisecond. Writes to *different* conversations never contend with each other.
