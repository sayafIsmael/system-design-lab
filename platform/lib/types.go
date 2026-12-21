// The contract between the platform (control service, CLI) and each system.
package lib

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

func itoa(n int) string { return strconv.Itoa(n) }

// Reply is what a scenario sees of one response. Header names are lower case.
type Reply struct {
	Status  int
	Headers map[string]string
	Body    []byte
	Ms      float64
}

// Field returns one field of a JSON body, or nil.
func (r Reply) Field(name string) any {
	var object map[string]any
	if json.Unmarshal(r.Body, &object) != nil {
		return nil
	}
	return object[name]
}

// Text returns a string field of a JSON body, or "".
func (r Reply) Text(name string) string {
	s, _ := r.Field(name).(string)
	return strings.TrimSpace(s)
}

// Millis is the time since start, rounded to a tenth of a millisecond.
func Millis(start time.Time) float64 {
	return float64(time.Since(start).Round(100*time.Microsecond).Microseconds()) / 1000
}

// Step is one check inside a scenario.
type Step struct {
	Title    string `json:"title"`
	Request  string `json:"request"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
	Pass     bool   `json:"pass"`
}

// ScenarioContext is what a scenario may do to the running system.
type ScenarioContext interface {
	// Request fails the scenario if the system cannot be reached.
	Request(method, path string, body any) Reply
	// RequestWith is Request with extra request headers.
	RequestWith(headers map[string]string, method, path string, body any) Reply
	Check(title, request, expected, actual string, pass bool)
	// Fault sets "cache" or "database" to "up", "down" or "slow".
	Fault(target, mode string, latencyMs int)
	Sleep(ms int)
	WaitHealthy()
}

// Scenario makes real requests and compares real answers with expectations.
type Scenario struct {
	ID    string                `json:"id"`
	Group string                `json:"group"`
	Title string                `json:"title"`
	Why   string                `json:"why"`
	Run   func(ScenarioContext) `json:"-"`
}

// ScenarioResult is the outcome of one scenario.
type ScenarioResult struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Group string `json:"group"`
	Why   string `json:"why"`
	Pass  bool   `json:"pass"`
	Ms    int64  `json:"ms"`
	Steps []Step `json:"steps"`
}

// Service describes one running service.
type Service struct {
	ID        string `json:"id"`
	Tech      string `json:"tech"`
	Role      string `json:"role"`
	OnFailure string `json:"onFailure"`
}

// Flow is a named request walk-through.
type Flow struct {
	Name  string
	Steps []string
}

// Flows is written as a JSON object that keeps its order.
type Flows []Flow

// MarshalJSON implements json.Marshaler.
func (f Flows) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	for i, flow := range f {
		if i > 0 {
			out.WriteByte(',')
		}
		name, err := json.Marshal(flow.Name)
		if err != nil {
			return nil, err
		}
		steps, err := json.Marshal(flow.Steps)
		if err != nil {
			return nil, err
		}
		out.Write(name)
		out.WriteByte(':')
		out.Write(steps)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

// Metric names one field of a system's /api/health answer that the terminal shows under "status".
type Metric struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// LoadRequest is one request a load test may send.
type LoadRequest struct {
	Method string
	Path   string
	Body   any
}

// LoadProfile tells the control service what traffic a system's load test sends.
type LoadProfile struct {
	// HitLabel names the ratio shown next to throughput, for example "cache hit %".
	HitLabel string
	// Setup prepares the system and returns the requests to send. The first two are sent most often.
	Setup func(send func(method, path string, body any) (Reply, error)) ([]LoadRequest, error)
	// Ok says whether a reply is a success. Anything else counts as an error.
	Ok func(Reply) bool
	// Hit says whether a reply counts towards the ratio named by HitLabel.
	Hit func(Reply) bool
}

// Manifest drives the CLI and the web page.
type Manifest struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Summary string `json:"summary"`
	// ASCII architecture, one string per line. Node names in [brackets] are coloured by health.
	Architecture []string    `json:"architecture"`
	Services     []Service   `json:"services"`
	Flows        Flows       `json:"flows"`
	Decisions    [][2]string `json:"decisions"`
	// Metrics are the /api/health fields worth showing in the terminal.
	Metrics []Metric `json:"metrics"`
}

// Percentile picks the nearest rank from sorted values.
func Percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	rank := int((p*float64(len(sorted)) + 99.999999) / 100)
	return sorted[max(0, min(len(sorted), rank)-1)]
}
