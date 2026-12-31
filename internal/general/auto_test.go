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
	r.report("a", "records", false, now.Add(3*time.Second))
	if r.pick("a") != "split" {
		t.Fatal("did not try combination")
	}
	r.report("a", "split", true, now.Add(4*time.Second))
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

func TestTLSProbeLeaseAndCooldown(t *testing.T) {
	var a autoRoutes
	now:=time.Now()
	a.pick("youtube.example")
	token:=a.claimProbe("youtube.example",now)
	if token==0 {t.Fatal("first flow denied")}
	for i:=0;i<100;i++{
		if a.claimProbe("youtube.example",now)!=0 {t.Fatal("duplicate concurrent probe")}
	}
	a.pick("other.example")
	if a.claimProbe("other.example",now)==0 {t.Fatal("other host blocked")}
	a.finishProbe("youtube.example",token,true,now)
	if a.claimProbe("youtube.example",now.Add(time.Second))!=0 {t.Fatal("cooldown ignored")}
	token2:=a.claimProbe("youtube.example",now.Add(3*time.Second))
	if token2==0||token2==token {t.Fatal("new probe not granted")}
	a.finishProbe("youtube.example",token,true,now)
	if a.claimProbe("youtube.example",now.Add(4*time.Second))!=0 {t.Fatal("stale lease released active probe")}
	a.finishProbe("youtube.example",token2,false,now.Add(4*time.Second))
	if a.claimProbe("youtube.example",now.Add(4*time.Second))==0 {t.Fatal("success should not impose cooldown")}
}

func TestTLSProbeGlobalLimit(t *testing.T) {
	var a autoRoutes
	now:=time.Now()
	for i:=0;i<13;i++ {
		host:=string(rune('a'+i))
		a.pick(host)
		token:=a.claimProbe(host,now)
		if (i<12)!=(token!=0) {t.Fatalf("unexpected probe %d: %d",i,token)}
	}
}

func TestRepeatedFailedTLSProbeBackoff(t *testing.T) {
	var a autoRoutes
	now:=time.Now()
	a.pick("test.example")
	for i,seconds:=range []int{2,4,8,16,16}{
		token:=a.claimProbe("test.example",now)
		if token==0{t.Fatalf("probe %d not granted",i)}
		a.finishProbe("test.example",token,true,now)
		if a.claimProbe("test.example",now.Add(time.Duration(seconds-1)*time.Second))!=0{t.Fatalf("probe %d repeated too soon",i)}
		now=now.Add(time.Duration(seconds)*time.Second)
	}
	token:=a.claimProbe("test.example",now)
	if token==0 {t.Fatal("probe not granted after max backoff")}
	a.finishProbe("test.example",token,false,now)
	if a.claimProbe("test.example",now)==0 {t.Fatal("confirmed success did not reset cooldown")}
}

func TestConfirmedRouteRetainsCooldown(t *testing.T) {
 var a autoRoutes
 now:=time.Now()
 a.pick("test.example")
 a.report("test.example","direct",false,now)
 a.report("test.example","direct",false,now)
 a.report("test.example","records",true,now.Add(time.Second))
 a.report("test.example","records",false,now.Add(3*time.Second))
 a.report("test.example","records",false,now.Add(4*time.Second))
 if got:=a.pick("test.example");got!="records" {t.Fatal("confirmed route changed too soon",got)}
 a.report("test.example","records",false,now.Add(16*time.Second))
 if got:=a.pick("test.example");got!="split" {t.Fatal("confirmed route did not recover",got)}
}

func TestFailedPairAdvancesUnconfirmedRoute(t *testing.T) {
 var a autoRoutes
 now:=time.Now()
 a.pick("example.org")
 a.failedPair("example.org","direct","records",now)
 if got:=a.pick("example.org");got!="split"{t.Fatal("failed pair repeated",got)}
 a.report("example.org","split",true,now.Add(time.Second))
 a.failedPair("example.org","split","records+split",now.Add(20*time.Second))
 if got:=a.pick("example.org");got!="split"{t.Fatal("confirmed route incorrectly abandoned",got)}
}

func TestConcurrentRequestsLearnAndPreserveBackoff(t *testing.T) {
	var a autoRoutes
	now := time.Now()
	host := "video.example"
	first := a.pick(host)
	for i := 0; i < 2; i++ {
		token := a.claimProbe(host, now)
		if token == 0 { t.Fatal("probe denied") }
		a.failedPair(host, first, nextTechnique(first), now)
		a.finishProbe(host, token, true, now)
		now = now.Add(3*time.Second)
		first = a.pick(host)
	}
	if a.claimProbe(host, now) != 0 { t.Fatal("rotation erased backoff") }
	other := a.concurrentChoice(host, first)
	if other == first { t.Fatal("repeated failing technique") }
	a.report(host, other, true, now)
	a.report(host, first, true, now)
	if a.pick(host) != other || a.concurrentChoice(host, other) != other {
		t.Fatal("late response displaced confirmed winner")
	}
}
