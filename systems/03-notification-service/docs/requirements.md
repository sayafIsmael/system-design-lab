# Requirements

## Functional

- **Accept.** `POST /api/notifications` takes a channel (`email`, `sms`, `push`), a user id, a recipient address, a message and an `Idempotency-Key`. It answers `202` only after the notification is stored.
- **Deliver.** Workers send queued notifications to a simulated provider, retrying temporary failures.
- **Track.** `GET /api/notifications/{id}` shows the status and every attempt. Statuses: `queued`, `sending`, `sent`, `dead`, `suppressed`.
- **Preferences.** A user can opt out of a channel. It is checked when sending, so an opt-out also stops messages already queued.
- **Dead letters.** List dead notifications and queue one again.

## Targets (design goals, none measured)

| Target | Planned scenario |
| --- | --- |
| No accepted notification is lost when a worker or the provider fails | `provider-down`, `worker-crash` |
| A repeated request with the same key creates one notification | `idempotent` |
| One provider message per notification in normal operation | `once` |
| A slow or failing channel does not delay the others | `slow-sms` |
| Temporary failures are retried; permanent ones are not | `retry`, `rejected` |
| Accept latency p95 under 50 ms while the provider is down | `provider-down` |
| First send attempt within 1 second when there is no backlog | `latency` |
| A database outage refuses new work with `503`, never a false `202` | `database-down` |

Scenario groups: happy path (`once`), bad input (`invalid`), scale (`latency`, `slow-sms`, `idempotent`), failure (the rest).

## Behaviour that is easy to get wrong

- `sent` means the provider accepted the message, not that a person received it.
- The same key with a different body is a `409`, not a silent replay.
- An opted-out notification is still accepted, then marked `suppressed`.

## Out of scope

Real providers, delivery receipts, templates, scheduled sends, ordering between messages, marketing campaigns, and authentication (the lab listens on localhost only, so idempotency keys are global).
