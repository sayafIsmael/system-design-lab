# 0002. Atomic counters with Valkey Lua scripts

## Context
Multiple stateless `api` instances share rate-limit state in Valkey. A naive read-modify-write or `INCR` + `EXPIRE` pair has a race condition under concurrent requests.

## Options
1. In-memory counters per instance: no network hop, but effective limit multiplies by instance count.
2. Valkey `INCR` + `EXPIRE`: simple, but can leak keys without TTL if a crash occurs between commands, and does not fit token bucket math.
3. Valkey Lua script (`EVALSHA`): executes atomically on the Valkey server in a single round trip, using Valkey's `TIME` so instance clock skew cannot corrupt refills.

## Decision
Execute token-bucket refill and consumption inside a single Valkey Lua script.

## Cost of this decision
Valkey becomes a shared dependency on the hot path; we mitigate unavailability with a configurable fail mode (ADR 0003).
