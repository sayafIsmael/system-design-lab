# 0001. Token bucket algorithm

## Context
The rate limiter must allow short bursts up to a configured capacity while enforcing a steady average rate, with minimal memory per key.

## Options
1. Fixed window counter: simple, but allows 2× bursts at window boundaries.
2. Sliding window log: exact, but stores every request timestamp in memory.
3. Token bucket: stores only two numbers per key (remaining tokens and last refill timestamp) and naturally supports bursts.

## Decision
Use the token bucket algorithm. Each rule defines `capacity` (burst size) and `refillPerSec` (steady rate).

## Cost of this decision
Two fields must be read, updated, and written atomically per check, which requires a Lua script in Valkey rather than a single `INCR`.
