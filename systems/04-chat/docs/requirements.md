# Requirements

## Functional

- **Conversations.** Create 1:1 direct messages or named group conversations (`POST /api/conversations`), and list a user's conversations with unread counts and last message preview (`GET /api/conversations?user={id}`). Creating a 1:1 conversation for the same pair of users is idempotent and returns the existing conversation.
- **Send messages.** Send a message to a conversation (`POST /api/messages` or over a WebSocket frame). Every message carries a sender, conversation ID, body, and optional `clientMsgId` for idempotency. Repeating the same `(conversation_id, sender_id, client_msg_id)` returns the original message without creating a duplicate.
- **Ordering and history.** Every message in a conversation receives a monotonically increasing per-conversation sequence number (`seq`). Clients fetch missed or historical messages in order via `GET /api/conversations/{id}/messages?after_seq={n}&limit={m}`.
- **Real-time delivery.** Clients connect over WebSocket (`GET /ws?user={id}`) to either `chat-1` or `chat-2`. When a message is sent on one instance, the recipient receives it over their open WebSocket regardless of which instance holds their connection.
- **Delivery and read receipts.** Clients acknowledge messages (`POST /api/conversations/{id}/ack`) up to a `seq` (`delivered` or `read`). The updated watermark is persisted and broadcast to other conversation members in real time.
- **Presence.** Online status is tracked per user while they hold an active WebSocket connection (or via heartbeat) and queried via `GET /api/presence/{user}`.

## Targets (design goals)

| Target | How it is checked |
| --- | --- |
| Cross-instance real-time delivery under 50 ms p95 inside the lab | `cross-instance` scenario and `latency` scenario |
| Strict per-conversation ordering (`seq = 1, 2, 3, ...`) with no gaps or duplicates under concurrency | `ordering` and `idempotency` scenarios |
| Offline catch-up returns every missed message in exact `seq` order | `offline-catchup` scenario |
| Valkey outage degrades real-time push and presence without losing durable messages | `cache-down` and `slow-cache` scenarios |
| PostgreSQL outage refuses durable writes with `503` instead of silently dropping messages | `database-down` scenario |
| Throughput of 50,000 messages/s at peak (planning figure, see [capacity](capacity.md)) | Not claimed: the lab measures one machine, see the README results |

## Behaviour that is easy to get wrong

- **Idempotency on retry.** Mobile and browser clients retry timed-out sends. Without `(conversation_id, sender_id, client_msg_id)` deduplication, a flaky network creates duplicate messages.
- **Per-conversation sequence vs global clock.** Wall-clock timestamps collide or skew across instances. A per-conversation monotonic `seq` allocated atomically in PostgreSQL guarantees deterministic ordering.
- **Membership check.** Only members of a conversation may send messages to it, read its history, or acknowledge its messages (`403` otherwise).
- **Presence is ephemeral.** Presence lives in Valkey with a short TTL, never in PostgreSQL, so connect/disconnect storms do not write-amplify the database.

## Out of scope

End-to-end encryption (Signal protocol), media/file attachments, push notifications (APNs/FCM) when the app is closed, full-text message search, and user authentication/OAuth (the lab uses explicit `user` identifiers on localhost only).
