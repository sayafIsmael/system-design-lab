// Runs every scenario against a running stack: `LAB_SYSTEM=02 lab test`.
package tests

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"sdlab/platform/lib"
	ratelimiter "sdlab/systems/02-rate-limiter"
)

func TestScenarios(t *testing.T) {
	control := os.Getenv("CONTROL_URL")
	if control == "" {
		t.Skip("CONTROL_URL is not set: start the stack and use `lab test`")
	}
	probe, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if running := lib.ActiveSystem(probe, control); running != ratelimiter.Manifest.ID {
		t.Skipf("the running stack is %q, not %q", running, ratelimiter.Manifest.ID)
	}
	for _, scenario := range ratelimiter.Scenarios {
		t.Run(scenario.ID, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			res, data, err := lib.Send(ctx, "POST", control+"/lab/scenarios/"+scenario.ID+"/run", map[string]string{"X-Lab": "1"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			var result lib.ScenarioResult
			if err := json.Unmarshal(data, &result); err != nil || res.StatusCode != 200 {
				t.Fatalf("status %d: %s", res.StatusCode, data)
			}
			for _, step := range result.Steps {
				if !step.Pass {
					t.Errorf("%s: expected %s, got %s", step.Title, step.Expected, step.Actual)
				}
			}
			if !result.Pass {
				t.Error("scenario failed")
			}
		})
	}
}
