package core

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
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
	wsCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	path := "/apiws"
	if r.test {
		path += "_test"
	}
	var last error
	for _, domain := range domains(r) {
		// Optional per-DC pin, then ordinary DNS. TLS validation always uses the Telegram domain.
		targets := []string{""}
		if ip := p.cfg.DCIPs[r.dc]; ip != "" && !r.test {
			targets = []string{ip, ""}
		}
		for _, ip := range targets {
			w, e := dialWS(wsCtx, "wss://"+domain+path, ip)
			if e == nil {
				return w, "wss", nil
			}
			last = e
		}
	}
	if p.cfg.TCPFallback {
		ip := defaultIPs[r.dc]
		if r.test {
			ip = testIPs[r.dc]
		}
		d := net.Dialer{Timeout: 5 * time.Second}
		c, e := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, "443"))
		if e == nil {
			return &tcpWire{c}, "tcp", nil
		}
		last = e
	}
	return nil, "", fmt.Errorf("DC%d upstream unavailable: %w", r.dc, last)
}
func dialWS(ctx context.Context, endpoint, ip string) (*wsWire, error) {
	return dialWSRoots(ctx, endpoint, ip, nil)
}

func dialWSRoots(ctx context.Context, endpoint, ip string, roots *x509.CertPool) (*wsWire, error) {
	d := websocket.Dialer{
		HandshakeTimeout: 7 * time.Second, Subprotocols: []string{"binary"},
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots},
	}
	if ip != "" {
		d.NetDialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, port, e := net.SplitHostPort(addr)
			if e != nil {
				return nil, e
			}
			return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(ip, port))
		}
	}
	c, resp, e := d.DialContext(ctx, endpoint, http.Header{})
	if e != nil {
		if resp != nil && resp.Body != nil {
			resp.Body.Close()
		}
		return nil, e
	}
	c.SetReadLimit(maxPacket + 64)
	w := &wsWire{c: c, done: make(chan struct{})}
	go w.keepalive()
	return w, nil
}

type wsWire struct {
	c    *websocket.Conn
	done chan struct{}
	once sync.Once
}

// Control frames can be written concurrently with the data writer in Gorilla.
func (w *wsWire) keepalive() {
	ticker := time.NewTicker(25 * time.Second)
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
	if t != websocket.BinaryMessage {
		return nil, fmt.Errorf("unexpected WS type %d", t)
	}
	return b, nil
}
func (w *wsWire) close() { w.once.Do(func() { close(w.done); w.c.Close() }) }

type tcpWire struct{ c net.Conn }

func (w *tcpWire) send(b []byte) error {
	w.c.SetWriteDeadline(time.Now().Add(30 * time.Second))
	return writeAll(w.c, b)
}
func (w *tcpWire) recv() ([]byte, error) {
	b := make([]byte, 64<<10)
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
