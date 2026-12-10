# System 01: how the URL shortener works

This page explains what runs, who is responsible for what, how a request travels, how it is set up and what it uses.

> **Current version:** Go services behind a Traefik gateway ([ADR 0005](adr/0005-go-backend.md)). Gateway decision: [ADR 0006](adr/0006-traefik-edge.md).

**Contents:** [Overview](#1-overview) · [Responsibilities](#2-who-does-what) · [Redirect](#3-redirect-a-short-link) · [Create](#4-create-a-short-link) · [Clicks](#5-count-clicks) · [Data](#6-data) · [Setup](#7-how-it-is-set-up) · [Resources](#8-resource-use) · [Failures](#9-when-something-fails) · [Best practices](#10-best-practices-done-and-missing) · [Technology choices](#11-technology-choices-why-this-and-why-not-that)

## 1. Overview

A short link turns into a redirect. Reads far outnumber writes, so the design keeps reads away from the database.

```mermaid
flowchart LR
  U([Browser or CLI]) -->|":8080"| G["<b>gateway</b><br/>Traefik"]
  G -->|"page files"| F["<b>web</b><br/>nginx"]
  subgraph stateless["Stateless: add more to scale"]
    A1["<b>api-1</b><br/>Go"]
    A2["<b>api-2</b><br/>Go"]
  end
  G --> A1 & A2
  G -->|"/lab/*"| C
  A1 & A2 --> C{{"<b>control</b><br/>Go, fault proxy"}}
  C -->|":6379"| V[("<b>cache</b><br/>Valkey")]
  C -->|":5432"| P[("<b>database</b><br/>PostgreSQL")]
  W["<b>worker</b><br/>Go"] --> C

  classDef edge fill:#dbeafe,stroke:#2563eb,color:#111
  classDef app fill:#dcfce7,stroke:#16a34a,color:#111
  classDef data fill:#fef3c7,stroke:#d97706,color:#111
  classDef lab fill:#f3f4f6,stroke:#6b7280,color:#111,stroke-dasharray:5 5
  class G,F edge
  class A1,A2,W app
  class V,P data
  class C lab
```

Blue is the edge, green is application code, amber holds data. The dashed `control` node exists so this lab can break things on purpose; a production system would not route data through it.

## 2. Who does what

| Node | Technology | Responsible for | Not responsible for | Keeps state? |
| --- | --- | --- | --- | --- |
| `gateway` | Traefik 3.8 | Routing, load balancing, API health checks, security headers, request size limit | Business rules, serving files | No |
| `web` | nginx | The web page files, reached only through the gateway | The API and redirects | No |
| `api-1`, `api-2` | Go 1.27 | Validate input, rate limit, create links, redirect, queue clicks | Saving clicks | Only clicks not yet sent, in memory |
| `cache` (`valkey`) | Valkey 9 | Cached links, rate limit buckets, click stream | Being the source of truth | Memory only |
| `database` (`postgres`) | PostgreSQL 19 | Links, clicks, code sequence | Serving hot reads | Yes, volume `pgdata` |
| `worker` | Go | Move clicks from the stream to the database | Answering requests | No |
| `control` | Go | Fault proxy, scenarios, load generator | Link logic | Faults and load results, in memory |
| `cli`, `test` | Go | The `lab>` terminal and `lab test`, started on demand | Running all the time | No |

### Where the code lives

| Concern | File |
| --- | --- |
| HTTP routes and cache-aside | [services/api/main.go](../services/api/main.go) |
| Click consumer | [services/worker/main.go](../services/worker/main.go) |
| Database queries | [services/shortener/store.go](../services/shortener/store.go) |
| Cache client and rate limit script | [services/shortener/cache.go](../services/shortener/cache.go) |
| Short code generation | [services/shortener/shortcode.go](../services/shortener/shortcode.go) |
| Input rules | [services/shortener/validate.go](../services/shortener/validate.go) |
| Service list and request flows | [system.go](../system.go) |
| Scenarios | [scenarios.go](../scenarios.go) |
| Routing | [gateway/dynamic.yml](../gateway/dynamic.yml), [gateway/traefik.yml](../gateway/traefik.yml) |
| Static file server | [gateway/nginx.conf](../gateway/nginx.conf) |
| Containers | [compose.yaml](../compose.yaml) |

## 3. Redirect a short link

```mermaid
sequenceDiagram
  autonumber
  participant U as Client
  participant G as gateway
  participant A as API
  participant V as cache
  participant P as database
  U->>G: GET /abc1234
  G->>A: pick api-1 or api-2
  A->>V: GET link:abc1234
  alt hit (the common case)
    V-->>A: destination
  else miss
    A->>P: SELECT link
    P-->>A: row or nothing
    A->>V: SET, up to 1 hour (30 s if not found or expired)
  end
  A-)V: queue the click, XADD in the background
  A-->>U: 302, 404 or 410
```

- **Why 302 and not 301:** browsers remember a 301, which would hide clicks and expiry.
- **Why "not found" is cached:** repeated wrong codes do not reach the database.
- **Expiry:** a link is never cached for longer than it has left to live.

## 4. Create a short link

```mermaid
sequenceDiagram
  autonumber
  participant U as Client
  participant A as API
  participant V as cache
  participant P as database
  U->>A: POST /api/links
  A->>V: take a rate limit token
  alt no token left
    A-->>U: 429
  else allowed, or cache is down
    A->>A: validate: http or https only
    A->>P: next sequence number
    A->>A: encode as 7 base62 characters
    A->>P: INSERT, unique on code
    A->>V: DEL old "not found" entry
    A-->>U: 201 with the short URL
  end
```

The rate limit is a token bucket per client address: bursts of 20, refilled at 10 a second, shared by both APIs because it lives in the cache. With a custom alias the sequence step is skipped, and a taken alias answers 409.

## 5. Count clicks

```mermaid
flowchart LR
  A[API] -->|"does not wait"| Q["queue in the API<br/>up to 10,000"]
  Q -->|"XADD, up to 200 at once"| S[["stream: clicks<br/>about 100,000 entries kept"]]
  S -->|"XREADGROUP, up to 500"| W[worker]
  W -->|"batch INSERT, skip duplicates"| P[(clicks table)]
  W -->|"XACK after the insert succeeds"| S
```

- **From the stream, delivery is at least once.** If the worker stops between insert and acknowledge, the batch is read again. The stream entry ID is the table's primary key, so nothing is counted twice.
- **Clicks can be lost** in these cases: the API's queue is full or the cache cannot be written (both counted as dropped); the API stops with clicks still queued (not counted); the worker is behind by more than about 100,000 clicks, so the oldest are trimmed; or the cache restarts, since it keeps nothing on disk.

## 6. Data

```mermaid
erDiagram
  LINKS ||--o{ CLICKS : "code (not a foreign key)"
  LINKS {
    text code PK "7 characters or an alias"
    text url
    timestamptz expires_at "optional"
    timestamptz created_at "indexed"
  }
  CLICKS {
    text event_id PK "stream entry id"
    text code "indexed"
    timestamptz clicked_at
  }
```

| Cache key | Holds | Lifetime |
| --- | --- | --- |
| `link:<code>` | Destination, `404` or `410` | Up to 1 hour, 30 s for 404 and 410 |
| `rate:<address>` | Token bucket | A few seconds after last use |
| `clicks` | Click stream | Trimmed to about 100,000 entries |

## 7. How it is set up

`.\lab up` builds two images and starts the containers in dependency order, waiting for health checks.

```mermaid
flowchart LR
  P[postgres] --> A["api-1, api-2"]
  V[valkey] --> A
  C[control] --> A
  A --> G[gateway]
  F[web] --> G
  A --> W[worker]
```

At start each API applies [db/001_init.sql](../db/001_init.sql). A database lock lets only one do it at a time.

| Port | Where | Used for | Reachable from your PC? |
| --- | --- | --- | --- |
| 8080 → 80 | gateway | Web page, API, lab controls | Yes, from this PC only |
| 8082 | gateway | Its own health check | No |
| 80 | web | Page files | No |
| 3000 | api-1, api-2 | HTTP API | No |
| 8474 | control | Lab API | No, only through the gateway |
| 6390, 5440 | control | Proxies to cache and database | No |
| 6379 | valkey | Cache | No |
| 5432 | postgres | Database | No |

| Setting | Value |
| --- | --- |
| Settings you can change | `LAB_PORT`, `POSTGRES_PASSWORD` (see `.env.example`) |
| Database connections | 10 per API at most |
| Database timeouts | 800 ms to connect, 3 s per query |
| Cache timeouts | 150 ms per read or write, so a slow cache does not stall a request |
| Gateway failover | Checks each API every 2 s, 1 s to connect, retries once |
| Gateway connections | Up to 200 idle connections kept per API (`maxIdleConnsPerHost`). Without it Traefik reconnected constantly and throughput fell |
| Cache memory | 128 MB, evicting only keys that have a lifetime |
| Restart policy | `unless-stopped` (`cli` never) |

The gateway has no dashboard and no access to the Docker socket.

## 8. Resource use

Measured with `docker stats` on 10 December 2026 on the Go services behind Traefik, on an Intel i5-10400 with 31.9 GB RAM and Docker limited to 6 CPUs and 6 GB. Load: 50 users for 30 seconds, 262,323 requests, 0 errors, one run. Three samples under load and one at rest, so treat them as indications.

**100% CPU means one core.**

| Node | CPU at rest | CPU under load | Memory at rest | Memory under load |
| --- | --- | --- | --- | --- |
| gateway | 7.3% | 156 to 168% | 49 MiB | 61 to 63 MiB |
| control | 0.4% | 126 to 133% | 12 MiB | 28 to 29 MiB |
| api-1 | 0.3% | 69 to 75% | 11 MiB | 18 to 19 MiB |
| api-2 | 0.2% | 71 to 77% | 11 MiB | 16 to 17 MiB |
| valkey | 2.6% | 33 to 38% | 18 MiB | 18 to 19 MiB |
| postgres | 0.1% | 31 to 35% | 238 MiB | 259 to 260 MiB |
| worker | 0.0% | 4 to 5% | 7 MiB | 11 MiB |
| web | 0.0% | 0 to 3% | 9 MiB | 8 to 9 MiB |

```mermaid
pie showData title CPU under load, median of three samples (percent of one core)
  "gateway (Traefik)" : 162
  "control (load generator and proxy)" : 129
  "api-1" : 72
  "api-2" : 72
  "valkey" : 36
  "postgres" : 32
  "worker" : 4
  "web" : 3
```

**What this says**

- The Go APIs stayed under 20 MiB each under load.
- The gateway used the most CPU, about as much as both APIs together.
- `control` generates the load and also proxies the data traffic, so the test tool competes with the system it measures. These runs do not show the system's limit.

| Image | Size | Used by |
| --- | --- | --- |
| `sdlab/url-shortener-test:dev` | 903 MB | `lab test` only |
| `postgres:19-alpine` | 452 MB | postgres |
| `sdlab/url-shortener-gateway:dev` | 293 MB | gateway |
| `sdlab/url-shortener-web:dev` | 101 MB | web |
| `valkey/valkey:9-alpine` | 75 MB | valkey |
| `sdlab/url-shortener-app:dev` | 71 MB | api, worker, control, cli |

## 9. When something fails

| Failure | What users see | Recovery | Proven by scenario |
| --- | --- | --- | --- |
| One API stops | Nothing, the gateway sends traffic to the other | `lab start api-1` | Not covered |
| Web file server stops | The page does not load; redirects and the API work | `lab start web` | Not covered |
| Cache down | Redirects work from the database; no rate limit; clicks dropped | Automatic | `cache-down` |
| Database down | Cached links work; others and new links get 503 | Automatic | `database-down` |
| Database slow | Cached links stay fast; misses wait | Automatic | `slow-database` |
| Worker stops | Nothing; click counts lag | `lab start worker` | Not covered |
| Gateway stops | Site unreachable | Restarts by itself after a crash | Not covered |

Step-by-step fixes are in the [runbook](runbook.md).

## 10. Best practices: done and missing

**In place**

- Stateless APIs behind a load balancer that checks their health
- Health checks on every long-running service except the worker
- Timeouts on database calls and gateway connections
- Idempotent click processing
- Input validation and a request size limit
- Go service containers run as a non-root user
- Only the gateway is published, on localhost
- Security headers on the web page
- Written decisions, and scenarios that test the main claims

**Missing before real use**

| Gap | Risk | Next step |
| --- | --- | --- |
| No CPU or memory limits | One container can starve the rest | Measure the Go services, then set limits |
| Worker has no health check | A stuck worker goes unnoticed | Add a heartbeat |
| No metrics, dashboards or tracing | Problems are hard to see | Prometheus and Grafana (on the [roadmap](../../../docs/ROADMAP.md)) |
| One database, one cache | Single points of failure | Replicas and failover |
| No backups | Losing the volume loses all links | Scheduled `pg_dump` and a tested restore |
| No authentication | Anyone who can reach it can create links and use lab controls | Add it before exposing the gateway |
| Local default password, no TLS | Unsafe outside one machine | Secrets store and TLS at the gateway |
| Image tags not pinned by digest, no log rotation | Builds can change; logs can grow | Pin digests, cap log size |
| No CI pipeline | Checks run only by hand | Run typecheck, checks and tests on every push |

## 11. Technology choices: why this, and why not that

```mermaid
flowchart LR
  subgraph need["What the system needs"]
    direction TB
    n1[Route and balance requests]
    n2[Run business logic]
    n3[Answer reads fast]
    n4[Never lose a link]
    n5[Count clicks without waiting]
  end
  subgraph chosen["What we use"]
    direction TB
    t1[Traefik]
    t2[Go]
    t3[Valkey]
    t4[PostgreSQL]
    t5[Valkey Streams]
  end
  n1 --> t1
  n2 --> t2
  n3 --> t3
  n4 --> t4
  n5 --> t5
```

The rule: add a technology only when a requirement needs it. A choice we cannot explain does not belong in the system.

| Job | We use | Why | Why not the alternatives | We would change when |
| --- | --- | --- | --- | --- |
| Backend | **Go** | One compiled language for every service and tool, small programs, simple concurrency | **Node.js** ran the first version and was replaced by project decision ([ADR 0005](adr/0005-go-backend.md)). **Java or .NET** would work with a heavier runtime. **Rust** is slower to write and read for teaching code | Not planned |
| Edge | **Traefik** | Chosen by project decision ([ADR 0006](adr/0006-traefik-edge.md)). Active health checks and retry between the two APIs, short file configuration, no Docker socket | **Open source nginx** has no active health checks; it still serves the page files. **Envoy** needs far more configuration. A **cloud load balancer** cannot run on one PC | We run behind a managed cloud edge |
| Cache and rate limit | **Valkey** | Key lookups, atomic scripts and streams in one server | **Redis** would work the same; Valkey is the openly licensed fork. **Memcached** has no streams or scripts. An **in-process cache** is not shared between APIs | One node is not enough: add replicas |
| Source of truth | **PostgreSQL** | A unique constraint settles alias races; a sequence gives codes without collisions ([ADR 0002](adr/0002-short-codes.md)) | **MySQL** would work too. **Cassandra or DynamoDB** are built for a scale we do not have. **MongoDB** adds nothing for two simple tables | Storage nears the estimated 3 TB |
| Click events | **Valkey Streams** | Consumer groups with acknowledgement, no extra system ([ADR 0004](adr/0004-streams-and-fail-open.md)) | **Kafka** is a durable log for many consumers; we have one. **RabbitMQ** is another server for one queue. **Writing during the redirect** makes every user wait | Clicks must not be lost, need replay, or gain consumers |
| Running it | **Docker Compose** | One command on one machine | **Kubernetes** solves scheduling across machines; we have one. **Manual installs** differ on every computer | More than one host |
| Web page | **Plain JavaScript and SVG** | No build step, strict content security policy | **React or Vue** add a bundler for a few views. **Chart libraries** are not needed for two line charts | The page becomes a product |
| Failures and load | **Own control service** | One place for faults, scenarios and load, used by page and terminal | **Toxiproxy** covers faults only. **k6** is a stronger load tester and the better tool for real capacity tests | We measure true limits |

**What each choice costs us**

- Traefik cannot serve files, so a separate `web` service is needed, and it used about twice the CPU of nginx for similar throughput in the ADR 0006 runs.
- One Valkey doing three jobs means one failure affects all three ([section 9](#9-when-something-fails)).
- A database sequence means every new link needs the database.
- Streams without disk persistence can lose clicks ([section 5](#5-count-clicks)).
- Compose gives no failover across machines.

### If the load grew 100 times

```mermaid
flowchart LR
  A["Today<br/>1 machine"] --> B["Edge cache or CDN<br/>for redirects"]
  B --> C["Replicated cache and<br/>database read replicas"]
  C --> D["ID ranges per API<br/>and sharded links"]
  D --> E["Kafka for clicks and a<br/>columnar analytics store"]
```

The order is a plan, not a measurement: measure first, then add the step that removes the real bottleneck. The design targets in [capacity.md](capacity.md) are assumptions for the exercise.
