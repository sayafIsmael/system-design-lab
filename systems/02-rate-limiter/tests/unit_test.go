package tests

import (
	"testing"

	ratelimiter "sdlab/systems/02-rate-limiter"
)

func TestManifestHasRequiredMetadata(t *testing.T) {
	if ratelimiter.Manifest.ID != "02-rate-limiter" {
		t.Fatalf("unexpected ID: %q", ratelimiter.Manifest.ID)
	}
	if ratelimiter.Schema == "" {
		t.Fatal("Schema must not be empty")
	}
}

func TestScenariosCoverAllFourGroups(t *testing.T) {
	groups := map[string]bool{}
	for _, s := range ratelimiter.Scenarios {
		groups[s.Group] = true
	}
	for _, want := range []string{"happy path", "bad input", "scale", "failure"} {
		if !groups[want] {
			t.Errorf("missing scenario group %q", want)
		}
	}
}
