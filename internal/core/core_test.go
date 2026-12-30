package core

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func testClientInit(t *testing.T, secret []byte, dc int16, tag byte) ([]byte, cipher.Stream, cipher.Stream) {
	t.Helper()
	// Deterministic independent wire construction for the test client.
	raw := make([]byte, 64)
	for i := range raw {
		raw[i] = byte(i + 1)
	}
	for i := 56; i < 60; i++ {
		raw[i] = tag
	}
	binary.LittleEndian.PutUint16(raw[60:], uint16(dc))
	enc := stream(raw, secret, false)
	dec := stream(raw, secret, true)
	encrypted := make([]byte, 64)
	enc.XORKeyStream(encrypted, raw)
	copy(raw[56:], encrypted[56:])
	return raw, enc, dec
}
func TestHandshake(t *testing.T) {
	secret := []byte("0123456789abcdef")
	for _, tc := range []struct {
		dc          int16
		tag         byte
		want        int
		media, test bool
	}{{2, 0xdd, 2, false, false}, {-4, 0xee, 4, true, false}, {-10003, 0xef, 3, true, true}} {
		h, enc, dec := testClientInit(t, secret, tc.dc, tc.tag)
		r, in, out, e := acceptInit(h, secret)
		if e != nil || r.dc != tc.want || r.media != tc.media || r.test != tc.test || r.tag != tc.tag {
			t.Fatalf("route: %+v %v", r, e)
		}
		if _, _, _, e := acceptInit(h, []byte("wrongwrongwrong!")); e == nil {
			t.Fatal("wrong secret accepted")
		}
		data := []byte("example request")
		b := make([]byte, len(data))
		enc.XORKeyStream(b, data)
		in.XORKeyStream(b, b)
		if !bytes.Equal(b, data) {
			t.Fatal("client stream offset")
		}
		out.XORKeyStream(b, data)
		dec.XORKeyStream(b, b)
		if !bytes.Equal(b, data) {
			t.Fatal("response stream offset")
		}
	}
}
func TestPacketBoundaries(t *testing.T) {
	p := []byte{4, 0, 0, 128, 1, 2, 3, 4}
	r := bytes.NewReader(append(append([]byte{}, p...), p...))
	for i := 0; i < 2; i++ {
		b, e := readPacket(r, 0xdd)
		if e != nil || !bytes.Equal(b, p) {
			t.Fatalf("packet %x %v", b, e)
		}
	}
	for _, p := range [][]byte{{1, 1, 2, 3, 4}, {0xff, 1, 0, 0, 1, 2, 3, 4}} {
		b, e := readPacket(bytes.NewReader(p), 0xef)
		if e != nil || !bytes.Equal(b, p) {
			t.Fatalf("abridged %x %v", b, e)
		}
	}
	if _, e := readPacket(bytes.NewReader([]byte{0xff, 0xff, 0xff, 0x7f}), 0xdd); e == nil {
		t.Fatal("oversized packet accepted")
	}
}
func TestWSSBridge(t *testing.T) {
	// Local WSS mock tests the binary message framing, relay init and both CTR directions.
	secret := []byte("0123456789abcdef")
	packets := [][]byte{{4, 0, 0, 0, 1, 2, 3, 4}, {8, 0, 0, 0, 5, 6, 7, 8, 9, 10, 11, 12}}
	response := []byte{4, 0, 0, 0, 8, 7, 6, 5}
	errs := make(chan error, 1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := websocket.Upgrader{Subprotocols: []string{"binary"}}
		c, e := u.Upgrade(w, r, nil)
		if e != nil {
			errs <- e
			return
		}
		defer c.Close()
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, h, e := c.ReadMessage()
		if e != nil {
			errs <- e
			return
		}
		route, dec, enc, e := acceptInit(h, nil)
		if e != nil {
			errs <- e
			return
		}
		if route.dc != 4 || !route.media || route.tag != 0xdd {
			errs <- io.ErrUnexpectedEOF
			return
		}
		for _, want := range packets {
			typ, b, e := c.ReadMessage()
			if e != nil {
				errs <- e
				return
			}
			dec.XORKeyStream(b, b)
			if typ != websocket.BinaryMessage || !bytes.Equal(b, want) {
				errs <- io.ErrUnexpectedEOF
				return
			}
		}
		b := append([]byte{}, response...)
		enc.XORKeyStream(b, b)
		errs <- c.WriteMessage(websocket.BinaryMessage, b)
	}))
	defer server.Close()
	p, e := New(Config{Port: 0, Secret: "30313233343536373839616263646566"})
	if e != nil {
		t.Fatal(e)
	}
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	p.connect = func(ctx context.Context, r route) (wire, string, error) {
		w, e := dialWSRoots(ctx, "wss"+strings.TrimPrefix(server.URL, "https"), "", roots)
		return w, "wss", e
	}
	if e = p.Start(); e != nil {
		t.Fatal(e)
	}
	defer p.Stop()
	c, e := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(p.Status().Port))
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	h, enc, dec := testClientInit(t, secret, -4, 0xdd)
	if e = writeAll(c, h[:20]); e != nil {
		t.Fatal(e)
	}
	if e = writeAll(c, h[20:]); e != nil {
		t.Fatal(e)
	}
	b := append(append([]byte{}, packets[0]...), packets[1]...)
	enc.XORKeyStream(b, b)
	if e = writeAll(c, b[:3]); e != nil {
		t.Fatal(e)
	}
	if e = writeAll(c, b[3:]); e != nil {
		t.Fatal(e)
	}
	received := make([]byte, len(response))
	if _, e = io.ReadFull(c, received); e != nil {
		t.Fatal(e)
	}
	dec.XORKeyStream(received, received)
	if !bytes.Equal(received, response) {
		t.Fatalf("response %x", received)
	}
	if e = <-errs; e != nil {
		t.Fatal(e)
	}
	// The forwarding goroutines update counters after successful writes.
	// Wait for the server to close abnormally and for both forwarding goroutines to exit.
	if _, e = io.ReadAll(c); e != nil {
		t.Fatal(e)
	}
	deadline := time.Now().Add(2 * time.Second)
	for p.Status().Active != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	s := p.Status()
	if s.WSS != 1 || s.Up != 20 || s.Down != int64(len(response)) || s.Interrupted != 1 || s.Errors != 0 {
		t.Fatalf("stats %+v", s)
	}
}
func TestStopRestart(t *testing.T) {
	p, e := New(Config{Port: 0})
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		if e = p.Start(); e != nil {
			t.Fatal(e)
		}
		c, e := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(p.Status().Port))
		if e != nil {
			t.Fatal(e)
		}
		p.Stop()
		if p.Status().Running {
			t.Fatal("still running")
		}
		c.Close()
	}
}

func TestKnownInit(t *testing.T) {
	// Generated independently using OpenSSL AES-256-CTR and Python SHA256.
	h, _ := hex.DecodeString("0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f202122232425262728292a2b2c2d2e2f3031323334353637387240e57900272a44")
	r, _, _, e := acceptInit(h, []byte("0123456789abcdef"))
	if e != nil || r.dc != 4 || !r.media || r.tag != 0xdd {
		t.Fatalf("known vector: %+v %v", r, e)
	}
}

func TestTLSVerification(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected verified connection") }))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	w, e := dialWS(ctx, "wss"+strings.TrimPrefix(server.URL, "https"), "")
	if e == nil {
		w.close()
		t.Fatal("untrusted certificate accepted")
	}
}

type failedHeaderWire struct{}

func (failedHeaderWire) send([]byte) error     { return io.ErrClosedPipe }
func (failedHeaderWire) recv() ([]byte, error) { return nil, io.EOF }
func (failedHeaderWire) close()                {}
func TestTCPBridge(t *testing.T) {
	// Inject a local test TCP endpoint; never contacts Telegram.
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer ln.Close()
	result := make(chan error, 1)
	request := []byte{4, 0, 0, 0, 11, 22, 33, 44}
	go func() {
		c, e := ln.Accept()
		if e != nil {
			result <- e
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(5 * time.Second))
		h := make([]byte, 64)
		if _, e = io.ReadFull(c, h); e != nil {
			result <- e
			return
		}
		r, dec, enc, e := acceptInit(h, nil)
		if e != nil {
			result <- e
			return
		}
		if r.dc != 2 {
			result <- io.ErrUnexpectedEOF
			return
		}
		b := make([]byte, len(request))
		if _, e = io.ReadFull(c, b); e != nil {
			result <- e
			return
		}
		dec.XORKeyStream(b, b)
		if !bytes.Equal(b, request) {
			result <- io.ErrUnexpectedEOF
			return
		}
		enc.XORKeyStream(b, b)
		result <- writeAll(c, b)
	}()
	p, e := New(Config{Port: 0, Secret: "30313233343536373839616263646566", TCPFallback: true})
	if e != nil {
		t.Fatal(e)
	}
	var connectCalls atomic.Int32
	p.connect = func(ctx context.Context, _ route) (wire, string, error) {
		if connectCalls.Add(1) == 1 {
			return failedHeaderWire{}, "tcp", nil
		}
		c, e := (&net.Dialer{}).DialContext(ctx, "tcp", ln.Addr().String())
		if e != nil {
			return nil, "", e
		}
		return &tcpWire{c:c}, "tcp", nil
	}
	if e = p.Start(); e != nil {
		t.Fatal(e)
	}
	defer p.Stop()
	c, e := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p.Status().Port)))
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	h, enc, dec := testClientInit(t, []byte("0123456789abcdef"), 2, 0xdd)
	b := append([]byte{}, request...)
	enc.XORKeyStream(b, b)
	if e = writeAll(c, append(h, b...)); e != nil {
		t.Fatal(e)
	}
	if _, e = io.ReadFull(c, b); e != nil {
		t.Fatal(e)
	}
	dec.XORKeyStream(b, b)
	if !bytes.Equal(b, request) {
		t.Fatalf("bad response %x", b)
	}
	if e = <-result; e != nil {
		t.Fatal(e)
	}
	if connectCalls.Load() != 2 {
		t.Fatal("header retry not attempted")
	}
	if p.Status().TCP != 1 {
		t.Fatal("TCP counter")
	}
}

func TestTwoProxiesSamePort(t *testing.T) {
	a, e := New(Config{})
	if e != nil {
		t.Fatal(e)
	}
	if e = a.Start(); e != nil {
		t.Fatal(e)
	}
	defer a.Stop()
	first := a.Status().Port
	b, e := New(Config{Port: first})
	if e != nil {
		t.Fatal(e)
	}
	if e = b.Start(); e != nil {
		t.Fatal(e)
	}
	defer b.Stop()
	second := b.Status().Port
	if first == second {
		t.Fatal("port collision")
	}
	b.Stop()
	if e = b.Start(); e != nil {
		t.Fatal(e)
	}
	if b.Status().Port != second {
		t.Fatalf("restart port changed: %d", b.Status().Port)
	}
	if !a.Status().Running {
		t.Fatal("first proxy stopped")
	}
}
