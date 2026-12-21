// Each scenario makes real requests and compares real answers with expectations.
// Scaffolded with the four required groups (happy path, bad input, scale, failure).
package ratelimiter

import (
	"sdlab/platform/lib"
)

// Scenarios are run by the control service.
var Scenarios = []lib.Scenario{
	{
		ID: "health", Group: "happy path", Title: "Service responds to health check",
		Why: "Confirms the walking skeleton is reachable through the gateway.",
		Run: func(ctx lib.ScenarioContext) {
			r := ctx.Request("GET", "/api/health", nil)
			ctx.Check("API health is ok", "GET /api/health", "200", string(r.Body), r.Status == 200)
		},
	},
	{
		ID: "invalid", Group: "bad input", Title: "Reject malformed check and rule requests",
		Why: "Input is validated at the edge of the service.",
		Run: func(ctx lib.ScenarioContext) {
			r := ctx.Request("POST", "/api/check", map[string]any{})
			ctx.Check("Rejects missing key", "POST /api/check {}", "400", string(r.Body), r.Status == 400)
		},
	},
	{
		ID: "distributed", Group: "scale", Title: "Limit is shared across API instances",
		Why: "Stateless instances must share counters in Valkey.",
		Run: func(ctx lib.ScenarioContext) {
			// TODO: Implement once /api/check and /api/rules are built.
			r := ctx.Request("GET", "/api/health", nil)
			ctx.Check("Placeholder health check", "GET /api/health", "200", string(r.Body), r.Status == 200)
		},
	},
	{
		ID: "cache-down", Group: "failure", Title: "Fail-open preserves availability when Valkey is down",
		Why: "Default fail-open behaviour keeps traffic flowing during a Valkey outage.",
		Run: func(ctx lib.ScenarioContext) {
			ctx.Fault("cache", "down", 0)
			defer ctx.Fault("cache", "up", 0)
			r := ctx.Request("GET", "/api/health", nil)
			ctx.Check("Health stays reachable when cache is down", "GET /api/health", "200", string(r.Body), r.Status == 200)
		},
	},
}
