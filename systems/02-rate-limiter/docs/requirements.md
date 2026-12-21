# Requirements

## Functional

- **Decide.** `POST /api/check` answers "may this key use this route now?" for a key (client address, API key or any identity), a route and a number of tokens. It answers 200 or 429 and always returns the standard headers: `X-RateLimit-Limit`, `X-RateLimit-Remaining`, `X-RateLimit-Reset`, and `Retry-After` when refused.
- **Guard.** `ANY /gw/{path}` limits a request to a protected service, then forwards it. A refused request never reaches the service. The identity is the client address (`X-Real-Ip`, set by the gateway) or the `X-Api-Key` header, depending on the rule.
- **Rules.** Create, update, list and delete rules. A rule has a name, a route pattern, a key type (`ip`, `api_key` or `route`), a capacity (burst), a refill rate per second and a fail mode (`open` or `closed`). Writing a name that exists updates that rule.
- **Matching.** A route pattern is `*`, an exact path such as `/orders`, or a prefix such as `/orders/*`. The most specific rule wins. A rule named `default` with pattern `*` always exists.
- **Key types.** `ip` and `api_key` give every identity its own bucket. `route` gives everybody one shared bucket, for limits that protect the service rather than the client.

## Targets (design goals)

| Target | How it is checked |
| --- | --- |
| Check overhead p95 under 5 ms for one client at a time, through the gateway | `overhead` scenario (its own bound is a loose 50 ms, so it only catches regressions); measured value in the README |
| Exact, race-free counting across stateless instances | `distributed` scenario: two instances, 40 parallel requests, exactly the capacity allowed |
| Rule changes seen by every instance within 2 seconds | `allow` and every scenario that creates a rule wait for it; the design is one second of polling (ADR 0004) |
| Counter store outage never takes the API down, unless a rule asks for it | `cache-down` and `slow-cache` scenarios |
| Database outage never stops limits being enforced | `database-down` scenario |
| Throughput of 30,000 checks per second at peak (planning figure, see [capacity](capacity.md)) | Not claimed: the lab measures one machine, see the README results |

## Behaviour that is easy to get wrong

- A request that asks for more tokens than the rule's capacity can never succeed, so it is a `400`, not a `429`.
- If no rule matches (only possible if the default rule was removed from the database by hand) the request is allowed and reported as `X-RateLimit-Rule: none`.
- Fail open means "let it through and say so": the response carries `X-RateLimit-Bypass: true` and no remaining count.
- Rates are whole tokens per second, at least 1. Slower rates such as 1 per minute are out of scope for this MVP.

## Out of scope

Billing and quotas per plan, user accounts and OAuth, WAF or bot detection, multi-region counter synchronisation, authentication of the rule management endpoints (the lab listens on localhost only).
