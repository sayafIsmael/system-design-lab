# Capacity estimates

Planning figures are assumptions for a design exercise (WhatsApp-scale reference vs lab budget).

## Traffic

| Quantity | Arithmetic | Result |
| --- | --- | --- |
| Daily active users (DAU) | assumption | 10,000,000 |
| Messages per user per day | assumption | 40 |
| Messages per day | 10M × 40 | 400 million |
| Average message rate | 400M ÷ 86,400 | ~4,630 msg/s |
| Peak message rate | 5 × average (evening spike) | ~23,150 msg/s |
| Concurrent WebSocket connections | 15% of DAU online at peak | 1,500,000 connections |

## Connections and Memory (Chat Servers)

| Quantity | Arithmetic | Result |
| --- | --- | --- |
| Memory per WebSocket connection (Go) | ~4 KB goroutine/buffer + socket state | ~4–8 KB |
| Memory for 1.5M connections | 1.5M × 6 KB | ~9 GB across fleet |
| Connections per chat node | 50,000 comfortable per 2 GB node | 30 nodes (+ spares) |

In the lab, two `chat` instances (`chat-1`, `chat-2`) demonstrate cross-instance routing behind Traefik.

## Valkey (Pub/Sub and Presence)

| Quantity | Arithmetic | Result |
| --- | --- | --- |
| Presence keys | 1.5M online users × ~100 B (`presence:<user>`) | ~150 MB |
| Presence TTL | 30 s, refreshed every 15 s | 100,000 heartbeats/s across cluster |
| Pub/Sub fan-out | 1 publish per message (1:1) or per member | 23,150 publishes/s at peak |
| Memory limit in the lab | 256 MB (`volatile-lru`) | 256 MB |

Valkey Pub/Sub is fire-and-forget and holds no message history; memory is only used for presence keys and client output buffers.

## PostgreSQL (Messages and Conversations)

| Quantity | Arithmetic | Result |
| --- | --- | --- |
| Average message row size | ~160 B payload + ~80 B metadata/index | ~240 B |
| Daily message storage | 400M × 240 B | ~96 GB/day |
| 1-year message storage | 96 GB × 365 | ~35 TB/year (sharded by `conversation_id` at scale) |
| Write IOPS at peak | 23,150 inserts + seq updates/s | Partitioned/sharded PostgreSQL |

In the lab, a single PostgreSQL 19 instance stores conversations, members, and messages. Every message write uses a single transaction that increments `conversations.last_seq` and inserts into `messages` with `(conversation_id, seq)` as the ordering key.
