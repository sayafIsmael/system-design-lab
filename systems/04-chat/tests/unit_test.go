package tests

import (
	"os"
	"regexp"
	"slices"
	"testing"

	chat "sdlab/systems/04-chat"
)

func TestScenarioGroupsCovered(t *testing.T) {
	required := []string{"happy path", "bad input", "scale", "failure"}
	seen := map[string]bool{}
	for _, s := range chat.Scenarios {
		seen[s.Group] = true
	}
	for _, g := range required {
		if !seen[g] {
			t.Errorf("missing scenario group %q", g)
		}
	}
}

func TestManifestComplete(t *testing.T) {
	m := chat.Manifest
	if m.ID != "04-chat" {
		t.Errorf("Manifest.ID = %q, want 04-chat", m.ID)
	}
	if len(m.Architecture) == 0 || len(m.Services) == 0 || len(m.Flows) == 0 || len(m.Decisions) == 0 || len(m.Metrics) == 0 {
		t.Error("Manifest has empty required sections")
	}
}

func TestReadmeAndScenariosAgree(t *testing.T) {
	data, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile("(?m)^\\|[^|]+\\|\\s*`([a-z0-9-]+)`\\s*\\|$")
	var inReadme []string
	for _, m := range re.FindAllStringSubmatch(string(data), -1) {
		inReadme = append(inReadme, m[1])
	}
	var inCode []string
	for _, s := range chat.Scenarios {
		inCode = append(inCode, s.ID)
	}
	for _, id := range inCode {
		if !slices.Contains(inReadme, id) {
			t.Errorf("scenario %q is in scenarios.go but missing from README.md", id)
		}
	}
	for _, id := range inReadme {
		if !slices.Contains(inCode, id) {
			t.Errorf("scenario %q is in README.md but missing from scenarios.go", id)
		}
	}
}
