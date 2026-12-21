package limiter

import (
	"fmt"
	"math"
	"regexp"
	"unicode/utf8"

	"sdlab/platform/lib"
)

// Limits of one check request. They match api/openapi.yaml.
const (
	MaxKey      = 128
	MaxRoute    = 256
	MaxTokens   = 100
	DefaultPath = "/"
)

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9._:@/+=-]+$`)

// Check is a validated request to POST /api/check.
type Check struct {
	Key    string
	Route  string
	Tokens int
}

// ValidKey reports whether an identity may be used in a bucket key.
func ValidKey(key string) bool {
	return key != "" && utf8.RuneCountInString(key) <= MaxKey && keyPattern.MatchString(key)
}

// ValidRoute reports whether route is a path: it starts with / and has no spaces or control characters.
func ValidRoute(route string) bool {
	if len(route) == 0 || len(route) > MaxRoute || route[0] != '/' {
		return false
	}
	for _, b := range []byte(route) {
		if b <= ' ' || b >= 0x7f {
			return false
		}
	}
	return true
}

// ParseCheck validates the body of POST /api/check.
func ParseCheck(body map[string]any) (Check, error) {
	check := Check{Route: DefaultPath, Tokens: 1}
	key, _ := body["key"].(string)
	if !ValidKey(key) {
		return check, lib.Fail(400, fmt.Sprintf("key is required: 1 to %d letters, digits or . _ : @ / + = -", MaxKey))
	}
	check.Key = key
	if value, given := body["route"]; given && value != nil {
		route, _ := value.(string)
		if !ValidRoute(route) {
			return check, lib.Fail(400, fmt.Sprintf("route must be a path that starts with / and has at most %d characters", MaxRoute))
		}
		check.Route = route
	}
	if value, given := body["tokens"]; given && value != nil {
		f, ok := value.(float64)
		if !ok || f != math.Trunc(f) || f < 1 || f > MaxTokens {
			return check, lib.Fail(400, fmt.Sprintf("tokens must be a whole number from 1 to %d", MaxTokens))
		}
		check.Tokens = int(f)
	}
	return check, nil
}
