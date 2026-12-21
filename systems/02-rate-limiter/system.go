// Package ratelimiter describes system 02: its manifest, schema and scenarios.
package ratelimiter

import (
	_ "embed"

	"sdlab/platform/lib"
)

// Schema creates the tables and the default rule. It is safe to run more than once.
//
//go:embed db/001_init.sql
var Schema string

// Manifest drives the CLI and the web page.
var Manifest = lib.Manifest{
	ID:      "02-rate-limiter",
	Name:    "Rate Limiter",
	Summary: "Protecting services: a distributed token bucket in one atomic Valkey script, rules in memory, fail open or closed per rule.",
	Architecture: []string{
		"                      [client]   browser, CLI, load test",
		"                          │",
		"                          ▼",
		"                    ┌───────────┐          ┌─────────┐",
		"                    │ [gateway] │─────────▶│  [web]  │   nginx, static files",
		"                    └─────┬─────┘          └─────────┘",
		"                          │   Traefik: routing, load balancing",
		"              ┌───────────┴───────────┐",
		"              ▼                       ▼",
		"        ┌───────────┐           ┌───────────┐",
		"        │  [api-1]  │           │  [api-2]  │   Go, stateless",
		"        └─────┬─────┘           └─────┬─────┘",
		"              └───────────┬───────────┘",
		"    ══════════════════[control]══════════════════   fault proxy",
		"              ┌───────────┴───────────┐",
		"              ▼                       ▼",
		"       ┌─────────────┐         ┌──────────────┐",
		"       │   [cache]   │         │  [database]  │",
		"       │   Valkey    │         │  PostgreSQL  │",
		"       │token buckets│         │  rate rules  │",
		"       └─────────────┘         └──────────────┘",
		"",
		"          allowed /gw/* requests go on to",
		"                    │",
		"                    ▼",
		"             ┌────────────┐",
		"             │ [upstream] │   the protected service",
		"             └────────────┘",
	},
	Services: []lib.Service{
		{ID: "gateway", Tech: "Traefik", Role: "Routes requests, sets X-Real-Ip and balances the two APIs", OnFailure: "The site is unreachable: it is the only entry point."},
		{ID: "web", Tech: "nginx", Role: "Serves the web page files", OnFailure: "The page does not load. The rate limit API keeps working."},
		{ID: "api-1", Tech: "Go", Role: "Decides limits, manages rules, guards the upstream", OnFailure: "The gateway sends requests to the other API."},
		{ID: "api-2", Tech: "Go", Role: "Decides limits, manages rules, guards the upstream", OnFailure: "The gateway sends requests to the other API."},
		{ID: "cache", Tech: "Valkey", Role: "Token buckets, refilled and taken in one atomic script", OnFailure: "Each rule's fail mode decides: open lets requests through and marks them X-RateLimit-Bypass, closed answers 503."},
		{ID: "database", Tech: "PostgreSQL", Role: "Source of truth for rules", OnFailure: "Limits keep being enforced from the rules held in memory. Rule changes answer 503."},
		{ID: "upstream", Tech: "Go", Role: "The protected service behind /gw/", OnFailure: "Guarded requests answer 502 or 504. Checks and rule management are unaffected."},
		{ID: "control", Tech: "Go", Role: "Fault proxy, scenarios and load generator", OnFailure: "The APIs lose Valkey and PostgreSQL, because that traffic passes through it."},
	},
	Flows: lib.Flows{
		{Name: "check", Steps: []string{
			"client   -> gateway    POST /api/check {key, route, tokens}",
			"gateway  -> api        picks api-1 or api-2",
			"api                    most specific rule for the route, from memory",
			"api      -> cache      EVALSHA token_bucket (bucket, capacity, refill, tokens)",
			"cache    -> api        allowed, tokens left, time until full (Valkey clock)",
			"api      -> client     200, or 429 with Retry-After, plus X-RateLimit-*",
			"api      -> client     cache unreachable: 200 + X-RateLimit-Bypass, or 503 if the rule fails closed",
		}},
		{Name: "guard", Steps: []string{
			"client   -> gateway    GET /gw/orders",
			"gateway  -> api        sets X-Real-Ip",
			"api                    rule for /orders, bucket for this IP or X-Api-Key",
			"api      -> cache      EVALSHA token_bucket",
			"api      -> client     over the limit: 429, the upstream is never called",
			"api      -> upstream   within the limit: forward the request",
			"upstream -> client     the answer, plus X-RateLimit-* headers",
		}},
		{Name: "rules", Steps: []string{
			"client   -> gateway    POST /api/rules {name, keyType, routePattern, capacity, refillPerSec}",
			"api      -> database   INSERT, or UPDATE when the name exists",
			"api                    reload this instance's rules at once",
			"api      -> client     201 created or 200 updated",
			"api-1    -> database   every second: has the rule fingerprint changed?",
			"api-2    -> database   if so, read all rules into memory",
		}},
	},
	Decisions: [][2]string{
		{"Token bucket", "Allows short bursts while enforcing a steady average rate, with two numbers per key."},
		{"One Valkey script", "Refill and take happen atomically, using Valkey's clock: no race between instances and no clock skew."},
		{"Rules in memory", "A check never waits for the database. The last good rules keep working through an outage."},
		{"Fail open by default", "Availability matters more than strict limiting, unless a rule opts into fail closed."},
		{"Most specific rule wins", "An exact path beats a prefix, a longer prefix beats a shorter one, and * is the last resort."},
	},
	Metrics: []lib.Metric{
		{Key: "allowed", Label: "checks allowed (this instance)"},
		{Key: "limited", Label: "checks limited (this instance)"},
		{Key: "bypassed", Label: "bypassed, cache down (this instance)"},
		{Key: "refused", Label: "refused, fail closed (this instance)"},
	},
}
