# 0001. Token bucket algorithm

## Context
The rate limiter must allow short bursts up to a configured capacity while enforcing a steady average rate, with minimal memory per key, and it must be explainable to API clients through response headers.

## Options
1. Fixed window counter: simple, but allows twice the limit around a window boundary.
2. Sliding window log: exact, but stores every request timestamp for every key.
3. Sliding window counter: an approximation from two windows. Cheap, but its error is hard to explain to a client.
4. Leaky bucket: smooths traffic into a steady stream instead of allowing a burst, which is not what most APIs want.
5. Token bucket: stores two numbers per key (tokens and last refill time) and naturally supports bursts.

## Decision
Use the token bucket. A rule defines `capacity` (the burst) and `refillPerSec` (the steady rate). Refill is computed when a request arrives, from the time since the last one, so nothing runs in the background. A request takes `tokens` tokens (1 by default); if the bucket has fewer, nothing is taken and the answer says how long until it will.

The headers follow from the bucket: `X-RateLimit-Limit` is the capacity, `X-RateLimit-Remaining` the whole tokens left, `X-RateLimit-Reset` the seconds until the bucket is full, `Retry-After` the seconds until the request would succeed.

## Cost of this decision
Two fields must be read, updated and written atomically per check, which needs a Lua script in Valkey rather than a single `INCR` (ADR 0002). The rate is a whole number of tokens per second, so a limit such as "1 per minute" cannot be expressed. Refill uses floating point, so a bucket can hold a fraction of a token; the answer always rounds down.
