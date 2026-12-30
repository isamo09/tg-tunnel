package core

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/gorilla/websocket"
	"github.com/isamo09/tg-tunnel/internal/loopback"
 "github.com/isamo09/tg-tunnel/internal/errorjournal"
	"io"
	"net"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// All listeners bind to IPv4 loopback only.
type Config struct {
	Port        int
	Secret      string         // 32 hex characters, no dd prefix
	DCIPs       map[int]string // optional WSS IP override
	TCPFallback bool           // opt-in, direct Telegram TCP only
}
type Stats struct {
	RouteMode        string  `json:"routeMode"`
	ClientClosed     int64   `json:"clientClosed"`
	Running          bool    `json:"running"`
	Port             int     `json:"port"`
	Link             string  `json:"link"`
	Active           int64   `json:"active"`
	Total            int64   `json:"total"`
	WSS              int64   `json:"wss"`
	TCP              int64   `json:"tcp"`
	Up               int64   `json:"up"`
	Down             int64   `json:"down"`
	Errors           int64   `json:"errors"`
	LastError        string  `json:"lastError"`
	Interrupted      int64   `json:"interrupted"`
	LastInterrupt    string  `json:"lastInterrupt"`
	Fallback         bool    `json:"fallback"`
	Strategy         string  `json:"strategy"`
	StrategySwitches int64   `json:"strategySwitches"`
	StrategyRate     float64 `json:"strategyRate"`
	StrategyLatency  float64 `json:"strategyLatency"`
}
type wire interface {
	send([]byte) error
	recv() ([]byte, error)
	close()
}
type connector func(context.Context, route) (wire, string, error)

type Proxy struct {
 journal errorjournal.Journal
	lifecycle                               sync.Mutex
	cfg                                     Config
	secret                                  []byte
	mu                                      sync.Mutex
	run                                     *run
	connect                                 connector
	selectRoute                             selector
	tcpFallback                             atomic.Bool
	total, active, wss, tcp, up, down, fail atomic.Int64
	errMu                                   sync.Mutex
	lastError                               string
	interrupted                             atomic.Int64
	clientClosed                            atomic.Int64
	lastInterrupt                           string
}
type run struct {
	ctx     context.Context
	cancel  context.CancelFunc
	ln      net.Listener
	clients map[net.Conn]context.CancelFunc
	wg      sync.WaitGroup
}

func New(cfg Config) (*Proxy, error) {
	if cfg.Port < 0 || cfg.Port > 65535 {
		return nil, errors.New("invalid proxy port")
	}
	s := make([]byte, 16)
	if cfg.Secret == "" {
		if _, e := rand.Read(s); e != nil {
			return nil, e
		}
	} else {
		v, e := hex.DecodeString(cfg.Secret)
		if e != nil || len(v) != 16 {
			return nil, errors.New("secret must have 32 hex characters")
		}
		copy(s, v)
	}
	ips := map[int]string{}
	for dc, ip := range cfg.DCIPs {
		if dc < 1 || dc > 5 || net.ParseIP(ip) == nil {
			return nil, fmt.Errorf("invalid DC IP override %d", dc)
		}
		ips[dc] = ip
	}
	cfg.DCIPs = ips
	p := &Proxy{cfg: cfg, secret: s}
	p.tcpFallback.Store(cfg.TCPFallback)
	p.connect = p.dial
	return p, nil
}

// SetPreferredPort applies only before the listener starts.
func (p *Proxy) SetPreferredPort(port int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if port < 0 || port > 65535 || p.run != nil {
		return errors.New("invalid port or proxy running")
	}
	p.cfg.Port = port
	return nil
}
func (p *Proxy) Start() error {
	p.lifecycle.Lock()
	defer p.lifecycle.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.run != nil {
		return nil
	}
	ln, e := loopback.Listen(p.cfg.Port)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{ctx: ctx, cancel: cancel, ln: ln, clients: map[net.Conn]context.CancelFunc{}}
	p.run = r
	// Keep the selected port on later start/stop cycles if available.
	p.cfg.Port = ln.Addr().(*net.TCPAddr).Port
	r.wg.Add(1)
	go p.accept(r)
	return nil
}
func (p *Proxy) Stop() { p.stopRun(nil) }
func (p *Proxy) stopRun(expected *run) {
	p.lifecycle.Lock()
	defer p.lifecycle.Unlock()
	p.mu.Lock()
	r := p.run
	if r == nil || (expected != nil && r != expected) {
		p.mu.Unlock()
		return
	}
	p.run = nil
	r.cancel()
	r.ln.Close()
	for c := range r.clients {
		c.Close()
	}
	p.mu.Unlock()
	r.wg.Wait()
}
func (p *Proxy) Status() Stats {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.errMu.Lock()
	last := p.lastError
	lastInterrupt := p.lastInterrupt
	p.errMu.Unlock()
	s := Stats{Running: p.run != nil, Port: p.cfg.Port, Active: p.active.Load(), Total: p.total.Load(), WSS: p.wss.Load(), TCP: p.tcp.Load(), Up: p.up.Load(), Down: p.down.Load(), Errors: p.fail.Load(), LastError: last, Interrupted: p.interrupted.Load(), LastInterrupt: lastInterrupt, Fallback: p.tcpFallback.Load()}
	s.RouteMode = p.RouteMode()
	s.ClientClosed = p.clientClosed.Load()
	s.Strategy, s.StrategySwitches, s.StrategyRate, s.StrategyLatency = p.selectRoute.snapshot()
	if p.run != nil {
		s.Port = p.run.ln.Addr().(*net.TCPAddr).Port
		q := url.Values{"server": {"127.0.0.1"}, "port": {strconv.Itoa(s.Port)}, "secret": {"dd" + hex.EncodeToString(p.secret)}}
		s.Link = "tg://proxy?" + q.Encode()
	}
	return s
}
func (p *Proxy) SetTCPFallback(enabled bool) {
	p.tcpFallback.Store(enabled)
	if !enabled {
		p.selectRoute.mu.Lock()
		if p.selectRoute.mode == "TCP" {
			p.selectRoute.mode = "auto"
		}
		p.selectRoute.mu.Unlock()
	}
}

// Reconnect closes existing sessions without changing the proxy address or secret.
func (p *Proxy) Reconnect() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.run == nil {
		return
	}
	for c, cancel := range p.run.clients {
		cancel()
		c.Close()
	}
}
func (p *Proxy) ResetStrategies() { p.selectRoute.reset() }
func (p *Proxy) ErrorJournal() string { return p.journal.Text() }
func (p *Proxy) record(e error) {
 p.journal.Add("MTProto",e.Error())
	p.fail.Add(1)
	p.errMu.Lock()
	p.lastError = e.Error()
	p.errMu.Unlock()
}
func (p *Proxy) accept(r *run) {
	defer r.wg.Done()
	for {
		c, e := r.ln.Accept()
		if e != nil {
			if r.ctx.Err() == nil {
				p.record(e)
				go p.stopRun(r)
			}
			return
		}
		p.mu.Lock()
		if p.run != r || len(r.clients) >= 64 {
			p.mu.Unlock()
			c.Close()
			continue
		}
		clientCtx, cancel := context.WithCancel(r.ctx)
		r.clients[c] = cancel
		r.wg.Add(1)
		p.total.Add(1)
		p.active.Add(1)
		p.mu.Unlock()
		go func() {
			defer r.wg.Done()
			defer c.Close()
			defer cancel()
			defer func() { p.mu.Lock(); delete(r.clients, c); p.mu.Unlock(); p.active.Add(-1) }()
			if e := p.handle(clientCtx, c); e != nil && clientCtx.Err() == nil && !errors.Is(e, io.EOF) && !errors.Is(e, net.ErrClosed) {
				p.record(e)
			}
		}()
	}
}
func (p *Proxy) handle(ctx context.Context, c net.Conn) error {
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	init := make([]byte, 64)
	if _, e := io.ReadFull(c, init); e != nil {
		if ctx.Err() == nil {
			p.clientClosed.Add(1)
		}
		return nil
	}
	r, in, out, e := acceptInit(init, p.secret)
	if e != nil {
		return e
	}
	c.SetReadDeadline(time.Time{})
	return p.relay(ctx,c,c,r,in,out)
}

func (p *Proxy) relay(ctx context.Context,c net.Conn,source io.Reader,r route,in,out cipher.Stream) error {
	var e error
	// A failed relay header may be retried safely before any client packet is
	// forwarded. Each retry generates new obfuscation keys. Never replay data.
	var w wire
	var kind string
	var enc, dec cipher.Stream
	var relay []byte
	var done func() bool
	handshakeCtx, cancelHandshake := context.WithTimeout(ctx, 45*time.Second)
	defer cancelHandshake()
	for attempt := 0; attempt < 2; attempt++ {
		relay, enc, dec, e = makeInit(r, nil)
		if e != nil {
			return e
		}
		w, kind, e = p.connect(handshakeCtx, r)
		if e != nil {
			return e
		}
		current := w
		done = context.AfterFunc(ctx, func() { current.close(); c.Close() })
		e = w.send(relay)
		if e == nil {
			break
		}
		if t, ok := w.(*trackedWire); ok && ctx.Err() == nil {
			t.finish(true)
		}
		done()
		w.close()
		if handshakeCtx.Err() != nil {
			return e
		}
	}
	cancelHandshake()
	if e != nil {
		return e
	}
	defer w.close()
	defer done()
	if kind == "wss" {
		p.wss.Add(1)
	} else {
		p.tcp.Add(1)
	}
	type result struct {
		err      error
		upstream bool
	}
	results := make(chan result, 2)
	var delivered atomic.Bool
	go func() {
		reader := source
		if in!=nil {reader=streamReader{source,in}}
		for {
			packet, e := readPacket(reader, r.tag)
			if e != nil {
				results <- result{e, false}
				return
			}
			enc.XORKeyStream(packet, packet)
			if e = w.send(packet); e != nil {
				results <- result{e, true}
				return
			}
			p.up.Add(int64(len(packet)))
		}
	}()
	go func() {
		for {
			b, e := w.recv()
			if e != nil {
				results <- result{e, true}
				return
			}
			dec.XORKeyStream(b, b)
			if out!=nil {out.XORKeyStream(b,b)}
			c.SetWriteDeadline(time.Now().Add(30 * time.Second))
			if e = writeAll(c, b); e != nil {
				results <- result{e, false}
				return
			}
			p.down.Add(int64(len(b)))
			delivered.Store(true)
		}
	}()
	first := <-results
	e = first.err
	if t, ok := w.(*trackedWire); ok && ctx.Err() == nil {
		t.finishWithInterrupt(first.upstream && t.requested() && !delivered.Load(),first.upstream && delivered.Load() && websocket.IsCloseError(e,websocket.CloseAbnormalClosure))
	}
	c.Close()
	w.close()
	<-results
	// Do not replay an MTProto session: the Telegram client reconnects with fresh keys.
	if ctx.Err() == nil && !first.upstream {
		p.clientClosed.Add(1)
		return nil
	}
	if ctx.Err() == nil && first.upstream && delivered.Load() && (websocket.IsCloseError(e, websocket.CloseAbnormalClosure) || (!errors.Is(e, io.EOF) && !errors.Is(e, net.ErrClosed))) {
		p.interrupted.Add(1)
		p.errMu.Lock()
		if t,ok:=w.(*trackedWire);ok {
    p.lastInterrupt=fmt.Sprintf("DC%d (%s, %s): %v",r.dc,t.s.name,time.Since(t.since).Round(time.Second),e)
 } else {p.lastInterrupt = fmt.Sprintf("DC%d: %v", r.dc, e)}
 p.journal.Add("MTProto interruption",p.lastInterrupt)
		p.errMu.Unlock()
		return nil
	}
	if e != nil && !errors.Is(e, io.EOF) && !errors.Is(e, net.ErrClosed) {
		return fmt.Errorf("DC%d %s: %w", r.dc, kind, e)
	}
	return e
}
func writeAll(w io.Writer, b []byte) error {
	for len(b) > 0 {
		n, e := w.Write(b)
		if e != nil {
			return e
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		b = b[n:]
	}
	return nil
}
