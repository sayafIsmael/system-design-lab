package shortener

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"sdlab/platform/lib"
)

// CodePattern matches a short code or an alias.
var CodePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{3,32}$`)

var reserved = map[string]bool{"api": true, "lab": true, "assets": true, "health": true, "metrics": true, "admin": true}

const (
	maxURL = 2048
	maxTTL = 60 * 60 * 24 * 365
)

// NewLink is a validated request to create a link.
type NewLink struct {
	URL        string
	Alias      string // empty when not asked for
	TTLSeconds *float64
}

// ParseNewLink validates the request body.
func ParseNewLink(body map[string]any) (NewLink, error) {
	bad := func(message string) (NewLink, error) { return NewLink{}, lib.Fail(400, message) }

	raw, ok := body["url"].(string)
	if !ok || raw == "" || utf8.RuneCountInString(raw) > maxURL {
		return bad(fmt.Sprintf("url is required and must be at most %d characters", maxURL))
	}
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" {
		return bad("url must be an absolute URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return bad("url must start with http:// or https://")
	}
	if parsed.Hostname() == "" {
		return bad("url must be an absolute URL")
	}

	var link NewLink
	if value := body["alias"]; value != nil {
		alias, ok := value.(string)
		if !ok || !CodePattern.MatchString(alias) {
			return bad("alias must be 3 to 32 letters, digits, _ or -")
		}
		if reserved[strings.ToLower(alias)] {
			return bad("alias is reserved")
		}
		link.Alias = alias
	}
	if value := body["ttlSeconds"]; value != nil {
		ttl, ok := value.(float64)
		if !ok || ttl != math.Trunc(ttl) || ttl < 1 || ttl > maxTTL {
			return bad("ttlSeconds must be a whole number of seconds, from 1 to one year")
		}
		link.TTLSeconds = &ttl
	}
	link.URL = normalise(parsed)
	return link, nil
}

// normalise writes the URL the same way a browser would for the common cases.
func normalise(u *url.URL) string {
	u.Host = strings.ToLower(u.Host)
	if port := u.Port(); (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		u.Host = strings.TrimSuffix(u.Host, ":"+port)
	}
	if u.Path == "" {
		u.Path = "/"
	}
	// A redirect header must be plain ASCII without spaces.
	var out strings.Builder
	for _, b := range []byte(u.String()) {
		if b <= ' ' || b >= 0x7f {
			fmt.Fprintf(&out, "%%%02X", b)
		} else {
			out.WriteByte(b)
		}
	}
	return out.String()
}
