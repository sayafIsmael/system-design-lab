// Package ratelimiter describes system 02: its manifest, schema and scenarios.
package ratelimiter

import (
	_ "embed"

	"sdlab/platform/lib"
)

// Schema creates the tables. It is safe to run more than once.
//
//go:embed db/001_init.sql
var Schema string

// Manifest drives the CLI and the web page.
var Manifest = lib.Manifest{
	ID:      "02-rate-limiter",
	Name:    "Rate Limiter",
	Summary: "Protecting services: distributed token bucket, atomic Valkey Lua scripts, configurable fail-open.",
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
		"       └─────────────┘         └──────────────┘",
	},
	Services: []lib.Service{
		{ID: "gateway", Tech: "Traefik", Role: "Routes requests, sets X-Real-Ip, balances the two APIs", OnFailure: "The site is unreachable: it is the only entry point."},
		{ID: "web", Tech: "nginx", Role: "Serves the web page files", OnFailure: "The page does not load. The rate-limit API keeps working."},
		{ID: "api-1", Tech: "Go", Role: "Evaluates rate limits and manages rules", OnFailure: "Traefik routes traffic to api-2."},
		{ID: "api-2", Tech: "Go", Role: "Evaluates rate limits and manages rules", OnFailure: "Traefik routes traffic to api-1."},
		{ID: "cache", Tech: "Valkey", Role: "Distributed token buckets via atomic Lua scripts", OnFailure: "Rules fall back to their configured failMode (open by default, or closed with 503)."},
		{ID: "database", Tech: "PostgreSQL", Role: "Source of truth for rate-limit rules", OnFailure: "In-memory cached rules continue to enforce limits; rule writes answer 503."},
		{ID: "control", Tech: "Go", Role: "Fault proxy, scenarios and load generator", OnFailure: "Services lose Valkey and PostgreSQL, because that traffic passes through it."},
	},
	Flows: lib.Flows{
		{Name: "check", Steps: []string{
			"client   -> gateway    POST /api/check",
			"gateway  -> api        picks api-1 or api-2",
			"api      -> cache      EVALSHA token_bucket (key, capacity, refill, now)",
			"cache    -> api        allowed=1/0, remaining, reset",
			"api      -> client     200 OK or 429 Too Many Requests with X-RateLimit-*",
		}},
		{Name: "rules", Steps: []string{
			"client   -> gateway    POST /api/rules",
			"api      -> database   INSERT or UPDATE rule",
			"api      -> client     201 Created",
		}},
	},
	Decisions: [][2]string{
		{"Token bucket", "Allows short bursts while enforcing a steady average rate with two numbers per key."},
		{"Valkey Lua script", "Atomic refill-and-take avoids INCR+EXPIRE races and instance clock skew."},
		{"Fail-open default", "Availability matters more than strict limiting unless a rule opts into fail-closed."},
	},
}
