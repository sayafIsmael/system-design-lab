package tests

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"sdlab/platform/lib"
	ratelimiter "sdlab/systems/02-rate-limiter"
	"sdlab/systems/02-rate-limiter/services/limiter"
)

func TestManifestAndSchema(t *testing.T) {
	if ratelimiter.Manifest.ID != "02-rate-limiter" {
		t.Fatalf("unexpected ID: %q", ratelimiter.Manifest.ID)
	}
	for _, want := range []string{"CREATE TABLE IF NOT EXISTS rules", "'default'"} {
		if !strings.Contains(ratelimiter.Schema, want) {
			t.Errorf("the schema must contain %q", want)
		}
	}
	// The terminal and the web page look services up by these names.
	have := map[string]bool{}
	for _, s := range ratelimiter.Manifest.Services {
		have[s.ID] = true
	}
	for _, want := range []string{"gateway", "web", "api-1", "api-2", "cache", "database", "upstream", "control"} {
		if !have[want] {
			t.Errorf("the manifest has no service %q", want)
		}
	}
}

func TestScenariosCoverAllFourGroups(t *testing.T) {
	groups, ids := map[string]bool{}, map[string]bool{}
	for _, s := range ratelimiter.Scenarios {
		groups[s.Group] = true
		if ids[s.ID] {
			t.Errorf("duplicate scenario %q", s.ID)
		}
		ids[s.ID] = true
		if s.Title == "" || s.Why == "" || s.Run == nil {
			t.Errorf("scenario %q needs a title, a reason and a body", s.ID)
		}
	}
	for _, want := range []string{"happy path", "bad input", "scale", "failure"} {
		if !groups[want] {
			t.Errorf("missing scenario group %q", want)
		}
	}
}

// Every claim in the README must have a scenario (rule 4), and every scenario must be explained.
func TestReadmeAndScenariosAgree(t *testing.T) {
	data, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	readme := string(data)
	for _, s := range ratelimiter.Scenarios {
		if !strings.Contains(readme, "`"+s.ID+"`") {
			t.Errorf("the README does not mention scenario `%s`", s.ID)
		}
	}
	// Every row of the claims table names a scenario that exists.
	section := readme[strings.Index(readme, "## What the scenarios prove"):]
	if end := strings.Index(section[3:], "\n## "); end >= 0 {
		section = section[:end+3]
	}
	known := map[string]bool{}
	for _, s := range ratelimiter.Scenarios {
		known[s.ID] = true
	}
	for _, line := range strings.Split(section, "\n") {
		cells := strings.Split(line, "|")
		if len(cells) < 4 || strings.Contains(line, "---") || strings.Contains(line, "Scenario") {
			continue
		}
		if id := strings.Trim(strings.TrimSpace(cells[len(cells)-2]), "`"); !known[id] {
			t.Errorf("the README claims a scenario that does not exist: %q", line)
		}
	}
}

func TestLoadProfile(t *testing.T) {
	p := ratelimiter.Load
	if p == nil || p.Setup == nil || p.Ok == nil || p.Hit == nil || p.HitLabel == "" {
		t.Fatal("the load profile is incomplete")
	}
	if !p.Ok(lib.Reply{Status: 429}) || p.Ok(lib.Reply{Status: 503}) {
		t.Error("a refusal is a success; a 503 is an error")
	}
	if !p.Hit(lib.Reply{Status: 429}) || p.Hit(lib.Reply{Status: 200}) {
		t.Error("only a 429 counts as limited")
	}
}

func rejects(t *testing.T, name string, err error, status int) {
	t.Helper()
	var known *lib.HTTPError
	if !errors.As(err, &known) || known.Status != status {
		t.Errorf("%s: want a %d error, got %v", name, status, err)
	}
}

func rule(overrides map[string]any) map[string]any {
	body := map[string]any{"name": "orders", "keyType": "api_key", "routePattern": "/orders", "capacity": float64(10), "refillPerSec": float64(5)}
	for k, v := range overrides {
		body[k] = v
	}
	return body
}

func TestParseRule(t *testing.T) {
	got, err := limiter.ParseRule(rule(nil))
	if err != nil {
		t.Fatal(err)
	}
	if got.FailMode != limiter.FailOpen || got.Capacity != 10 || got.RefillPerSec != 5 {
		t.Errorf("unexpected rule %+v", got)
	}
	if closed, err := limiter.ParseRule(rule(map[string]any{"failMode": "closed"})); err != nil || closed.FailMode != limiter.FailClosed {
		t.Errorf("fail closed was not kept: %+v %v", closed, err)
	}
	for name, change := range map[string]map[string]any{
		"upper case name":      {"name": "Orders"},
		"empty name":           {"name": ""},
		"name over 64":         {"name": strings.Repeat("a", 65)},
		"name as number":       {"name": 5.0},
		"unknown key type":     {"keyType": "user"},
		"pattern no slash":     {"routePattern": "orders"},
		"pattern with space":   {"routePattern": "/a b"},
		"pattern with query":   {"routePattern": "/a?b"},
		"pattern too long":     {"routePattern": "/" + strings.Repeat("a", 256)},
		"zero capacity":        {"capacity": 0.0},
		"capacity too large":   {"capacity": 1_000_001.0},
		"capacity as text":     {"capacity": "10"},
		"fractional capacity":  {"capacity": 1.5},
		"negative refill":      {"refillPerSec": -1.0},
		"fail mode":            {"failMode": "maybe"},
		"default on one route": {"name": "default", "routePattern": "/x"},
	} {
		_, err := limiter.ParseRule(rule(change))
		rejects(t, name, err, 400)
	}
	if _, err := limiter.ParseRule(map[string]any{"name": "x"}); err == nil {
		t.Error("a rule without the other fields must be rejected")
	}
}

func TestValidPattern(t *testing.T) {
	for pattern, want := range map[string]bool{
		"*": true, "/": true, "/orders": true, "/orders/*": true, "/*": true, "/a/b-c_d.e~f": true,
		"": false, "orders": false, "/a b": false, "/a*": false, "/a/*/b": false, "/é": false,
	} {
		if got := limiter.ValidPattern(pattern); got != want {
			t.Errorf("ValidPattern(%q) = %v, want %v", pattern, got, want)
		}
	}
}

func TestSpecificity(t *testing.T) {
	for _, c := range []struct {
		pattern, route string
		ok             bool
	}{
		{"*", "/anything", true},
		{"/orders", "/orders", true},
		{"/orders", "/orders/1", false},
		{"/orders/*", "/orders", true},
		{"/orders/*", "/orders/1/items", true},
		{"/orders/*", "/ordersX", false},
		{"/orders/*", "/order", false},
		{"/*", "/x", true},
	} {
		if _, ok := limiter.Specificity(c.pattern, c.route); ok != c.ok {
			t.Errorf("Specificity(%q, %q) matched = %v, want %v", c.pattern, c.route, ok, c.ok)
		}
	}
}

func TestSelectPrefersTheMostSpecificRule(t *testing.T) {
	rules := []limiter.Rule{
		{Name: "default", RoutePattern: "*"},
		{Name: "all", RoutePattern: "/*"},
		{Name: "orders", RoutePattern: "/orders/*"},
		{Name: "items", RoutePattern: "/orders/items/*"},
		{Name: "exact", RoutePattern: "/orders/items/7"},
		{Name: "b-twin", RoutePattern: "/twin"},
		{Name: "a-twin", RoutePattern: "/twin"},
	}
	for route, want := range map[string]string{
		"/orders/items/7":   "exact",
		"/orders/items/8":   "items",
		"/orders/items":     "items",
		"/orders/other":     "orders",
		"/orders":           "orders",
		"/elsewhere":        "all",
		"/twin":             "a-twin", // equally specific: the name decides, not the order
		"relative-no-slash": "default",
	} {
		got, ok := limiter.Select(rules, route)
		if !ok || got.Name != want {
			t.Errorf("Select(%q) = %q, want %q", route, got.Name, want)
		}
	}
	if _, ok := limiter.Select(nil, "/x"); ok {
		t.Error("no rules must match nothing")
	}
}

func TestBucketKeys(t *testing.T) {
	ip := limiter.Rule{ID: "rule_a", KeyType: limiter.KeyIP}
	shared := limiter.Rule{ID: "rule_b", KeyType: limiter.KeyRoute}
	if ip.BucketKey("1.1.1.1") == ip.BucketKey("2.2.2.2") {
		t.Error("two clients must not share a bucket")
	}
	if ip.BucketKey("1.1.1.1") == (limiter.Rule{ID: "rule_c", KeyType: limiter.KeyIP}).BucketKey("1.1.1.1") {
		t.Error("two rules must not share a bucket")
	}
	if shared.BucketKey("alice") != shared.BucketKey("bob") {
		t.Error("a route rule has one bucket for everybody")
	}
}

func TestParseCheck(t *testing.T) {
	got, err := limiter.ParseCheck(map[string]any{"key": "user-1"})
	if err != nil || got.Route != "/" || got.Tokens != 1 || got.Key != "user-1" {
		t.Fatalf("defaults: %+v %v", got, err)
	}
	got, err = limiter.ParseCheck(map[string]any{"key": "10.0.0.1", "route": "/orders", "tokens": 3.0})
	if err != nil || got.Route != "/orders" || got.Tokens != 3 {
		t.Fatalf("values: %+v %v", got, err)
	}
	for name, body := range map[string]map[string]any{
		"no key":           {},
		"empty key":        {"key": ""},
		"key with space":   {"key": "a b"},
		"key with newline": {"key": "a\nb"},
		"key too long":     {"key": strings.Repeat("k", 129)},
		"key as number":    {"key": 5.0},
		"route no slash":   {"key": "k", "route": "orders"},
		"route with space": {"key": "k", "route": "/a b"},
		"route too long":   {"key": "k", "route": "/" + strings.Repeat("a", 256)},
		"zero tokens":      {"key": "k", "tokens": 0.0},
		"too many tokens":  {"key": "k", "tokens": 101.0},
		"fractional":       {"key": "k", "tokens": 1.5},
		"text tokens":      {"key": "k", "tokens": "1"},
	} {
		_, err := limiter.ParseCheck(body)
		rejects(t, name, err, 400)
	}
	if limiter.ValidKey("é") {
		t.Error("only ASCII identity characters are allowed")
	}
}

func TestDecisionRounding(t *testing.T) {
	refused := limiter.Decision{RetryAfterMs: 1}
	if refused.RetryAfterSeconds() != 1 {
		t.Error("a refusal must say at least one second")
	}
	if (limiter.Decision{RetryAfterMs: 2001}).RetryAfterSeconds() != 3 {
		t.Error("Retry-After rounds up")
	}
	if (limiter.Decision{Allowed: true, RetryAfterMs: 500}).RetryAfterSeconds() != 0 {
		t.Error("an allowed request has no Retry-After")
	}
	if (limiter.Decision{ResetMs: 1001}).ResetSeconds() != 2 || (limiter.Decision{}).ResetSeconds() != 0 {
		t.Error("X-RateLimit-Reset rounds up")
	}
}

// fakeSource is a rule store that can be changed and broken.
type fakeSource struct {
	mu      sync.Mutex
	rules   []limiter.Rule
	version string
	down    bool
}

func (f *fakeSource) set(version string, rules ...limiter.Rule) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.version, f.rules = version, rules
}

func (f *fakeSource) outage(down bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = down
}

func (f *fakeSource) Fingerprint(context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return "", errors.New("database down")
	}
	return f.version, nil
}

func (f *fakeSource) List(context.Context) ([]limiter.Rule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, errors.New("database down")
	}
	return append([]limiter.Rule(nil), f.rules...), nil
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", what)
}

func TestSnapshotUsesFallbackUntilLoaded(t *testing.T) {
	source := &fakeSource{}
	source.outage(true)
	snapshot := limiter.NewSnapshot(source)
	if _, err := snapshot.Reload(context.Background()); err == nil {
		t.Fatal("reload must fail while the source is down")
	}
	got, ok := snapshot.Match("/anything")
	if !ok || got.Name != limiter.Fallback.Name || got.Capacity != limiter.Fallback.Capacity {
		t.Errorf("want the fallback rule, got %+v", got)
	}
	if info := snapshot.Info(); info.Loaded || !info.Stale {
		t.Errorf("an unloaded snapshot is stale: %+v", info)
	}
}

func TestSnapshotKeepsTheLastGoodRulesThroughAnOutage(t *testing.T) {
	source := &fakeSource{}
	source.set("1", limiter.Rule{ID: "rule_a", Name: "orders", RoutePattern: "/orders", Capacity: 3})
	snapshot := limiter.NewSnapshot(source)
	version, err := snapshot.Reload(context.Background())
	if err != nil || version != "1" {
		t.Fatalf("reload: %q %v", version, err)
	}
	if info := snapshot.Info(); !info.Loaded || info.Stale || info.Count != 1 {
		t.Errorf("fresh snapshot: %+v", info)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go snapshot.Run(ctx, 2*time.Millisecond)

	source.outage(true)
	eventually(t, "the snapshot to notice the outage", func() bool { return snapshot.Info().Stale })
	if got, ok := snapshot.Match("/orders"); !ok || got.Capacity != 3 {
		t.Errorf("the last good rule must keep working, got %+v", got)
	}

	source.set("2", limiter.Rule{ID: "rule_a", Name: "orders", RoutePattern: "/orders", Capacity: 9})
	source.outage(false)
	eventually(t, "the new rule to be loaded", func() bool {
		got, _ := snapshot.Match("/orders")
		return got.Capacity == 9 && !snapshot.Info().Stale
	})
	if info := snapshot.Info(); info.Version != "2" {
		t.Errorf("the version must follow the source: %+v", info)
	}
}
