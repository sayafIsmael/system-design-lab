# Requirements

## Functional
- Evaluate rate-limit decisions for a request key (client IP, API key, or route) and return standard `X-RateLimit-Limit`, `X-RateLimit-Remaining`, `X-RateLimit-Reset`, and `Retry-After` headers.
- Create, list, and delete rate-limit rules (capacity, refill rate, key type, fail mode).
- Proxy or gate requests to a downstream target, returning `429 Too Many Requests` when a limit is exceeded.

## Targets (design goals, not yet measured)
- Rate-limit check overhead p95 under 5 ms inside the Docker network.
- Atomic, race-free counting across multiple stateless API instances.
- Configurable fail-open (default) or fail-closed behaviour when Valkey is unavailable.

## Out of scope
Billing, user accounts/OAuth, WAF or bot detection, multi-region counter synchronisation.
