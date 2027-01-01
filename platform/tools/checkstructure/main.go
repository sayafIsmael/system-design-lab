// Fails when a built system does not follow docs/SYSTEM_GUIDE.md, or when a file breaks the
// language rule of AGENTS.md: Go for every backend, plain JavaScript for the web front end only.
// Run from the repository root: go run ./platform/tools/checkstructure
package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
)

var required = []string{
	"README.md", "compose.yaml", "system.go", "scenarios.go", "services", "web", "api/openapi.yaml",
	"docs/requirements.md", "docs/capacity.md", "docs/runbook.md", "docs/adr", "requests", "tests",
}

// Extensions of languages and runtimes a backend could be written in, and their project files.
var foreign = []string{
	".ts", ".tsx", ".mts", ".cts", ".jsx", ".py", ".rb", ".php", ".java", ".kt", ".scala",
	".cs", ".rs", ".c", ".cc", ".cpp", ".swift", ".ex", ".exs", ".erl", ".clj", ".pl", ".lua",
}

var webScript = regexp.MustCompile(`^systems/[^/]+/web/`)

// breaksLanguageRule reports whether a file, named by its path from the repository root, is not allowed.
func breaksLanguageRule(file string) bool {
	switch ext := strings.ToLower(path.Ext(file)); ext {
	case ".js", ".mjs", ".cjs":
		return !webScript.MatchString(file)
	default:
		return path.Base(file) == "package.json" || slices.Contains(foreign, ext)
	}
}

// languageProblems walks the repository and names every file that breaks the language rule.
func languageProblems(repository fs.FS) (problems []string, err error) {
	err = fs.WalkDir(repository, ".", func(file string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case entry.IsDir() && (entry.Name() == ".git" || entry.Name() == "node_modules"):
			return fs.SkipDir
		case !entry.IsDir() && breaksLanguageRule(file):
			problems = append(problems, file+": backend code must be Go (AGENTS.md)")
		}
		return nil
	})
	return problems, err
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
	problems, err := languageProblems(os.DirFS("."))
	if err != nil {
		log.Fatal(err)
	}
	var listed []string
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
