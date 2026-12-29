package general

import (
	"crypto/tls"
	"io"
	"net"
	"testing"
	"time"
)

func TestServerName(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	go tls.Client(a, &tls.Config{ServerName: "github.com"}).Handshake()
	b.SetReadDeadline(time.Now().Add(time.Second))
	h := make([]byte, 5)
	if _, e := io.ReadFull(b, h); e != nil {
		t.Fatal(e)
	}
	n := int(h[3])<<8 | int(h[4])
	p := make([]byte, n)
	if _, e := io.ReadFull(b, p); e != nil {
		t.Fatal(e)
	}
	if name := serverName(append(h, p...)); name != "github.com" {
		t.Fatal(name)
	}
}
func TestTunnelTCPDirect(t *testing.T) {
	p, e := New(0, Defaults())
	if e != nil {
		t.Fatal(e)
	}
	if e = p.Start(); e != nil {
		t.Fatal(e)
	}
	defer p.Stop()
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	go func() {
		c, e := l.Accept()
		if e == nil {
			defer c.Close()
			b := make([]byte, 5)
			io.ReadFull(c, b)
			c.Write(b)
		}
	}()
	a, b := net.Pipe()
	defer a.Close()
	go p.ForwardTCP(b, l.Addr().String(), false)
	a.SetDeadline(time.Now().Add(2 * time.Second))
	if _, e = a.Write([]byte("hello")); e != nil {
		t.Fatal(e)
	}
	buf := make([]byte, 5)
	if _, e = io.ReadFull(a, buf); e != nil || string(buf) != "hello" {
		t.Fatalf("%q %v", buf, e)
	}
}
