package core

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"fmt"
	"github.com/isamo09/tg-tunnel/internal/netpath"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var defaultIPs = map[int]string{1: "149.154.175.50", 2: "149.154.167.51", 3: "149.154.175.100", 4: "149.154.167.91", 5: "149.154.171.5", 203: "91.105.192.100"}
var testIPs = map[int]string{1: "149.154.175.10", 2: "149.154.167.40", 3: "149.154.175.117"}

func domains(r route) []string {
	dc := r.dc
	if dc == 203 {
		dc = 2
	}
	h := fmt.Sprintf("kws%d.web.telegram.org", dc)
	if r.media {
		return []string{fmt.Sprintf("kws%d-1.web.telegram.org", dc), h}
	}
	return []string{h}
}
func (p *Proxy) dial(ctx context.Context, r route) (wire, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	path := "/apiws"
	if r.test {
		path += "_test"
	}
	now:=time.Now()
 choices := p.selectRoute.eligible(r,p.selectRoute.ordered(r,p.strategies(r),now),now)
	type outcome struct {
		w       wire
		kind    string
		s       strategy
		started time.Time
		err     error
	}
	results := make(chan outcome, len(choices))
	next, active := 0, 0
	launch := func() {
		s := choices[next]
		next++
		active++
		go func() {
			attempt, done := context.WithTimeout(ctx, 5*time.Second)
			defer done()
			started := time.Now()
			var w wire
			var e error
			kind := "wss"
			if s.tcp {
				kind = "tcp"
				var c net.Conn
				c, e = netpath.Dialer().DialContext(attempt, "tcp", net.JoinHostPort(s.ip, "443"))
				if e == nil {
					w = &tcpWire{c:c}
				}
			} else {
				var ws *wsWire
				ws, e = dialWSStrategy(attempt, "wss://"+s.domain+path, s, nil)
				if e == nil {
					w = ws
				}
			}
			results <- outcome{w, kind, s, started, e}
		}()
	}
	cleanup := func(n int) {
		cancel()
		go func() {
			for i := 0; i < n; i++ {
				res := <-results
				if res.w != nil {
					res.w.close()
				}
			}
		}()
	}
	if len(choices) == 0 {
		return nil, "", fmt.Errorf("DC%d: selected route %s is unavailable", r.dc, p.RouteMode())
	}
	sticky := p.selectRoute.sticky(r, choices[0], time.Now())
	launch()
	firstStarted:=time.Now()
	hedge:=1200*time.Millisecond
	stickyGrace:=2400*time.Millisecond
	if r.media {hedge=600*time.Millisecond;stickyGrace=1200*time.Millisecond}
	timer := time.NewTicker(hedge)
	defer timer.Stop()
	var last error
	for active > 0 {
		select {
		case <-ctx.Done():
			cleanup(active)
			return nil, "", fmt.Errorf("DC%d upstream unavailable: %w", r.dc, ctx.Err())
		case <-timer.C:
			if (!sticky || time.Since(firstStarted)>=stickyGrace) && active < 2 && next < len(choices) {
				launch()
			}
		case res := <-results:
			active--
			if res.err == nil && res.w != nil {
				cleanup(active)
				p.selectRoute.chosen(r, res.s)
				return &trackedWire{wire: res.w, a: &p.selectRoute, r: r, s: res.s, since: res.started}, res.kind, nil
			}
			sticky = false
			last = res.err
			if ctx.Err() == nil {
				p.selectRoute.observe(r, res.s, time.Now(), 0, 0, true)
			}
			if next < len(choices) && active < 2 {
				launch()
			}
		}
	}
	return nil, "", fmt.Errorf("DC%d upstream unavailable: %w", r.dc, last)
}
func dialWS(ctx context.Context, endpoint, ip string) (*wsWire, error) {
	return dialWSRoots(ctx, endpoint, ip, nil)
}

func dialWSRoots(ctx context.Context, endpoint, ip string, roots *x509.CertPool) (*wsWire, error) {
	return dialWSStrategy(ctx, endpoint, strategy{ip: ip, network: "tcp"}, roots)
}
var wsWritePool sync.Pool

func dialWSStrategy(ctx context.Context, endpoint string, s strategy, roots *x509.CertPool) (*wsWire, error) {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	if s.tls12 {
		tlsCfg.MaxVersion = tls.VersionTLS12
	}
	if s.tls13 {
		tlsCfg.MinVersion = tls.VersionTLS13
	}
	d := websocket.Dialer{ReadBufferSize:16<<10, WriteBufferSize:16<<10, WriteBufferPool:&wsWritePool, HandshakeTimeout: 5 * time.Second, Subprotocols: []string{"binary"}, TLSClientConfig: tlsCfg}
	d.NetDialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if s.ip != "" {
			_, port, e := net.SplitHostPort(addr)
			if e != nil {
				return nil, e
			}
			addr = net.JoinHostPort(s.ip, port)
		}
		if s.network != "" {
			network = s.network
		}
		c, e := netpath.Dialer().DialContext(ctx, network, addr)
		if e != nil {
			return nil, e
		}
		if s.split {
			return &splitHelloConn{Conn: c}, nil
		}
		if s.recordSplit {
			return &recordHelloConn{Conn: c}, nil
		}
		return c, nil
	}

	c, resp, e := d.DialContext(ctx, endpoint, http.Header{})
	if e != nil {
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		return nil, e
	}
	c.SetReadLimit(maxPacket + 64)
	// Some Telegram endpoints do not respond to control pings. Only enforce a
	// read timeout once a pong has actually been observed.
	w := &wsWire{c: c, done: make(chan struct{})}
	c.SetPongHandler(func(string) error { w.pongSeen = true; return c.SetReadDeadline(time.Now().Add(150 * time.Second)) })
	go w.keepalive()
	return w, nil
}

type wsWire struct {
	c        *websocket.Conn
	done     chan struct{}
	once     sync.Once
	pongSeen bool
}

// Control frames can be written concurrently with the data writer in Gorilla.
func (w *wsWire) keepalive() {
	ticker := time.NewTicker(45 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-w.done:
			return
		case <-ticker.C:
			if e := w.c.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); e != nil {
				w.close()
				return
			}
		}
	}
}

func (w *wsWire) send(b []byte) error {
	w.c.SetWriteDeadline(time.Now().Add(30 * time.Second))
	return w.c.WriteMessage(websocket.BinaryMessage, b)
}
func (w *wsWire) recv() ([]byte, error) {
	t, b, e := w.c.ReadMessage()
	if e != nil {
		if websocket.IsCloseError(e, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
			return nil, io.EOF
		}
		return nil, e
	}
	if w.pongSeen {
		_ = w.c.SetReadDeadline(time.Now().Add(150 * time.Second))
	}
	if t != websocket.BinaryMessage {
		return nil, fmt.Errorf("unexpected WS type %d", t)
	}
	return b, nil
}
func (w *wsWire) close() { w.once.Do(func() { close(w.done); w.c.Close() }) }

type tcpWire struct{ c net.Conn; recvBuf []byte }

func (w *tcpWire) send(b []byte) error {
	w.c.SetWriteDeadline(time.Now().Add(30 * time.Second))
	return writeAll(w.c, b)
}
func (w *tcpWire) recv() ([]byte, error) {
	if w.recvBuf==nil{w.recvBuf=make([]byte,64<<10)}
 b:=w.recvBuf
	n, e := w.c.Read(b)
	if n > 0 {
		return b[:n], nil
	}
	if e == nil {
		e = io.ErrNoProgress
	}
	return nil, e
}
func (w *tcpWire) close() { w.c.Close() }

// Split just the initial TLS record write. This is a best-effort TCP write
// boundary (not a guarantee of packet fragmentation); TLS content is unchanged.
type splitHelloConn struct {
	net.Conn
	once sync.Once
}

func (c *splitHelloConn) Write(b []byte) (int, error) {
	split := false
	c.once.Do(func() { split = len(b) > 8 && b[0] == 22 })
	if !split {
		return c.Conn.Write(b)
	}
	n, e := c.Conn.Write(b[:5])
	if e != nil {
		return n, e
	}
	if n != 5 {
		return n, io.ErrShortWrite
	}
	n2, e := c.Conn.Write(b[5:])
	return n + n2, e
}

// Fragment the initial unencrypted TLS handshake record into valid records.
// The ClientHello handshake bytes, hostname and TLS certificate verification
// are unchanged. This is not a forged packet or certificate.
type recordHelloConn struct {
	net.Conn
	once sync.Once
}

func (c *recordHelloConn) Write(b []byte) (int, error) {
	split := false
	c.once.Do(func() { split = len(b) > 10 && b[0] == 22 })
	if !split {
		return c.Conn.Write(b)
	}
	size := int(binary.BigEndian.Uint16(b[3:5]))
	if size < 4 || size+5 > len(b) {
		return c.Conn.Write(b)
	}
	// Split only plaintext handshake, before the first encrypted TLS record.
	cut := size / 2
	first := append([]byte(nil), b[:5]...)
	binary.BigEndian.PutUint16(first[3:5], uint16(cut))
	first = append(first, b[5:5+cut]...)
	second := append([]byte(nil), b[:5]...)
	binary.BigEndian.PutUint16(second[3:5], uint16(size-cut))
	second = append(second, b[5+cut:]...)
	if e := writeAll(c.Conn, first); e != nil {
		return 0, e
	}
	if e := writeAll(c.Conn, second); e != nil {
		return 0, e
	}
	return len(b), nil
}
