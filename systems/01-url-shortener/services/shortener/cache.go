// Valkey access. Every call may fail; callers decide how to degrade.
package shortener

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/logging"
	"github.com/redis/go-redis/v9/maintnotifications"

	"sdlab/platform/lib"
)

// ClickStream is the stream that carries click events.
const ClickStream = "clicks"

func init() {
	// Outages are reported through health checks, not log spam.
	logging.Disable()
}

// NewCache connects to Valkey. A blocking client waits for stream entries.
func NewCache(blocking bool) (*redis.Client, error) {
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
	// A slow cache must never be slower than asking the database.
	if !blocking {
		options.ReadTimeout = 150 * time.Millisecond
		options.WriteTimeout = 150 * time.Millisecond
		options.PoolTimeout = 150 * time.Millisecond
		options.PoolSize = 64
	}
	return redis.NewClient(options), nil
}

// tokenBucket is evaluated atomically inside Valkey. It returns [allowed, tokensLeft].
var tokenBucket = redis.NewScript(`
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
`)

// Allow takes one token from the client's bucket.
func Allow(ctx context.Context, cache *redis.Client, client string, capacity, refill int) (bool, error) {
	result, err := tokenBucket.Run(ctx, cache, []string{"rate:" + client}, capacity, refill).Int64Slice()
	if err != nil {
		return false, err
	}
	return len(result) > 0 && result[0] == 1, nil
}
