# 0003. Fail open by default when Valkey is unavailable

## Context
If Valkey is down, or does not answer within 150 ms, the limiter cannot check or update a counter. It must still answer something, quickly.

## Options
1. Always fail closed: answer `503`. Protects the service absolutely, but turns a counter outage into a total outage.
2. Always fail open: let the request through. Keeps the API available, but leaves everything unprotected during the outage, including routes such as login that need the limit most.
3. A local in-memory limiter as a fallback: bounded protection during an outage, at the cost of the extra code and an approximation.
4. Choose per rule.

## Decision
Per rule, with `open` as the default. `failMode: open` lets the request through, marked `X-RateLimit-Bypass: true` and without a remaining count, so clients and operators can see that the request was not counted. `failMode: closed` answers `503`. Both give up after 150 ms, so a slow Valkey costs at most that, not the full latency. Fail-open and fail-closed decisions are counted per instance and shown by `/api/health`.

The fault is limited to the counter store. If PostgreSQL is down the rules in memory keep working (ADR 0004).

## Cost of this decision
During an outage, fail-open routes are unprotected, and a client that notices can send unlimited traffic. The `X-RateLimit-Bypass` header and the health counters make this visible but do not stop it. A local fallback limiter (option 3) is the next step if that is not acceptable.
