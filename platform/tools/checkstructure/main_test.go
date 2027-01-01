package main

import (
	"slices"
	"testing"
	"testing/fstest"
)

func TestLanguageRule(t *testing.T) {
	repository := fstest.MapFS{}
	for _, file := range []string{
		"platform/cli/main.go", "systems/01-a/web/assets/app.js", "systems/01-a/db/001.sql", "lab.sh",
		".git/hooks/x.py", "node_modules/x/index.js",
		"package.json", "platform/cli/main.ts", "systems/01-a/services/api.js", "systems/01-a/services/w.PY",
	} {
		repository[file] = &fstest.MapFile{}
	}
	got, err := languageProblems(repository)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, file := range []string{"package.json", "platform/cli/main.ts", "systems/01-a/services/api.js", "systems/01-a/services/w.PY"} {
		want = append(want, file+": backend code must be Go (AGENTS.md)")
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
