package core

import (
	"fmt"
	"errors"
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
type recoveryProbe struct {
	until time.Time
	recovered bool
}

type selector struct {
	recovery map[route]*recoveryProbe
	mu        sync.Mutex
	samples   map[strategyKey]sample
	preferred map[route]string
	mode      string
	last      string
	switches  int64
	rate      float64
	latency   float64
}

func key(r route, s strategy) strategyKey { return strategyKey{r.dc, r.media, r.test, s.name} }

// Framing tags do not change the upstream network route.
func routeScope(r route) route { return route{dc: r.dc, media: r.media, test: r.test} }
func (a *selector) ordered(r route, ss []strategy, now time.Time) []strategy {
	a.mu.Lock()
	defer a.mu.Unlock()
	r = routeScope(r)
	out := make([]strategy, 0, len(ss))
	manual := a.mode != "" && a.mode != "auto"
	for _, s := range ss {
		if !manual || s.matches(a.mode) {
			out = append(out, s)
		}
	}
	if manual {
		return out
	}
	preferred := a.preferred[r]
	score := func(s strategy) int {
		v := a.samples[key(r, s)]
		if now.Before(v.retry) {
			return -1000 - v.failures
		}
		if s.name == preferred {
			return 1000
		}
		if v.failures > 0 {
			return -v.failures
		}
		if v.attempts > 0 {
			return 10
		}
		return 0
	}
	sort.SliceStable(out, func(i, j int) bool { return score(out[i]) > score(out[j]) })
	return out
}
// Avoid dialing every known-dead variant on each new client session.
func (a *selector) eligible(r route,ordered []strategy,now time.Time) []strategy {
 a.mu.Lock();defer a.mu.Unlock()
 if a.mode!=""&&a.mode!="auto"{return ordered}
 var ready []strategy
 earliest:=time.Time{}
 var probe strategy
 for _,s:=range ordered {
  v:=a.samples[key(r,s)]
  if !now.Before(v.retry){ready=append(ready,s);continue}
  if earliest.IsZero()||v.retry.Before(earliest){earliest=v.retry;probe=s}
 }
 if len(ready)>0{return ready}
 if !earliest.IsZero(){return []strategy{probe}}
 return ready
}
// When every strategy is cooling, only one client may test recovery.
// Never share an authenticated stream or constrain healthy parallel sessions.
func (a *selector) beginDial(r route, ordered []strategy, now time.Time) ([]strategy, *recoveryProbe) {
	choices := a.eligible(r, ordered, now)
	if len(choices) != 1 {
		return choices, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	r = routeScope(r)
	if (a.mode != "" && a.mode != "auto") || !now.Before(a.samples[key(r, choices[0])].retry) {
		return choices, nil
	}
	if old := a.recovery[r]; old != nil && (old.until.IsZero() || now.Before(old.until)) {
		return nil, nil
	}
	if a.recovery == nil {
		a.recovery = make(map[route]*recoveryProbe)
	}
	probe := &recoveryProbe{}
	a.recovery[r] = probe
	return choices, probe
}

func (a *selector) endDial(r route, probe *recoveryProbe) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r = routeScope(r)
	if a.recovery[r] != probe {
		return
	}
	if probe.recovered {
		delete(a.recovery, r)
	} else {
		probe.until = time.Now().Add(2 * time.Second)
	}
}

func (a *selector) sticky(r route, s strategy, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return (a.mode != "" && a.mode != "auto") || (a.preferred[routeScope(r)] == s.name && !now.Before(a.samples[key(r, s)].retry))
}
func (a *selector) observe(r route, s strategy, now time.Time, latency time.Duration, rate float64, failed bool) {
 a.observeSince(r,s,now,time.Time{},latency,rate,failed)
}
func (a *selector) observeSince(r route,s strategy,now,started time.Time,latency time.Duration,rate float64,failed bool){

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.samples == nil {
		a.samples = map[strategyKey]sample{}
	}
	r = routeScope(r)
	k := key(r, s)
	v := a.samples[k]
	// An older live session must not erase a newer route failure/cooldown.
 if !failed && !started.IsZero() && started.Before(v.last) && now.Before(v.retry) {return}
 v.attempts++
 v.last = now
	if failed {
		v.failures++
		n := v.failures
		if n > 5 {
			n = 5
		}
		v.retry = now.Add(time.Duration(1<<n) * 5 * time.Second)
	} else {
		v.failures = 0
		v.retry = time.Time{}
		if a.preferred == nil {
			a.preferred = map[route]string{}
		}
		old := a.preferred[r]
		// A healthy route is not replaced by a noisy speed sample or a
		// competing connection. Change only after failure or first success.
		if (a.mode == "" || a.mode == "auto") && (old == "" || (old != s.name && a.samples[strategyKey{r.dc, r.media, r.test, old}].failures > 0)) {
			if old != "" && old != s.name {
				a.switches++
			}
			a.preferred[r] = s.name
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
	a.recovery = nil
	a.preferred = nil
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
	// Try the second official hostname before exhausting every TLS option
	// on an unreachable media endpoint. Keep each hostname's own order.
	if r.media && len(domains(r)) == 2 {
		both := make([]strategy, 0, len(out))
		half := len(out)/2
		for i := 0; i < half; i++ {
			both = append(both, out[i], out[i+half])
		}
		out = both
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
	firstReplyTimer *time.Timer
	firstReplyLimit time.Duration // override for tests
	firstReplyTimedOut, closed bool
}

var errFirstReplyTimeout=errors.New("Telegram: no first upstream reply")

func (w *trackedWire) recv() ([]byte, error) {
	b, e := w.wire.recv()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.firstReplyTimedOut && len(b)==0 {return nil,errFirstReplyTimeout}
	if len(b) > 0 {
		if w.firstReplyTimer!=nil {w.firstReplyTimer.Stop();w.firstReplyTimer=nil}
		now := time.Now()
		if w.first.IsZero() {
			w.first = now
			if !w.finished {
				w.a.observeSince(w.r,w.s,now,w.since,w.first.Sub(w.since),0,false)
			}
			w.lastReport = now
		}
		w.last = now
		w.n += int64(len(b))
		if !w.finished && now.Sub(w.lastReport) >= time.Second && w.n-w.reportBytes >= 64*1024 {
			rate := float64(w.n-w.reportBytes) / now.Sub(w.lastReport).Seconds()
			w.a.observeSince(w.r,w.s,now,w.since,w.first.Sub(w.since),rate,false)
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
	if err:=w.wire.send(b);err!=nil{return err}
	w.mu.Lock()
	defer w.mu.Unlock()
	// The first message is the relay header, not an application request.
	// Time out a stalled fresh session only after the first real packet.
	// Close rather than replay the client's encrypted request.
	if w.sends>1 && w.first.IsZero() && !w.finished && !w.closed && w.firstReplyTimer==nil && !w.firstReplyTimedOut {
		limit:=10*time.Second
		if w.r.media {limit=7*time.Second}
		if w.firstReplyLimit>0 {limit=w.firstReplyLimit}
		w.firstReplyTimer=time.AfterFunc(limit,func(){
			w.mu.Lock()
			if w.finished||w.closed||!w.first.IsZero(){w.mu.Unlock();return}
			w.firstReplyTimedOut=true
			w.mu.Unlock()
			w.wire.close()
		})
	}
	return nil
}
func (w *trackedWire) requested() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.sends > 1 }
func (w *trackedWire) close() {
	w.mu.Lock()
	if w.firstReplyTimer!=nil {w.firstReplyTimer.Stop();w.firstReplyTimer=nil}
	w.closed=true
	w.mu.Unlock()
	w.wire.close()
}
func (w *trackedWire) finish(upstreamFailure bool) { w.finishWithInterrupt(upstreamFailure,false) }
func (w *trackedWire) finishWithInterrupt(upstreamFailure,abnormal bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.finished {
		return
	}
	w.finished = true

	if upstreamFailure && w.first.IsZero() || abnormal && !w.first.IsZero() && time.Since(w.first)<90*time.Second && w.n<1024*1024 {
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
		w.a.observeSince(w.r,w.s,time.Now(),w.since,latency,rate,false)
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
