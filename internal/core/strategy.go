package core

import (
	"fmt"
	"math"
	"sort"
	"strings"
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
	mu          sync.Mutex
	samples     map[strategyKey]sample
	selections  map[route]int
	preferred   map[route]string
	lastChosen  map[route]string
	lastExplore map[route]time.Time
	mode        string
	last        string
	switches    int64
	rate        float64
	latency     float64
}

func key(r route, s strategy) strategyKey { return strategyKey{r.dc, r.media, r.test, s.name} }
func (a *selector) ordered(r route, ss []strategy, now time.Time) []strategy {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := append([]strategy(nil), ss...)
	if a.preferred == nil {
		a.preferred = map[route]string{}
		a.lastExplore = map[route]time.Time{}
	}
	if a.lastExplore[r].IsZero() {
		a.lastExplore[r] = now
	}
	preferred := a.preferred[r]
	// Keep a working route stable. Explore at most once in five minutes per DC.
	explore := !now.Before(a.lastExplore[r].Add(5 * time.Minute))
	score := func(s strategy) float64 {
		v := a.samples[key(r, s)]
		if now.Before(v.retry) {
			return -1e9 - v.retry.Sub(now).Seconds()
		}
		if a.mode != "" && a.mode != "auto" && s.matches(a.mode) {
			return 1e7
		}
		if explore && v.attempts == 0 {
			return 1e6
		}
		if v.failures > 0 {
			return -100 - float64(v.failures)*35
		}
		if v.attempts == 0 {
			return -1
		}
		bonus := 0.0
		if s.name == preferred {
			bonus = 60
		}
		return 100 + bonus + math.Log1p(v.rate/1024)*12 - v.latency/120
	}
	sort.SliceStable(out, func(i, j int) bool { return score(out[i]) > score(out[j]) })
	if explore {
		a.lastExplore[r] = now
	}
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
		v.retry = now.Add(time.Duration(1<<n) * 5 * time.Second)
		if a.preferred[r] == s.name && v.failures >= 2 {
			delete(a.preferred, r)
		}
	} else {
		v.failures = 0
		v.retry = time.Time{}
		if a.preferred == nil {
			a.preferred = map[route]string{}
			a.lastExplore = map[route]time.Time{}
		}
		old := a.preferred[r]
		if old == "" || old == s.name || a.samples[strategyKey{r.dc, r.media, r.test, old}].failures > 0 {
			a.preferred[r] = s.name
		} else {
			prev := a.samples[strategyKey{r.dc, r.media, r.test, old}]
			if rate > 0 && prev.rate > 0 && rate > prev.rate*1.6 {
				a.preferred[r] = s.name
			}
		}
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
func (a *selector) chosen(r route, s strategy) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lastChosen == nil {
		a.lastChosen = map[route]string{}
	}
	if old := a.lastChosen[r]; old != "" && old != s.name {
		a.switches++
	}
	a.lastChosen[r] = s.name
	if a.last != s.name {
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
	a.preferred = nil
	a.lastChosen = nil
	a.lastExplore = nil
	a.last = ""
	a.switches = 0
	a.rate = 0
	a.latency = 0
}

var routeModes = []string{"auto", "DNS", "IP", "IPv4", "IPv6", "TLS 1.2", "TLS 1.3", "TLS records", "TLS split", "IP + TLS split", "IP + TLS records", "TCP"}

func (s strategy) matches(mode string) bool {
	if mode == "TCP" {
		return s.tcp
	}
	return strings.HasSuffix(s.name, " / "+mode)
}
func (p *Proxy) SetRouteMode(mode string) error {
	for _, v := range routeModes {
		if v == mode {
			p.selectRoute.mu.Lock()
			p.selectRoute.mode = mode
			p.selectRoute.mu.Unlock()
			if mode == "TCP" {
				p.SetTCPFallback(true)
			}
			return nil
		}
	}
	return fmt.Errorf("unknown route preference")
}
func (p *Proxy) RouteMode() string {
	p.selectRoute.mu.Lock()
	defer p.selectRoute.mu.Unlock()
	if p.selectRoute.mode == "" {
		return "auto"
	}
	return p.selectRoute.mode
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
			if !w.finished {
				w.a.observe(w.r, w.s, now, w.first.Sub(w.since), 0, false)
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
	w.mu.Unlock()
	return w.wire.send(b)
}
func (w *trackedWire) requested() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.sends > 1 }
func (w *trackedWire) close()          { w.wire.close() }
func (w *trackedWire) finish(upstreamFailure bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.finished {
		return
	}
	w.finished = true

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
