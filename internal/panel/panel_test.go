package panel

import (
	"encoding/json"
	"github.com/isamo09/tg-tunnel/internal/core"
	"net/http"
	"net/url"
	"strconv"
	"testing"
)

func TestPanel(t *testing.T) {
	p, e := core.New(core.Config{})
	if e != nil {
		t.Fatal(e)
	}
	defer p.Stop()
	w, e := New(p, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	r, e := http.Get(w.URL)
	if e != nil || r.StatusCode != 200 {
		t.Fatalf("index %v %v", r, e)
	}
	r.Body.Close()
	call := func(method, path, origin string, allow bool, status int) {
		req, e := http.NewRequest(method, w.URL+path, nil)
		if e != nil {
			t.Fatal(e)
		}
		if allow {
			req.Header.Set("X-Tunnel-Control", "1")
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		if res.StatusCode != status {
			t.Fatalf("%s %d", path, res.StatusCode)
		}
		if status == 200 && path == "api/status" {
			var s core.Stats
			if e = json.NewDecoder(res.Body).Decode(&s); e != nil || !s.Running || s.Link == "" {
				t.Fatalf("%+v %v", s, e)
			}
		}
	}
	call("GET", "icon.svg", "", false, 200)
	call("GET", "api/version", "", false, 200)
	call("GET", "api/update", "", true, 405)
	call("POST", "api/update", "", false, 403)
	call("POST", "api/start", "", false, 403)
	call("POST", "api/start", "https://example.com", true, 403)
	call("GET", "api/start", "", true, 405)
	call("POST", "api/start", "", true, 200)
	call("GET", "api/status", "", false, 200)
	call("GET", "api/strategy?action=reset", "", true, 405)
	call("POST", "api/strategy?action=tcp&enabled=true", "", false, 403)
	call("POST", "api/strategy?action=tcp&enabled=true", "https://example.com", true, 403)
	call("POST", "api/strategy?action=tcp&enabled=true", "", true, 200)
	if !p.Status().Fallback {
		t.Fatal("fallback not enabled")
	}
	call("POST", "api/strategy?action=reset", "", true, 200)
	call("POST", "api/strategy?action=select&mode=IPv4", "", false, 403)
	call("POST", "api/strategy?action=select&mode=IPv4", "", true, 200)
	if p.Status().RouteMode != "IPv4" {
		t.Fatal("route mode not selected")
	}
	call("POST", "api/strategy?action=select&mode=bad", "", true, 400)
	call("POST", "api/stop", "", true, 200)
	if p.Status().Running {
		t.Fatal("still running")
	}
}

func TestTwoPanelsSamePort(t *testing.T) {
	p, e := core.New(core.Config{})
	if e != nil {
		t.Fatal(e)
	}
	first, e := New(p, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer first.Close()
	u, e := url.Parse(first.URL)
	if e != nil {
		t.Fatal(e)
	}
	port, e := strconv.Atoi(u.Port())
	if e != nil {
		t.Fatal(e)
	}
	second, e := New(p, port)
	if e != nil {
		t.Fatal(e)
	}
	defer second.Close()
	u2, e := url.Parse(second.URL)
	if e != nil {
		t.Fatal(e)
	}
	if u.Port() == u2.Port() {
		t.Fatal("panel collision")
	}
	for _, addr := range []string{first.URL, second.URL} {
		r, e := http.Get(addr)
		if e != nil {
			t.Fatal(e)
		}
		r.Body.Close()
		if r.StatusCode != 200 {
			t.Fatal(r.StatusCode)
		}
	}
}
