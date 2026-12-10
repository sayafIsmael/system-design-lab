// Package lib holds what every Go service and system shares.
package lib

import (
	"log"
	"os"
	"strconv"
)

// Str reads an environment variable, with a fallback.
func Str(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

// Int reads a whole number, so a bad value fails at start-up.
func Int(name string, fallback int) int {
	raw := os.Getenv(name)
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		log.Fatalf("%s must be an integer, got %q", name, raw)
	}
	return v
}
