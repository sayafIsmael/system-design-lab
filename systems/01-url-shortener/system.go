// Package urlshortener describes system 01: its manifest, schema and scenarios.
package urlshortener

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
	ID:      "01-url-shortener",
	Name:    "URL Shortener",
	Summary: "Read-heavy redirects: cache-aside, stateless instances, asynchronous analytics.",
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
		"       └──────┬──────┘         └──────▲───────┘",
		"              │       ┌──────────┐    │",
		"              └──────▶│ [worker] │────┘   saves clicks later",
		"                      └──────────┘",
	},
	Services: []lib.Service{
		{ID: "gateway", Tech: "Traefik", Role: "Routes requests and balances the two APIs", OnFailure: "The site is unreachable: it is the only entry point."},
		{ID: "web", Tech: "nginx", Role: "Serves the web page files", OnFailure: "The page does not load. Redirects and the API keep working."},
		{ID: "api-1", Tech: "Go", Role: "Creates links and answers redirects", OnFailure: "The gateway sends requests to the other API."},
		{ID: "api-2", Tech: "Go", Role: "Creates links and answers redirects", OnFailure: "The gateway sends requests to the other API."},
		{ID: "cache", Tech: "Valkey", Role: "Cached links, rate limit, click stream", OnFailure: "Redirects read the database, the limiter lets writes through, clicks are dropped and counted."},
		{ID: "database", Tech: "PostgreSQL", Role: "Source of truth for links and clicks", OnFailure: "Cached links still redirect. Uncached links and new links answer 503."},
		{ID: "worker", Tech: "Go", Role: "Saves clicks from the stream to the database", OnFailure: "Redirects are unaffected. Clicks wait in the stream, which keeps about the latest 100,000."},
		{ID: "control", Tech: "Go", Role: "Fault proxy, scenarios and load generator", OnFailure: "Services lose the cache and database, because that traffic passes through it."},
	},
	Flows: lib.Flows{
		{Name: "redirect", Steps: []string{
			"client   -> gateway    GET /abc1234",
			"gateway  -> api        picks api-1 or api-2",
			"api      -> cache      GET link:abc1234",
			"cache    -> api        hit: answer now",
			"api      -> database   on a miss only: SELECT",
			"api      -> cache      SET with expiry",
			"api      -> cache      XADD click (not awaited)",
			"api      -> client     302 Location: the long URL",
			"worker   -> database   later: batch insert clicks",
		}},
		{Name: "create", Steps: []string{
			"client   -> gateway    POST /api/links",
			"api      -> cache      take a token (rate limit)",
			"api      -> database   next sequence number",
			"api                    encode as 7 base62 characters",
			"api      -> database   INSERT, unique on code",
			`api      -> cache      DEL stale "not found" entry`,
			"api      -> client     201 with the short URL",
		}},
	},
	Decisions: [][2]string{
		{"302, not 301", "Browsers cache a 301, which would hide clicks and expiry."},
		{"Sequence + base62", "No collisions to retry, and codes do not look sequential."},
		{"Cache-aside", "The system still works when the cache is down."},
		{"Stream for clicks", "Redirects never wait for analytics."},
		{"Limiter fails open", "Availability of writes matters more than the limit."},
	},
	Metrics: []lib.Metric{{Key: "queued", Label: "click events in stream"}, {Key: "clicksDropped", Label: "clicks dropped"}},
}
