/** Valkey access. Every call may fail; callers decide how to degrade. */
import { Redis } from 'ioredis';
import { str } from '../../../platform/lib/env.ts';

export const CLICK_STREAM = 'clicks';

export function createCache(options: { blocking?: boolean } = {}) {
  const client = new Redis(str('VALKEY_URL', 'redis://localhost:6379'), {
    enableOfflineQueue: false,
    maxRetriesPerRequest: 0,
    connectTimeout: 500,
    // A slow cache must never be slower than asking the database.
    ...(options.blocking ? {} : { commandTimeout: 150 }),
    retryStrategy: () => 250,
  });
  client.on('error', () => { /* reported through health checks, not log spam */ });
  return client;
}

/** Token bucket, evaluated atomically inside Valkey. Returns [allowed, tokensLeft]. */
export const TOKEN_BUCKET = `
local capacity, refill = tonumber(ARGV[1]), tonumber(ARGV[2])
local time = redis.call('TIME')
local now = tonumber(time[1]) + tonumber(time[2]) / 1000000
local state = redis.call('HMGET', KEYS[1], 'tokens', 'at')
local tokens = tonumber(state[1]) or capacity
local at = tonumber(state[2]) or now
tokens = math.min(capacity, tokens + (now - at) * refill)
local allowed = 0
if tokens >= 1 then tokens = tokens - 1; allowed = 1 end
redis.call('HSET', KEYS[1], 'tokens', tokens, 'at', now)
redis.call('EXPIRE', KEYS[1], math.ceil(capacity / refill) + 1)
return { allowed, math.floor(tokens) }
`;
