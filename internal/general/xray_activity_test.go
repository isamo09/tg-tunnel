package general

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/isamo09/tg-tunnel/internal/core"
)

func TestXrayActivity(t *testing.T) {
	x := &xRouter{}
	if x.status().State != "off" {
		t.Fatal(x.status())
	}
	x.cfg.Keys = []string{"secret"}
	x.traffic = &xTraffic{}
	if x.status().State != "idle" {
		t.Fatal(x.status())
	}
	a, b := net.Pipe()
	defer b.Close()
	a.SetDeadline(time.Now().Add(time.Second))
	c := x.traffic.track(context.Background(), a)
	defer c.Close()
	if x.status().State != "waiting" {
		t.Fatal(x.status())
	}
	go func() { var buf [3]byte; b.Read(buf[:]); b.Write(buf[:]) }()
	if _, e := c.Write([]byte("abc")); e != nil {
		t.Fatal(e)
	}
	if x.status().State != "waiting" {
		t.Fatal("write marked connected")
	}
	if _, e := c.Read(make([]byte, 3)); e != nil {
		t.Fatal(e)
	}
	if s := x.status(); s.State != "connected" || s.Answered != 1 || s.Down != 3 || s.Up != 3 {
		t.Fatal(s)
	}
	c.Close()
	c.Close()
	if s := x.status(); s.State != "idle" || s.Active != 0 || s.Answered != 0 {
		t.Fatal(s)
	}
	x.close()
	if s := x.status(); s.Down != 0 || s.Up != 0 {
		t.Fatal(s)
	}
}

func TestXrayNoReply(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		x := &xRouter{cfg: xSettings{Keys: []string{"test"}}, traffic: &xTraffic{}}
		ctx, cancel := context.WithCancel(context.Background())
		a, b := net.Pipe()
		a.SetDeadline(time.Now().Add(time.Second))
		c := x.traffic.track(ctx, a)
		go func() { b.Read(make([]byte, 1)); b.Close() }()
		c.Write([]byte{1})
		if cancelled {
			cancel()
		}
		c.Read(make([]byte, 1))
		c.Close()
		cancel()
		if (x.status().State == "failed") == cancelled || xrayUnanswered(c) == cancelled {
			t.Fatal(x.status())
		}
	}
}

func TestXrayTelegramEndpoints(t *testing.T) {
	for _, ip := range []string{"149.154.167.255", "149.154.175.211", "149.154.162.123", "91.108.56.128", "149.154.167.50"} {
		if !core.TelegramEndpoint(ip+":443") || core.TelegramEndpoint(ip+":2121") {
			t.Fatal(ip)
		}
	}
	for _, addr := range []string{"10.8.1.18:443", "149.154.176.1:443", "91.108.60.1:443", "example.org:443"} {
		if core.TelegramEndpoint(addr) {
			t.Fatal(addr)
		}
	}
}

// A Telegram connection with no TLS hostname must reach the selected
// outbound unchanged. Keep it open until the UI counters are sampled.
func TestXrayTelegramLive(t *testing.T) {
	const dst = "149.154.167.255:443"
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != dst {
			t.Errorf("unexpected destination %q", r.Host)
			return
		}
		c, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(5 * time.Second))
		io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
		data := make([]byte, 4)
		if _, err = io.ReadFull(rw, data); err != nil || string(data) != "test" {
			t.Error("wrong request", err)
			return
		}
		c.Write([]byte("ok"))
		<-release
	}))
	defer upstream.Close()
	defer close(release)
	p, err := New(0, Rules{XrayGroups: []string{"Telegram"}, Technique: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.ConfigureXray(context.Background(), XRequest{Action: "key", Value: upstream.URL}); err != nil {
		t.Fatal(err)
	}
	p.SetTunnelDialer(func(context.Context, string, string) (net.Conn, error) { return nil, io.EOF })
	if err = p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	a, b := net.Pipe()
	defer a.Close()
	a.SetDeadline(time.Now().Add(5 * time.Second))
	go p.ForwardTCP(b, dst, false)
	if _, err = a.Write([]byte("test")); err != nil {
		t.Fatal(err)
	}
	if _, err = io.ReadFull(a, make([]byte, 2)); err != nil {
		t.Fatal(err)
	}
	if s := p.Status().Xray; s.State != "connected" || s.Answered != 1 || s.Down != 2 || s.Up != 4 {
		t.Fatal(s)
	}
}
