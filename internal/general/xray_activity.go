package general

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// Each profile generation owns its own counters. Late reads from a retired
// engine cannot make a replacement server appear online.
type xTraffic struct {
	active, answered, up, down, failures, lastFailure, lastReply atomic.Int64
}
type XrayStatus struct {
	State    string `json:"state"`
	Server   int    `json:"server"`
	Active   int64  `json:"active"`
	Answered int64  `json:"answered"`
	Up       int64  `json:"up"`
	Down     int64  `json:"down"`
	Failures int64  `json:"failures"`
}

func (x *xRouter) status() XrayStatus {
	x.mu.Lock()
	defer x.mu.Unlock()
	if len(x.cfg.Keys) == 0 || x.cfg.Paused {
		return XrayStatus{State: "off"}
	}
	s := XrayStatus{State: "idle", Server: x.cfg.Index + 1}
	t := x.traffic
	if t == nil {
		return s
	}
	s.Active = t.active.Load()
	s.Answered = t.answered.Load()
	s.Up = t.up.Load()
	s.Down = t.down.Load()
	s.Failures = t.failures.Load()
	failed := t.lastFailure.Load()
	switch {
	case s.Answered > 0:
		s.State = "connected"
	case s.Active > 0:
		s.State = "waiting"
	case failed > t.lastReply.Load() && time.Since(time.Unix(0, failed)) < 30*time.Second:
		s.State = "failed"
	}
	return s
}
func (t *xTraffic) failure() {
	t.failures.Add(1)
	t.lastFailure.Store(time.Now().UnixNano())
}

type meteredXray struct {
	net.Conn
	t                             *xTraffic
	ctx                           context.Context
	mu                            sync.Mutex
	sent, replied, closed, failed bool
}

func (t *xTraffic) track(ctx context.Context, c net.Conn) *meteredXray {
	t.active.Add(1)
	return &meteredXray{Conn: c, t: t, ctx: ctx}
}

func (m *meteredXray) Write(b []byte) (int, error) {
	if len(b) > 0 {
		m.mu.Lock()
		m.sent = true
		m.mu.Unlock()
	}
	n, e := m.Conn.Write(b)
	m.t.up.Add(int64(n))
	if e != nil {
		m.noReply()
	}
	return n, e
}
func (m *meteredXray) noReply() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sent && !m.replied && !m.closed && !m.failed && m.ctx.Err() == nil {
		m.failed = true
		m.t.failure()
	}
}
func (m *meteredXray) Read(b []byte) (int, error) {
	n, e := m.Conn.Read(b)
	if n > 0 {
		m.t.down.Add(int64(n))
		m.mu.Lock()
		if !m.closed {
			if !m.replied {
				m.replied = true
				m.t.answered.Add(1)
			}
			m.t.lastReply.Store(time.Now().UnixNano())
		}
		m.mu.Unlock()
	} else if e != nil {
		m.noReply()
	}
	return n, e
}
func (m *meteredXray) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	if m.replied {
		m.t.answered.Add(-1)
	}
	m.t.active.Add(-1)
	m.mu.Unlock()
	return m.Conn.Close()
}

func xrayUnanswered(c net.Conn) bool {
	if w, ok := c.(*watchedXray); ok {
		c = w.Conn
	}
	m, ok := c.(*meteredXray)
	if !ok {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.failed
}
