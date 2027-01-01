# 0003. Retries, dead letters and channel isolation

## Context
Providers fail for a moment, for hours, or for one bad message.

## Options
1. Retry immediately: hammers a provider that is already struggling.
2. Fixed delay: every failed message returns at the same moment.
3. Exponential backoff with jitter and an attempt limit.

## Decision
Option 3. A timeout (5 s), `429` or `5xx` is temporary: wait a random time up to `min(base x 2^attempts, cap)`, for at most 8 attempts, then `dead`. Other `4xx` answers are permanent: `dead` at once. Production values are base 30 s and cap 1 hour; the lab uses seconds so a scenario can watch it. Attempts are counted at claim time, so a message that crashes workers also ends up `dead`.

Each channel has its own claim loop and concurrency limit, so a slow SMS provider cannot use up the slots for email.

## Cost of this decision
An outage longer than the retry window (about an hour with production values) sends messages to the dead list, to be queued again by hand. A circuit breaker would avoid spending attempts during a known outage; add it if the scenarios show the need. Unused slots of one channel cannot help another.

## Needed from the platform
The control service can break only `cache` and `database`. The build step must add a `provider` fault and allow a system without a cache. The same `provider` style of fault covers the open upstream item of system 02.
