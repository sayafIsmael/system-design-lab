# 0002. At least once, with duplicates suppressed where possible

## Context
A worker can die after the provider accepted a message and before it recorded that. It cannot tell whether the message went out.

## Options
1. At most once: record first, then send. A crash loses the message.
2. At least once: send, then record. A crash repeats the send.
3. Exactly once: not achievable across a network unless the provider removes duplicates.

## Decision
Option 2. Callers send an `Idempotency-Key`, which is unique in the database, so their retries create nothing new. Workers pass the notification id to the provider, which ignores an id it has already accepted. The simulated provider does this.

## Cost of this decision
With a real provider that does not remove duplicates, a user can occasionally receive a message twice. The documentation must say "at least once", never "exactly once".
