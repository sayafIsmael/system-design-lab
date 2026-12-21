# System 02: how the rate limiter works

## 1. Overview

A rate limiter answers one question: may this client do this now? It is hard because the answer must be exact across several stateless servers, must cost almost nothing, and must still be sensible when the store that holds the counters is down.

```text
  client --> gateway (Traefik) --> api-1 / api-2 --> Valkey (token buckets)
                |                        |---------> PostgreSQL (rules, read into memory)
                |                        '---------> upstream (the protected service, via /gw/*)
                '--> web (nginx, page files)
```

Two ways to use it:

- **Check:** `POST /api/check` with a key, a route and a number of tokens. The caller decides what to do with the answer.
- **Guard:** `GET /gw/orders` (any method). The API applies the limit, then forwards the request to the upstream, or refuses it with 429.

## 2. Who does what

| Service | Built with | Job | If it fails |
| --- | --- | --- | --- |
| gateway | Traefik | Routes, sets `X-Real-Ip`, balances the two APIs, health checks | The site is unreachable: it is the only entry point |
| web | nginx | Serves the page files | The page does not load. The API keeps working |
| api-1, api-2 | Go | Match the rule, take tokens, manage rules, guard the upstream | The gateway uses the other |
| cache | Valkey | Token buckets, one atomic script | Each rule fails open (marked bypass) or closed (503) |
| database | PostgreSQL | Rules | Limits keep being enforced from memory. Rule changes answer 503 |
| upstream | Go | The protected service | `/gw/*` answers 502 or 504. Checks are unaffected |
| control | Go | Fault proxy, scenarios, load generator | The APIs lose Valkey and PostgreSQL, because that traffic passes through it |

### Where the code lives

| Path | What |
| --- | --- |
| `services/api/` | The API: handlers, headers, proxy, health |
| `services/limiter/rules.go` | Rule type, validation, pattern matching, bucket keys |
| `services/limiter/bucket.go` | The Lua script and the Valkey client |
| `services/limiter/store.go` | PostgreSQL access |
| `services/limiter/snapshot.go` | Rules in memory and how they refresh |
| `services/limiter/check.go` | Validation of a check request |
| `services/upstream/` | The protected service |
| `system.go`, `scenarios.go`, `load.go` | What the terminal, the page and the control service show and run |

## 3. A check

1. `POST /api/check {key, route, tokens}` reaches the gateway, which picks an API.
2. The API validates the input (key characters and length, a route that starts with `/`, whole tokens from 1 to 100). Bad input is a 400 before any counter is touched.
3. It picks the rule from its in-memory copy: the most specific pattern wins (exact path, then the longest prefix, then `*`). If the request asks for more tokens than the rule's capacity the answer is 400, because it can never succeed.
4. It runs the bucket script in Valkey. The script reads Valkey's clock, adds `elapsed × refill` tokens up to the capacity, takes the tokens if there are enough, stores the bucket and sets its lifetime. All of it is one atomic step.
5. It answers 200, or 429 with `Retry-After`. Headers: `X-RateLimit-Rule`, `-Limit`, `-Remaining`, `-Reset`.
6. If Valkey does not answer within 150 ms the rule's fail mode applies: `open` answers 200 with `X-RateLimit-Bypass: true`, `closed` answers 503.

Why a token bucket: a burst is allowed up to the capacity, then only the refill rate, and the state is two numbers ([ADR 0001](adr/0001-rate-limit-algorithm.md)). Why one script: [ADR 0002](adr/0002-valkey-atomic-lua.md).

## 4. Guarding a service

`GET /gw/orders?page=1` is limited by the rule for `/orders`. The identity depends on the rule: the client address for `ip` (Traefik sets it and discards what the client sent), the `X-Api-Key` header for `api_key`, nothing for `route` (one bucket for everybody). A refused request is answered by the API and never reaches the upstream. An allowed one is forwarded with its query and body, and the answer is returned with the limit headers added. If the upstream cannot be reached the answer is 502, or 504 after 2 seconds. See [ADR 0005](adr/0005-identity-and-guard.md).

## 5. Rules and how they spread

Rules are rows in PostgreSQL. Every API keeps all of them in memory, so a check never waits for the database. Each API asks the database once a second for a fingerprint (`count(*)` and `max(updated_at)`) and reloads only when it changed. The API that handles a write reloads at once. A write with the name of an existing rule updates it and keeps its id, so repeating a request is harmless. The rule named `default` (pattern `*`) always exists and cannot be deleted. If the database is down the last rules stay in use and `/api/health` says `stale`. See [ADR 0004](adr/0004-rules-in-memory.md).

## 6. Data

**Valkey:** one hash per bucket, `rl:{rule id}:{identity}` (or `rl:{rule id}:-` for a `route` rule), with fields `tokens` and `at` (milliseconds, Valkey's clock). It expires when the bucket would be full again, so expiry loses nothing. No persistence: a restart gives every client a full bucket.

**PostgreSQL:** one table.

```text
rules(id PK, name UNIQUE, key_type, route_pattern, capacity, refill_per_s, fail_mode, created_at, updated_at)
```

`key_type` is `ip`, `api_key` or `route`. `fail_mode` is `open` or `closed`. Capacity and refill are 1 to 1,000,000, enforced by CHECK constraints as well as by the API. The schema is applied by the APIs at start-up under an advisory lock, so two instances starting together do not clash.

## 7. How it is set up

`docker compose -f systems/02-rate-limiter/compose.yaml up --build`, or `LAB_SYSTEM=02` with the `lab` launcher. Compose starts: `postgres`, `valkey`, `control` (the fault proxy that both APIs reach them through), `upstream`, `api-1`, `api-2`, `web`, `gateway`. Start-up order follows health checks. The gateway binds to `127.0.0.1` only. All images are built from the one `platform/docker/Dockerfile` with `SYSTEM=02-rate-limiter`, which builds every program under `services/`.

Settings (environment variables, defaults in the compose file): `DATABASE_URL`, `VALKEY_URL`, `UPSTREAM_URL`, `INSTANCE`, `PORT`, `LAB_PORT`, `POSTGRES_PASSWORD` (a local-only demo value).

## 8. Resource use and capacity

See [capacity](capacity.md) for the arithmetic. In short: a bucket takes about 122 bytes in Valkey (measured), so a million active keys need about 122 MB; Valkey executes the script about 50,000 times a second on the lab machine (measured); a check makes no database call.

## 9. When something fails

| Fault | What happens | Proved by |
| --- | --- | --- |
| Valkey down | Fail-open rules let requests through, marked `X-RateLimit-Bypass`; fail-closed rules answer 503; health says degraded; recovery is automatic | `cache-down` |
| Valkey slow | The limiter gives up after 150 ms, so requests are not slowed by more than that | `slow-cache` |
| PostgreSQL down | Checks keep using the rules in memory; rule changes and listing answer 503; recovery is automatic | `database-down` |
| One API down | Traefik's health check (every 2 s) removes it; a retry covers the gap | not a scenario: try `lab stop api-1` and keep checking |
| Upstream down | `/gw/*` answers 502 or 504; checks are unaffected | not simulated: the control service can only break Valkey and PostgreSQL |

## 10. Technology choices: why this, and why not that

| Choice | Why | Why not the alternatives |
| --- | --- | --- |
| Go | Repository standard for every backend | Not open for debate per system |
| Traefik | Repository standard; active health checks; sets `X-Real-Ip` | nginx open source has no active health checks |
| Token bucket | Burst plus steady rate, two numbers per key, easy to explain in headers | Fixed window (boundary burst), sliding log (memory), leaky bucket (no burst) |
| Valkey with one Lua script | Atomic, one round trip, server clock | `INCR`+`EXPIRE` (race, leaked keys), per-instance counters (limit multiplies), `WATCH`/`MULTI` (retries) |
| PostgreSQL plus memory for rules | Durable, and off the hot path | Read per check (database on the hot path), TTL cache (stale deletes), a message bus (too much for one system) |
| Per-rule fail mode | Availability for most routes, safety for a few | Always open (login unprotected), always closed (outage amplifier) |
| Gateway mode inside the API | One place to prove "refused requests never reach the service" | Traefik's built-in rate limit (counters per gateway instance, rules not in the database) |
| Plain JavaScript and SVG | No build step, strict content security policy | A framework is more than a few views need |

### If the load grew 100 times

See "At 100 times the load" in the [README](../README.md#at-100-times-the-load).
