// Commands that only the rate limiter (system 02) understands.
package main

import (
	"fmt"
	"strconv"
	"strings"

	c "sdlab/platform/lib"
)

func init() {
	systemCommands["02-rate-limiter"] = []command{
		{"check", "check <key> [route] [tokens]", "ask the limiter, with every hop and header", checkCommand},
		{"burst", "burst <key> <count> [route]", "send a burst and see which requests pass", burstCommand},
		{"rules", "rules", "the rules in force", func([]string) error { return rulesCommand() }},
		{"rule", "rule add|rm ...", "add or remove a rule (see: rule)", ruleCommand},
	}
}

type decision struct {
	failure
	Allowed   bool `json:"allowed"`
	Bypass    bool `json:"bypass"`
	Remaining *int `json:"remaining"`
	Limit     *int `json:"limit"`
	Rule      *struct {
		Name         string
		KeyType      string
		RoutePattern string
	} `json:"rule"`
	RetryAfterSeconds int    `json:"retryAfterSeconds"`
	ServedBy          string `json:"servedBy"`
	Trace             []struct {
		Node, Action, Result string
		Ms                   float64
	} `json:"trace"`
}

func send(key, route string, tokens int) (decision, int, error) {
	var d decision
	status, _, err := callFull(gateway, "/api/check", "POST", map[string]any{"key": key, "route": route, "tokens": tokens}, &d)
	return d, status, err
}

func checkCommand(args []string) error {
	if len(args) == 0 {
		fmt.Println("Usage: check <key> [route] [tokens]")
		return nil
	}
	route, tokens := "/", 1
	if len(args) > 1 {
		route = args[1]
	}
	if len(args) > 2 {
		if n, err := strconv.Atoi(args[2]); err == nil {
			tokens = n
		}
	}
	d, status, err := send(args[0], route, tokens)
	if err != nil {
		return err
	}
	if status != 200 && status != 429 {
		fmt.Println(c.Red(fmt.Sprintf("%d %s", status, d.Error)))
		return nil
	}
	slowest := 0.0
	for _, h := range d.Trace {
		slowest = max(slowest, h.Ms)
	}
	lines := []string{c.Cyan("client") + " " + c.Dim("─▶") + " " + c.Cyan("gateway") + " " + c.Dim("─▶") + " " + c.Cyan(d.ServedBy), ""}
	var rows [][]string
	for i, h := range d.Trace {
		branch, paint := "├─", c.Paint(c.Blue)
		if i == len(d.Trace)-1 {
			branch = "└─"
		}
		if h.Result == "unavailable" {
			paint = c.Red
		}
		rows = append(rows, []string{c.Dim(branch), c.Magenta(h.Node), h.Action, c.Bold(h.Result),
			c.Bar(h.Ms, slowest, 12, paint), c.Dim(fmt.Sprintf("%g ms", h.Ms))})
	}
	lines = append(lines, c.Table(rows)...)
	outcome := c.Green("✔ 200 allowed")
	switch {
	case status == 429:
		outcome = c.Red(fmt.Sprintf("✖ 429 limited, retry in %d s", d.RetryAfterSeconds))
	case d.Bypass:
		outcome = c.Yellow("▲ 200 let through: the counter store is unavailable (fail open)")
	}
	if d.Remaining != nil && d.Limit != nil {
		outcome += c.Dim(fmt.Sprintf("  %d of %d left", *d.Remaining, *d.Limit))
	}
	fmt.Println(c.Box("POST /api/check "+args[0]+" "+route, append(lines, "", outcome), 70))
	return nil
}

func burstCommand(args []string) error {
	if len(args) < 2 {
		fmt.Println("Usage: burst <key> <count> [route]")
		return nil
	}
	count, err := strconv.Atoi(args[1])
	if err != nil || count < 1 || count > 200 {
		fmt.Println("count must be a number from 1 to 200")
		return nil
	}
	route := "/"
	if len(args) > 2 {
		route = args[2]
	}
	var strip strings.Builder
	passed, limited, other := 0, 0, 0
	rule := ""
	for range count {
		d, status, err := send(args[0], route, 1)
		if err != nil {
			return err
		}
		switch {
		case status == 200 && d.Bypass:
			strip.WriteString(c.Yellow("▲"))
			passed++
		case status == 200:
			strip.WriteString(c.Green("■"))
			passed++
		case status == 429:
			strip.WriteString(c.Red("■"))
			limited++
		default:
			strip.WriteString(c.Dim("?"))
			other++
		}
		if d.Rule != nil {
			rule = d.Rule.Name
		}
	}
	fmt.Println(strip.String())
	fmt.Printf("%s %d allowed   %s %d limited", c.Green("■"), passed, c.Red("■"), limited)
	if other > 0 {
		fmt.Printf("   %d failed", other)
	}
	fmt.Println(c.Dim("   rule: " + rule))
	return nil
}

type ruleRow struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	KeyType      string `json:"keyType"`
	RoutePattern string `json:"routePattern"`
	Capacity     int    `json:"capacity"`
	RefillPerSec int    `json:"refillPerSec"`
	FailMode     string `json:"failMode"`
}

func loadRules() ([]ruleRow, bool, error) {
	var data struct {
		failure
		Rules []ruleRow `json:"rules"`
	}
	status, err := call(gateway, "/api/rules", "GET", nil, &data)
	if err != nil {
		return nil, false, err
	}
	if status != 200 {
		fmt.Println(c.Red(fmt.Sprintf("%d %s", status, data.Error)))
		return nil, false, nil
	}
	return data.Rules, true, nil
}

func rulesCommand() error {
	list, ok, err := loadRules()
	if err != nil || !ok {
		return err
	}
	rows := [][]string{{c.Dim("name"), c.Dim("route"), c.Dim("per"), c.Dim("burst"), c.Dim("refill/s"), c.Dim("fail")}}
	for _, r := range list {
		rows = append(rows, []string{c.Bold(r.Name), r.RoutePattern, r.KeyType, strconv.Itoa(r.Capacity), strconv.Itoa(r.RefillPerSec), r.FailMode})
	}
	fmt.Println(c.Box("rules", c.Table(rows), 74))
	return nil
}

func ruleCommand(args []string) error {
	usage := func() error {
		fmt.Println("Usage: rule add <name> <route pattern> <burst> <refill/s> [ip|api_key|route] [open|closed]")
		fmt.Println("       rule rm <name>")
		return nil
	}
	if len(args) == 0 {
		return usage()
	}
	switch {
	case args[0] == "add" && len(args) >= 5:
		burst, err1 := strconv.Atoi(args[3])
		refill, err2 := strconv.Atoi(args[4])
		if err1 != nil || err2 != nil {
			return usage()
		}
		body := map[string]any{"name": args[1], "routePattern": args[2], "capacity": burst, "refillPerSec": refill, "keyType": "ip", "failMode": "open"}
		if len(args) > 5 {
			body["keyType"] = args[5]
		}
		if len(args) > 6 {
			body["failMode"] = args[6]
		}
		var data struct {
			failure
			ruleRow
		}
		status, err := call(gateway, "/api/rules", "POST", body, &data)
		if err != nil {
			return err
		}
		if status != 200 && status != 201 {
			fmt.Println(c.Red(fmt.Sprintf("%d %s", status, data.Error)))
			return nil
		}
		verb := map[int]string{200: "updated", 201: "created"}[status]
		fmt.Printf("%s rule %s %s\n", c.Green("✔"), c.Bold(data.Name), verb)
	case args[0] == "rm" && len(args) == 2:
		list, ok, err := loadRules()
		if err != nil || !ok {
			return err
		}
		for _, r := range list {
			if r.Name != args[1] {
				continue
			}
			var data failure
			status, err := call(gateway, "/api/rules/"+r.ID, "DELETE", nil, &data)
			if err != nil {
				return err
			}
			if status != 204 {
				fmt.Println(c.Red(fmt.Sprintf("%d %s", status, data.Error)))
				return nil
			}
			fmt.Printf("%s rule %s deleted\n", c.Green("✔"), c.Bold(r.Name))
			return nil
		}
		fmt.Println(c.Red("No rule named " + args[1]))
	default:
		return usage()
	}
	return nil
}
