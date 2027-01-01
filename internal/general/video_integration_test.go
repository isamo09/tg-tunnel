package general

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Capture a real ClientHello without contacting a public server.
func videoHello(t *testing.T, host string) []byte {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	go tls.Client(a, &tls.Config{ServerName: host}).Handshake()
	b.SetDeadline(time.Now().Add(3 * time.Second))
	header := make([]byte, 5)
	if _, err := io.ReadFull(b, header); err != nil {
		t.Fatal(err)
	}
	body := make([]byte, binary.BigEndian.Uint16(header[3:]))
	if _, err := io.ReadFull(b, body); err != nil {
		t.Fatal(err)
	}
	return append(header, body...)
}

func TestVideoFirstRecord(t *testing.T) {
	p, err := New(0, Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	hello := videoHello(t, "www.youtube.com")
	up, server := net.Pipe()
	defer server.Close()
	p.SetTunnelDialer(func(context.Context, string, string) (net.Conn, error) { return up, nil })
	a, b := net.Pipe()
	defer a.Close()
	go p.ForwardTCP(b, "142.251.157.4:443", false)
	go a.Write(hello)
	server.SetDeadline(time.Now().Add(2 * time.Second))
	first := make([]byte, 5)
	if _, err := io.ReadFull(server, first); err != nil {
		t.Fatal(err)
	}
	if int(binary.BigEndian.Uint16(first[3:])) >= len(hello)-5 {
		t.Fatal("first attempt still sends entire ClientHello")
	}
}

func TestVideoXrayTunnel(t *testing.T) {
	const name = "youtubei.googleapis.com"
	hello := videoHello(t, name)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != name+":443" {
			t.Errorf("unexpected destination %q", r.Host)
			return
		}
		c, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(4 * time.Second))
		fmt.Fprint(c, "HTTP/1.1 200 OK\r\n\r\n")
		data := make([]byte, len(hello))
		if _, err = io.ReadFull(rw, data); err != nil || string(data) != string(hello) {
			t.Error("wrong handshake", err)
			return
		}
		c.Write([]byte{22, 3, 3})
	}))
	defer upstream.Close()
	rules := Defaults()
	rules.XrayGroups = []string{"YouTube"}
	p, err := New(0, rules)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.ConfigureXray(context.Background(), XRequest{Action: "key", Value: upstream.URL}); err != nil {
		t.Fatal(err)
	}
	if err = p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	p.SetTunnelDialer(func(context.Context, string, string) (net.Conn, error) {
		return nil, fmt.Errorf("local path unavailable")
	})
	for _, route := range []int{p.AppRoute("com.google.android.youtube"), 0} {
		a, b := net.Pipe()
		a.SetDeadline(time.Now().Add(4 * time.Second))
		go p.ForwardApp(b, "172.217.118.4:443", "tcp", route)
		go a.Write(hello)
		if v, err := bufio.NewReader(a).ReadByte(); err != nil || v != 22 {
			t.Fatalf("route %d: %v %s", route, err, p.ErrorJournal())
		}
		a.Close()
	}
	if !strings.Contains(p.ErrorJournal(), "Xray TCP 2") {
		t.Fatal(p.ErrorJournal())
	}
}

func TestVideoSavedRouteOverridesLegacyProfile(t *testing.T) {
	path := t.TempDir() + "/settings"
	old, err := New(0, Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if err = old.LoadXray(path); err != nil {
		t.Fatal(err)
	}
	if _, err = old.ConfigureXray(context.Background(), XRequest{Action: "key", Value: "socks5://vpn.example.org:1080"}); err != nil {
		t.Fatal(err)
	}
	for _, groups := range [][]string{{"YouTube"}, {}} {
		rules := Defaults()
		rules.XrayGroups = groups
		p, err := New(0, rules)
		if err != nil {
			t.Fatal(err)
		}
		if err = p.LoadXray(path); err != nil {
			t.Fatal(err)
		}
		want := len(groups) > 0
		if !p.XrayConfigured() || p.xray.matches("youtubei.googleapis.com") != want || (p.AppRoute("com.google.android.youtube") == 2) != want || p.xray.matches("chatgpt.com") {
			t.Fatalf("restored wrong routes for %v", groups)
		}
	}
}
