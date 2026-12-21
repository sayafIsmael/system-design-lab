// Runs a system's scenarios against the real gateway and records every check.
package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"sdlab/platform/lib"
)

func request(base, method, path string, body any) (lib.Reply, error) {
	return requestWith(base, nil, method, path, body)
}

func requestWith(base string, extra map[string]string, method, path string, body any) (lib.Reply, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	started := time.Now()
	res, data, err := lib.Send(ctx, method, base+path, extra, body)
	if err != nil {
		return lib.Reply{}, err
	}
	headers := map[string]string{}
	for name := range res.Header {
		headers[strings.ToLower(name)] = res.Header.Get(name)
	}
	return lib.Reply{Status: res.StatusCode, Headers: headers, Body: data, Ms: lib.Millis(started)}, nil
}

func healthy(base string) bool {
	reply, err := request(base, "GET", "/api/health", nil)
	return err == nil && reply.Status == 200 && reply.Text("status") == "ok"
}

type run struct {
	base   string
	faults *faultProxy
	steps  []lib.Step
}

// abort stops a scenario; runScenario turns it into a failed step.
type abort struct{ err error }

func (r *run) Request(method, path string, body any) lib.Reply {
	return r.RequestWith(nil, method, path, body)
}

func (r *run) RequestWith(headers map[string]string, method, path string, body any) lib.Reply {
	reply, err := requestWith(r.base, headers, method, path, body)
	if err != nil {
		panic(abort{err})
	}
	return reply
}

func (r *run) Check(title, req, expected, actual string, pass bool) {
	r.steps = append(r.steps, lib.Step{Title: title, Request: req, Expected: expected, Actual: actual, Pass: pass})
}

func (r *run) Fault(target, mode string, latencyMs int) { r.faults.set(target, mode, latencyMs) }

func (r *run) Sleep(ms int) { time.Sleep(time.Duration(ms) * time.Millisecond) }

// WaitHealthy wants several successes in a row, because the gateway alternates between instances.
func (r *run) WaitHealthy() {
	streak := 0
	for i := 0; i < 60 && streak < 4; i++ {
		if healthy(r.base) {
			streak++
		} else {
			streak = 0
		}
		if streak == 0 {
			r.Sleep(200)
		} else if streak < 4 {
			r.Sleep(20)
		}
	}
	if streak < 4 {
		panic(abort{errors.New("System did not become healthy")})
	}
}

func runScenario(base string, faults *faultProxy, scenario lib.Scenario) lib.ScenarioResult {
	r := &run{base: base, faults: faults, steps: []lib.Step{}}
	started := time.Now()
	func() {
		defer func() {
			if p := recover(); p != nil {
				message := fmt.Sprint(p)
				if a, ok := p.(abort); ok {
					message = a.err.Error()
				}
				r.Check("Scenario finished", "-", "no error", message, false)
			}
			faults.reset()
		}()
		faults.reset()
		r.WaitHealthy()
		scenario.Run(r)
	}()
	pass := len(r.steps) > 0
	for _, s := range r.steps {
		pass = pass && s.Pass
	}
	return lib.ScenarioResult{
		ID: scenario.ID, Title: scenario.Title, Group: scenario.Group, Why: scenario.Why,
		Pass: pass, Ms: time.Since(started).Milliseconds(), Steps: r.steps,
	}
}
