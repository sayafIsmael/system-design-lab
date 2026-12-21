package limiter

import (
	"context"
	"log"
	"sync"
	"time"
)

// Source is where rules come from. The PostgreSQL store is one; tests use another.
type Source interface {
	Fingerprint(ctx context.Context) (string, error)
	List(ctx context.Context) ([]Rule, error)
}

// Snapshot keeps the rules in memory, so a check never waits for the database (ADR 0004).
// If the database goes away the last good copy keeps being used.
type Snapshot struct {
	source Source

	mu       sync.RWMutex
	rules    []Rule
	version  string
	loaded   bool
	checked  time.Time
	failures int
}

// NewSnapshot creates an empty snapshot. Until a load succeeds, Match answers with Fallback.
func NewSnapshot(source Source) *Snapshot { return &Snapshot{source: source} }

// Reload reads the rules now and returns their version.
func (s *Snapshot) Reload(ctx context.Context) (string, error) {
	// The version is read first: a change between the two reads is picked up on the next tick.
	version, err := s.source.Fingerprint(ctx)
	if err != nil {
		s.fail()
		return "", err
	}
	rules, err := s.source.List(ctx)
	if err != nil {
		s.fail()
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rules, s.version, s.loaded, s.checked, s.failures = rules, version, true, time.Now(), 0
	return version, nil
}

func (s *Snapshot) fail() {
	s.mu.Lock()
	s.failures++
	s.mu.Unlock()
}

// refresh reloads only when the fingerprint moved.
func (s *Snapshot) refresh(ctx context.Context) {
	version, err := s.source.Fingerprint(ctx)
	if err != nil {
		s.fail()
		return
	}
	s.mu.RLock()
	same := s.loaded && version == s.version
	s.mu.RUnlock()
	if same {
		s.mu.Lock()
		s.checked, s.failures = time.Now(), 0
		s.mu.Unlock()
		return
	}
	if _, err := s.Reload(ctx); err != nil {
		log.Printf("[rules] reload failed: %v", err)
	}
}

// Run keeps the snapshot fresh until ctx ends.
func (s *Snapshot) Run(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.refresh(ctx)
		}
	}
}

// Match returns the rule for a route. Before the first load it is the fallback rule.
func (s *Snapshot) Match(route string) (Rule, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.loaded {
		return Fallback, true
	}
	return Select(s.rules, route)
}

// Info describes the snapshot for the health check.
type Info struct {
	Count   int    `json:"count"`
	Version string `json:"version"`
	AgeMs   int64  `json:"ageMs"`
	// Stale means the database could not be asked, so rule changes are not being seen.
	Stale bool `json:"stale"`
	// Loaded is false until the rules have been read once.
	Loaded bool `json:"loaded"`
}

// Info reports how fresh the snapshot is.
func (s *Snapshot) Info() Info {
	s.mu.RLock()
	defer s.mu.RUnlock()
	info := Info{Count: len(s.rules), Version: s.version, Loaded: s.loaded, Stale: s.failures > 0 || !s.loaded}
	if s.loaded {
		info.AgeMs = time.Since(s.checked).Milliseconds()
	}
	return info
}
