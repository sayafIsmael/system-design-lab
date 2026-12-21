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
	HitLabel    string   `json:"hitLabel"`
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

// resetLoad marks a new run as started, before the first second has been measured.
func resetLoad(seconds, concurrency int, hitLabel string) {
	loadMu.Lock()
	defer loadMu.Unlock()
	load = loadState{Running: true, HitLabel: hitLabel, Seconds: seconds, Concurrency: concurrency, Series: []second{}}
}

func startLoad(base string, seconds, concurrency int, profile *lib.LoadProfile) error {
	defer func() {
		loadMu.Lock()
		load.Running = false
		loadMu.Unlock()
	}()

	targets, err := profile.Setup(func(method, path string, body any) (lib.Reply, error) {
		return request(base, method, path, body)
	})
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return errors.New("The load profile produced no requests")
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
				// Skewed traffic: 80% of requests go to the two hot targets.
				pool := targets
				if rand.Float64() < 0.8 {
					pool = targets[:min(2, len(targets))]
				}
				target := pool[rand.IntN(len(pool))]
				reply, err := request(base, target.Method, target.Path, target.Body)
				mu.Lock()
				if err != nil {
					errorCount++
				} else {
					latencies = append(latencies, reply.Ms)
					if !profile.Ok(reply) {
						errorCount++
					}
					if profile.Hit(reply) {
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
