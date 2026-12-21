// Commands that only the URL shortener (system 01) understands.
package main

import (
	"fmt"
	"math"
	"net/url"
	"strconv"

	c "sdlab/platform/lib"
)

func init() {
	systemCommands["01-url-shortener"] = []command{
		{"shorten", "shorten <url> [alias]", "create a short link", func(a []string) error { return shorten(arg(a, 0), arg(a, 1)) }},
		{"trace", "trace <code>", "every hop of a redirect, with timings", func(a []string) error { return trace(arg(a, 0)) }},
		{"links", "links", "recent links and click counts", func([]string) error { return links() }},
	}
}

// arg returns the n-th argument, or "" when it was not given.
func arg(args []string, n int) string {
	if n < len(args) {
		return args[n]
	}
	return ""
}

func shorten(target, alias string) error {
	if target == "" {
		fmt.Println("Usage: shorten <url> [alias]")
		return nil
	}
	body := map[string]any{"url": target}
	if alias != "" {
		body["alias"] = alias
	}
	var data struct {
		failure
		ShortURL string `json:"shortUrl"`
		ServedBy string `json:"servedBy"`
	}
	code, err := call(gateway, "/api/links", "POST", body, &data)
	if err != nil {
		return err
	}
	if code != 201 {
		fmt.Println(c.Red(fmt.Sprintf("%d %s", code, data.Error)))
		return nil
	}
	fmt.Printf("%s %s  %s\n", c.Green("✔"), c.Bold(data.ShortURL), c.Dim("by "+data.ServedBy))
	return nil
}

func trace(code string) error {
	if code == "" {
		fmt.Println("Usage: trace <code>")
		return nil
	}
	var data struct {
		failure
		URL      string `json:"url"`
		Cache    string `json:"cache"`
		ServedBy string `json:"servedBy"`
		Trace    []struct {
			Node, Action, Result string
			Ms                   float64
		} `json:"trace"`
	}
	status, err := call(gateway, "/api/resolve/"+url.PathEscape(code), "GET", nil, &data)
	if err != nil {
		return err
	}
	if data.ServedBy == "" {
		data.ServedBy = "?"
	}
	slowest := 0.0
	for _, h := range data.Trace {
		slowest = math.Max(slowest, h.Ms)
	}
	lines := []string{c.Cyan("client") + " " + c.Dim("─▶") + " " + c.Cyan("gateway") + " " + c.Dim("─▶") + " " + c.Cyan(data.ServedBy), ""}
	var rows [][]string
	for i, h := range data.Trace {
		branch, paint := "├─", c.Paint(c.Blue)
		if i == len(data.Trace)-1 {
			branch = "└─"
		}
		if h.Result == "unavailable" {
			paint = c.Red
		}
		rows = append(rows, []string{c.Dim(branch), c.Magenta(h.Node), h.Action, c.Bold(h.Result),
			c.Bar(h.Ms, slowest, 12, paint), c.Dim(fmt.Sprintf("%g ms", h.Ms))})
	}
	lines = append(lines, c.Table(rows)...)
	outcome := c.Red(fmt.Sprintf("✖ %d %s", status, data.Error))
	if status == 200 {
		outcome = c.Green("✔ 302 → " + data.URL)
	}
	cache := ""
	if data.Cache != "" {
		cache = "cache " + data.Cache
	}
	fmt.Println(c.Box("GET /"+code, append(lines, "", outcome+"  "+c.Dim(cache)), 60))
	return nil
}

func links() error {
	var data struct {
		failure
		Links []struct {
			Code, URL string
			Clicks    int
		} `json:"links"`
	}
	code, err := call(gateway, "/api/links", "GET", nil, &data)
	if err != nil {
		return err
	}
	if code != 200 {
		fmt.Println(c.Red(data.Error))
		return nil
	}
	rows := [][]string{{c.Dim("short"), c.Dim("clicks"), c.Dim("destination")}}
	for _, l := range data.Links {
		destination := []rune(l.URL)
		rows = append(rows, []string{public + "/" + l.Code, strconv.Itoa(l.Clicks), string(destination[:min(50, len(destination))])})
	}
	fmt.Println(c.Box("recent links", c.Table(rows), 74))
	return nil
}
