// Each scenario makes real requests and compares real answers with expectations.
// Every scenario creates its own rule with a unique route, so scenarios never share a bucket,
// and removes it again when it is done.
package ratelimiter

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"

	"sdlab/platform/lib"
)

type object = map[string]any

func unique() string { return strconv.FormatUint(rand.Uint64N(1<<31)+1<<30, 36) }

// rule is a rule a scenario created.
type rule struct {
	id, name, route string
}

// defineRule creates an exact-route rule, then waits until both API instances use it.
// Rule changes spread within a second (ADR 0004), and a scenario must not race that.
func defineRule(ctx lib.ScenarioContext, keyType string, capacity, refill int, failMode string) rule {
	u := unique()
	r := rule{name: "t-" + u, route: "/t/" + u}
	r.id = defineRuleFor(ctx, r, r.route, keyType, capacity, refill, failMode)
	return r
}

// defineRuleFor is defineRule with a chosen name and pattern. It returns the new rule's id.
func defineRuleFor(ctx lib.ScenarioContext, r rule, pattern, keyType string, capacity, refill int, failMode string) string {
	reply := ctx.Request("POST", "/api/rules", object{
		"name": r.name, "keyType": keyType, "routePattern": pattern,
		"capacity": capacity, "refillPerSec": refill, "failMode": failMode,
	})
	if reply.Status != 201 {
		panic(fmt.Sprintf("creating rule %s failed with %d: %s", r.name, reply.Status, reply.Body))
	}
	waitForRules(ctx, reply.Text("version"))
	return reply.Text("id")
}

// waitForRules waits until six health answers in a row, from both instances, report the version.
func waitForRules(ctx lib.ScenarioContext, version string) {
	if version == "" {
		panic("the API did not report a rules version")
	}
	streak := 0
	for i := 0; i < 80 && streak < 6; i++ {
		info, _ := ctx.Request("GET", "/api/health", nil).Field("rules").(object)
		if info["version"] == version {
			streak++
			ctx.Sleep(10)
		} else {
			streak = 0
			ctx.Sleep(100)
		}
	}
	if streak < 6 {
		panic("the API instances did not pick up the new rule")
	}
}

func (r rule) drop(ctx lib.ScenarioContext) {
	ctx.Request("DELETE", "/api/rules/"+r.id, nil)
}

func check(ctx lib.ScenarioContext, key, route string, tokens int) lib.Reply {
	return ctx.Request("POST", "/api/check", object{"key": key, "route": route, "tokens": tokens})
}

func status(r lib.Reply) string { return strconv.Itoa(r.Status) }

// parallel runs a request several times at once. It must be called from the scenario goroutine.
func parallel(times int, send func() lib.Reply) []lib.Reply {
	replies := make([]lib.Reply, times)
	failures := make([]any, times)
	var group sync.WaitGroup
	for i := range times {
		group.Go(func() {
			// A panic in another goroutine would stop the whole service.
			defer func() { failures[i] = recover() }()
			replies[i] = send()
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

func statuses(replies []lib.Reply) string {
	var out []string
	for _, r := range replies {
		out = append(out, status(r))
	}
	return strings.Join(out, " ")
}

// find returns the rule with this name from a GET /api/rules answer.
func find(r lib.Reply, name string) object {
	list, _ := r.Field("rules").([]any)
	for _, item := range list {
		if rule, ok := item.(object); ok && rule["name"] == name {
			return rule
		}
	}
	return nil
}

// Scenarios are run by the control service.
var Scenarios = []lib.Scenario{
	{
		ID: "allow", Group: "happy path", Title: "An allowed request carries its limits",
		Why: "Clients need to know their limit, what is left and when it resets.",
		Run: func(ctx lib.ScenarioContext) {
			r := defineRule(ctx, "api_key", 5, 1, "open")
			reply := check(ctx, "alice", r.route, 1)
			ctx.Check("Allowed", "POST /api/check", "200", status(reply), reply.Status == 200 && reply.Field("allowed") == true)
			ctx.Check("Names the rule that applied", "X-RateLimit-Rule", r.name, reply.Headers["x-ratelimit-rule"], reply.Headers["x-ratelimit-rule"] == r.name)
			ctx.Check("Reports the limit", "X-RateLimit-Limit", "5", reply.Headers["x-ratelimit-limit"], reply.Headers["x-ratelimit-limit"] == "5")
			ctx.Check("Reports what is left", "X-RateLimit-Remaining", "4", reply.Headers["x-ratelimit-remaining"], reply.Headers["x-ratelimit-remaining"] == "4")
			ctx.Check("Reports when the bucket is full again", "X-RateLimit-Reset", "1 second", reply.Headers["x-ratelimit-reset"], reply.Headers["x-ratelimit-reset"] == "1")
			r.drop(ctx)
		},
	},
	{
		ID: "limit", Group: "happy path", Title: "A burst is cut off, then the bucket refills",
		Why: "A token bucket allows a burst up to its capacity, then only the steady rate.",
		Run: func(ctx lib.ScenarioContext) {
			r := defineRule(ctx, "api_key", 5, 2, "open")
			var replies []lib.Reply
			for range 8 {
				replies = append(replies, check(ctx, "bursty", r.route, 1))
			}
			want := "200 200 200 200 200 429 429 429"
			ctx.Check("Five allowed, three refused", "8 x POST /api/check, capacity 5", want, statuses(replies), statuses(replies) == want)
			last := replies[7]
			ctx.Check("The refusal says when to retry", "Retry-After", "1 or more seconds", last.Headers["retry-after"],
				last.Headers["retry-after"] != "" && last.Headers["retry-after"] != "0")
			ctx.Check("The refusal is explained in the body", "POST /api/check", "error: Rate limit exceeded", last.Text("error"), last.Text("error") == "Rate limit exceeded")
			ctx.Sleep(1100)
			later := check(ctx, "bursty", r.route, 1)
			ctx.Check("The bucket refilled at 2 tokens per second", "POST /api/check after 1.1 s", "200", status(later), later.Status == 200)
			r.drop(ctx)
		},
	},
	{
		ID: "isolation", Group: "happy path", Title: "Every key has its own bucket",
		Why: "One noisy client must not use up the allowance of another.",
		Run: func(ctx lib.ScenarioContext) {
			r := defineRule(ctx, "api_key", 2, 1, "open")
			var alice []lib.Reply
			for range 3 {
				alice = append(alice, check(ctx, "alice", r.route, 1))
			}
			bob := check(ctx, "bob", r.route, 1)
			ctx.Check("Alice runs out", "3 x POST /api/check key=alice, capacity 2", "200 200 429", statuses(alice), statuses(alice) == "200 200 429")
			ctx.Check("Bob is not affected", "POST /api/check key=bob", "200", status(bob), bob.Status == 200 && bob.Headers["x-ratelimit-remaining"] == "1")
			r.drop(ctx)
		},
	},
	{
		ID: "route-bucket", Group: "happy path", Title: "A route rule shares one bucket between everybody",
		Why: "Some limits protect the service, not the client: total calls to an expensive route.",
		Run: func(ctx lib.ScenarioContext) {
			r := defineRule(ctx, "route", 3, 1, "open")
			var replies []lib.Reply
			for _, key := range []string{"k1", "k2", "k3", "k4"} {
				replies = append(replies, check(ctx, key, r.route, 1))
			}
			ctx.Check("Four different keys drain one bucket", "4 x POST /api/check, capacity 3", "200 200 200 429", statuses(replies), statuses(replies) == "200 200 200 429")
			r.drop(ctx)
		},
	},
	{
		ID: "specific", Group: "happy path", Title: "The most specific rule wins",
		Why: "A hot endpoint needs a tighter limit than the rest of its prefix.",
		Run: func(ctx lib.ScenarioContext) {
			u := unique()
			prefix := rule{name: "t-" + u + "-prefix", route: "/p-" + u}
			prefix.id = defineRuleFor(ctx, prefix, "/p-"+u+"/*", "api_key", 50, 25, "open")
			hot := rule{name: "t-" + u + "-hot", route: "/p-" + u + "/hot"}
			hot.id = defineRuleFor(ctx, hot, hot.route, "api_key", 1, 1, "open")

			first := check(ctx, "alice", hot.route, 1)
			second := check(ctx, "alice", hot.route, 1)
			other := check(ctx, "alice", prefix.route+"/other", 1)
			deep := check(ctx, "alice", prefix.route+"/a/b/c", 1)
			ctx.Check("The exact rule applies to its own path", "POST /api/check "+hot.route, hot.name, first.Headers["x-ratelimit-rule"], first.Headers["x-ratelimit-rule"] == hot.name)
			ctx.Check("...and is tighter", "2 x POST /api/check "+hot.route, "200 then 429", status(first)+" then "+status(second), first.Status == 200 && second.Status == 429)
			ctx.Check("A sibling path uses the prefix rule", "POST /api/check "+prefix.route+"/other", prefix.name, other.Headers["x-ratelimit-rule"], other.Headers["x-ratelimit-rule"] == prefix.name)
			ctx.Check("So does a deeper path", "POST /api/check "+prefix.route+"/a/b/c", prefix.name, deep.Headers["x-ratelimit-rule"], deep.Headers["x-ratelimit-rule"] == prefix.name)
			prefix.drop(ctx)
			hot.drop(ctx)
		},
	},
	{
		ID: "rules-crud", Group: "happy path", Title: "Create, update, list and delete a rule",
		Why: "Writing the same rule twice must leave one rule, not an error and not two.",
		Run: func(ctx lib.ScenarioContext) {
			name := "t-" + unique()
			rule := object{"name": name, "keyType": "ip", "routePattern": "/t/" + name, "capacity": 5, "refillPerSec": 5}
			created := ctx.Request("POST", "/api/rules", rule)
			ctx.Check("Create", "POST /api/rules", "201 with an id", status(created)+" "+created.Text("id"), created.Status == 201 && created.Text("id") != "")
			rule["capacity"] = 7
			updated := ctx.Request("POST", "/api/rules", rule)
			ctx.Check("The same name updates the rule", "POST /api/rules capacity=7", "200, same id", status(updated)+" "+updated.Text("id"),
				updated.Status == 200 && updated.Text("id") == created.Text("id") && updated.Field("capacity") == float64(7))
			listed := ctx.Request("GET", "/api/rules", nil)
			found := find(listed, name)
			ctx.Check("The list shows the new capacity once", "GET /api/rules", "capacity 7", fmt.Sprint(found["capacity"]), found != nil && found["capacity"] == float64(7))
			removed := ctx.Request("DELETE", "/api/rules/"+created.Text("id"), nil)
			ctx.Check("Delete", "DELETE /api/rules/{id}", "204", status(removed), removed.Status == 204)
			again := ctx.Request("DELETE", "/api/rules/"+created.Text("id"), nil)
			ctx.Check("Deleting twice is a clear 404", "DELETE /api/rules/{id}", "404", status(again), again.Status == 404)
			ctx.Check("It is gone from the list", "GET /api/rules", "no such rule", "gone", find(ctx.Request("GET", "/api/rules", nil), name) == nil)
		},
	},
	{
		ID: "guard", Group: "happy path", Title: "The gateway protects the upstream service",
		Why: "A refused request must never reach the service behind the limiter.",
		Run: func(ctx lib.ScenarioContext) {
			r := defineRule(ctx, "ip", 2, 1, "open")
			path := "/gw" + r.route
			first := ctx.Request("GET", path+"?q=1", nil)
			second := ctx.Request("GET", path, nil)
			third := ctx.Request("GET", path, nil)
			ctx.Check("Allowed requests reach the upstream", "GET "+path, "200 from upstream, path "+r.route,
				fmt.Sprintf("%d %s %s", first.Status, first.Text("service"), first.Text("path")),
				first.Status == 200 && first.Text("service") == "upstream" && first.Text("path") == r.route)
			ctx.Check("The query string is forwarded", "GET "+path+"?q=1", "q=1", first.Text("query"), first.Text("query") == "q=1")
			ctx.Check("Limit headers are added to the upstream's answer", "X-RateLimit-Remaining", "1", first.Headers["x-ratelimit-remaining"], first.Headers["x-ratelimit-remaining"] == "1")
			ctx.Check("The second request is allowed too", "GET "+path, "200", status(second), second.Status == 200)
			ctx.Check("The third is refused", "GET "+path, "429 and no upstream answer", fmt.Sprintf("%d %q", third.Status, third.Text("service")),
				third.Status == 429 && third.Text("service") == "" && third.Headers["retry-after"] != "")
			r.drop(ctx)
		},
	},
	{
		ID: "api-key", Group: "happy path", Title: "A rule can limit per API key through the gateway",
		Why: "Clients are told apart by the key they send, and a request without one is not left unlimited.",
		Run: func(ctx lib.ScenarioContext) {
			r := defineRule(ctx, "api_key", 1, 1, "open")
			path := "/gw" + r.route
			as := func(key string) map[string]string { return map[string]string{"X-Api-Key": key} }
			first := ctx.RequestWith(as("key-one"), "GET", path, nil)
			again := ctx.RequestWith(as("key-one"), "GET", path, nil)
			other := ctx.RequestWith(as("key-two"), "GET", path, nil)
			none := ctx.Request("GET", path, nil)
			ctx.Check("The first request with a key is allowed", "GET "+path+" X-Api-Key: key-one", "200", status(first), first.Status == 200)
			ctx.Check("The same key is refused", "GET "+path+" X-Api-Key: key-one", "429", status(again), again.Status == 429)
			ctx.Check("Another key has its own bucket", "GET "+path+" X-Api-Key: key-two", "200", status(other), other.Status == 200)
			ctx.Check("No key is a clear 400, not unlimited access", "GET "+path, "400", fmt.Sprintf("%d %s", none.Status, none.Text("error")), none.Status == 400)
			r.drop(ctx)
		},
	},
	{
		ID: "invalid", Group: "bad input", Title: "Reject malformed check requests",
		Why: "Input is validated at the edge of the service, before it touches a counter.",
		Run: func(ctx lib.ScenarioContext) {
			cases := []struct {
				name string
				body any
			}{
				{"missing key", object{}},
				{"key with a space", object{"key": "a b"}},
				{"key over 128 characters", object{"key": strings.Repeat("k", 129)}},
				{"route without a leading slash", object{"key": "k", "route": "orders"}},
				{"zero tokens", object{"key": "k", "tokens": 0}},
				{"more than 100 tokens", object{"key": "k", "tokens": 101}},
				{"fractional tokens", object{"key": "k", "tokens": 1.5}},
				{"tokens as text", object{"key": "k", "tokens": "1"}},
				{"more tokens than the rule holds", object{"key": "k", "route": "/t/" + unique(), "tokens": 11}},
				{"broken JSON", `{"key":`},
			}
			for _, c := range cases {
				r := ctx.Request("POST", "/api/check", c.body)
				sent, raw := c.body.(string)
				if !raw {
					data, _ := json.Marshal(c.body)
					sent = string(data)
				}
				ctx.Check("Rejects "+c.name, "POST /api/check "+sent, "400", fmt.Sprintf("%d %s", r.Status, r.Text("error")), r.Status == 400)
			}
			wrong := ctx.Request("GET", "/api/check", nil)
			ctx.Check("Wrong method", "GET /api/check", "405", status(wrong), wrong.Status == 405)
		},
	},
	{
		ID: "spoofing", Group: "bad input", Title: "A client cannot choose its own bucket",
		Why: "If a client could set its own address, it would get a fresh bucket for every request.",
		Run: func(ctx lib.ScenarioContext) {
			r := defineRule(ctx, "ip", 2, 1, "open")
			path := "/gw" + r.route
			var replies []lib.Reply
			for _, fake := range []string{"203.0.113.1", "203.0.113.2", "203.0.113.3"} {
				replies = append(replies, ctx.RequestWith(map[string]string{"X-Real-Ip": fake, "X-Forwarded-For": fake}, "GET", path, nil))
			}
			ctx.Check("Three requests that claim three different addresses share one bucket", "3 x GET "+path+" with forged X-Real-Ip", "200 200 429",
				statuses(replies), statuses(replies) == "200 200 429")
			r.drop(ctx)
		},
	},
	{
		ID: "invalid-rules", Group: "bad input", Title: "Reject malformed rules",
		Why: "A bad rule could lock out every client, so it never reaches the database.",
		Run: func(ctx lib.ScenarioContext) {
			good := func(change object) object {
				rule := object{"name": "t-bad", "keyType": "ip", "routePattern": "/t/bad", "capacity": 5, "refillPerSec": 5}
				for k, v := range change {
					rule[k] = v
				}
				return rule
			}
			cases := []struct {
				name string
				body any
			}{
				{"upper case name", good(object{"name": "Bad Name"})},
				{"unknown key type", good(object{"keyType": "user"})},
				{"pattern without a slash", good(object{"routePattern": "orders"})},
				{"pattern with a space", good(object{"routePattern": "/a b"})},
				{"zero capacity", good(object{"capacity": 0})},
				{"capacity over a million", good(object{"capacity": 1_000_001})},
				{"fractional refill", good(object{"refillPerSec": 1.5})},
				{"unknown fail mode", good(object{"failMode": "maybe"})},
				{"default rule on one route", good(object{"name": "default"})},
				{"missing capacity", object{"name": "t-bad", "keyType": "ip", "routePattern": "/t/bad", "refillPerSec": 5}},
			}
			for _, c := range cases {
				r := ctx.Request("POST", "/api/rules", c.body)
				data, _ := json.Marshal(c.body)
				ctx.Check("Rejects "+c.name, "POST /api/rules "+string(data), "400", fmt.Sprintf("%d %s", r.Status, r.Text("error")), r.Status == 400)
			}
			unknown := ctx.Request("DELETE", "/api/rules/not-an-id", nil)
			ctx.Check("Unknown id", "DELETE /api/rules/not-an-id", "404", status(unknown), unknown.Status == 404)
			protected := ctx.Request("DELETE", "/api/rules/rule_default", nil)
			ctx.Check("The default rule cannot be deleted", "DELETE /api/rules/rule_default", "409", status(protected), protected.Status == 409)
		},
	},
	{
		ID: "distributed", Group: "scale", Title: "Both instances enforce one shared limit",
		Why: "If each instance counted for itself, two instances would allow twice the limit.",
		Run: func(ctx lib.ScenarioContext) {
			r := defineRule(ctx, "api_key", 20, 1, "open")
			replies := parallel(40, func() lib.Reply { return check(ctx, "shared", r.route, 1) })
			ok, refused, unchecked, slowest := 0, 0, 0, 0.0
			served := map[string]bool{}
			for _, reply := range replies {
				// Let through because Valkey did not answer in time (ADR 0003): not counted by any bucket.
				if reply.Headers["x-ratelimit-bypass"] == "true" {
					unchecked++
				}
				switch reply.Status {
				case 200:
					ok++
				case 429:
					refused++
				}
				served[reply.Headers["x-served-by"]] = true
				slowest = math.Max(slowest, reply.Ms)
			}
			// The bucket refills one token a second, so a slow burst may earn a token or two.
			most := 20 + int(math.Ceil(slowest/1000))
			ctx.Check("Both instances took part", "40 parallel POST /api/check", "answers from 2 instances", fmt.Sprintf("%d instances", len(served)), len(served) >= 2)
			ctx.Check("Every check reached the shared counter", "40 parallel POST /api/check", "0 failed open",
				fmt.Sprintf("%d failed open", unchecked), unchecked == 0)
			ctx.Check("Exactly the capacity is allowed", "40 parallel POST /api/check, capacity 20", fmt.Sprintf("20 allowed (at most %d), the rest refused", most),
				fmt.Sprintf("%d allowed, %d refused", ok, refused), ok >= 20 && ok <= most && ok+refused == 40)
			r.drop(ctx)
		},
	},
	{
		ID: "overhead", Group: "scale", Title: "A check adds little latency",
		Why: "The limiter sits in front of every request, so it has to be cheap.",
		Run: func(ctx lib.ScenarioContext) {
			r := defineRule(ctx, "api_key", 1_000_000, 1_000_000, "open")
			var times []float64
			failed := 0
			for i := range 100 {
				reply := check(ctx, "k"+strconv.Itoa(i%10), r.route, 1)
				times = append(times, reply.Ms)
				if reply.Status != 200 {
					failed++
				}
			}
			slices.Sort(times)
			p95 := lib.Percentile(times, 95)
			// The design target is 5 ms inside the network. This only guards against a regression, so it is loose.
			ctx.Check("Every check is answered", "100 x POST /api/check", "100 allowed", fmt.Sprintf("%d allowed", 100-failed), failed == 0)
			ctx.Check("p95 latency through the gateway", "100 x POST /api/check", "under 50 ms", fmt.Sprintf("%g ms", p95), p95 < 50)
			r.drop(ctx)
		},
	},
	{
		ID: "cache-down", Group: "failure", Title: "Valkey outage: each rule picks open or closed",
		Why: "Losing the counters must not take the API down, unless a rule says it must.",
		Run: func(ctx lib.ScenarioContext) {
			u := unique()
			open := rule{name: "t-" + u + "-open", route: "/t/" + u + "/open"}
			open.id = defineRuleFor(ctx, open, open.route, "ip", 2, 1, "open")
			closed := rule{name: "t-" + u + "-closed", route: "/t/" + u + "/closed"}
			closed.id = defineRuleFor(ctx, closed, closed.route, "ip", 2, 1, "closed")

			ctx.Fault("cache", "down", 0)
			a := check(ctx, "alice", open.route, 1)
			b := check(ctx, "alice", closed.route, 1)
			g := ctx.Request("GET", "/gw"+open.route, nil)
			health := ctx.Request("GET", "/api/health", nil)
			ctx.Check("Fail-open: the request goes through, marked", "POST /api/check "+open.route+" with Valkey down", "200 X-RateLimit-Bypass: true",
				status(a)+" bypass="+a.Headers["x-ratelimit-bypass"], a.Status == 200 && a.Headers["x-ratelimit-bypass"] == "true" && a.Field("bypass") == true)
			ctx.Check("Fail-closed: the request is refused", "POST /api/check "+closed.route+" with Valkey down", "503", status(b), b.Status == 503)
			ctx.Check("The upstream stays reachable through a fail-open rule", "GET /gw"+open.route, "200 from upstream",
				status(g)+" "+g.Text("service"), g.Status == 200 && g.Text("service") == "upstream")
			ctx.Check("Health reports it", "GET /api/health", "degraded, cache down", health.Text("status")+", cache "+health.Text("cache"),
				health.Text("status") == "degraded" && health.Text("cache") == "down")

			ctx.Fault("cache", "up", 0)
			ctx.WaitHealthy()
			after := check(ctx, "alice", open.route, 1)
			ctx.Check("Recovers by itself: limits are enforced again", "POST /api/check "+open.route, "200, 1 left, no bypass",
				fmt.Sprintf("%d, %s left, bypass=%q", after.Status, after.Headers["x-ratelimit-remaining"], after.Headers["x-ratelimit-bypass"]),
				after.Status == 200 && after.Headers["x-ratelimit-remaining"] == "1" && after.Headers["x-ratelimit-bypass"] == "")
			open.drop(ctx)
			closed.drop(ctx)
		},
	},
	{
		ID: "slow-cache", Group: "failure", Title: "Slow Valkey: the limiter gives up quickly",
		Why: "A slow counter store must not make every request slow.",
		Run: func(ctx lib.ScenarioContext) {
			u := unique()
			open := rule{name: "t-" + u + "-open", route: "/t/" + u + "/open"}
			open.id = defineRuleFor(ctx, open, open.route, "ip", 2, 1, "open")
			closed := rule{name: "t-" + u + "-closed", route: "/t/" + u + "/closed"}
			closed.id = defineRuleFor(ctx, closed, closed.route, "ip", 2, 1, "closed")

			ctx.Fault("cache", "slow", 400)
			a := check(ctx, "alice", open.route, 1)
			b := check(ctx, "alice", closed.route, 1)
			ctx.Check("Fail-open answers before Valkey would have", "POST /api/check "+open.route+" with Valkey 400 ms slow", "200 bypass, under 350 ms",
				fmt.Sprintf("%d bypass=%s, %g ms", a.Status, a.Headers["x-ratelimit-bypass"], a.Ms), a.Status == 200 && a.Headers["x-ratelimit-bypass"] == "true" && a.Ms < 350)
			ctx.Check("Fail-closed also gives up quickly", "POST /api/check "+closed.route+" with Valkey 400 ms slow", "503, under 350 ms",
				fmt.Sprintf("%d, %g ms", b.Status, b.Ms), b.Status == 503 && b.Ms < 350)
			ctx.Fault("cache", "up", 0)
			ctx.WaitHealthy()
			open.drop(ctx)
			closed.drop(ctx)
		},
	},
	{
		ID: "database-down", Group: "failure", Title: "PostgreSQL outage: limits keep being enforced",
		Why: "The rules are held in memory, so the database is not on the path of a check.",
		Run: func(ctx lib.ScenarioContext) {
			r := defineRule(ctx, "api_key", 3, 1, "open")
			ctx.Fault("database", "down", 0)
			var replies []lib.Reply
			for range 4 {
				replies = append(replies, check(ctx, "alice", r.route, 1))
			}
			write := ctx.Request("POST", "/api/rules", object{"name": "t-late", "keyType": "ip", "routePattern": "/t/late", "capacity": 1, "refillPerSec": 1})
			read := ctx.Request("GET", "/api/rules", nil)
			health := ctx.Request("GET", "/api/health", nil)
			ctx.Check("The cached rule is still enforced", "4 x POST /api/check, capacity 3, database down", "200 200 200 429", statuses(replies), statuses(replies) == "200 200 200 429")
			ctx.Check("Changing rules is refused clearly", "POST /api/rules", "503", status(write), write.Status == 503)
			ctx.Check("Listing rules is refused clearly", "GET /api/rules", "503", status(read), read.Status == 503)
			ctx.Check("Health reports it", "GET /api/health", "degraded, database down", health.Text("status")+", database "+health.Text("database"),
				health.Text("status") == "degraded" && health.Text("database") == "down")

			ctx.Fault("database", "up", 0)
			ctx.WaitHealthy()
			again := ctx.Request("POST", "/api/rules", object{"name": r.name, "keyType": "api_key", "routePattern": r.route, "capacity": 3, "refillPerSec": 1})
			ctx.Check("Recovers by itself: rule changes work again", "POST /api/rules", "200", status(again), again.Status == 200)
			r.drop(ctx)
		},
	},
}
