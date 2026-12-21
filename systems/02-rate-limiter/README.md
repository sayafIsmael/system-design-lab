# 02. Rate limiter and API gateway

> Protect downstream services from overload and abuse. The hard part: enforce accurate limits across stateless instances with sub-millisecond overhead, even when the shared store fails.

## Run it

From the repository root, using Docker Compose against this system:

```sh
docker compose -f systems/02-rate-limiter/compose.yaml up --build
```

## Architecture

```mermaid
flowchart LR
  C([Browser or CLI]) --> G["gateway<br/>Traefik"]
  G --> F["web<br/>nginx, page files"]
  G --> A1["api-1<br/>Go"] & A2["api-2<br/>Go"]
  A1 & A2 --> V[("Valkey<br/>counters, token buckets")]
  A1 & A2 --> P[("PostgreSQL<br/>rate limit rules")]
  A1 & A2 --> U["upstream<br/>echo target"]

  classDef edge fill:#dbeafe,stroke:#2563eb,color:#111
  classDef app fill:#dcfce7,stroke:#16a34a,color:#111
  classDef data fill:#fef3c7,stroke:#d97706,color:#111
  class G,F edge
  class A1,A2,U app
  class V,P data
```

In the lab, cache and database traffic also passes through the `control` service so failures can be injected.

## Technology at a glance

| Job | We use | Why not the obvious alternative |
| --- | --- | --- |
| Backend | Go | Repository standard (`docs/SYSTEM_GUIDE.md`) |
| Edge | Traefik | Repository standard; active health checks and `X-Real-Ip` handling |
| Counters | Valkey | Atomic Lua scripts avoid `INCR` + `EXPIRE` race conditions |
| Rule store | PostgreSQL | Durable source of truth for rules and fail-mode configuration |
| Running it | Docker Compose | Single-command local lab |

## Request check, step by step

```mermaid
sequenceDiagram
  participant C as Client
  participant G as Traefik
  participant A as Rate Limiter API
  participant V as Valkey
  C->>G: POST /api/check (or proxied request)
  G->>A: Forward with X-Real-Ip
  A->>V: EVALSHA token_bucket (key, capacity, refill, now)
  alt allowed
    V-->>A: allowed=1, remaining, reset
    A-->>C: 200 OK + X-RateLimit-* headers
  else exceeded
    V-->>A: allowed=0, retry_after
    A-->>C: 429 Too Many Requests + Retry-After
  else Valkey down
    A-->>C: 200 OK (fail-open) or 503 (fail-closed) per rule
  end
```

## What the scenarios will prove

| Claim | Scenario |
| --- | --- |
| Allowed requests succeed with rate-limit headers | `allow` |
| Bursts beyond capacity are rejected with 429 and `Retry-After` | `limit` |
| Instances share the same counter | `distributed` |
| Malformed rules and keys are rejected at the edge | `invalid` |
| Fail-open preserves availability when Valkey is down | `cache-down` |
| Cached rules survive a database outage | `database-down` |

## Design documents

[Requirements](docs/requirements.md) · [Capacity](docs/capacity.md) · [Runbook](docs/runbook.md) · [Decisions](docs/adr/) · [API](api/openapi.yaml)

## Results

Not yet measured. (Scaffolded; implementation pending.)

## Limits of this MVP

- Single Valkey and single PostgreSQL instance: both are single points of failure.
- Clock skew between instances is avoided by using Valkey server time (`TIME`) inside the Lua script, or a single control clock.
- No authentication on rule management endpoints; intended for localhost lab use only.

## At 100 times the load

Consistent-hash sharding across a Valkey cluster by rate-limit key, local in-memory token batching (reserving N tokens at a time) for ultra-hot keys, and read replicas or config push (e.g. etcd/NATS) for rule distribution.
