// A tiny TCP proxy placed between the services and their dependencies, so that
// outages and latency can be injected for real, without touching Docker.
package main

import (
	"log"
	"net"
	"sync"
	"time"
)

type faultState struct {
	Mode      string `json:"mode"`
	LatencyMs int    `json:"latencyMs"`
}

type link struct {
	listen, upstream string

	mu      sync.Mutex
	state   faultState
	sockets map[net.Conn]struct{}
}

type faultProxy struct{ links map[string]*link }

func newLink(listen, upstream string) *link {
	return &link{listen: listen, upstream: upstream, state: faultState{Mode: "up"}, sockets: map[net.Conn]struct{}{}}
}

func (p *faultProxy) start() {
	for _, l := range p.links {
		listener, err := net.Listen("tcp", l.listen)
		if err != nil {
			log.Fatalf("[control] %v", err)
		}
		go func() {
			for {
				client, err := listener.Accept()
				if err != nil {
					log.Printf("[control] %v", err)
					time.Sleep(100 * time.Millisecond)
					continue
				}
				go l.pipe(client)
			}
		}()
	}
}

func (p *faultProxy) set(target, mode string, latencyMs int) {
	l := p.links[target]
	l.mu.Lock()
	defer l.mu.Unlock()
	l.state = faultState{Mode: mode}
	if mode == "slow" {
		l.state.LatencyMs = latencyMs
	}
	if mode == "down" {
		for socket := range l.sockets {
			_ = socket.Close()
		}
	}
}

func (p *faultProxy) reset() {
	p.set("cache", "up", 0)
	p.set("database", "up", 0)
}

func (p *faultProxy) snapshot() map[string]faultState {
	out := map[string]faultState{}
	for name, l := range p.links {
		l.mu.Lock()
		out[name] = l.state
		l.mu.Unlock()
	}
	return out
}

// track registers sockets, unless the link went down in the meantime.
func (l *link) track(sockets ...net.Conn) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.state.Mode == "down" {
		return false
	}
	for _, s := range sockets {
		l.sockets[s] = struct{}{}
	}
	return true
}

func (l *link) latency() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	return time.Duration(l.state.LatencyMs) * time.Millisecond
}

func (l *link) pipe(client net.Conn) {
	defer client.Close()
	if !l.track(client) {
		return
	}
	defer l.forget(client)
	upstream, err := net.DialTimeout("tcp", l.upstream, 2*time.Second)
	if err != nil {
		return
	}
	defer upstream.Close()
	if !l.track(upstream) {
		return
	}
	defer l.forget(upstream)

	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := client.Read(buf)
			if n > 0 {
				if _, werr := upstream.Write(buf[:n]); werr != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		_ = client.Close()
		_ = upstream.Close()
	}()

	// Delay replies while keeping their order, even if the latency changes mid-stream.
	type chunk struct {
		data []byte
		at   time.Time
	}
	queue := make(chan chunk, 256)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for c := range queue {
			time.Sleep(time.Until(c.at))
			if _, err := client.Write(c.data); err != nil {
				_ = upstream.Close()
				for range queue {
				}
				return
			}
		}
	}()
	var releaseAt time.Time
	buf := make([]byte, 32*1024)
	for {
		n, err := upstream.Read(buf)
		if n > 0 {
			if at := time.Now().Add(l.latency()); at.After(releaseAt) {
				releaseAt = at
			}
			queue <- chunk{append([]byte(nil), buf[:n]...), releaseAt}
		}
		if err != nil {
			break
		}
	}
	close(queue)
	<-done
}

func (l *link) forget(socket net.Conn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.sockets, socket)
}
