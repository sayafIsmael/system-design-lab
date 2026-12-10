// Creates the folder skeleton of a system from the template.
// Run from the repository root: go run ./platform/tools/newsystem 02-rate-limiter
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func main() {
	if len(os.Args) != 2 || !regexp.MustCompile(`^\d{2}-[a-z0-9-]+$`).MatchString(os.Args[1]) {
		log.Fatal("Usage: go run ./platform/tools/newsystem NN-name   (for example 02-rate-limiter)")
	}
	id := os.Args[1]
	target := filepath.Join("systems", id)
	if _, err := os.Stat(target); err == nil {
		log.Fatalf("%s already exists", target)
	}
	readme, err := os.ReadFile("systems/_template/README.md")
	if err != nil {
		log.Fatal(err)
	}
	files := map[string]string{
		"README.md":                       strings.ReplaceAll(string(readme), "NN-name", id),
		"docs/requirements.md":            "# Requirements\n\n## Functional\n\n## Targets\n\n## Out of scope\n",
		"docs/capacity.md":                "# Capacity estimates\n\nShow the arithmetic and label every assumption.\n",
		"docs/runbook.md":                 "# Runbook\n\n| Symptom | Check | Action |\n| --- | --- | --- |\n",
		"docs/adr/0001-first-decision.md": "# 0001. Title\n\n## Context\n\n## Options\n\n## Decision\n\n## Cost of this decision\n",
	}
	for path, content := range files {
		full := filepath.Join(target, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Printf("Created %s. Follow docs/SYSTEM_GUIDE.md. Keep its status \"planned\" until it passes the structure check.\n", target)
}
