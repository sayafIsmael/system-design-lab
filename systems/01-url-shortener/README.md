# 01. URL shortener

> Turn long URLs into short ones. The hard part: redirects vastly outnumber writes and must stay fast, even when parts fail.

## Run it

From the repository root: `.\lab` (Windows) or `sh lab.sh`.

## Architecture

```mermaid
flowchart LR
  C[Browser / CLI] --> G[nginx gateway]
  G --> A1[api-1]
  G --> A2[api-2]
  A1 & A2 --> V[(Valkey: cache, limiter, stream)]
  A1 & A2 --> P[(PostgreSQL)]
  V --> W[worker] --> P
```

## Redirect, step by step

```mermaid
sequenceDiagram
  participant C as Client
  participant A as API
  participant V as Valkey
  participant P as PostgreSQL
  participant W as Worker
  C->>A: GET /abc1234
  A->>V: GET link:abc1234
  alt cache miss or cache down
    A->>P: SELECT link
    A->>V: SET with expiry
  end
  A-->>V: XADD click (not awaited)
  A->>C: 302 Location
  W->>V: XREADGROUP
  W->>P: INSERT clicks, then XACK
```

## What the scenarios prove

| Claim | Scenario |
| --- | --- |
| Reads are served from cache | `cache` |
| Instances share the traffic | `balance` |
| Writes are rate limited across instances | `flood` |
| An alias is given out once, even under a race | `alias` |
| Redirects survive a cache outage | `cache-down` |
| Cached links survive a database outage | `database-down` |
| A slow database does not slow cached reads | `slow-database` |

## Design documents

[Requirements](docs/requirements.md) · [Capacity](docs/capacity.md) · [Runbook](docs/runbook.md) · [Decisions](docs/adr/) · [API](api/openapi.yaml)

## Results

Measured on 10 December 2026 with `lab load 30 50` (30 seconds, 50 concurrent users). One run.

| Measure | Result |
| --- | --- |
| Requests served | 104,200, about 3,470 per second on average |
| Throughput, per second | 2,097 to 4,431 requests |
| p50 latency, per second | 10.1 to 19.6 ms |
| p95 latency, per second | 19.3 to 50.4 ms |
| Cache hit ratio | 97% in the first second, 100% after |
| Errors | 0 |

Machine: Intel Core i5-10400, 31.9 GB RAM, Windows 10 Pro (build 19045). Docker Desktop 4.84.0, Engine 29.6.2, with WSL 2 limited to 6 CPUs and 6 GB RAM.

The load generator ran in a container on the same machine, and a few unrelated containers were running too, so treat these as figures for this setup, not as the system's limit.

In the same setup, `lab test` passed 16 of 16 tests and `lab run all` passed 12 of 12 scenarios.

## Limits of this MVP

- One PostgreSQL and one Valkey: both are single points of failure.
- Clicks that happen while the cache is down are dropped and counted, not buffered.
- No authentication. Anyone who can reach the gateway can create links and use the lab controls, so it listens on localhost only.
- Links can point anywhere on http or https. A public service would need abuse screening.

## At 100 times the load

A CDN or edge cache in front of redirects, a replicated cache, read replicas, pre-allocated ID ranges per instance, and clicks moved to a log such as Kafka with a columnar store for analytics.
