// A small closed-loop load generator with per-second latency percentiles.
package main

import (
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"sdlab/platform/lib"
)

type second struct {
	T        int     `json:"t"`
	RPS      int     `json:"rps"`
	P50      float64 `json:"p50"`
	P95      float64 `json:"p95"`
	Errors   int     `json:"errors"`
	HitRatio int     `json:"hitRatio"`
}

type loadState struct {
	Running     bool     `json:"running"`
	Seconds     int      `json:"seconds"`
	Concurrency int      `json:"concurrency"`
	Series      []second `json:"series"`
}

var (
	loadMu sync.Mutex
	load   = loadState{Series: []second{}}
)

func loadSnapshot() loadState {
	loadMu.Lock()
	defer loadMu.Unlock()
	out := load
	out.Series = append([]second{}, load.Series...)
	return out
}

func startLoad(base string, seconds, concurrency int) error {
	loadMu.Lock()
	load = loadState{Running: true, Seconds: seconds, Concurrency: concurrency, Series: []second{}}
	loadMu.Unlock()
	defer func() {
		loadMu.Lock()
		load.Running = false
		loadMu.Unlock()
	}()

	var codes []string
	for i := range 10 {
		reply, err := request(base, "POST", "/api/links", map[string]any{"url": "https://example.com/load/" + string(rune('0'+i))})
		if err != nil {
			return err
		}
		if reply.Status == 201 {
			codes = append(codes, reply.Text("code"))
		}
	}
	if len(codes) == 0 {
		return errors.New("Could not create test links")
	}

	var (
		mu         sync.Mutex
		latencies  []float64
		errorCount int
		hits       int
		users      sync.WaitGroup
	)
	end := time.Now().Add(time.Duration(seconds) * time.Second)
	for range concurrency {
		users.Go(func() {
			for time.Now().Before(end) {
				// Skewed traffic: 80% of requests go to two hot links.
				pool := codes
				if rand.Float64() < 0.8 {
					pool = codes[:min(2, len(codes))]
				}
				reply, err := request(base, "GET", "/"+pool[rand.IntN(len(pool))], nil)
				mu.Lock()
				if err != nil {
					errorCount++
				} else {
					latencies = append(latencies, reply.Ms)
					if reply.Status != 302 {
						errorCount++
					}
					if reply.Headers["x-cache"] == "HIT" {
						hits++
					}
				}
				mu.Unlock()
				if err != nil {
					time.Sleep(50 * time.Millisecond)
				}
			}
		})
	}
	started := time.Now()
	for t := 1; t <= seconds; t++ {
		time.Sleep(time.Until(started.Add(time.Duration(t) * time.Second)))
		mu.Lock()
		batch, failed, cached := latencies, errorCount, hits
		latencies, errorCount, hits = nil, 0, 0
		mu.Unlock()
		slices.Sort(batch)
		point := second{T: t, RPS: len(batch), Errors: failed, P50: lib.Percentile(batch, 50), P95: lib.Percentile(batch, 95)}
		if len(batch) > 0 {
			point.HitRatio = int(math.Round(float64(cached) / float64(len(batch)) * 100))
		}
		loadMu.Lock()
		load.Series = append(load.Series, point)
		loadMu.Unlock()
	}
	users.Wait()
	return nil
}
