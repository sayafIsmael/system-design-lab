# 01. URL shortener

> Turn long URLs into short ones. The hard part: redirects vastly outnumber writes and must stay fast, even when parts fail.

## Run it

From the repository root: `.\lab` (Windows) or `sh lab.sh`.

## Architecture

**[Read the full documentation](docs/architecture.md):** responsibilities, request flows, setup, resource use, failures and technology choices.

```mermaid
flowchart LR
  C([Browser or CLI]) --> G["gateway<br/>Traefik"]
  G --> F["web<br/>nginx, page files"]
  G --> A1["api-1<br/>Go"] & A2["api-2<br/>Go"]
  A1 & A2 --> V[("Valkey<br/>cache, limiter, stream")]
  A1 & A2 --> P[("PostgreSQL<br/>links, clicks")]
  V --> W["worker<br/>Go"] --> P

  classDef edge fill:#dbeafe,stroke:#2563eb,color:#111
  classDef app fill:#dcfce7,stroke:#16a34a,color:#111
  classDef data fill:#fef3c7,stroke:#d97706,color:#111
  class G,F edge
  class A1,A2,W app
  class V,P data
```

In the lab, cache and database traffic also passes through the `control` service so failures can be injected.

## Technology at a glance

| Job | We use | Why not the obvious alternative |
| --- | --- | --- |
| Backend | Go | Node.js ran the first version; replaced by project decision |
| Edge | Traefik | Open source nginx has no active health checks |
| Cache, rate limit, queue | Valkey | Memcached has no streams or scripts |
| Source of truth | PostgreSQL | Wide-column stores solve a scale we do not have |
| Click events | Valkey Streams | Kafka is more than one consumer needs |
| Running it | Docker Compose | Kubernetes is for many machines |

[Full reasoning and trade-offs](docs/architecture.md#11-technology-choices-why-this-and-why-not-that)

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

Measured on 10 December 2026 with `lab load 30 50` (30 seconds, 50 concurrent users), Go services
behind Traefik. One run.

| Measure | Result |
| --- | --- |
| Requests served | 221,109, about 7,370 per second on average |
| Throughput, per second | 5,063 to 9,127 requests |
| p50 latency, per second | 4.7 to 7.5 ms |
| p95 latency, per second | 12.0 to 26.8 ms |
| Cache hit ratio | 100% |
| Errors | 0 |

Machine: Intel Core i5-10400, 31.9 GB RAM, Windows 10 Pro (build 19045). Docker Desktop 4.84.0, Engine 29.6.2, with WSL 2 limited to 6 CPUs and 6 GB RAM.

The load generator ran in a container on the same machine, and a few unrelated containers were running too, so treat these as figures for this setup, not as the system's limit.

In the same setup, `lab test` passed with no failures and `lab run all` passed 12 of 12 scenarios.

The earlier TypeScript version behind nginx averaged about 3,470 requests per second in one run of the same command.

## Limits of this MVP

- One PostgreSQL and one Valkey: both are single points of failure.
- Clicks that happen while the cache is down are dropped and counted, not buffered.
- No authentication. Anyone who can reach the gateway can create links and use the lab controls, so it listens on localhost only.
- Links can point anywhere on http or https. A public service would need abuse screening.

## At 100 times the load

A CDN or edge cache in front of redirects, a replicated cache, read replicas, pre-allocated ID ranges per instance, and clicks moved to a log such as Kafka with a columnar store for analytics.
