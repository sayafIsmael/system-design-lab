// URL shortener API: create, redirect, inspect. Stateless, so it scales sideways.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"regexp"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"sdlab/platform/lib"
	"sdlab/systems/01-url-shortener/services/shortener"
)

const (
	cacheTTL    = 3600
	negativeTTL = 30
	cacheWait   = 300 * time.Millisecond
)

var (
	hostname, _ = os.Hostname()
	instance    = lib.Str("INSTANCE", hostname)
	publicURL   = lib.Str("PUBLIC_URL", "http://localhost:8080")
	capacity    = lib.Int("RATE_CAPACITY", 20)
	refill      = lib.Int("RATE_REFILL", 10)

	store *shortener.Store
	cache *redis.Client

	clicks        = make(chan string, 10_000)
	clicksDropped atomic.Int64
)

// hop is one step of a request, returned to the UI and CLI so the path can be drawn.
type hop struct {
	Node   string  `json:"node"`
	Action string  `json:"action"`
	Result string  `json:"result"`
	Ms     float64 `json:"ms"`
}

// traced runs a job and records it.
func traced[T any](trace *[]hop, node, action string, job func() (T, error), describe func(T) string) (T, error) {
	started := time.Now()
	value, err := job()
	result := "unavailable"
	if err == nil {
		result = describe(value)
	}
	*trace = append(*trace, hop{node, action, result, lib.Millis(started)})
	return value, err
}

func either(condition bool, yes, no string) string {
	if condition {
		return yes
	}
	return no
}

type resolution struct {
	Status int    `json:"status"`
	URL    string `json:"url,omitempty"`
	Cache  string `json:"cache"`
	Trace  []hop  `json:"trace"`
}

// resolve is the cache-aside read path with negative caching (ADR 0003).
func resolve(ctx context.Context, code string) (resolution, error) {
	trace := []hop{}
	key := "link:" + code
	state := "MISS"
	cached, err := traced(&trace, "cache", "GET "+key, func() (string, error) {
		quick, cancel := context.WithTimeout(ctx, cacheWait)
		defer cancel()
		value, err := cache.Get(quick, key).Result()
		if errors.Is(err, redis.Nil) {
			return "", nil
		}
		return value, err
	}, func(v string) string { return either(v == "", "miss", "hit") })
	switch {
	case err != nil:
		state = "BYPASS"
	case cached == "404":
		return resolution{404, "", "HIT", trace}, nil
	case cached == "410":
		return resolution{410, "", "HIT", trace}, nil
	case cached != "":
		return resolution{200, cached, "HIT", trace}, nil
	}

	link, err := traced(&trace, "database", "SELECT link",
		func() (*shortener.Link, error) { return store.FindLink(ctx, code) },
		func(l *shortener.Link) string { return either(l != nil, "found", "not found") })
	if err != nil {
		return resolution{}, lib.Fail(503, "Database unavailable and this link is not cached")
	}

	status, value, ttl := 200, "", cacheTTL
	switch {
	case link == nil:
		status = 404
	case link.ExpiresAt != nil && !link.ExpiresAt.After(time.Now()):
		status = 410
	default:
		value = link.URL
		if link.ExpiresAt != nil {
			// A link in its last second is not cached: it would outlive its expiry.
			ttl = min(cacheTTL, int(math.Floor(time.Until(*link.ExpiresAt).Seconds())))
		}
	}
	stored := value
	if status != 200 {
		stored, ttl = fmt.Sprint(status), negativeTTL
	}
	if state != "BYPASS" && ttl > 0 {
		_, _ = traced(&trace, "cache", fmt.Sprintf("SET %s EX %d", key, ttl), func() (string, error) {
			quick, cancel := context.WithTimeout(ctx, cacheWait)
			defer cancel()
			return cache.Set(quick, key, stored, time.Duration(ttl)*time.Second).Result()
		}, func(string) string { return "stored" })
	}
	return resolution{status, value, state, trace}, nil
}

// enforceRateLimit fails open: losing the limiter is better than refusing every write (ADR 0004).
func enforceRateLimit(r *http.Request, trace *[]hop) error {
	client := r.Header.Get("X-Real-Ip")
	if client == "" {
		client, _, _ = net.SplitHostPort(r.RemoteAddr)
	}
	allowed, err := traced(trace, "cache", "token bucket", func() (bool, error) {
		quick, cancel := context.WithTimeout(r.Context(), cacheWait)
		defer cancel()
		return shortener.Allow(quick, cache, client, capacity, refill)
	}, func(ok bool) string { return either(ok, "allowed", "limited") })
	if err == nil && !allowed {
		return lib.Fail(429, "Rate limit exceeded, retry shortly")
	}
	return nil
}

// sendClicks writes queued clicks in batches, so redirects never wait for the cache.
func sendClicks() {
	for first := range clicks {
		batch := []string{first}
		for len(batch) < 200 && len(clicks) > 0 {
			batch = append(batch, <-clicks)
		}
		ctx, cancel := context.WithTimeout(context.Background(), cacheWait)
		results, _ := cache.Pipelined(ctx, func(pipe redis.Pipeliner) error {
			for _, code := range batch {
				pipe.XAdd(ctx, &redis.XAddArgs{Stream: shortener.ClickStream, MaxLen: 100_000, Approx: true, Values: []string{"code", code}})
			}
			return nil
		})
		cancel()
		for _, result := range results {
			if result.Err() != nil {
				clicksDropped.Add(1)
			}
		}
	}
}

func createLink(w http.ResponseWriter, r *http.Request) error {
	trace := []hop{}
	if err := enforceRateLimit(r, &trace); err != nil {
		return err
	}
	body, err := lib.ReadJSON(r)
	if err != nil {
		return err
	}
	input, err := shortener.ParseNewLink(body)
	if err != nil {
		return err
	}
	ctx := r.Context()
	insert := func(action, code string) (*shortener.Link, error) {
		return traced(&trace, "database", action,
			func() (*shortener.Link, error) { return store.InsertLink(ctx, code, input.URL, input.TTLSeconds) },
			func(l *shortener.Link) string { return either(l != nil, "created", "conflict") })
	}

	var link *shortener.Link
	if input.Alias != "" {
		link, err = insert("INSERT alias", input.Alias)
	} else {
		// A generated code can collide with a custom alias, so take the next number.
		for i := 0; i < 5 && link == nil && err == nil; i++ {
			var n int64
			if n, err = store.NextSequence(ctx); err == nil {
				code := shortener.Encode(uint64(n))
				link, err = insert("INSERT "+code, code)
			}
		}
	}
	if err != nil {
		return lib.Fail(503, "Database unavailable")
	}
	if link == nil {
		return lib.Fail(409, "That alias is already taken")
	}
	// Drop any cached "not found" for this code.
	quick, cancel := context.WithTimeout(ctx, cacheWait)
	defer cancel()
	_ = cache.Del(quick, "link:"+link.Code).Err()
	lib.JSON(w, 201, struct {
		*shortener.Link
		ShortURL string `json:"shortUrl"`
		ServedBy string `json:"servedBy"`
		Trace    []hop  `json:"trace"`
	}{link, publicURL + "/" + link.Code, instance, trace})
	return nil
}

func health(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	databaseUp := make(chan bool, 1)
	go func() { databaseUp <- store.Ping(ctx) == nil }()
	quick, cancel := context.WithTimeout(ctx, cacheWait)
	defer cancel()
	cacheUp := cache.Ping(quick).Err() == nil
	var queued *int64
	if n, err := cache.XLen(quick, shortener.ClickStream).Result(); err == nil {
		queued = &n
	}
	database := <-databaseUp
	lib.JSON(w, 200, map[string]any{
		"status":   either(database && cacheUp, "ok", "degraded"),
		"instance": instance, "database": either(database, "up", "down"), "cache": either(cacheUp, "up", "down"),
		"queued": queued, "clicksDropped": clicksDropped.Load(),
	})
}

var (
	statsPath   = regexp.MustCompile(`^/api/links/([A-Za-z0-9_-]{3,32})/stats$`)
	resolvePath = regexp.MustCompile(`^/api/resolve/([A-Za-z0-9_-]{3,32})$`)
)

func handle(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("X-Served-By", instance)
	path, get := r.URL.Path, r.Method == "GET"

	switch {
	case get && path == "/api/health":
		health(w, r)
	case r.Method == "POST" && path == "/api/links":
		return createLink(w, r)
	case get && path == "/api/links":
		links, err := store.RecentLinks(r.Context(), 10)
		if err != nil {
			return lib.Fail(503, "Database unavailable")
		}
		lib.JSON(w, 200, map[string]any{"links": links})
	case get && statsPath.MatchString(path):
		code := statsPath.FindStringSubmatch(path)[1]
		n, err := store.ClickCount(r.Context(), code)
		if err != nil {
			return lib.Fail(503, "Database unavailable")
		}
		lib.JSON(w, 200, map[string]any{"code": code, "clicks": n})
	// Same read path as a redirect, but returns the hops and records no click.
	case get && resolvePath.MatchString(path):
		found, err := resolve(r.Context(), resolvePath.FindStringSubmatch(path)[1])
		if err != nil {
			return err
		}
		w.Header().Set("X-Cache", found.Cache)
		lib.JSON(w, found.Status, struct {
			resolution
			ServedBy string `json:"servedBy"`
		}{found, instance})
	case get && len(path) > 1 && shortener.CodePattern.MatchString(path[1:]):
		code := path[1:]
		found, err := resolve(r.Context(), code)
		if err != nil {
			return err
		}
		w.Header().Set("X-Cache", found.Cache)
		if found.Status != 200 {
			lib.JSON(w, found.Status, map[string]string{"error": either(found.Status == 404, "Unknown short link", "This link has expired")})
			return nil
		}
		// Not awaited: analytics must never slow down or break a redirect.
		select {
		case clicks <- code:
		default:
			clicksDropped.Add(1)
		}
		w.Header().Set("Location", found.URL)
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(302)
	default:
		return lib.Fail(404, "Not found")
	}
	return nil
}

func main() {
	var err error
	if store, err = shortener.NewStore(); err != nil {
		log.Fatalf("[%s] %v", instance, err)
	}
	if cache, err = shortener.NewCache(false); err != nil {
		log.Fatalf("[%s] %v", instance, err)
	}
	for attempt := 1; ; attempt++ {
		if err = store.Migrate(context.Background()); err == nil {
			break
		}
		if attempt == 30 {
			log.Fatalf("[%s] migration failed: %v", instance, err)
		}
		time.Sleep(time.Second)
	}
	go sendClicks()
	lib.Serve(lib.Int("PORT", 3000), instance, handle)
}
