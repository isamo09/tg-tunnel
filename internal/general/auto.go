package general

import (
	"io"
	"errors"
	"net"
	"sync"
	"time"
)

// Automatic selection is per hostname/IP, bounded and sticky. A first TLS
// response is only a heuristic, not proof of successful HTTPS or DPI bypass.
// No application bytes are replayed and active flows are never replaced.
var techniques = []string{"direct", "records", "split", "records+split"}

type routeHistory struct {
	choice, failures int
	changed          time.Time
	probeToken uint64
	probeUntil, probeCooldown time.Time
	probeMisses int
}
type autoRoutes struct {
	mu                            sync.Mutex
	hosts                         map[string]routeHistory
	last                          string
	switches, successes, failures int64
	latency                       float64
	probeSeq uint64
}

func (a *autoRoutes) pick(host string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.hosts == nil {
		a.hosts = make(map[string]routeHistory)
	}
	if len(a.hosts) >= 512 {
		if _, ok := a.hosts[host]; !ok {
			for k := range a.hosts {
				delete(a.hosts, k)
				break
			}
		}
	}
	h := a.hosts[host]
	a.hosts[host] = h
	if a.last != techniques[h.choice] {
		a.latency = 0
	}
	a.last = techniques[h.choice]
	return techniques[h.choice]
}
func (a *autoRoutes) report(host, choice string, success bool, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	h, ok := a.hosts[host]
	if !ok || techniques[h.choice] != choice {
		return
	}
	if success {
		a.successes++
		h.failures = 0
		h.probeMisses=0
		h.probeCooldown=time.Time{}
	} else {
		a.failures++
		h.failures++
		if h.failures >= 2 && (h.changed.IsZero() || now.Sub(h.changed) >= 15*time.Second) {
			h.choice = (h.choice + 1) % len(techniques)
			a.switches++
			h.failures = 0
			h.changed = now
		}
	}
	a.hosts[host] = h
}

// RouteStats describes observed TLS responses, not successful HTTPS transactions.
type RouteStats struct {
	Last      string  `json:"last"`
	Switches  int64   `json:"switches"`
	Successes int64   `json:"successes"`
	Failures  int64   `json:"failures"`
	Hosts     int     `json:"hosts"`
	Latency   float64 `json:"latency"`
}

func (a *autoRoutes) snapshot() RouteStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	return RouteStats{Last: a.last, Switches: a.switches, Successes: a.successes, Failures: a.failures, Hosts: len(a.hosts), Latency: a.latency}
}

func (a *autoRoutes) reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.hosts = nil
	a.last = ""
	a.switches, a.successes, a.failures = 0, 0, 0
	a.latency = 0
}

func (a *autoRoutes) measured(choice string, latency time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.last == choice {
		a.latency = float64(latency.Milliseconds())
	}
}

func (a *autoRoutes) manual(choice string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.last = choice
}

type tlsProbe struct {
	mu             sync.Mutex
	source         io.Reader
	routes         *autoRoutes
	host, choice   string
	began          time.Time
	first          byte
	seen, reported bool
	remoteEnded bool
}

func (p *tlsProbe) begin(host, choice string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.host, p.choice, p.began = host, choice, time.Now()
	// Bound the first TLS response, not the lifetime of an established stream.
	if !p.seen {
		if d, ok := p.source.(interface{ SetReadDeadline(time.Time) error }); ok {
			_ = d.SetReadDeadline(p.began.Add(8 * time.Second))
		}
	}
	p.observe()
	p.failIfRemoteEnded()
}
func (p *tlsProbe) observe() {
	if p.reported || p.began.IsZero() || !p.seen {
		return
	}
	p.reported = true
	p.routes.measured(p.choice, time.Since(p.began))
	p.routes.report(p.host, p.choice, p.first == 22 || p.first == 23, time.Now())
}
func (p *tlsProbe) Read(b []byte) (int, error) {
	n, e := p.source.Read(b)
	if n > 0 || e != nil {
		p.mu.Lock()
		if n > 0 && !p.seen {
			p.seen = true
			p.first = b[0]
			if !p.began.IsZero() {
				if d, ok := p.source.(interface{ SetReadDeadline(time.Time) error }); ok {
					_ = d.SetReadDeadline(time.Time{})
				}
			}
		}
		if e!=nil&&!errors.Is(e,net.ErrClosed)&&!errors.Is(e,io.ErrClosedPipe){p.remoteEnded=true}
		p.observe()
		p.failIfRemoteEnded()
		p.mu.Unlock()
	}
	return n, e
}
func (p *tlsProbe) failIfRemoteEnded(){
	if !p.reported && !p.began.IsZero() && p.remoteEnded && !p.seen {
		p.reported=true
		p.routes.report(p.host,p.choice,false,time.Now())
	}
}
func (p *tlsProbe) finish() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failIfRemoteEnded()
}


// confirmedFallback promotes a route only when the failed candidate is still
// current (or another concurrent flow already promoted the same alternative).
func (a *autoRoutes) confirmedFallback(host, failed, next string, latency time.Duration) {
	a.mu.Lock()
	defer a.mu.Unlock()
	h, ok := a.hosts[host]
	if !ok { return }
	current := techniques[h.choice]
	if current != failed && current != next { return }
	if current != next {
		for i,t := range techniques {
			if t == next {
				h.choice = i
				h.changed = time.Now()
				a.switches++
				break
			}
		}
	}
	h.failures = 0
	h.probeMisses=0
	h.probeCooldown=time.Time{}
	a.hosts[host] = h
	a.successes++
	a.last = next
	a.latency = float64(latency.Milliseconds())
}
func nextTechnique(choice string) string {
	for i,t := range techniques {
		if t == choice { return techniques[(i+1)%len(techniques)] }
	}
	return techniques[0]
}

// A burst of requests to the same host should not open one replacement
// connection per request. Only an elected flow may retry its ClientHello.
// Other flows use the normal relay and the currently selected technique.
func (a *autoRoutes) claimProbe(host string, now time.Time) uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	h, ok := a.hosts[host]
	if !ok || now.Before(h.probeUntil) || now.Before(h.probeCooldown) { return 0 }
	active := 0
	for _, entry := range a.hosts {
		if now.Before(entry.probeUntil) { active++ }
	}
	if active >= 12 { return 0 }
	a.probeSeq++
	h.probeToken = a.probeSeq
	h.probeUntil = now.Add(20*time.Second)
	a.hosts[host] = h
	return h.probeToken
}

func (a *autoRoutes) finishProbe(host string, token uint64, failed bool, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	h, ok := a.hosts[host]
	if !ok || token == 0 || h.probeToken != token { return }
	h.probeToken = 0
	h.probeUntil = time.Time{}
	if failed {
		if h.probeMisses<4 {h.probeMisses++}
		h.probeCooldown=now.Add((8*time.Second)<<uint(h.probeMisses-1))
	} else {
		h.probeMisses=0
		h.probeCooldown=time.Time{}
	}
	a.hosts[host] = h
}

func (p *tlsProbe) failedBeforeResponse() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.began.IsZero() && !p.seen && p.remoteEnded {return p.host};return ""
}
