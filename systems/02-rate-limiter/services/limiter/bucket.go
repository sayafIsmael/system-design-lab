// Valkey access. Every call may fail; callers apply the rule's fail mode.
package limiter

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/logging"
	"github.com/redis/go-redis/v9/maintnotifications"

	"sdlab/platform/lib"
)

func init() {
	// Outages are reported through health checks, not log spam.
	logging.Disable()
}

// CacheWait is how long one limiter call may take. A slow Valkey must never make the API slow:
// after this the rule's fail mode decides (ADR 0003).
const CacheWait = 150 * time.Millisecond

// NewValkey connects to Valkey. It does not connect until first use.
func NewValkey() (*redis.Client, error) {
	options, err := redis.ParseURL(lib.Str("VALKEY_URL", "redis://localhost:6379"))
	if err != nil {
		return nil, err
	}
	options.DialTimeout = 500 * time.Millisecond
	options.DialerRetries = 1
	options.MaxRetries = -1
	options.ContextTimeoutEnabled = true
	options.DisableIdentity = true
	options.MaintNotificationsConfig = &maintnotifications.Config{Mode: maintnotifications.ModeDisabled}
	options.ReadTimeout = CacheWait
	options.WriteTimeout = CacheWait
	options.PoolTimeout = CacheWait
	options.PoolSize = 64
	return redis.NewClient(options), nil
}

// tokenBucket refills and takes in one atomic step (ADR 0001, ADR 0002).
//
// KEYS[1] is the bucket. ARGV is capacity, refill per second and the number of tokens to take.
// Time comes from Valkey itself, so instances with different clocks cannot corrupt a refill.
// It returns { allowed, tokens left, milliseconds until enough tokens, milliseconds until full }.
//
// The key expires once the bucket would be full again: a full bucket is what a missing key means,
// so nothing is lost and idle keys do not pile up.
var tokenBucket = redis.NewScript(`
local capacity, refill, cost = tonumber(ARGV[1]), tonumber(ARGV[2]), tonumber(ARGV[3])
local t = redis.call('TIME')
local now = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)
local state = redis.call('HMGET', KEYS[1], 'tokens', 'at')
local tokens = tonumber(state[1]) or capacity
local at = tonumber(state[2]) or now
if now > at then
  tokens = math.min(capacity, tokens + (now - at) * refill / 1000)
end
local allowed, retry = 0, 0
if tokens >= cost then
  tokens = tokens - cost
  allowed = 1
else
  retry = math.ceil((cost - tokens) * 1000 / refill)
end
redis.call('HSET', KEYS[1], 'tokens', tokens, 'at', now)
redis.call('PEXPIRE', KEYS[1], math.ceil(capacity * 1000 / refill) + 1000)
return { allowed, math.floor(tokens), retry, math.ceil((capacity - tokens) * 1000 / refill) }
`)

// Decision is the answer to one check.
type Decision struct {
	Allowed      bool
	Remaining    int
	RetryAfterMs int
	ResetMs      int
}

// RetryAfterSeconds is Retry-After: whole seconds, at least one when the request was refused.
func (d Decision) RetryAfterSeconds() int {
	if d.Allowed {
		return 0
	}
	return max(1, int(math.Ceil(float64(d.RetryAfterMs)/1000)))
}

// ResetSeconds is X-RateLimit-Reset: whole seconds until the bucket is full again.
func (d Decision) ResetSeconds() int { return int(math.Ceil(float64(d.ResetMs) / 1000)) }

// Take removes cost tokens from the bucket, if it has them.
func Take(ctx context.Context, client *redis.Client, rule Rule, identity string, cost int) (Decision, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*CacheWait)
	defer cancel()
	out, err := tokenBucket.Run(ctx, client, []string{rule.BucketKey(identity)}, rule.Capacity, rule.RefillPerSec, cost).Int64Slice()
	if err != nil {
		return Decision{}, err
	}
	if len(out) != 4 {
		return Decision{}, errors.New("unexpected answer from the token bucket script")
	}
	return Decision{Allowed: out[0] == 1, Remaining: int(out[1]), RetryAfterMs: int(out[2]), ResetMs: int(out[3])}, nil
}
