# Architecture — 04. Chat

## 1. Responsibilities

| Component | Technology | Responsibility | Failure behavior |
| --- | --- | --- | --- |
| `gateway` | Traefik | Routes `/api/*`, `/ws`, `/lab/*`, and `/` (web). Upgrades WebSockets and balances across `chat-1` and `chat-2`. | Entry point; unreachable if down. |
| `web` | nginx | Serves the static two-pane chat UI and assets. | UI unavailable; API and WebSockets keep working. |
| `chat-1`, `chat-2` | Go | Stateless chat servers: HTTP API, RFC 6455 WebSocket connections, Valkey Pub/Sub fan-out, and PostgreSQL persistence. | Traefik routes new connections to the surviving instance; clients reconnect and catch up via `after_seq`. |
| `cache` | Valkey | Pub/Sub message bus (`chat:events`) and ephemeral presence keys (`presence:<user>`, 30s TTL). | Cross-instance push and presence pause; durable PostgreSQL writes and history reads continue. |
| `database` | PostgreSQL | Source of truth for conversations, members, per-conversation `last_seq`, messages, and read/delivery watermarks. | Durable writes and history reads return `503`. |
| `control` | Go | Fault proxy (`cache`, `database`), scenario runner, and load generator. | Chat servers lose Valkey and PostgreSQL because traffic passes through it. |

## 2. Request flows

- **Send message (`POST /api/messages` or WS `send`):**
  1. Validate `sender`, `conversationId`, `body`, and optional `clientMsgId`.
  2. Begin PostgreSQL transaction: verify `sender` is a member; if `clientMsgId` already exists for `(conversation_id, sender_id)`, return the existing row (`200`).
  3. Otherwise, `UPDATE conversations SET last_seq = last_seq + 1 ... RETURNING last_seq`, insert into `messages`, commit (`201`).
  4. Publish `{type: "message", ...}` to Valkey Pub/Sub (best-effort, 150 ms timeout) and deliver to local WebSockets.
- **Cross-instance delivery:**
  1. Each `chat` instance runs a background Valkey Pub/Sub subscriber on `chat:events`.
  2. On receiving an event, it looks up which target `members` have open WebSocket connections on *this* instance and writes the JSON frame to each socket.
- **Offline catch-up (`GET /api/conversations/{id}/messages?user=...&after_seq=N`):**
  1. Verify `user` is a member of `{id}`.
  2. Query `messages WHERE conversation_id = $1 AND seq > $2 ORDER BY seq ASC LIMIT $3`.
- **Delivery / Read receipt (`POST /api/conversations/{id}/ack`):**
  1. Update `last_delivered_seq` or `last_read_seq` in `conversation_members` using `GREATEST(...)` so watermarks never move backwards.
  2. Publish `{type: "ack", ...}` to Valkey Pub/Sub.
