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
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"

	c "sdlab/platform/lib"
)

var (
	gateway = c.Str("BASE_URL", "http://localhost:8080")
	control = c.Str("CONTROL_URL", gateway)
	public  = c.Str("PUBLIC_URL", "http://localhost:8080")
)

// callFull decodes the JSON body into out and returns the status and the response headers.
func callFull(base, path, method string, body, out any) (int, http.Header, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	res, data, err := c.Send(ctx, method, base+path, map[string]string{"X-Lab": "1"}, body)
	if err != nil {
		return 0, nil, err
	}
	if out != nil {
		_ = json.Unmarshal(data, out)
	}
	return res.StatusCode, res.Header, nil
}

// call is callFull without the headers.
func call(base, path, method string, body, out any) (int, error) {
	status, _, err := callFull(base, path, method, body, out)
	return status, err
}

type failure struct {
	Error string `json:"error"`
}

type systemInfo struct {
	Manifest struct {
		ID           string              `json:"id"`
		Name         string              `json:"name"`
		Summary      string              `json:"summary"`
		Architecture []string            `json:"architecture"`
		Services     []c.Service         `json:"services"`
		Flows        map[string][]string `json:"flows"`
		Decisions    [][2]string         `json:"decisions"`
		Metrics      []c.Metric          `json:"metrics"`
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

// help lists the commands every system has. Commands of one system are in its own file.
var help = [][2]string{
	{"arch", "architecture diagram with live health"},
	{"flow [name]", "animated walk through a request"},
	{"decisions", "why it is built this way"},
	{"systems", "the ten-system roadmap"},
	{"status", "health, faults and metrics"},
	{"scenarios", "list test scenarios"},
	{"run <id>|all", "run scenarios and show each check"},
	{"load [seconds] [users]", "load test with live graphs"},
	{"break cache|database [slow]", "inject a failure"},
	{"heal", "remove all failures"},
	{"exit", "leave the terminal (the system keeps running)"},
}

// command is something only one system understands.
type command struct {
	name, usage, help string
	run               func(args []string) error
}

// systemCommands are registered by the files of each system, keyed by system ID.
var systemCommands = map[string][]command{}

var (
	activeOnce sync.Once
	activeID   string
)

// active returns the ID of the running system, or "" when it cannot be reached.
func active() string {
	activeOnce.Do(func() {
		if s, err := system(); err == nil {
			activeID = s.Manifest.ID
		}
	})
	return activeID
}

// helpRows are the commands of the running system, with its own commands before the shared ones.
func helpRows() [][2]string {
	var rows [][2]string
	for _, cmd := range systemCommands[active()] {
		rows = append(rows, [2]string{cmd.usage, cmd.help})
	}
	return append(rows, help...)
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

// health is whatever the API reports. Only a few fields are the same for every system.
type health map[string]any

func (h health) text(key string) string {
	v, ok := h[key]
	if !ok || v == nil {
		return ""
	}
	if f, isNumber := v.(float64); isNumber {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

type faultState struct {
	Mode string `json:"mode"`
}

type snapshot struct {
	faults map[string]faultState
	health health
	state  map[string]string
}

// live shows only what can be observed from outside. Services without a probe stay "unknown".
func live(services []c.Service) (snapshot, error) {
	now := snapshot{faults: map[string]faultState{}}
	if _, err := call(control, "/lab/faults", "GET", nil, &now.faults); err != nil {
		return now, err
	}
	// The gateway alternates between instances, so ask several times to see both.
	seen := map[string]bool{}
	for range 6 {
		var h health
		if status, err := call(gateway, "/api/health", "GET", nil, &h); err == nil && status == 200 {
			seen[h.text("instance")] = true
			if now.health == nil {
				now.health = h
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
	// A dependency is down when a fault was injected or the API says so.
	dependency := func(name string) string {
		mode := now.faults[name].Mode
		switch {
		case mode == "down" || now.health.text(name) == "down":
			return "down"
		case mode == "slow":
			return "slow"
		case now.health != nil && now.health.text(name) != "":
			return "up"
		}
		return "unknown"
	}
	now.state = map[string]string{}
	for _, s := range services {
		switch {
		case s.ID == "gateway":
			now.state[s.ID] = updown(web || now.health != nil)
		case s.ID == "web":
			now.state[s.ID] = updown(web)
		case s.ID == "control":
			now.state[s.ID] = "up"
		case strings.HasPrefix(s.ID, "api-"):
			now.state[s.ID] = updown(seen[s.ID])
		default:
			now.state[s.ID] = dependency(s.ID)
		}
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
	now, err := live(s.Manifest.Services)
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
	var names []string
	for n := range s.Manifest.Flows {
		names = append(names, n)
	}
	slices.Sort(names)
	if name != "" && s.Manifest.Flows[name] == nil {
		fmt.Println(c.Red("Unknown flow. Try: " + strings.Join(names, ", ")))
		return nil
	}
	if name != "" {
		names = []string{name}
	}
	for _, n := range names {
		fmt.Printf("\n  %s\n\n", c.Bold(n+" flow"))
		steps := s.Manifest.Flows[n]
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
	}
	return nil
}

func status() error {
	s, err := system()
	if err != nil {
		return err
	}
	now, err := live(s.Manifest.Services)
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
	answered := now.health.text("instance")
	if answered == "" {
		answered = "?"
	}
	rows := [][]string{{"answered by", answered}, {"injected faults", injected}}
	for _, m := range s.Manifest.Metrics {
		value := now.health.text(m.Key)
		if value == "" {
			value = "?"
		}
		rows = append(rows, []string{m.Label, value})
	}
	fmt.Println(c.Box("status", c.Table(rows), 40))
	fmt.Println(legend())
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
	var label struct {
		HitLabel string `json:"hitLabel"`
	}
	_, _ = call(control, "/lab/load", "GET", nil, &label)
	width := max(len(label.HitLabel), 5)
	fmt.Println(c.Dim(fmt.Sprintf("%ds with %d users\n", started.Seconds, started.Concurrency)))
	fmt.Println(c.Dim(fmt.Sprintf("  sec  %-22s  req/s  p50 ms  p95 ms  %*s  errors", "throughput", width, label.HitLabel)))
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
			fmt.Printf("  %3d  %s  %5d  %6g  %6g  %*d  %s\n", p.T, c.Bar(float64(p.RPS), float64(peak), 22, c.Blue),
				p.RPS, p.P50, p.P95, width, p.HitRatio, paint(fmt.Sprintf("%6d", p.Errors)))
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
	fields := strings.Fields(line)
	words := append(slices.Clone(fields), "", "", "")
	command, a, b := words[0], words[1], words[2]
	for _, own := range systemCommands[active()] {
		if own.name == command {
			return true, own.run(fields[1:])
		}
	}
	switch command {
	case "":
	case "help":
		var rows [][]string
		for _, h := range helpRows() {
			rows = append(rows, []string{c.Cyan(h[0]), h[1]})
		}
		fmt.Println(c.Box("commands", c.Table(rows), 70))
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
	for _, h := range helpRows() {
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
