package panel

import (
	"encoding/json"
	"github.com/isamo09/tg-tunnel/internal/core"
	"github.com/isamo09/tg-tunnel/internal/modes"
	"net/http"
	"net/url"
	"strconv"
	"strings"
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

func TestGeneralModeAPI(t *testing.T) {
	p, e := core.New(core.Config{})
	if e != nil {
		t.Fatal(e)
	}
	m, e := modes.New(p, "", "")
	if e != nil {
		t.Fatal(e)
	}
	defer m.Stop()
	w, e := NewModes(m, 0, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer w.Close()
	call := func(path, body string, auth bool, want int) {
		req, e := http.NewRequest("POST", w.URL+path, strings.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		if auth {
			req.Header.Set("X-Tunnel-Control", "1")
		}
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s: %d want %d", path, resp.StatusCode, want)
		}
	}
	call("api/mode?mode=general", "", false, 403)
	call("api/mode?mode=general", "", true, 200)
	if m.Status().General.Running {
		t.Fatal("general started on selection")
	}
	call("api/start", "", true, 200)
	call("api/general", `{"groups":["YouTube"],"custom":["*.example.org"],"technique":"records"}`, true, 200)
	call("api/general", `{"groups":[],"custom":["http://not-a-rule"],"technique":"records"}`, true, 400)
	call("api/strategy?action=select&mode=IPv4", "", true, 400)
 call("api/strategy?action=select&mode=direct&profile=telegram", "", true, 409)
 call("api/strategy?action=select&mode=split&profile=general", "", false, 403)
 call("api/strategy?action=select&mode=split&profile=general", "", true, 200)
 if rules:=m.Status().General.Rules; rules.Technique!="split" || len(rules.Custom)!=1 || rules.Custom[0]!="*.example.org" { t.Fatalf("route changed rules: %+v",rules) }
 call("api/strategy?action=reset&profile=general", "", true, 200)
	call("api/keep-general?enabled=false", "", true, 200)
	call("api/mode?mode=telegram", "", true, 200)
	if p.Status().Running || m.Status().General.Running {
		t.Fatal("wrong lifecycle")
	}
}
