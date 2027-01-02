# 04. Chat (WhatsApp)

> Real-time 1:1 and group messaging across stateless chat servers. The hard part: deliver messages in under 50 ms across instances while guaranteeing strict per-conversation order, idempotent retries, and reliable offline catch-up.

## Run it

From the repository root, choose this system and start it:

| Windows | macOS and Linux |
| --- | --- |
| `set LAB_SYSTEM=04` then `.\lab` | `LAB_SYSTEM=04 sh lab.sh` |

Only one system runs at a time: `lab down` the other first. Open the two-pane WebSocket playground at <http://localhost:8080>, or run `run all` in the `lab>` terminal.

## Architecture

**[Read the full documentation](docs/architecture.md):** responsibilities, request flows, failure behaviour and [requirements](docs/requirements.md).

```mermaid
flowchart LR
  C([Browser or CLI]) --> G["gateway<br/>Traefik (HTTP + WS)"]
  G --> F["web<br/>nginx, static UI"]
  G --> C1["chat-1<br/>Go"] & C2["chat-2<br/>Go"]
  C1 & C2 -->|"Pub/Sub + presence"| V[("Valkey")]
  C1 & C2 -->|"messages + seq"| P[("PostgreSQL")]

  classDef edge fill:#dbeafe,stroke:#2563eb,color:#111
  classDef app fill:#dcfce7,stroke:#16a34a,color:#111
  classDef data fill:#fef3c7,stroke:#d97706,color:#111
  class G,F edge
  class C1,C2 app
  class V,P data
```

In the lab, Valkey and PostgreSQL traffic passes through the `control` service so faults can be injected.

## Technology at a glance

| Job | We use | Why not the obvious alternative |
| --- | --- | --- |
| Backend | Go | Repository standard for every system |
| Edge | Traefik | Repository standard; upgrades WebSockets and balances across `chat-1` and `chat-2` |
| Real-time | Pure-stdlib RFC 6455 WebSockets | Bidirectional push without polling overhead or external WS dependencies |
| Cross-instance bus | Valkey Pub/Sub | Keeps `chat-1` and `chat-2` stateless without an instance-to-instance RPC mesh |
| Ordering & durability | PostgreSQL per-conversation `seq` | Total order without global contention or wall-clock skew |
| Presence | Valkey keys with 30s TTL | Avoids PostgreSQL write amplification on connect/disconnect storms |

## What the scenarios prove

| Claim | Scenario |
| --- | --- |
| DM creation is idempotent, `seq` starts at 1, and read acks clear unread counts | `send-and-receive` |
| Messages sent over HTTP push in real time to open WebSockets via Valkey Pub/Sub | `cross-instance` |
| Presence tracks WebSocket connect and disconnect in Valkey | `presence` |
| Offline catch-up returns missed messages in exact `seq` order via `after_seq` | `offline-catchup` |
| Retrying with `clientMsgId` returns `200` with the original message without duplicating | `idempotency` |
| Invalid payloads return `400`, non-members `403`, and missing conversations `404` | `bad-input` |
| 20 concurrent sends produce gap-free `seq = 1..20` | `ordering` |
| 25 message sends stay under 50 ms p95 inside the lab | `latency` |
| Valkey outage degrades presence (`503`) without losing durable messages | `cache-down` |
| Slow Valkey times out at 150 ms without stalling message sends | `slow-cache` |
| PostgreSQL outage refuses durable writes with `503` and recovers cleanly | `database-down` |
