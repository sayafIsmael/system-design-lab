// `lab>` — an interactive terminal for exploring a running system.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	c "sdlab/platform/lib"
)

var (
	gateway = c.Str("BASE_URL", "http://localhost:8080")
	control = c.Str("CONTROL_URL", gateway)
	public  = c.Str("PUBLIC_URL", "http://localhost:8080")
)

// call decodes the JSON body into out and returns the status.
func call(base, path, method string, body, out any) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	res, data, err := c.Send(ctx, method, base+path, map[string]string{"X-Lab": "1"}, body)
	if err != nil {
		return 0, err
	}
	if out != nil {
		_ = json.Unmarshal(data, out)
	}
	return res.StatusCode, nil
}

type failure struct {
	Error string `json:"error"`
}

type systemInfo struct {
	Manifest struct {
		Name         string              `json:"name"`
		Summary      string              `json:"summary"`
		Architecture []string            `json:"architecture"`
		Services     []c.Service         `json:"services"`
		Flows        map[string][]string `json:"flows"`
		Decisions    [][2]string         `json:"decisions"`
	} `json:"manifest"`
	Scenarios []c.Scenario `json:"scenarios"`
	Catalog   []struct {
		ID, Name, Proves, Status string
	} `json:"catalog"`
}

func system() (s systemInfo, err error) {
	_, err = call(control, "/lab/system", "GET", nil, &s)
	return
}

var help = [][2]string{
	{"arch", "architecture diagram with live health"},
	{"flow redirect|create", "animated walk through a request"},
	{"decisions", "why it is built this way"},
	{"systems", "the ten-system roadmap"},
	{"status", "health, faults and queue"},
	{"shorten <url> [alias]", "create a short link"},
	{"trace <code>", "every hop of a redirect, with timings"},
	{"links", "recent links and click counts"},
	{"scenarios", "list test scenarios"},
	{"run <id>|all", "run scenarios and show each check"},
	{"load [seconds] [users]", "load test with live graphs"},
	{"break cache|database [slow]", "inject a failure"},
	{"heal", "remove all failures"},
	{"exit", "leave the terminal (the system keeps running)"},
}

var looks = map[string]struct {
	glyph, label string
	paint        c.Paint
}{
	"up":      {"●", "up", c.Green},
	"slow":    {"▲", "slow", c.Yellow},
	"down":    {"✖", "down", c.Red},
	"unknown": {"○", "no probe", c.Dim},
}

type health struct {
	Instance      string `json:"instance"`
	Database      string `json:"database"`
	Cache         string `json:"cache"`
	Queued        *int   `json:"queued"`
	ClicksDropped *int   `json:"clicksDropped"`
}

type faultState struct {
	Mode string `json:"mode"`
}

type snapshot struct {
	faults map[string]faultState
	health *health
	state  map[string]string
}

// live shows only what can be observed from outside. The worker has no health check.
func live() (snapshot, error) {
	now := snapshot{faults: map[string]faultState{}}
	if _, err := call(control, "/lab/faults", "GET", nil, &now.faults); err != nil {
		return now, err
	}
	// The gateway alternates between instances, so ask several times to see both.
	seen := map[string]bool{}
	for range 6 {
		var h health
		if status, err := call(gateway, "/api/health", "GET", nil, &h); err == nil && status == 200 {
			seen[h.Instance] = true
			if now.health == nil {
				now.health = &h
			}
		}
	}
	page, err := call(gateway, "/", "GET", nil, nil)
	web := err == nil && page == 200
	updown := func(ok bool) string {
		if ok {
			return "up"
		}
		return "down"
	}
	dependency := func(name string) string {
		mode := now.faults[name].Mode
		reported := ""
		if now.health != nil {
			reported = map[string]string{"cache": now.health.Cache, "database": now.health.Database}[name]
		}
		switch {
		case mode == "down" || reported == "down":
			return "down"
		case mode == "slow":
			return "slow"
		case now.health != nil:
			return "up"
		}
		return "unknown"
	}
	now.state = map[string]string{
		"gateway": updown(web || now.health != nil), "web": updown(web),
		"api-1": updown(seen["api-1"]), "api-2": updown(seen["api-2"]),
		"cache": dependency("cache"), "database": dependency("database"),
		"worker": "unknown", "control": "up",
	}
	return now, nil
}

var node = regexp.MustCompile(`\[[\w-]+\]`)

// diagram replaces [name] with a status mark of the same width, so the boxes stay aligned.
func diagram(lines []string, state map[string]string) []string {
	out := make([]string, len(lines))
	for i, line := range lines {
		var b strings.Builder
		last := 0
		for _, m := range node.FindAllStringIndex(line, -1) {
			b.WriteString(c.Dim(line[last:m[0]]))
			name := line[m[0]+1 : m[1]-1]
			if status, ok := state[name]; ok {
				b.WriteString(looks[status].paint(c.Bold(looks[status].glyph + name + " ")))
			} else {
				b.WriteString(c.Cyan(c.Bold(" " + name + " ")))
			}
			last = m[1]
		}
		b.WriteString(c.Dim(line[last:]))
		out[i] = b.String()
	}
	return out
}

func serviceRows(services []c.Service, state map[string]string) []string {
	rows := [][]string{{"", c.Dim("service"), c.Dim("status"), c.Dim("built with"), c.Dim("job")}}
	for _, s := range services {
		status, ok := state[s.ID]
		if !ok {
			status = "unknown"
		}
		l := looks[status]
		rows = append(rows, []string{l.paint(l.glyph), c.Bold(s.ID), l.paint(l.label), c.Cyan(s.Tech), s.Role})
	}
	return c.Table(rows)
}

func legend() string {
	return "  " + c.Green("●") + " up   " + c.Yellow("▲") + " slow   " + c.Red("✖") + " down   ○ no health check"
}

func arch() error {
	s, err := system()
	if err != nil {
		return err
	}
	now, err := live()
	if err != nil {
		return err
	}
	fmt.Println(c.Box(s.Manifest.Name, append([]string{c.Dim(s.Manifest.Summary), ""}, diagram(s.Manifest.Architecture, now.state)...), 74))
	fmt.Println(c.Box("services", serviceRows(s.Manifest.Services, now.state), 74))
	fmt.Println(legend())
	return nil
}

var hop = regexp.MustCompile(`^(\S+)(\s*)->(\s*)(\S+)(.*)$`)
var firstWord = regexp.MustCompile(`^\S+`)

func flow(name string) error {
	s, err := system()
	if err != nil {
		return err
	}
	if name == "" {
		name = "redirect"
	}
	steps, ok := s.Manifest.Flows[name]
	if !ok {
		var names []string
		for n := range s.Manifest.Flows {
			names = append(names, n)
		}
		slices.Sort(names)
		fmt.Println(c.Red("Unknown flow. Try: " + strings.Join(names, ", ")))
		return nil
	}
	fmt.Printf("\n  %s\n\n", c.Bold(name+" flow"))
	for i, step := range steps {
		if term.IsTerminal(int(os.Stdout.Fd())) {
			time.Sleep(350 * time.Millisecond)
		}
		line := firstWord.ReplaceAllStringFunc(step, c.Cyan)
		if m := hop.FindStringSubmatch(step); m != nil {
			line = c.Cyan(m[1]) + m[2] + c.Dim("─▶") + m[3] + c.Magenta(m[4]) + m[5]
		}
		branch := "├"
		if i == len(steps)-1 {
			branch = "└"
		}
		fmt.Printf("  %s %s  %s\n", c.Dim(branch), c.Bold(strconv.Itoa(i+1)), line)
	}
	return nil
}

func status() error {
	s, err := system()
	if err != nil {
		return err
	}
	now, err := live()
	if err != nil {
		return err
	}
	fmt.Println(c.Box("services", serviceRows(s.Manifest.Services, now.state), 74))
	var faults []string
	for _, n := range []string{"cache", "database"} {
		if now.faults[n].Mode != "up" {
			faults = append(faults, n+" "+now.faults[n].Mode)
		}
	}
	injected := c.Green("none")
	if len(faults) > 0 {
		injected = c.Yellow(strings.Join(faults, ", "))
	}
	answered, queued, dropped := "?", "?", "?"
	if h := now.health; h != nil {
		answered = h.Instance
		if h.Queued != nil {
			queued = strconv.Itoa(*h.Queued)
		}
		if h.ClicksDropped != nil {
			dropped = strconv.Itoa(*h.ClicksDropped)
		}
	}
	fmt.Println(c.Box("status", c.Table([][]string{
		{"answered by", answered}, {"injected faults", injected},
		{"click events in stream", queued}, {"clicks dropped", dropped},
	}), 40))
	fmt.Println(legend())
	return nil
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

func runScenarios(id string) (bool, error) {
	s, err := system()
	if err != nil {
		return false, err
	}
	var list []c.Scenario
	for _, scenario := range s.Scenarios {
		if id == "all" || scenario.ID == id {
			list = append(list, scenario)
		}
	}
	if len(list) == 0 {
		fmt.Println("Usage: run <id>|all  (see: scenarios)")
		return false, nil
	}
	passed := 0
	var summary [][]string
	for i, scenario := range list {
		fmt.Printf("\n%s %s %s\n", c.Dim(fmt.Sprintf("%d/%d", i+1, len(list))), c.Bold(scenario.Title), c.Magenta("["+scenario.Group+"]"))
		fmt.Println(c.Dim("    " + scenario.Why))
		var data struct {
			failure
			c.ScenarioResult
		}
		code, err := call(control, "/lab/scenarios/"+scenario.ID+"/run", "POST", nil, &data)
		if err != nil {
			return false, err
		}
		if code != 200 {
			fmt.Println(c.Red("    " + data.Error))
			summary = append(summary, []string{c.Red("✖"), scenario.Title, c.Dim(scenario.Group), c.Red(data.Error)})
			continue
		}
		for j, step := range data.Steps {
			branch, rail, mark := "├", "│", c.Green("✔")
			if j == len(data.Steps)-1 {
				branch, rail = "└", " "
			}
			if !step.Pass {
				mark = c.Red("✖")
			}
			request := []rune(step.Request)
			fmt.Printf("  %s %s %s\n", c.Dim(branch), mark, step.Title)
			fmt.Printf("  %s     %s\n", c.Dim(rail), c.Dim(string(request[:min(80, len(request))])))
			fmt.Printf("  %s     %s\n", c.Dim(rail), c.Dim("expected "+step.Expected+"  ·  got "+step.Actual))
		}
		mark := c.Red("✖")
		if data.Pass {
			passed++
			mark = c.Green("✔")
		}
		summary = append(summary, []string{mark, scenario.Title, c.Dim(scenario.Group), c.Dim(fmt.Sprintf("%d ms", data.Ms))})
	}
	ok := passed == len(list)
	paint, verdict := c.Paint(c.Red), c.Red("FAIL")
	if ok {
		paint, verdict = c.Green, c.Green("PASS")
	}
	total := fmt.Sprintf("%s  %s  %d/%d scenarios", c.Bar(float64(passed), float64(len(list)), 36, paint), verdict, passed, len(list))
	fmt.Println("\n" + c.Box("results", append(c.Table(summary), "", total), 74))
	return ok, nil
}

func loadTest(seconds, users string) error {
	number := func(s string, fallback float64) float64 {
		if v, err := strconv.ParseFloat(s, 64); err == nil {
			return v
		}
		return fallback
	}
	var started struct {
		failure
		Seconds, Concurrency int
	}
	code, err := call(control, "/lab/load", "POST", map[string]any{"seconds": number(seconds, 10), "concurrency": number(users, 20)}, &started)
	if err != nil {
		return err
	}
	if code != 202 {
		fmt.Println(c.Red(started.Error))
		return nil
	}
	fmt.Println(c.Dim(fmt.Sprintf("%ds with %d users\n", started.Seconds, started.Concurrency)))
	fmt.Println(c.Dim(fmt.Sprintf("  sec  %-22s  req/s  p50 ms  p95 ms  hit %%  errors", "throughput")))
	type point struct {
		T, RPS, Errors, HitRatio int
		P50, P95                 float64
	}
	var state struct {
		Running bool    `json:"running"`
		Series  []point `json:"series"`
	}
	shown, peak := 0, 1
	for {
		time.Sleep(500 * time.Millisecond)
		if _, err := call(control, "/lab/load", "GET", nil, &state); err != nil {
			return err
		}
		for _, p := range state.Series[min(shown, len(state.Series)):] {
			peak = max(peak, p.RPS)
			paint := c.Paint(c.Green)
			if p.Errors > 0 {
				paint = c.Red
			}
			fmt.Printf("  %3d  %s  %5d  %6g  %6g  %5d  %s\n", p.T, c.Bar(float64(p.RPS), float64(peak), 22, c.Blue),
				p.RPS, p.P50, p.P95, p.HitRatio, paint(fmt.Sprintf("%6d", p.Errors)))
		}
		shown = len(state.Series)
		if !state.Running {
			break
		}
	}
	total, failed, worst := 0, 0, 0.0
	var rps, p95 []float64
	for _, p := range state.Series {
		total += p.RPS
		failed += p.Errors
		worst = math.Max(worst, p.P95)
		rps = append(rps, float64(p.RPS))
		p95 = append(p95, p.P95)
	}
	errorText := c.Green("0")
	if failed > 0 {
		errorText = c.Red(strconv.Itoa(failed))
	}
	fmt.Println(c.Box("summary", c.Table([][]string{
		{"requests", c.Bold(strconv.Itoa(total))},
		{"average", fmt.Sprintf("%.0f req/s", float64(total)/float64(max(1, len(state.Series))))},
		{"worst p95", fmt.Sprintf("%g ms", worst)},
		{"errors", errorText},
		{"throughput", c.Blue(c.Sparkline(rps))},
		{"p95 latency", c.Yellow(c.Sparkline(p95))},
	}), 40))
	return nil
}

// execute returns false when a one-shot command should exit with a failure.
func execute(line string) (bool, error) {
	words := append(strings.Fields(line), "", "", "")
	command, a, b := words[0], words[1], words[2]
	switch command {
	case "":
	case "help":
		var rows [][]string
		for _, h := range help {
			rows = append(rows, []string{c.Cyan(h[0]), h[1]})
		}
		fmt.Println(c.Box("commands", c.Table(rows), 60))
	case "arch":
		return true, arch()
	case "flow":
		return true, flow(a)
	case "decisions", "systems", "scenarios":
		s, err := system()
		if err != nil {
			return false, err
		}
		var rows [][]string
		switch command {
		case "decisions":
			for _, d := range s.Manifest.Decisions {
				rows = append(rows, []string{c.Bold(d[0]), d[1]})
			}
		case "systems":
			command = "ten systems"
			for _, item := range s.Catalog {
				state := c.Dim("○ planned")
				if item.Status == "built" {
					state = c.Green("● built")
				}
				rows = append(rows, []string{item.ID, item.Name, c.Dim(item.Proves), state})
			}
		case "scenarios":
			for _, item := range s.Scenarios {
				rows = append(rows, []string{c.Cyan(item.ID), c.Magenta(item.Group), item.Title})
			}
		}
		fmt.Println(c.Box(command, c.Table(rows), 74))
	case "status":
		return true, status()
	case "shorten":
		return true, shorten(a, b)
	case "trace":
		return true, trace(a)
	case "links":
		return true, links()
	case "run":
		return runScenarios(a)
	case "load":
		return true, loadTest(a, b)
	case "break":
		mode := "down"
		if b == "slow" {
			mode = "slow"
		}
		var data failure
		code, err := call(control, "/lab/faults", "POST", map[string]any{"target": a, "mode": mode, "latencyMs": 400}, &data)
		if err != nil {
			return false, err
		}
		if code != 200 {
			fmt.Println(c.Red(data.Error))
			return true, nil
		}
		return true, arch()
	case "heal":
		for _, target := range []string{"cache", "database"} {
			if _, err := call(control, "/lab/faults", "POST", map[string]any{"target": target, "mode": "up"}, nil); err != nil {
				return false, err
			}
		}
		fmt.Println(c.Green("✔ all faults removed"))
	default:
		fmt.Printf("Unknown command %q. Type %s.\n", command, c.Cyan("help"))
	}
	return true, nil
}

// complete finishes a command name when Tab is pressed.
func complete(line string, pos int, key rune) (string, int, bool) {
	if key != '\t' || pos != len(line) {
		return "", 0, false
	}
	var hits []string
	for _, h := range help {
		if name := strings.Fields(h[0])[0]; strings.HasPrefix(name, line) {
			hits = append(hits, name)
		}
	}
	if len(hits) != 1 {
		return "", 0, false
	}
	return hits[0] + " ", len(hits[0]) + 1, true
}

// reader returns a function that reads one line, with history and Tab completion on a terminal.
func reader() func() (string, error) {
	prompt := c.Green("lab> ")
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		scanner := bufio.NewScanner(os.Stdin)
		return func() (string, error) {
			fmt.Print(prompt)
			if !scanner.Scan() {
				return "", io.EOF
			}
			return scanner.Text(), nil
		}
	}
	t := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{os.Stdin, os.Stdout}, prompt)
	t.AutoCompleteCallback = complete
	return func() (string, error) {
		old, err := term.MakeRaw(fd)
		if err != nil {
			return "", err
		}
		defer term.Restore(fd, old)
		if w, h, err := term.GetSize(fd); err == nil {
			_ = t.SetSize(w, h)
		}
		return t.ReadLine()
	}
}

func unreachable(err error) string {
	return c.Red(fmt.Sprintf("Cannot reach the system (%v). Start it first with \"lab up\".", err))
}

func main() {
	if args := os.Args[1:]; len(args) > 0 {
		// One-shot mode, for scripts and CI: `cli run all`.
		ok, err := execute(strings.Join(args, " "))
		if err != nil {
			fmt.Println(unreachable(err))
		}
		if !ok || err != nil {
			os.Exit(1)
		}
		return
	}

	if err := arch(); err != nil {
		fmt.Println(unreachable(err))
	}
	fmt.Printf("\n  Web page: %s    Type %s for commands.\n\n", c.Cyan(public), c.Cyan("help"))
	read := reader()
	for {
		line, err := read()
		if err != nil && !errors.Is(err, term.ErrPasteIndicator) {
			return
		}
		if t := strings.TrimSpace(line); t == "exit" || t == "quit" {
			return
		}
		if _, err := execute(line); err != nil {
			fmt.Println(c.Red("Failed: " + err.Error()))
		}
	}
}
