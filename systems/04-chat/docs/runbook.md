# Runbook

## Starting and checking health

- Start: `LAB_SYSTEM=04 sh lab.sh up` (or `LAB_SYSTEM=04 sh lab.sh` for the interactive CLI).
- Health check: `GET /api/health` returns `status` (`ok` or `degraded`), `database` (`up` or `down`), `cache` (`up` or `down`), `connections` (active WebSockets on that instance), and `messagesSent`.

## Common failures and what to expect

### Valkey is down or slow (`break cache`)

- **Symptom:** `/api/health` reports `status: "degraded"`, `cache: "down"`. `GET /api/presence/{user}` returns `503` (or `online: false` / degraded).
- **Impact:** Messages are still persisted to PostgreSQL (`POST /api/messages` returns `201`), and clients can still fetch history via `GET /api/conversations/{id}/messages`. Cross-instance real-time push over Valkey Pub/Sub is unavailable until Valkey recovers; local-instance WebSocket delivery still works.
- **Recovery:** `heal` (or `POST /lab/faults {"target":"cache","mode":"up"}`). Chat instances automatically reconnect their Pub/Sub subscriber loop.

### PostgreSQL is down (`break database`)

- **Symptom:** `/api/health` reports `status: "degraded"`, `database: "down"`.
- **Impact:** Durable operations (`POST /api/conversations`, `POST /api/messages`, `GET /api/conversations/{id}/messages`, `POST /api/conversations/{id}/ack`) return `503 Service Unavailable`. No message is ever acknowledged as sent if it was not persisted.
- **Recovery:** `heal` restores PostgreSQL connectivity; `pgxpool` reconnects automatically.

### One chat instance (`chat-1` or `chat-2`) stops

- **Symptom:** Clients connected to the stopped instance see their WebSocket close and reconnect through Traefik to the surviving instance.
- **Impact:** Zero message loss. On reconnect, the client fetches `GET /api/conversations/{id}/messages?after_seq=<lastSeen>` to catch up on anything sent during the reconnect window.
