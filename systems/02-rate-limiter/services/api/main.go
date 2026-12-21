// Rate limiter API: decides, manages rules, and guards a downstream service.
// Stateless: the buckets live in Valkey and the rules in PostgreSQL, so it scales sideways.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"sdlab/platform/lib"
	"sdlab/systems/02-rate-limiter/services/limiter"
)

const (
	rulesEvery   = time.Second
	upstreamWait = 300 * time.Millisecond
	bodyLimit    = 16_384
)

var (
	hostname, _ = os.Hostname()
	instance    = lib.Str("INSTANCE", hostname)

	store    *limiter.Store
	valkey   *redis.Client
	rules    *limiter.Snapshot
	upstream *url.URL
	proxy    *httputil.ReverseProxy
	probe    = &http.Client{Timeout: upstreamWait}

	// Counted per instance and shown by the health check.
	allowed, limited, bypassed, refused atomic.Int64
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

// verdict is what one evaluation decided.
type verdict struct {
	Rule     *limiter.Rule // nil when no rule applies
	Decision limiter.Decision
	Bypass   bool // the counter store was unavailable and the rule fails open
	Trace    []hop
}

// refusedRequest reports whether the request must be answered with 429.
func (v verdict) refusedRequest() bool { return !v.Bypass && !v.Decision.Allowed }

// evaluate finds the rule for a route and takes tokens from the right bucket (ADR 0001, 0003).
// identity says whose bucket that is, because a check names it and the gateway derives it.
func evaluate(ctx context.Context, route string, cost int, identity func(limiter.Rule) (string, error)) (verdict, error) {
	v := verdict{Trace: []hop{}}
	started := time.Now()
	rule, found := rules.Match(route)
	if !found {
		// Only possible if the default rule was removed from the database by hand.
		v.Decision = limiter.Decision{Allowed: true}
		v.Trace = append(v.Trace, hop{"api", "match rule", "none: not limited", lib.Millis(started)})
		allowed.Add(1)
		return v, nil
	}
	v.Rule = &rule
	v.Trace = append(v.Trace, hop{"api", "match rule", fmt.Sprintf("%s: %d, +%d/s", rule.Name, rule.Capacity, rule.RefillPerSec), lib.Millis(started)})
	if cost > rule.Capacity {
		return v, lib.Fail(400, fmt.Sprintf("tokens (%d) is more than the capacity of rule %q (%d)", cost, rule.Name, rule.Capacity))
	}
	who, err := identity(rule)
	if err != nil {
		return v, err
	}

	decision, err := traced(&v.Trace, "cache", "EVALSHA token_bucket", func() (limiter.Decision, error) {
		return limiter.Take(ctx, valkey, rule, who, cost)
	}, func(d limiter.Decision) string {
		if d.Allowed {
			return fmt.Sprintf("allowed, %d left", d.Remaining)
		}
		return fmt.Sprintf("limited, retry in %ds", d.RetryAfterSeconds())
	})
	switch {
	case err != nil && rule.FailMode == limiter.FailClosed:
		refused.Add(1)
		return v, lib.Fail(503, fmt.Sprintf("The counter store is unavailable and rule %q fails closed", rule.Name))
	case err != nil:
		bypassed.Add(1)
		v.Bypass, v.Decision = true, limiter.Decision{Allowed: true}
	case decision.Allowed:
		allowed.Add(1)
		v.Decision = decision
	default:
		limited.Add(1)
		v.Decision = decision
	}
	return v, nil
}

// setHeaders writes the standard X-RateLimit-* headers.
func setHeaders(w http.ResponseWriter, v verdict) {
	h := w.Header()
	if v.Rule == nil {
		h.Set("X-RateLimit-Rule", "none")
		return
	}
	h.Set("X-RateLimit-Rule", v.Rule.Name)
	h.Set("X-RateLimit-Limit", strconv.Itoa(v.Rule.Capacity))
	if v.Bypass {
		// There is no count to report: the request was let through without one.
		h.Set("X-RateLimit-Bypass", "true")
		return
	}
	h.Set("X-RateLimit-Remaining", strconv.Itoa(v.Decision.Remaining))
	h.Set("X-RateLimit-Reset", strconv.Itoa(v.Decision.ResetSeconds()))
	if !v.Decision.Allowed {
		h.Set("Retry-After", strconv.Itoa(v.Decision.RetryAfterSeconds()))
	}
}

func clientIP(r *http.Request) string {
	if ip := r.Header.Get("X-Real-Ip"); ip != "" {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type checkAnswer struct {
	Allowed           bool          `json:"allowed"`
	Key               string        `json:"key"`
	Route             string        `json:"route"`
	Rule              *limiter.Rule `json:"rule"`
	Limit             *int          `json:"limit"`
	Remaining         *int          `json:"remaining"`
	ResetSeconds      *int          `json:"resetSeconds"`
	RetryAfterSeconds int           `json:"retryAfterSeconds"`
	Bypass            bool          `json:"bypass"`
	Error             string        `json:"error,omitempty"`
	ServedBy          string        `json:"servedBy"`
	Trace             []hop         `json:"trace"`
}

// check answers "may this key use this route now?" (POST /api/check).
func check(w http.ResponseWriter, r *http.Request) error {
	body, err := lib.ReadJSON(r)
	if err != nil {
		return err
	}
	in, err := limiter.ParseCheck(body)
	if err != nil {
		return err
	}
	v, err := evaluate(r.Context(), in.Route, in.Tokens, func(limiter.Rule) (string, error) { return in.Key, nil })
	if err != nil {
		return err
	}
	setHeaders(w, v)

	answer := checkAnswer{Allowed: !v.refusedRequest(), Key: in.Key, Route: in.Route, Rule: v.Rule, Bypass: v.Bypass, ServedBy: instance, Trace: v.Trace}
	status := 200
	if v.Rule != nil {
		answer.Limit = &v.Rule.Capacity
		if !v.Bypass {
			remaining, reset := v.Decision.Remaining, v.Decision.ResetSeconds()
			answer.Remaining, answer.ResetSeconds = &remaining, &reset
		}
	}
	if v.refusedRequest() {
		status = 429
		answer.RetryAfterSeconds = v.Decision.RetryAfterSeconds()
		answer.Error = "Rate limit exceeded"
	}
	lib.JSON(w, status, answer)
	return nil
}

// guard limits a request to the protected service, then forwards it (ANY /gw/...).
func guard(w http.ResponseWriter, r *http.Request) error {
	route := strings.TrimPrefix(r.URL.Path, "/gw")
	if route == "" {
		route = "/"
	}
	if len(route) > limiter.MaxRoute {
		return lib.Fail(400, "The path is too long")
	}
	v, err := evaluate(r.Context(), route, 1, func(rule limiter.Rule) (string, error) {
		switch rule.KeyType {
		case limiter.KeyAPIKey:
			key := r.Header.Get("X-Api-Key")
			if !limiter.ValidKey(key) {
				return "", lib.Fail(400, fmt.Sprintf("Rule %q limits per API key: send a valid X-Api-Key header", rule.Name))
			}
			return key, nil
		case limiter.KeyRoute:
			return "", nil
		}
		return clientIP(r), nil
	})
	if err != nil {
		return err
	}
	setHeaders(w, v)
	if v.refusedRequest() {
		lib.JSON(w, 429, map[string]any{"error": "Rate limit exceeded", "retryAfterSeconds": v.Decision.RetryAfterSeconds()})
		return nil
	}
	r.Body = http.MaxBytesReader(w, r.Body, bodyLimit)
	r.URL.Path, r.URL.RawPath = route, ""
	proxy.ServeHTTP(w, r)
	return nil
}

func pingUpstream(ctx context.Context) bool {
	req, err := http.NewRequestWithContext(ctx, "GET", upstream.String()+"/healthz", nil)
	if err != nil {
		return false
	}
	res, err := probe.Do(req)
	if err != nil {
		return false
	}
	_ = res.Body.Close()
	return res.StatusCode == 200
}

func word(up bool) string {
	if up {
		return "up"
	}
	return "down"
}

func health(w http.ResponseWriter, r *http.Request) {
	var databaseUp, cacheUp, upstreamUp bool
	var group sync.WaitGroup
	group.Go(func() { databaseUp = store.Ping(r.Context()) == nil })
	group.Go(func() {
		quick, cancel := context.WithTimeout(r.Context(), limiter.CacheWait)
		defer cancel()
		cacheUp = valkey.Ping(quick).Err() == nil
	})
	group.Go(func() { upstreamUp = pingUpstream(r.Context()) })
	group.Wait()

	info := rules.Info()
	status := "degraded"
	if databaseUp && cacheUp && upstreamUp && !info.Stale {
		status = "ok"
	}
	lib.JSON(w, 200, map[string]any{
		"status": status, "instance": instance,
		"database": word(databaseUp), "cache": word(cacheUp), "upstream": word(upstreamUp),
		"rules": info, "allowed": allowed.Load(), "limited": limited.Load(), "bypassed": bypassed.Load(), "refused": refused.Load(),
	})
}

func listRules(w http.ResponseWriter, r *http.Request) error {
	list, err := store.List(r.Context())
	if err != nil {
		return lib.Fail(503, "Database unavailable")
	}
	lib.JSON(w, 200, map[string]any{"rules": list})
	return nil
}

// saveRule creates a rule, or updates the one with the same name.
func saveRule(w http.ResponseWriter, r *http.Request) error {
	body, err := lib.ReadJSON(r)
	if err != nil {
		return err
	}
	input, err := limiter.ParseRule(body)
	if err != nil {
		return err
	}
	rule, created, err := store.Upsert(r.Context(), input)
	if err != nil {
		return lib.Fail(503, "Database unavailable")
	}
	// This instance sees the change now; the others see it within a second (ADR 0004).
	version, _ := rules.Reload(r.Context())
	status := 200
	if created {
		status = 201
	}
	lib.JSON(w, status, struct {
		limiter.Rule
		Version string `json:"version"`
	}{rule, version})
	return nil
}

func deleteRule(w http.ResponseWriter, r *http.Request, id string) error {
	if !limiter.IDPattern.MatchString(id) {
		return lib.Fail(404, "Rule not found")
	}
	found, err := store.Delete(r.Context(), id)
	switch {
	case errors.Is(err, limiter.ErrProtected):
		return lib.Fail(409, "The default rule cannot be deleted: update it instead")
	case err != nil:
		return lib.Fail(503, "Database unavailable")
	case !found:
		return lib.Fail(404, "Rule not found")
	}
	_, _ = rules.Reload(r.Context())
	w.WriteHeader(204)
	return nil
}

var rulePath = regexp.MustCompile(`^/api/rules/([^/]+)$`)

func handle(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("X-Served-By", instance)
	path, method := r.URL.Path, r.Method
	wrong := lib.Fail(405, "Method not allowed")

	switch {
	case path == "/api/health":
		if method != "GET" {
			return wrong
		}
		health(w, r)
	case path == "/api/check":
		if method != "POST" {
			return wrong
		}
		return check(w, r)
	case path == "/api/rules":
		switch method {
		case "GET":
			return listRules(w, r)
		case "POST":
			return saveRule(w, r)
		}
		return wrong
	case rulePath.MatchString(path):
		if method != "DELETE" {
			return wrong
		}
		return deleteRule(w, r, rulePath.FindStringSubmatch(path)[1])
	case path == "/gw" || strings.HasPrefix(path, "/gw/"):
		return guard(w, r)
	default:
		return lib.Fail(404, "Not found")
	}
	return nil
}

func newProxy(target *url.URL) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Header.Set("X-Real-Ip", clientIP(pr.In))
		},
		Transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 500 * time.Millisecond}).DialContext,
			MaxIdleConnsPerHost:   100,
			IdleConnTimeout:       30 * time.Second,
			ResponseHeaderTimeout: 2 * time.Second,
		},
		ErrorLog: log.New(os.Stderr, "[proxy] ", 0),
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			var network net.Error
			if errors.As(err, &network) && network.Timeout() {
				lib.JSON(w, 504, map[string]string{"error": "The protected service did not answer in time"})
				return
			}
			lib.JSON(w, 502, map[string]string{"error": "The protected service is unavailable"})
		},
	}
}

func main() {
	var err error
	if store, err = limiter.NewStore(); err != nil {
		log.Fatalf("[%s] %v", instance, err)
	}
	if valkey, err = limiter.NewValkey(); err != nil {
		log.Fatalf("[%s] %v", instance, err)
	}
	if upstream, err = url.Parse(lib.Str("UPSTREAM_URL", "http://upstream:3100")); err != nil {
		log.Fatalf("[%s] UPSTREAM_URL: %v", instance, err)
	}
	proxy = newProxy(upstream)
	for attempt := 1; ; attempt++ {
		if err = store.Migrate(context.Background()); err == nil {
			break
		}
		if attempt == 30 {
			log.Fatalf("[%s] migration failed: %v", instance, err)
		}
		time.Sleep(time.Second)
	}
	rules = limiter.NewSnapshot(store)
	if _, err := rules.Reload(context.Background()); err != nil {
		log.Printf("[%s] rules not loaded yet, using the fallback rule: %v", instance, err)
	}
	go rules.Run(context.Background(), rulesEvery)
	lib.Serve(lib.Int("PORT", 3000), instance, handle)
}
