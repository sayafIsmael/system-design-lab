package tests

import (
	"errors"
	"testing"

	"sdlab/platform/lib"
	"sdlab/systems/01-url-shortener/services/shortener"
)

func TestCodesHaveFixedLengthAndDoNotCollide(t *testing.T) {
	codes := map[string]bool{}
	for i := range uint64(20_000) {
		code := shortener.Encode(i)
		if len(code) != shortener.Length || !shortener.CodePattern.MatchString(code) {
			t.Fatalf("bad code %q", code)
		}
		codes[code] = true
	}
	if len(codes) != 20_000 {
		t.Fatalf("%d codes", len(codes))
	}
}

// The expected codes were produced by the earlier TypeScript version, so existing links keep their meaning.
func TestCodesMatchThePreviousVersion(t *testing.T) {
	for n, want := range map[uint64]string{
		0: "00zzzzz", 1: "cKinsO8", 2: "EeRbkmH", 1000: "27eTFR9", 123456789: "kAa5rWm", 3521614606207: "NhHC7bq",
	} {
		if got := shortener.Encode(n); got != want {
			t.Errorf("Encode(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestMultiplierIsCoprimeWithTheCodeSpace(t *testing.T) {
	a, b := shortener.Multiplier, shortener.Space
	for b != 0 {
		a, b = b, a%b
	}
	if a != 1 {
		t.Fatalf("gcd = %d", a)
	}
}

func TestInputValidationAcceptsHTTPOnly(t *testing.T) {
	for raw, want := range map[string]string{
		"https://example.com":               "https://example.com/",
		"HTTP://Example.COM:80/a b?q=x y#f": "http://example.com/a%20b?q=x%20y#f",
		"https://a.io:443":                  "https://a.io/",
	} {
		link, err := shortener.ParseNewLink(map[string]any{"url": raw})
		if err != nil || link.URL != want {
			t.Errorf("%q: got %q, %v, want %q", raw, link.URL, err, want)
		}
	}
	bad := []map[string]any{
		{"url": "javascript:alert(1)"}, {"url": "ftp://x"}, {"url": "nope"}, {"url": ""}, {"url": "http://"},
		{"url": "https://a.io", "alias": "LAB"}, {"url": "https://a.io", "ttlSeconds": 1.5},
		{"url": "https://a.io", "ttlSeconds": "60"},
	}
	for _, body := range bad {
		var failure *lib.HTTPError
		if _, err := shortener.ParseNewLink(body); !errors.As(err, &failure) || failure.Status != 400 {
			t.Errorf("%v: got %v, want status 400", body, err)
		}
	}
}

func TestPercentilePicksTheNearestRank(t *testing.T) {
	values := make([]float64, 100)
	for i := range values {
		values[i] = float64(i + 1)
	}
	if lib.Percentile(values, 50) != 50 || lib.Percentile(values, 95) != 95 || lib.Percentile(nil, 95) != 0 {
		t.Fatal(lib.Percentile(values, 50), lib.Percentile(values, 95))
	}
}
