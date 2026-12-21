# 02. Rate limiter and API gateway

> Protect downstream services from overload and abuse. The hard part: enforce accurate limits across stateless instances with very little overhead, even when the shared store fails.

## Run it

From the repository root, choose this system and start it (system 01 runs when `LAB_SYSTEM` is not set):

| Windows | macOS and Linux |
| --- | --- |
| `set LAB_SYSTEM=02` then `.\lab` | `LAB_SYSTEM=02 sh lab.sh` |

Only one system runs at a time: `lab down` the other first. Then try `check alice /orders`, `burst alice 20 /orders`, `rules`, `run all`, `break cache` and `heal` in the `lab>` terminal, or use the web page at <http://localhost:8080>.

## Architecture

**[Read the full documentation](docs/architecture.md):** responsibilities, request flows, data, setup, resource use, failures and technology choices.

```mermaid
flowchart LR
  C([Browser or CLI]) --> G["gateway<br/>Traefik"]
  G --> F["web<br/>nginx, page files"]
  G --> A1["api-1<br/>Go"] & A2["api-2<br/>Go"]
  A1 & A2 --> V[("Valkey<br/>token buckets")]
  A1 & A2 --> P[("PostgreSQL<br/>rules")]
  A1 & A2 -->|"allowed /gw/* requests"| U["upstream<br/>Go, protected service"]

  classDef edge fill:#dbeafe,stroke:#2563eb,color:#111
  classDef app fill:#dcfce7,stroke:#16a34a,color:#111
  classDef data fill:#fef3c7,stroke:#d97706,color:#111
  class G,F edge
  class A1,A2,U app
  class V,P data
```

In the lab, cache and database traffic also passes through the `control` service so failures can be injected. The upstream does not, so it cannot be broken that way.

## Technology at a glance

| Job | We use | Why not the obvious alternative |
| --- | --- | --- |
| Backend | Go | Repository standard for every system |
| Edge | Traefik | Repository standard; sets `X-Real-Ip` so a client cannot choose its own bucket |
| Algorithm | Token bucket | A fixed window allows twice the limit at a boundary; a sliding log stores every request |
| Counters | Valkey, one Lua script | `INCR` + `EXPIRE` can leave a key without a lifetime and cannot do bucket arithmetic |
| Rules | PostgreSQL, held in memory by each API | Reading the database on every check puts it on the hot path |
| Running it | Docker Compose | Kubernetes is for many machines |

[Full reasoning and trade-offs](docs/architecture.md#10-technology-choices-why-this-and-why-not-that)

## A check, step by step

```mermaid
sequenceDiagram
  participant C as Client
  participant G as Traefik
  participant A as API
  participant V as Valkey
  C->>G: POST /api/check (or GET /gw/orders)
  G->>A: forward with X-Real-Ip
  A->>A: most specific rule, from memory
  A->>V: EVALSHA token_bucket (bucket, capacity, refill, tokens)
  alt tokens available
    V-->>A: allowed, tokens left
    A-->>C: 200 + X-RateLimit-* (or the upstream's answer)
  else bucket empty
    V-->>A: refused, time until enough tokens
    A-->>C: 429 + Retry-After
  else Valkey slow or down (150 ms)
    A-->>C: 200 + X-RateLimit-Bypass (fail open) or 503 (fail closed)
  end
```

## What the scenarios prove

| Claim | Scenario |
| --- | --- |
| An allowed request reports its rule, limit, remaining tokens and reset time | `allow` |
| A burst is cut off at the capacity, refused with `Retry-After`, and the bucket refills | `limit` |
| Every key has its own bucket | `isolation` |
| A `route` rule shares one bucket between all keys | `route-bucket` |
| The most specific rule wins | `specific` |
| Rules can be created, updated (same name, same id), listed and deleted | `rules-crud` |
| A refused request never reaches the protected service | `guard` |
| A rule can limit per API key through the gateway, and a missing key is a 400 | `api-key` |
| Malformed checks are rejected before touching a counter | `invalid` |
| A client cannot choose its own bucket by forging its address | `spoofing` |
| Malformed rules are rejected, and the default rule is protected | `invalid-rules` |
| Two instances enforce one shared limit | `distributed` |
| A check adds little latency | `overhead` |
| A Valkey outage lets fail-open rules through marked and refuses fail-closed rules, then recovers | `cache-down` |
| A slow Valkey is given up on after 150 ms | `slow-cache` |
| A PostgreSQL outage does not stop limits being enforced, then recovers | `database-down` |

A test (`TestReadmeAndScenariosAgree`) fails if this table and `scenarios.go` disagree.

## Design documents

[Requirements](docs/requirements.md) · [Capacity](docs/capacity.md) · [Runbook](docs/runbook.md) · [Decisions](docs/adr/) · [API](api/openapi.yaml)

## Results

Measured on 21 December 2026 with `lab load 30 50` (30 seconds, 50 concurrent users sending `POST /api/check` for 50 keys, most of them for two hot keys), Go services behind Traefik. One run.

| Measure | Result |
| --- | --- |
| Requests served | 252,045, about 8,400 per second on average |
| Throughput, per second | 7,259 to 9,320 requests |
| p50 latency, per second | 4.7 to 5.9 ms |
| p95 latency, per second | 10.7 to 15.6 ms |
| Requests refused with 429 | 79% to 86% per second (the hot keys running out of tokens, which is the limiter working) |
| Errors (anything that is not 200 or 429) | 0 |

Machine: Intel Core i5-10400, 31.9 GB RAM, Windows 10 Pro (build 19045). Docker Engine 29.6.2 on Docker Desktop, with WSL 2 limited to 6 CPUs and 6 GB RAM.

The load generator ran in a container on the same machine as the system, and unrelated containers were running too, so treat these as figures for this setup, not as the system's limit. The p95 here includes queueing: 50 users keep every CPU busy. It is not the 5 ms design target, which is for one client at a time.

Other measurements, same machine, one run each:

| Measure | Result |
| --- | --- |
| `overhead` scenario: p95 of 100 sequential checks through Traefik | 1.2 ms |
| `distributed` scenario: 40 parallel checks over 2 instances, capacity 20 | exactly 20 allowed |
| Valkey memory per bucket (200,000 keys of the real shape) | 122 bytes |
| Valkey script ceiling (`valkey-benchmark`, 50 clients, the real script, inside the Valkey container) | about 50,000 per second |
| `lab run all` | 16 of 16 scenarios passed |

## Limits of this MVP

- One Valkey and one PostgreSQL: both are single points of failure. A Valkey outage turns the limiter into fail open or fail closed per rule, but it does not replace the counters.
- Valkey keeps no data on disk here, so a restart gives every client a full bucket.
- A rule change takes up to a second to reach the other API instance.
- Rates are whole tokens per second, at least 1: "1 per minute" cannot be expressed.
- API keys are counted, not verified. This is a limiter, not authentication.
- No authentication on rule management. Anyone who can reach the gateway can change rules and use the lab controls, so it listens on localhost only.
- On Docker Desktop all clients reach Traefik from one internal address, so all `ip` buckets look like one client in the lab.

## At 100 times the load

Shard buckets across a Valkey cluster by key (one node tops out near 50,000 checks per second, and one hot key cannot be spread), reserve batches of tokens in each API for very hot keys so most checks need no network call, run the limiter as an external authorisation service called by the edge instead of proxying bodies, push rule changes with a message bus instead of polling, and add a local in-memory fallback limiter for fail-open routes during a Valkey outage.
