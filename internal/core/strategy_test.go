package core

import (
	"bytes"
	"context"
	"crypto/x509"
	"github.com/gorilla/websocket"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStrategySelection(t *testing.T) {
	a := selector{}
	r := route{dc: 2}
	now := time.Now()
	s := []strategy{{name: "a"}, {name: "b"}, {name: "c"}}
	a.observe(r, s[0], now, 100*time.Millisecond, 200000, true)
	a.observe(r, s[1], now, 300*time.Millisecond, 100000, false)
	a.observe(r, s[2], now, 100*time.Millisecond, 2000000, false)
	if got := a.ordered(r, s, now)[0].name; got != "b" {
		t.Fatalf("expected stable b: %s", got)
	}
	a.observe(r, s[1], now, 0, 0, true)
	if got := a.ordered(r, s, now)[0].name; got != "c" {
		t.Fatalf("expected fallback c: %s", got)
	}
	if got := a.ordered(route{dc: 3}, s, now)[0].name; got != "a" {
		t.Fatalf("DC isolation: %s", got)
	}
	a.reset()
	a.observe(r, s[0], now, 100*time.Millisecond, 200000, false)
	for i := 0; i < 5; i++ {
		if a.ordered(r, s, now)[0].name != "a" {
			t.Fatal("baseline")
		}
	}
	if a.ordered(r, s, now.Add(5*time.Minute))[0].name != "a" {
		t.Fatal("healthy route switched periodically")
	}
}
func TestConfirmedRouteSwitchesOnlyOnFailure(t *testing.T) {
	var a selector
	r := route{dc: 2, tag: 0xef}
	nextFrame := route{dc: 2, tag: 0xee}
	now := time.Now()
	ss := []strategy{{name: "host / DNS"}, {name: "host / IPv4"}}
	a.observe(r, ss[0], now, time.Millisecond, 1000, false)
	a.observe(nextFrame, ss[1], now, time.Millisecond, 10000000, false)
	if a.ordered(nextFrame, ss, now)[0] != ss[0] {
		t.Fatal("framing tag or rate caused a switch")
	}
	if !a.sticky(r, ss[0], now) {
		t.Fatal("working route should not race alternatives")
	}
	a.observe(r, ss[0], now, 0, 0, true)
	if a.ordered(r, ss, now)[0] != ss[1] {
		t.Fatal("failure did not prioritize fallback")
	}
	a.observe(r, ss[1], now, time.Millisecond, 1000, false)
	a.observe(r, ss[0], now.Add(time.Minute), time.Millisecond, 10000000, false)
	if a.ordered(r, ss, now.Add(time.Hour))[0] != ss[1] {
		t.Fatal("recovered alternate displaced working route")
	}
	_, switches, _, _ := a.snapshot()
	if switches != 1 {
		t.Fatalf("want exactly one confirmed switch, got %d", switches)
	}
	a.mode = "DNS"
	a.observe(r, ss[0], now, 0, 0, true)
	got := a.ordered(r, ss, now)
	if len(got) != 1 || got[0] != ss[0] {
		t.Fatal("manual selection ignored because of cooldown")
	}
}

func TestStrategyCandidates(t *testing.T) {
	p, e := New(Config{DCIPs: map[int]string{2: "149.154.167.220"}})
	if e != nil {
		t.Fatal(e)
	}
	r := route{dc: 2}
	ss := p.strategies(r)
	if len(ss) < 7 {
		t.Fatalf("candidates %d", len(ss))
	}
	for _, s := range ss {
		if s.tcp {
			t.Fatal("TCP must be opt-in")
		}
	}
	p.SetTCPFallback(true)
	ss = p.strategies(r)
	if !ss[len(ss)-1].tcp {
		t.Fatal("TCP missing")
	}
	for _, s := range p.strategies(route{dc: 2, test: true}) {
		if s.ip == "149.154.167.220" {
			t.Fatal("production IP on test DC")
		}
	}
}
func TestTLSWriteSplitPreservesBytes(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	c := &splitHelloConn{Conn: a}
	want := []byte{22, 3, 1, 0, 5, 1, 2, 3, 4, 5}
	errc := make(chan error, 1)
	go func() { _, e := c.Write(want); errc <- e }()
	got := make([]byte, len(want))
	if _, e := io.ReadFull(b, got); e != nil {
		t.Fatal(e)
	}
	if e := <-errc; e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("bytes changed")
	}
}

func TestRecordSplitTLSServer(t *testing.T) {
	host := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := websocket.Upgrader{Subprotocols: []string{"binary"}}
		c, e := u.Upgrade(w, r, nil)
		if e != nil {
			return
		}
		defer c.Close()
		_ = c.WriteMessage(websocket.BinaryMessage, []byte("ok"))
	}))
	defer host.Close()
	roots := x509.NewCertPool()
	roots.AddCert(host.Certificate())
	w, e := dialWSStrategy(context.Background(), "wss"+strings.TrimPrefix(host.URL, "https"), strategy{recordSplit: true, network: "tcp"}, roots)
	if e != nil {
		t.Fatal(e)
	}
	defer w.close()
	b, e := w.recv()
	if e != nil || string(b) != "ok" {
		t.Fatalf("TLS fragmented handshake: %q %v", b, e)
	}
}

func TestManualRoutePreference(t *testing.T) {
	p, e := New(Config{})
	if e != nil {
		t.Fatal(e)
	}
	r := route{dc: 2}
	if e = p.SetRouteMode("IPv4"); e != nil {
		t.Fatal(e)
	}
	if s := p.selectRoute.ordered(r, p.strategies(r), time.Now())[0]; !s.matches("IPv4") {
		t.Fatalf("manual route not selected: %s", s.name)
	}
	if e = p.SetRouteMode("IP"); e != nil {
		t.Fatal(e)
	} // no fixed IP: strict selection must not silently fall back
	if len(p.selectRoute.ordered(r, p.strategies(r), time.Now())) != 0 {
		t.Fatal("unexpected fallback")
	}
	if e = p.SetRouteMode("invalid"); e == nil {
		t.Fatal("accepted invalid preference")
	}
}

type testStallWire struct{closed chan struct{};once sync.Once;reply chan []byte}
func(w *testStallWire)send([]byte)error{return nil}
func(w *testStallWire)recv()([]byte,error){select{case <-w.closed:return nil,io.EOF;case b:=<-w.reply:return b,nil}}
func(w *testStallWire)close(){w.once.Do(func(){close(w.closed)})}
func TestFirstReplyWatchdog(t *testing.T){
	var a selector
	base:=&testStallWire{closed:make(chan struct{}),reply:make(chan []byte,1)}
	w:=&trackedWire{wire:base,a:&a,r:route{dc:4,media:true},s:strategy{name:"media"},since:time.Now(),firstReplyLimit:40*time.Millisecond}
	defer w.close()
	if err:=w.send([]byte("header"));err!=nil{t.Fatal(err)}
	select{case <-base.closed:t.Fatal("header alone started watchdog");case <-time.After(70*time.Millisecond):}
	if err:=w.send([]byte("request"));err!=nil{t.Fatal(err)}
	if _,err:=w.recv();err!=errFirstReplyTimeout{t.Fatalf("expected timeout, got %v",err)}
	w.finish(true)
	if a.samples[key(w.r,w.s)].failures!=1{t.Fatal("timeout not recorded")}
}
func TestFirstReplyWatchdogLeavesEstablishedStream(t *testing.T){
	var a selector
	base:=&testStallWire{closed:make(chan struct{}),reply:make(chan []byte,1)}
	w:=&trackedWire{wire:base,a:&a,r:route{dc:4,media:true},s:strategy{name:"media"},since:time.Now(),firstReplyLimit:70*time.Millisecond}
	defer w.close()
	w.send([]byte("header"));w.send([]byte("request"))
	base.reply<-[]byte("answer")
	if _,err:=w.recv();err!=nil{t.Fatal(err)}
	select{case <-base.closed:t.Fatal("watchdog closed established media");case <-time.After(120*time.Millisecond):}
}

func TestCoolingStrategiesAreNotRetriedAsBatch(t *testing.T){
 var a selector
 r:=route{dc:1};now:=time.Now()
 ss:=[]strategy{{name:"a"},{name:"b"},{name:"c"}}
 a.observe(r,ss[0],now,0,0,true)
 a.observe(r,ss[1],now,0,0,true)
 got:=a.eligible(r,a.ordered(r,ss,now),now)
 if len(got)!=1||got[0]!=ss[2]{t.Fatalf("expected only ready strategy: %v",got)}
 a.observe(r,ss[2],now,0,0,true)
 if got:=a.eligible(r,a.ordered(r,ss,now),now);len(got)!=1{t.Fatalf("only one probe expected: %v",got)}
 if got:=a.eligible(r,a.ordered(r,ss,now.Add(time.Minute)),now.Add(time.Minute));len(got)!=3{t.Fatalf("recovery did not reopen candidates: %v",got)}
}

func TestOlderSessionCannotEraseCooldown(t *testing.T) {
 var a selector
 r:=route{dc:2};s:=strategy{name:"primary"}
 began:=time.Now()
 a.observe(r,s,began,time.Millisecond,0,false)
 a.observe(r,s,began.Add(5*time.Second),0,0,true)
 a.observeSince(r,s,began.Add(6*time.Second),began,time.Millisecond,1000,false)
 if a.sticky(r,s,began.Add(6*time.Second)){t.Fatal("old session cleared failure")}
 a.observeSince(r,s,began.Add(7*time.Second),began.Add(6*time.Second),time.Millisecond,0,false)
 if !a.sticky(r,s,began.Add(7*time.Second)){t.Fatal("fresh session cannot recover")}
}

func TestOnlyOneRecoveryDialPerDC(t *testing.T) {
	var a selector
	now := time.Now()
	r := route{dc: 1}
	ss := []strategy{{name: "DNS"}, {name: "IPv4"}}
	for _, s := range ss { a.observe(r, s, now, 0, 0, true) }
	_, probe := a.beginDial(r, ss, now)
	if probe == nil { t.Fatal("no recovery probe") }
	if got, _ := a.beginDial(r, ss, now); len(got) != 0 { t.Fatal("duplicate dial") }
	if got, _ := a.beginDial(route{dc: 2}, ss, now); len(got) != 2 { t.Fatal("other DC limited") }
	a.endDial(r, probe)
	if got, _ := a.beginDial(r, ss, now); len(got) != 0 { t.Fatal("failure storm") }
	if got, _ := a.beginDial(r, ss, now.Add(time.Minute)); len(got) != 2 { t.Fatal("did not recover") }
}

func TestMediaTriesSecondHostnameEarly(t *testing.T) {
	p, err := New(Config{})
	if err != nil { t.Fatal(err) }
	ss := p.strategies(route{dc: 1, media: true})
	if len(ss) < 2 || ss[0].domain == ss[1].domain {
		t.Fatal("media fallback stuck on first hostname")
	}
}

func TestDialHistoryOnlySkipsFailedTCPDestination(t *testing.T) {
 var h dialHistory
 addr:=&net.TCPAddr{IP:net.IPv4(192,0,2,1),Port:443}
 h.remember(&net.OpError{Op:"read",Addr:addr,Err:context.DeadlineExceeded})
 if _,ok:=h.failed.Load(addr.String());ok {t.Fatal("TLS read failure suppressed other techniques")}
 h.remember(&net.OpError{Op:"dial",Addr:addr,Err:context.DeadlineExceeded})
 if e:=h.dialer().Control("tcp4",addr.String(),nil);e==nil {t.Fatal("duplicate timeout not blocked")}
 if _,ok:=h.failed.Load("192.0.2.2:443");ok {t.Fatal("unrelated address blocked")}
 var fresh dialHistory
 if _,ok:=fresh.failed.Load(addr.String());ok {t.Fatal("next connection inherited failure")}
}
