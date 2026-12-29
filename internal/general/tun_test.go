package general

import (
	"crypto/tls"
	"context"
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

func TestTunnelUDPDirect(t *testing.T) {
	p, e := New(0, Defaults())
	if e != nil {
		t.Fatal(e)
	}
	if e = p.Start(); e != nil {
		t.Fatal(e)
	}
	defer p.Stop()
	u, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	defer u.Close()
	go func() {
		b := make([]byte, 128)
		n, a, e := u.ReadFromUDP(b)
		if e == nil {
			_, _ = u.WriteToUDP(b[:n], a)
		}
	}()
	a, b := net.Pipe()
	defer a.Close()
	go p.ForwardUDP(b, u.LocalAddr().String())
	a.SetDeadline(time.Now().Add(2 * time.Second))
	if _, e = a.Write([]byte("dns-test")); e != nil {
		t.Fatal(e)
	}
	data := make([]byte, 8)
	if _, e = io.ReadFull(a, data); e != nil || string(data) != "dns-test" {
		t.Fatalf("UDP echo: %q %v", data, e)
	}
}

// A short non-TLS request must not be held waiting for a TLS header.
func TestTunnelShortDirectRequest(t *testing.T) {
 p, e := New(0, Defaults())
 if e != nil { t.Fatal(e) }
 if e = p.Start(); e != nil { t.Fatal(e) }
 defer p.Stop()
 l, e := net.Listen("tcp", "127.0.0.1:0")
 if e != nil { t.Fatal(e) }
 defer l.Close()
 go func() {
  c, e := l.Accept()
  if e != nil { return }
  defer c.Close()
  b := make([]byte, 1)
  if _, e = io.ReadFull(c,b); e==nil { _,_ = c.Write(b) }
 }()
 a,b:=net.Pipe()
 defer a.Close()
 go p.ForwardTCP(b,l.Addr().String(),false)
 a.SetDeadline(time.Now().Add(650*time.Millisecond))
 if _,e=a.Write([]byte("x"));e!=nil { t.Fatal(e) }
 data:=make([]byte,1)
 if _,e=io.ReadFull(a,data);e!=nil || string(data)!="x" { t.Fatalf("direct short request: %q %v",data,e) }
 if st:=p.Status();st.Direct!=1 || st.Modified!=0 { t.Fatalf("unexpected direct stats: %+v",st) }
}


// UDP/443 is deliberately forwarded unchanged; it must not inflate TLS stats.
func TestTunnelUDP443Diagnostic(t *testing.T) {
	p, e := New(0, Defaults())
	if e != nil { t.Fatal(e) }
	if e = p.Start(); e != nil { t.Fatal(e) }
	defer p.Stop()
	remote, echo := net.Pipe()
	defer echo.Close()
	p.SetTunnelDialer(func(context.Context, string, string) (net.Conn, error) { return remote, nil })
	go func() {
		b := make([]byte, 4)
		if _, e := io.ReadFull(echo, b); e == nil { _, _ = echo.Write(b) }
	}()
	a, b := net.Pipe()
	defer a.Close()
	go p.ForwardUDP(b, "192.0.2.1:443")
	a.SetDeadline(time.Now().Add(2*time.Second))
	if _, e = a.Write([]byte("test")); e != nil { t.Fatal(e) }
	got := make([]byte,4)
	if _, e = io.ReadFull(a,got); e != nil || string(got)!="test" { t.Fatalf("UDP echo: %q %v",got,e) }
	st := p.Status()
	if st.UDP443 != 1 || st.UDP443Replies != 1 || st.Direct != 1 || st.Modified != 0 || st.TLSNames != 0 { t.Fatalf("unexpected stats: %+v",st) }
}
