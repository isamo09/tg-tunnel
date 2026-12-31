package general

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestRules(t *testing.T) {
	r, e := Normalize(Rules{Groups: []string{"YouTube"}, Custom: []string{"*.example.org", "198.51.100.0/24", "2001:db8::1"}, Technique: "records"})
	if e != nil {
		t.Fatal(e)
	}
	for _, x := range []string{"youtube.com", "a.googlevideo.com", "a.example.org", "198.51.100.2", "2001:db8::1"} {
		if !r.Matches(x) {
			t.Errorf("missing %s", x)
		}
	}
	for _, x := range []string{"notyoutube.com", "youtube.com.other.org", "example.org", "198.51.101.2", "2001:db8::2"} {
		if r.Matches(x) {
			t.Errorf("false match %s", x)
		}
	}
	if _, e = Normalize(Rules{Technique: "records", Custom: []string{"http://example.org"}}); e == nil {
		t.Fatal("invalid rule accepted")
	}
}
func TestTLSRecords(t *testing.T) {
	input := []byte{22, 3, 1, 0, 8, 1, 2, 3, 4, 5, 6, 7, 8}
	var out bytes.Buffer
	n, changed, e := firstTLS(bufio.NewReader(bytes.NewReader(input)), &out, "records")
	if e != nil || !changed || n != len(input) {
		t.Fatal(n, changed, e)
	}
	got := out.Bytes()
	if !bytes.Equal(append(append([]byte{}, got[5:9]...), got[14:]...), input[5:]) {
		t.Fatalf("payload changed: %x", got)
	}
}
func TestTLSProxy(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	defer server.Close()
	addr := server.Listener.Addr().String()
	p, e := New(0, Rules{Technique: "records", Custom: []string{"*.example.org"}})
	if e != nil {
		t.Fatal(e)
	}
	p.dial = func(ctx context.Context, network, target string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	if e = p.Start(); e != nil {
		t.Fatal(e)
	}
	defer p.Stop()
	for _, tc := range []struct {
		host string
		port int
	}{{"a.example.org", p.Status().Port}, {"other.test", p.Status().Port}, {"other.test", p.Status().AppPort}} {
		u, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", tc.port))
		// We intentionally pin the mock server's certificate rather than disable TLS checks.
		// The actual request uses the mock certificate's DNS name and the proxy routes
		// to the mock server through the test-only dialer.
		tr := &http.Transport{Proxy: http.ProxyURL(u), TLSClientConfig: server.Client().Transport.(*http.Transport).TLSClientConfig.Clone(), DisableKeepAlives: true}
		tr.TLSClientConfig.ServerName = server.Certificate().DNSNames[0]
		client := &http.Client{Transport: tr, Timeout: 5 * time.Second}
		resp, e := client.Get("https://" + tc.host + "/")
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(resp.Body)
		resp.Body.Close()
		tr.CloseIdleConnections()
		if e != nil || string(b) != "ok" {
			t.Fatalf("body %s %v", b, e)
		}
	}
	s := p.Status()
	if s.Selected != 2 || s.Direct != 1 || s.Modified != 2 {
		t.Fatalf("wrong stats %+v", s)
	}
	p.Stop()
	if p.Status().Running {
		t.Fatal("still running")
	}
}
func TestPrivateBlocked(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, addr := range []string{"127.0.0.1:80", "169.254.169.254:80", "10.0.0.1:80", "[::1]:80"} {
		c, e := safeDial(ctx, "tcp", addr)
		if e == nil {
			c.Close()
			t.Fatalf("allowed %s", addr)
		}
	}
}

func TestCombinedTLSRecords(t *testing.T) {
	input := []byte{22, 3, 1, 0, 8, 1, 2, 3, 4, 5, 6, 7, 8}
	var out bytes.Buffer
	n, changed, e := firstTLS(bufio.NewReader(bytes.NewReader(input)), &out, "records+split")
	if e != nil || !changed || n != len(input) {
		t.Fatalf("combined %d %v %v", n, changed, e)
	}
	got := out.Bytes()
	if len(got) != len(input)+5 || !bytes.Equal(append(append([]byte{}, got[5:9]...), got[14:]...), input[5:]) {
		t.Fatalf("modified TLS data: %x", got)
	}
}


func TestGoogleSearchOptIn(t *testing.T) {
	if Defaults().Matches("www.google.com") || !Defaults().Matches("t.me") {
		t.Fatal("Google Search must remain direct by default and t.me must be selected")
	}
	r, e := Normalize(Rules{Groups: []string{"Google Search"}, Technique: "auto"})
	if e != nil || !r.Matches("www.google.com") || !r.Matches("google.ru") || r.Matches("notgoogle.com") {
		t.Fatalf("Google Search rules: %+v %v", r, e)
	}
}

func TestPresetAndroidPackages(t *testing.T) {
	r := Defaults()
	for _, pkg := range []string{"org.telegram.messenger", "com.google.android.youtube", "com.discord", "com.whatsapp", "com.github.android"} {
		if !r.MatchesApp(pkg) { t.Errorf("missing %s", pkg) }
	}
	for _, pkg := range []string{"com.google.android.googlequicksearchbox", "com.google.android.youtube.fake", "com.ozon"} {
		if r.MatchesApp(pkg) { t.Errorf("unexpected %s", pkg) }
	}
	r.Groups = []string{"Google Search"}
	if !r.MatchesApp("com.google.android.googlequicksearchbox") || r.MatchesApp("com.google.android.youtube") {
		t.Fatal("disabled groups must not select apps")
	}
}

func TestPreferTCPAndSpeedtest(t *testing.T) {
	r := Defaults()
	if r.PreferTCP || !r.Matches("www.speedtest.net") || !r.MatchesApp("org.zwanoo.android.speedtest") {
		t.Fatal("unexpected default rules")
	}
	r.PreferTCP = true
	p,e := New(0,r)
	if e != nil || !p.PreferTCP() || !p.Status().Rules.PreferTCP { t.Fatalf("prefer TCP not preserved: %v",e) }
	r.PreferTCP = false
	if e = p.SetRules(r); e != nil || p.PreferTCP() { t.Fatalf("could not restore UDP: %v",e) }
}

func TestAllTrafficAndExpandedCatalog(t *testing.T) {
 r,e:=Normalize(Rules{Groups:[]string{"Медуза","RuTracker"},Technique:"auto",AllTraffic:true})
 if e!=nil||!r.AllTraffic||!r.Matches("example.org")||!r.Matches("203.0.113.1")||r.Matches("") {t.Fatalf("all-traffic rules: %+v %v",r,e)}
 r.AllTraffic=false
 if r.Matches("example.org")||!r.Matches("www.meduza.io")||!r.Matches("rutracker.org")||r.Matches("notrutracker.org") {t.Fatal("selected service rules not restored")}
 if Defaults().Matches("meduza.io")||!Defaults().Matches("yt3.ggpht.com"){t.Fatal("unexpected catalog defaults")}
}
