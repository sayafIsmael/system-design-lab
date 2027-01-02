// The control service: one place that knows about scenarios, load and faults.
// The web page and the terminal both call it, so they can never disagree.
package main

import (
	"encoding/json"
	"log"
	"math"
	"net/http"
	"os"
	"regexp"
	"sync/atomic"

	"sdlab/platform/lib"
	urlshortener "sdlab/systems/01-url-shortener"
	ratelimiter "sdlab/systems/02-rate-limiter"
	chat "sdlab/systems/04-chat"
)

type system struct {
	manifest  lib.Manifest
	scenarios []lib.Scenario
	load      *lib.LoadProfile
}

// Every built system is registered here.
var systems = map[string]system{
	"01-url-shortener": {urlshortener.Manifest, urlshortener.Scenarios, urlshortener.Load},
	"02-rate-limiter":  {ratelimiter.Manifest, ratelimiter.Scenarios, ratelimiter.Load},
	"04-chat":          {chat.Manifest, chat.Scenarios, chat.Load},
}

var runPath = regexp.MustCompile(`^/lab/scenarios/([\w-]+)/run$`)

func clamp(value any, fallback, low, high int) int {
	n := fallback
	if f, ok := value.(float64); ok && math.Trunc(f) != 0 {
		n = int(math.Max(float64(low), math.Min(float64(high), math.Trunc(f))))
	}
	return n
}

func main() {
	name := lib.Str("SYSTEM", "01-url-shortener")
	chosen, ok := systems[name]
	if !ok {
		log.Fatalf("[control] unknown system %q", name)
	}
	base := lib.Str("BASE_URL", "http://gateway")
	catalog, err := os.ReadFile(lib.Str("CATALOG", "systems/catalog.json"))
	if err != nil {
		log.Fatalf("[control] %v", err)
	}

	faults := &faultProxy{links: map[string]*link{
		"cache": newLink(":"+lib.Str("CACHE_PROXY_PORT", "6390"),
			lib.Str("CACHE_HOST", "valkey")+":"+lib.Str("CACHE_PORT", "6379")),
		"database": newLink(":"+lib.Str("DB_PROXY_PORT", "5440"),
			lib.Str("DB_HOST", "postgres")+":"+lib.Str("DB_PORT", "5432")),
	}}
	faults.start()

	// Scenarios and load change shared state, so only one of them runs at a time.
	var busy atomic.Bool
	const taken = "Another scenario or load test is running"

	lib.Serve(lib.Int("PORT", 8474), "control", func(w http.ResponseWriter, r *http.Request) error {
		path := r.URL.Path
		get, post := r.Method == "GET", r.Method == "POST"
		// A custom header forces a CORS preflight, so other web pages cannot trigger actions.
		if post && r.Header.Get("X-Lab") != "1" {
			return lib.Fail(403, "Missing X-Lab header")
		}

		switch {
		case path == "/lab/health":
			lib.JSON(w, 200, map[string]string{"status": "ok"})
		case path == "/lab/system":
			lib.JSON(w, 200, map[string]any{
				"manifest": chosen.manifest, "catalog": json.RawMessage(catalog), "scenarios": chosen.scenarios,
			})
		case path == "/lab/faults" && get:
			lib.JSON(w, 200, faults.snapshot())
		case path == "/lab/faults" && post:
			if busy.Load() {
				return lib.Fail(409, "A scenario is controlling the faults right now")
			}
			body, err := lib.ReadJSON(r)
			if err != nil {
				return err
			}
			target, _ := body["target"].(string)
			mode, _ := body["mode"].(string)
			if (target != "cache" && target != "database") || (mode != "up" && mode != "down" && mode != "slow") {
				return lib.Fail(400, "target must be cache|database and mode must be up|down|slow")
			}
			faults.set(target, mode, clamp(body["latencyMs"], 300, 1, 2000))
			lib.JSON(w, 200, faults.snapshot())
		case runPath.MatchString(path) && post:
			id := runPath.FindStringSubmatch(path)[1]
			for _, scenario := range chosen.scenarios {
				if scenario.ID != id {
					continue
				}
				if !busy.CompareAndSwap(false, true) {
					return lib.Fail(409, taken)
				}
				defer busy.Store(false)
				lib.JSON(w, 200, runScenario(base, faults, scenario))
				return nil
			}
			return lib.Fail(404, "Unknown scenario")
		case path == "/lab/load" && get:
			lib.JSON(w, 200, loadSnapshot())
		case path == "/lab/load" && post:
			body, err := lib.ReadJSON(r)
			if err != nil {
				return err
			}
			if chosen.load == nil {
				return lib.Fail(404, "This system has no load profile")
			}
			seconds := clamp(body["seconds"], 10, 1, 60)
			concurrency := clamp(body["concurrency"], 20, 1, 100)
			if !busy.CompareAndSwap(false, true) {
				return lib.Fail(409, taken)
			}
			resetLoad(seconds, concurrency, chosen.load.HitLabel)
			go func() {
				defer busy.Store(false)
				if err := startLoad(base, seconds, concurrency, chosen.load); err != nil {
					log.Printf("[load] %v", err)
				}
			}()
			lib.JSON(w, 202, map[string]int{"seconds": seconds, "concurrency": concurrency})
		default:
			return lib.Fail(404, "Not found")
		}
		return nil
	})
}
