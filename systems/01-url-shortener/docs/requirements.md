# Requirements

## Functional
- Create a short link, with an optional alias and expiry.
- Redirect a short link to its destination.
- Count clicks.

## Targets (design goals, not yet measured)
- Cached redirect p95 under 20 ms inside the Docker network.
- Redirects keep working when the cache is down.
- A click may be counted late, never twice.

## Out of scope
Accounts, billing, custom domains, link editing, abuse screening.
