# 0002. Atomic counters with a Valkey Lua script

## Context
Several stateless `api` instances share rate limit state in Valkey. A read, change, write sequence from two instances at once loses updates, and instances disagree about the time.

## Options
1. Counters in each instance's memory: no network hop, but the effective limit is multiplied by the number of instances, and a restart forgets everything.
2. `INCR` and `EXPIRE`: simple, but a crash between the two commands leaves a key without a lifetime, and it does not fit token bucket arithmetic.
3. `WATCH` and `MULTI`: retries under contention, and several round trips per check.
4. A Lua script run with `EVALSHA`: executes atomically on the Valkey server, in one round trip.

## Decision
Refill and take run inside one Lua script (`services/limiter/bucket.go`). The script reads the time with Valkey's own `TIME` command, so the clocks of the API instances never matter, and it is passed only the capacity, the refill rate and the number of tokens. The bucket key is `rl:{rule id}:{identity}` (or `rl:{rule id}:-` for a `route` rule), so two rules never share a bucket and a client cannot reach another rule's bucket through its own key.

The script sets the key's lifetime to the time the bucket needs to fill from empty, plus one second. A key that has expired is the same as a full bucket, so nothing is lost and idle keys disappear by themselves.

## Cost of this decision
Valkey is on the hot path of every check, and one Valkey node executes the scripts one at a time. The measured ceiling is about 50,000 per second for one node on the lab machine ([capacity](../capacity.md)). Unavailability is handled by the fail mode of each rule (ADR 0003). The script must stay short: a long script blocks every other client.
