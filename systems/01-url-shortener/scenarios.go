// Each scenario makes real requests and compares real answers with expectations.
package urlshortener

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"

	"sdlab/platform/lib"
)

type object = map[string]any

func unique() string { return strconv.FormatUint(rand.Uint64N(1<<31)+1<<30, 36) }

type link struct{ code, url string }

func create(ctx lib.ScenarioContext, extra object) link {
	body := object{"url": "https://example.com/" + unique()}
	for k, v := range extra {
		body[k] = v
	}
	reply := ctx.Request("POST", "/api/links", body)
	if reply.Status != 201 {
		panic(fmt.Sprintf("create failed with %d: %s", reply.Status, reply.Body))
	}
	return link{reply.Text("code"), reply.Text("url")}
}

func show(r lib.Reply) string {
	if cache := r.Headers["x-cache"]; cache != "" {
		return fmt.Sprintf("%d cache=%s", r.Status, cache)
	}
	return strconv.Itoa(r.Status)
}

// parallel sends the same request several times at once. It must be used from the scenario goroutine.
func parallel(ctx lib.ScenarioContext, times int, body object) []lib.Reply {
	replies := make([]lib.Reply, times)
	failures := make([]any, times)
	var group sync.WaitGroup
	for i := range times {
		group.Go(func() {
			// A panic in another goroutine would stop the whole service.
			defer func() { failures[i] = recover() }()
			replies[i] = ctx.Request("POST", "/api/links", body)
		})
	}
	group.Wait()
	for _, f := range failures {
		if f != nil {
			panic(f)
		}
	}
	return replies
}

// Scenarios are run by the control service.
var Scenarios = []lib.Scenario{
	{
		ID: "redirect", Group: "happy path", Title: "Create a link and follow it",
		Why: "The core user journey.",
		Run: func(ctx lib.ScenarioContext) {
			l := create(ctx, nil)
			ctx.Check("Link created", "POST /api/links", "a 7 character code", l.code, len(l.code) == 7)
			r := ctx.Request("GET", "/"+l.code, nil)
			ctx.Check("Redirects to the original", "GET /"+l.code, "302 to "+l.url,
				fmt.Sprintf("%d to %s", r.Status, r.Headers["location"]), r.Status == 302 && r.Headers["location"] == l.url)
		},
	},
	{
		ID: "cache", Group: "scale", Title: "Cache miss, then cache hit",
		Why: "Most traffic must not reach the database.",
		Run: func(ctx lib.ScenarioContext) {
			l := create(ctx, nil)
			first := ctx.Request("GET", "/"+l.code, nil)
			second := ctx.Request("GET", "/"+l.code, nil)
			ctx.Check("First read goes to the database", "GET /"+l.code, "302 cache=MISS", show(first), first.Headers["x-cache"] == "MISS")
			ctx.Check("Second read is served from cache", "GET /"+l.code, "302 cache=HIT", show(second), second.Headers["x-cache"] == "HIT")
		},
	},
	{
		ID: "alias", Group: "happy path", Title: "Custom alias, taken only once",
		Why: "Uniqueness is enforced by the database, not by a check-then-write race.",
		Run: func(ctx lib.ScenarioContext) {
			alias := "promo-" + unique()
			var codes []string
			for _, r := range parallel(ctx, 5, object{"url": "https://example.com/", "alias": alias}) {
				codes = append(codes, strconv.Itoa(r.Status))
			}
			slices.Sort(codes)
			ctx.Check("Five simultaneous claims", "POST /api/links alias="+alias, "one 201 and four 409",
				strings.Join(codes, " "), strings.Join(codes, " ") == "201 409 409 409 409")
		},
	},
	{
		ID: "invalid", Group: "bad input", Title: "Reject unsafe and malformed input",
		Why: "Only http and https links may be stored.",
		Run: func(ctx lib.ScenarioContext) {
			cases := []struct {
				name string
				body any
			}{
				{"script URL", object{"url": "javascript:alert(1)"}},
				{"not a URL", object{"url": "hello"}},
				{"reserved alias", object{"url": "https://example.com", "alias": "api"}},
				{"negative expiry", object{"url": "https://example.com", "ttlSeconds": -5}},
				{"broken JSON", `{"url":`},
			}
			for _, c := range cases {
				r := ctx.Request("POST", "/api/links", c.body)
				sent, raw := c.body.(string)
				if !raw {
					data, _ := json.Marshal(c.body)
					sent = string(data)
				}
				ctx.Check("Rejects "+c.name, "POST /api/links "+sent, "400",
					fmt.Sprintf("%d %s", r.Status, r.Text("error")), r.Status == 400)
			}
		},
	},
	{
		ID: "unknown", Group: "bad input", Title: "Unknown code is remembered as missing",
		Why: "Negative caching stops repeated misses from hammering the database.",
		Run: func(ctx lib.ScenarioContext) {
			code := "no-" + unique()
			first := ctx.Request("GET", "/"+code, nil)
			second := ctx.Request("GET", "/"+code, nil)
			ctx.Check("First request", "GET /"+code, "404 cache=MISS", show(first), first.Status == 404 && first.Headers["x-cache"] == "MISS")
			ctx.Check("Repeat is answered by the cache", "GET /"+code, "404 cache=HIT", show(second), second.Status == 404 && second.Headers["x-cache"] == "HIT")
		},
	},
	{
		ID: "expiry", Group: "happy path", Title: "Expired link stops working",
		Why: "The cache lifetime must never outlive the link.",
		Run: func(ctx lib.ScenarioContext) {
			l := create(ctx, object{"ttlSeconds": 3})
			before := ctx.Request("GET", "/"+l.code, nil)
			ctx.Check("Works before expiry", "GET /"+l.code, "302", show(before), before.Status == 302)
			ctx.Sleep(4000)
			after := ctx.Request("GET", "/"+l.code, nil)
			ctx.Check("Gone after expiry", "GET /"+l.code, "410", show(after), after.Status == 410)
		},
	},
	{
		ID: "balance", Group: "scale", Title: "Traffic is spread across instances",
		Why: "Stateless instances scale horizontally.",
		Run: func(ctx lib.ScenarioContext) {
			var names []string
			for range 10 {
				name := ctx.Request("GET", "/api/health", nil).Headers["x-served-by"]
				if name == "" {
					name = "?"
				}
				names = append(names, name)
			}
			slices.Sort(names)
			names = slices.Compact(names)
			ctx.Check("Both instances answer", "10 x GET /api/health", "at least 2 instances", strings.Join(names, ", "), len(names) >= 2)
		},
	},
	{
		ID: "flood", Group: "scale", Title: "A flood of writes is rate limited",
		Why: "A token bucket in Valkey is shared by all instances.",
		Run: func(ctx lib.ScenarioContext) {
			ok, limited := 0, 0
			for _, r := range parallel(ctx, 60, object{"url": "https://example.com/flood"}) {
				switch r.Status {
				case 201:
					ok++
				case 429:
					limited++
				}
			}
			ctx.Check("Excess requests get 429", "60 parallel POST /api/links", "some 201, the rest 429",
				fmt.Sprintf("%d accepted, %d limited", ok, limited), ok > 0 && limited > 0 && ok+limited == 60)
			ctx.Sleep(2500)
			later := ctx.Request("POST", "/api/links", object{"url": "https://example.com/after"})
			ctx.Check("Bucket refills", "POST /api/links after 2.5 s", "201", strconv.Itoa(later.Status), later.Status == 201)
		},
	},
	{
		ID: "analytics", Group: "happy path", Title: "Clicks are counted asynchronously",
		Why: "The worker catches up without slowing redirects.",
		Run: func(ctx lib.ScenarioContext) {
			l := create(ctx, nil)
			for range 5 {
				ctx.Request("GET", "/"+l.code, nil)
			}
			clicks := 0.0
			for i := 0; i < 40 && clicks < 5; i++ {
				ctx.Sleep(100)
				clicks, _ = ctx.Request("GET", "/api/links/"+l.code+"/stats", nil).Field("clicks").(float64)
			}
			ctx.Check("All clicks arrive", "GET /api/links/"+l.code+"/stats", "5 clicks", fmt.Sprintf("%g clicks", clicks), clicks == 5)
		},
	},
	{
		ID: "cache-down", Group: "failure", Title: "Cache outage: redirects keep working",
		Why: "The cache is an optimisation, not a dependency.",
		Run: func(ctx lib.ScenarioContext) {
			l := create(ctx, nil)
			ctx.Fault("cache", "down", 0)
			r := ctx.Request("GET", "/"+l.code, nil)
			ctx.Check("Served from the database", "GET /"+l.code+" with cache down", "302 cache=BYPASS", show(r), r.Status == 302 && r.Headers["x-cache"] == "BYPASS")
			health := ctx.Request("GET", "/api/health", nil)
			ctx.Check("Health reports it", "GET /api/health", "degraded", health.Text("status"), health.Text("status") == "degraded")
			ctx.Fault("cache", "up", 0)
			ctx.WaitHealthy()
			ctx.Check("Recovers by itself", "GET /api/health", "ok", "ok", true)
		},
	},
	{
		ID: "database-down", Group: "failure", Title: "Database outage: cached links survive",
		Why: "Popular links stay up while writes fail clearly.",
		Run: func(ctx lib.ScenarioContext) {
			hot := create(ctx, nil)
			cold := create(ctx, nil)
			ctx.Request("GET", "/"+hot.code, nil)
			ctx.Fault("database", "down", 0)
			a := ctx.Request("GET", "/"+hot.code, nil)
			b := ctx.Request("GET", "/"+cold.code, nil)
			c := ctx.Request("POST", "/api/links", object{"url": "https://example.com/"})
			ctx.Check("Cached link still redirects", "GET /"+hot.code, "302 cache=HIT", show(a), a.Status == 302)
			ctx.Check("Uncached link fails honestly", "GET /"+cold.code, "503", show(b), b.Status == 503)
			ctx.Check("Writes are refused", "POST /api/links", "503", strconv.Itoa(c.Status), c.Status == 503)
			ctx.Fault("database", "up", 0)
			ctx.WaitHealthy()
			d := ctx.Request("GET", "/"+cold.code, nil)
			ctx.Check("Recovers by itself", "GET /"+cold.code, "302", show(d), d.Status == 302)
		},
	},
	{
		ID: "slow-database", Group: "failure", Title: "Slow database: cached reads stay fast",
		Why: "Latency in one dependency should not spread to every request.",
		Run: func(ctx lib.ScenarioContext) {
			hot := create(ctx, nil)
			cold := create(ctx, nil)
			ctx.Request("GET", "/"+hot.code, nil)
			ctx.Fault("database", "slow", 400)
			a := ctx.Request("GET", "/"+hot.code, nil)
			b := ctx.Request("GET", "/"+cold.code, nil)
			ctx.Check("Cached read is unaffected", "GET /"+hot.code, "under 200 ms", fmt.Sprintf("%g ms", a.Ms), a.Status == 302 && a.Ms < 200)
			ctx.Check("Uncached read pays the latency", "GET /"+cold.code, "over 350 ms", fmt.Sprintf("%g ms", b.Ms), b.Status == 302 && b.Ms > 350)
		},
	},
}
