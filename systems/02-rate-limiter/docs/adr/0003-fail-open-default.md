# 0003. Fail-open by default when Valkey is unavailable

## Context
If Valkey goes down or times out, the rate limiter cannot check or update distributed counters.

## Options
1. Fail-closed: reject all requests with `503 Service Unavailable`. Protects downstream services absolutely, but turns a cache outage into a total API outage.
2. Fail-open: allow requests through when Valkey is unreachable, marking the response with `X-RateLimit-Bypass: true`.

## Decision
Fail-open by default, with `failMode` (`open` or `closed`) configurable per rule so critical endpoints can opt into fail-closed.

## Cost of this decision
During a Valkey outage, downstream services are unprotected for fail-open rules until Valkey recovers.
