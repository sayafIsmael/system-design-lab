// Package limiter holds what the rate limiter API needs: rules, the token bucket and their storage.
package limiter

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"sdlab/platform/lib"
)

// DefaultRuleName is the rule that matches every route. It always exists and cannot be deleted.
const DefaultRuleName = "default"

// Key types decide whose requests share one bucket.
const (
	KeyIP     = "ip"      // one bucket per client address
	KeyAPIKey = "api_key" // one bucket per API key
	KeyRoute  = "route"   // one bucket for everybody who uses the route
)

// Fail modes decide what happens when the counter store is unavailable (ADR 0003).
const (
	FailOpen   = "open"
	FailClosed = "closed"
)

// Rule limits the requests whose route matches RoutePattern.
type Rule struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	KeyType      string    `json:"keyType"`
	RoutePattern string    `json:"routePattern"`
	Capacity     int       `json:"capacity"`
	RefillPerSec int       `json:"refillPerSec"`
	FailMode     string    `json:"failMode"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// Fallback protects the API while the rules have never been loaded, for example when the
// database is down at start-up. It is the same as the default rule that the schema creates.
var Fallback = Rule{
	ID: "rule_fallback", Name: DefaultRuleName, KeyType: KeyIP, RoutePattern: "*",
	Capacity: 10, RefillPerSec: 5, FailMode: FailOpen,
}

// Limits of what a rule may ask for. They match api/openapi.yaml and the CHECK constraints.
const (
	MaxCapacity = 1_000_000
	MaxRefill   = 1_000_000
	maxPattern  = 256
)

var (
	namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	// IDPattern matches the id of a rule, for the path of a DELETE.
	IDPattern = regexp.MustCompile(`^rule_[a-z0-9]{1,32}$`)
)

// NewRule is a validated request to create or update a rule.
type NewRule struct {
	Name, KeyType, RoutePattern, FailMode string
	Capacity, RefillPerSec                int
}

func whole(value any, name string, low, high int) (int, error) {
	f, ok := value.(float64)
	if !ok || f != math.Trunc(f) || f < float64(low) || f > float64(high) {
		return 0, lib.Fail(400, fmt.Sprintf("%s must be a whole number from %d to %d", name, low, high))
	}
	return int(f), nil
}

// ValidPattern reports whether p is "*", an exact path such as /orders, or a prefix such as /orders/*.
func ValidPattern(p string) bool {
	if p == "*" {
		return true
	}
	if len(p) > maxPattern || !strings.HasPrefix(p, "/") {
		return false
	}
	for _, r := range strings.TrimSuffix(p, "/*") {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._~/-", r)) {
			return false
		}
	}
	return true
}

// ParseRule validates the body of POST /api/rules.
func ParseRule(body map[string]any) (NewRule, error) {
	var rule NewRule
	name, _ := body["name"].(string)
	if !namePattern.MatchString(name) {
		return rule, lib.Fail(400, "name must be 1 to 64 characters: lower case letters, digits and -")
	}
	rule.Name = name

	rule.KeyType, _ = body["keyType"].(string)
	if !slices.Contains([]string{KeyIP, KeyAPIKey, KeyRoute}, rule.KeyType) {
		return rule, lib.Fail(400, "keyType must be ip, api_key or route")
	}
	rule.RoutePattern, _ = body["routePattern"].(string)
	if !ValidPattern(rule.RoutePattern) {
		return rule, lib.Fail(400, "routePattern must be *, a path such as /orders, or a prefix such as /orders/*")
	}
	var err error
	if rule.Capacity, err = whole(body["capacity"], "capacity", 1, MaxCapacity); err != nil {
		return rule, err
	}
	if rule.RefillPerSec, err = whole(body["refillPerSec"], "refillPerSec", 1, MaxRefill); err != nil {
		return rule, err
	}
	rule.FailMode = FailOpen
	if value, given := body["failMode"]; given && value != nil {
		mode, _ := value.(string)
		if mode != FailOpen && mode != FailClosed {
			return rule, lib.Fail(400, "failMode must be open or closed")
		}
		rule.FailMode = mode
	}
	// The default rule is what protects routes nobody wrote a rule for.
	if rule.Name == DefaultRuleName && rule.RoutePattern != "*" {
		return rule, lib.Fail(400, "the default rule must keep routePattern *")
	}
	return rule, nil
}

// exact is larger than any prefix length, so an exact match always beats a prefix.
const exact = 1 << 20

// Specificity says how well pattern fits route. A higher number is a closer match.
func Specificity(pattern, route string) (int, bool) {
	switch {
	case pattern == "*":
		return 0, true
	case strings.HasSuffix(pattern, "/*"):
		base := strings.TrimSuffix(pattern, "/*")
		if route == base || strings.HasPrefix(route, base+"/") {
			return 1 + len(base), true
		}
	case pattern == route:
		return exact, true
	}
	return 0, false
}

// Select returns the rule that applies to route: the most specific pattern wins, and
// equally specific rules are told apart by name so the answer never depends on list order.
func Select(rules []Rule, route string) (Rule, bool) {
	var best Rule
	bestScore, found := -1, false
	for _, rule := range rules {
		score, ok := Specificity(rule.RoutePattern, route)
		if !ok {
			continue
		}
		if !found || score > bestScore || (score == bestScore && rule.Name < best.Name) {
			best, bestScore, found = rule, score, true
		}
	}
	return best, found
}

// Subject names whose bucket a request uses. A route rule has one bucket for everybody.
func (r Rule) Subject(identity string) string {
	if r.KeyType == KeyRoute {
		return "-"
	}
	return identity
}

// BucketKey is the Valkey key of one bucket. The rule id keeps the buckets of different rules apart.
func (r Rule) BucketKey(identity string) string {
	return "rl:" + r.ID + ":" + r.Subject(identity)
}
