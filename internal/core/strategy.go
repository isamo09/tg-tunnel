package core

import (
	"fmt"
	"math"
	"sort"
	"sync"
	"time"
)

// Strategies are scoped to one DC and its media/test flag; no synthetic traffic
// is sent to measure throughput. Selection learns from real sessions.
type strategy struct {
	name, domain, ip, network             string
	tls12, tls13, split, recordSplit, tcp bool
}
type strategyKey struct {
	dc          int
	media, test bool
	name        string
}
type sample struct {
	attempts, failures int
	latency, rate      float64
	last, retry        time.Time
}
type selector struct {
	mu         sync.Mutex
	samples    map[strategyKey]sample
	selections map[route]int
	last       string
	switches   int64
	rate       float64
	latency    float64
}

func key(r route, s strategy) strategyKey { return strategyKey{r.dc, r.media, r.test, s.name} }
func (a *selector) ordered(r route, ss []strategy, now time.Time) []strategy {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := append([]strategy(nil), ss...)
	if a.selections == nil {
		a.selections = map[route]int{}
	}
	a.selections[r]++
	explore := a.selections[r]%6 == 0
	score := func(s strategy) float64 {
		v := a.samples[key(r, s)]
		if now.Before(v.retry) {
			return -1e9 - v.retry.Sub(now).Seconds()
		}
		if v.attempts == 0 {
			if explore {
				return 2e6
			}
			return -1
		} // try baseline first, then explore new strategies
		if v.failures > 0 {
			if explore && now.Sub(v.last) > 30*time.Second {
				return 1e5
			}
			return -100 - float64(v.failures)*35
		}
		if now.Sub(v.last) > 3*time.Minute {
			return 1e6
		} // periodically retry
		// Prefer proven speed, low first-response latency and successful sessions.
		return 100 + math.Log1p(v.rate/1024)*12 - v.latency/120 - float64(v.failures)*35
	}
	sort.SliceStable(out, func(i, j int) bool { return score(out[i]) > score(out[j]) })
	return out
}
func (a *selector) observe(r route, s strategy, now time.Time, latency time.Duration, rate float64, failed bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.samples == nil {
		a.samples = map[strategyKey]sample{}
	}
	k := key(r, s)
	v := a.samples[k]
	v.attempts++
	v.last = now
	if failed {
		v.failures++
		n := v.failures
		if n > 5 {
			n = 5
		}
		v.retry = now.Add(time.Duration(1<<n) * time.Second)
	} else {
		v.failures = 0
		v.retry = time.Time{}
		if latency > 0 {
			m := float64(latency.Milliseconds())
			if v.latency == 0 {
				v.latency = m
			} else {
				v.latency = .7*v.latency + .3*m
			}
		}
		if rate > 0 {
			if v.rate == 0 {
				v.rate = rate
			} else {
				v.rate = .7*v.rate + .3*rate
			}
		}
	}
	a.samples[k] = v
}
func (a *selector) chosen(s strategy) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.last != s.name {
		if a.last != "" {
			a.switches++
		}
		a.rate = 0
		a.latency = 0
	}
	a.last = s.name
}
func (a *selector) snapshot() (string, int64, float64, float64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.last, a.switches, a.rate, a.latency
}
func (a *selector) reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.samples = nil
	a.selections = nil
	a.last = ""
	a.switches = 0
	a.rate = 0
	a.latency = 0
}

func (p *Proxy) strategies(r route) []strategy {
	var out []strategy
	for _, domain := range domains(r) {
		// Use only official Telegram hosts, matching DC and TLS certificate.
		add := func(label, ip, network string, tls12, split bool) {
			out = append(out, strategy{name: fmt.Sprintf("%s / %s", domain, label), domain: domain, ip: ip, network: network, tls12: tls12, split: split})
		}
		if ip := p.cfg.DCIPs[r.dc]; ip != "" && !r.test {
			add("IP", ip, "tcp", false, false)
		}
		add("DNS", "", "tcp", false, false)
		add("IPv4", "", "tcp4", false, false)
		add("IPv6", "", "tcp6", false, false)
		add("TLS 1.2", "", "tcp", true, false)
		out = append(out, strategy{name: domain + " / TLS 1.3", domain: domain, network: "tcp", tls13: true})
		out = append(out, strategy{name: domain + " / TLS records", domain: domain, network: "tcp", recordSplit: true})
		add("TLS split", "", "tcp", false, true)
		if ip := p.cfg.DCIPs[r.dc]; ip != "" && !r.test {
			add("IP + TLS split", ip, "tcp", false, true)
			out = append(out, strategy{name: domain + " / IP + TLS records", domain: domain, ip: ip, network: "tcp", recordSplit: true})
		}
	}
	if p.tcpFallback.Load() {
		ip := defaultIPs[r.dc]
		if r.test {
			ip = testIPs[r.dc]
		}
		if ip != "" {
			out = append(out, strategy{name: "Direct TCP / " + ip, ip: ip, tcp: true})
		}
	}
	return out
}

// trackedWire observes downstream delivery, not merely a successful WebSocket upgrade.
type trackedWire struct {
	wire
	a           *selector
	r           route
	s           strategy
	since       time.Time
	mu          sync.Mutex
	first, last time.Time
	n           int64
	finished    bool
	sends       int
	watchdog    *time.Timer
	lastReport  time.Time
	reportBytes int64
}

func (w *trackedWire) recv() ([]byte, error) {
	b, e := w.wire.recv()
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(b) > 0 {
		now := time.Now()
		if w.first.IsZero() {
			w.first = now
			if w.watchdog != nil {
				w.watchdog.Stop()
			}
			w.lastReport = now
		}
		w.last = now
		w.n += int64(len(b))
		if !w.finished && now.Sub(w.lastReport) >= time.Second && w.n-w.reportBytes >= 64*1024 {
			rate := float64(w.n-w.reportBytes) / now.Sub(w.lastReport).Seconds()
			w.a.observe(w.r, w.s, now, w.first.Sub(w.since), rate, false)
			w.a.mu.Lock()
			if w.a.last == w.s.name {
				w.a.rate = rate
				w.a.latency = float64(w.first.Sub(w.since).Milliseconds())
			}
			w.a.mu.Unlock()
			w.lastReport = now
			w.reportBytes = w.n
		}
	}
	return b, e
}
func (w *trackedWire) send(b []byte) error {
	w.mu.Lock()
	w.sends++
	if w.sends == 2 && w.first.IsZero() && !w.finished {
		w.watchdog = time.AfterFunc(20*time.Second, func() {
			w.mu.Lock()
			expired := w.first.IsZero() && !w.finished
			w.mu.Unlock()
			if expired {
				w.wire.close()
			}
		})
	}
	w.mu.Unlock()
	return w.wire.send(b)
}
func (w *trackedWire) close() {
	w.mu.Lock()
	if w.watchdog != nil {
		w.watchdog.Stop()
	}
	w.mu.Unlock()
	w.wire.close()
}
func (w *trackedWire) finish(upstreamFailure bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.finished {
		return
	}
	w.finished = true
	if w.watchdog != nil {
		w.watchdog.Stop()
	}
	if upstreamFailure {
		w.a.observe(w.r, w.s, time.Now(), 0, 0, true)
		return
	}
	if !w.first.IsZero() {
		rate := 0.0
		// Small messages are not bandwidth benchmarks. Measure only substantial streams.
		if w.n >= 64*1024 && w.last.Sub(w.first) >= 200*time.Millisecond {
			rate = float64(w.n) / w.last.Sub(w.first).Seconds()
		}
		latency := w.first.Sub(w.since)
		w.a.observe(w.r, w.s, time.Now(), latency, rate, false)
		w.a.mu.Lock()
		if w.a.last == w.s.name {
			if rate > 0 {
				w.a.rate = rate
			}
			w.a.latency = float64(latency.Milliseconds())
		}
		w.a.mu.Unlock()
	}
}
