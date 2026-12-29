package general

import (
	"testing"
	"strings"
	"io"
	"time"
)

func TestAutoRouteStickyAndCooldown(t *testing.T) {
	var r autoRoutes
	now := time.Now()
	if r.pick("a") != "direct" {
		t.Fatal("unexpected initial route")
	}
	r.report("a", "direct", false, now)
	if r.pick("a") != "direct" {
		t.Fatal("rotated after one failure")
	}
	r.report("a", "direct", false, now)
	if r.pick("a") != "records" {
		t.Fatal("did not rotate")
	}
	r.report("a", "direct", false, now)
	r.report("a", "records", false, now)
	r.report("a", "records", false, now)
	if r.pick("a") != "records" {
		t.Fatal("ignored cooldown")
	}
	r.report("a", "records", false, now.Add(16*time.Second))
	if r.pick("a") != "split" {
		t.Fatal("did not try combination")
	}
	r.report("a", "split", true, now.Add(17*time.Second))
	r.report("a", "split", false, now.Add(40*time.Second))
	if r.pick("a") != "split" || r.pick("b") != "direct" {
		t.Fatal("success/host isolation lost")
	}
}

func TestAutoRouteDiagnosticsAndReset(t *testing.T) {
 var r autoRoutes
 now:=time.Now()
 route:=r.pick("example.org")
 r.report("example.org",route,false,now)
 r.report("example.org",route,false,now)
 route=r.pick("example.org")
 r.report("example.org",route,true,now)
 r.measured(route,20*time.Millisecond)
 if s:=r.snapshot(); s.Last!="records" || s.Switches!=1 || s.Successes!=1 || s.Failures!=2 || s.Hosts!=1 || s.Latency!=20 { t.Fatalf("bad diagnostics: %+v",s) }
 r.reset()
 if s:=r.snapshot();s!=(RouteStats{}) { t.Fatalf("reset did not clear: %+v",s) }
}

func TestAutoRouteImmediatePeerEOF(t *testing.T) {
	var r autoRoutes
	for i := 0; i < 2; i++ {
		choice := r.pick("example.org")
		p := &tlsProbe{source: strings.NewReader(""), routes: &r}
		p.begin("example.org", choice)
		if _, err := p.Read(make([]byte, 1)); err != io.EOF { t.Fatal(err) }
		p.finish()
	}
	if got := r.pick("example.org"); got != "records" { t.Fatal(got) }
}
