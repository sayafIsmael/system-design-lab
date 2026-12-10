// Runs every scenario against a running stack: `lab test`.
package tests

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"sdlab/platform/lib"
	urlshortener "sdlab/systems/01-url-shortener"
)

func TestScenarios(t *testing.T) {
	control := os.Getenv("CONTROL_URL")
	if control == "" {
		t.Skip("CONTROL_URL is not set: start the stack and use `lab test`")
	}
	for _, scenario := range urlshortener.Scenarios {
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
