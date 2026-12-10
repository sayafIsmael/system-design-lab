// Fails when a built system does not follow docs/SYSTEM_GUIDE.md.
// Run from the repository root: go run ./platform/tools/checkstructure
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
)

var required = []string{
	"README.md", "compose.yaml", "system.go", "scenarios.go", "services", "web", "api/openapi.yaml",
	"docs/requirements.md", "docs/capacity.md", "docs/runbook.md", "docs/adr", "requests", "tests",
}

func main() {
	data, err := os.ReadFile("systems/catalog.json")
	if err != nil {
		log.Fatal(err)
	}
	var catalog []struct{ ID, Status string }
	if err := json.Unmarshal(data, &catalog); err != nil {
		log.Fatal(err)
	}
	var problems, listed []string
	for _, system := range catalog {
		listed = append(listed, system.ID)
		if system.Status == "planned" {
			continue
		}
		for _, path := range required {
			if _, err := os.Stat("systems/" + system.ID + "/" + path); err != nil {
				problems = append(problems, system.ID+": missing "+path)
			}
		}
	}
	entries, err := os.ReadDir("systems")
	if err != nil {
		log.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() && entry.Name() != "_template" && !slices.Contains(listed, entry.Name()) {
			problems = append(problems, entry.Name()+": not listed in systems/catalog.json")
		}
	}
	if len(problems) > 0 {
		fmt.Println(strings.Join(problems, "\n"))
		os.Exit(1)
	}
	fmt.Println("Structure OK")
}
