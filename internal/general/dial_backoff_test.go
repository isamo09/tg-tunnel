package general

import (
	"testing"
	"time"
)

func TestEndpointBackoff(t *testing.T){
	var b endpointBackoff
	now:=time.Now()
	addr:="192.0.2.1:443"
	b.timeout(addr,now)
	if b.blocked(addr,now){t.Fatal("one timeout blocked endpoint")}
	b.timeout(addr,now.Add(time.Second))
	if !b.blocked(addr,now.Add(2*time.Second)){t.Fatal("repeated timeout not delayed")}
	if b.blocked("192.0.2.2:443",now.Add(2*time.Second))||b.blocked("192.0.2.1:80",now.Add(2*time.Second)){t.Fatal("other endpoint affected")}
	b.timeout(addr,now.Add(3*time.Second))
	if b.blocked(addr,now.Add(4*time.Second)){t.Fatal("parallel failures extended delay")}
	b.timeout(addr,now.Add(5*time.Second))
	if !b.blocked(addr,now.Add(10*time.Second)){t.Fatal("second delay not increased")}
	b.success(addr)
	if b.blocked(addr,now.Add(10*time.Second)){t.Fatal("success did not clear delay")}
	b.timeout(addr,now.Add(50*time.Second))
	if b.blocked(addr,now.Add(50*time.Second)){t.Fatal("history not cleared")}
}

func TestSingleRetryAfterTimeout(t *testing.T){
 var b endpointBackoff
 now:=time.Now();address:="192.0.2.1:80"
 b.timeout(address,now)
 ok,done:=b.begin(address,now);if !ok{t.Fatal("first retry denied")}
 if ok,_:=b.begin(address,now);ok{t.Fatal("concurrent retry allowed")}
 if ok,_:=b.begin("192.0.2.2:80",now);!ok{t.Fatal("different address blocked")}
 done()
 ok,done=b.begin(address,now);if !ok{t.Fatal("retry not released")};done()
}

func TestRefusedDNSBackoff(t *testing.T){
 var b endpointBackoff
 now:=time.Now();addr:="192.0.2.1:853"
 b.refused(addr,now)
 if !b.blocked(addr,now.Add(time.Second)){t.Fatal("refused DNS not delayed")}
 if b.blocked("192.0.2.1:53",now.Add(time.Second)){t.Fatal("other port affected")}
 if b.blocked(addr,now.Add(6*time.Second)){t.Fatal("retry did not resume")}
 b.success(addr)
 if b.blocked(addr,now){t.Fatal("successful connection did not clear backoff")}
}

func TestRefusedOtherPortBackoff(t *testing.T) {
 var b endpointBackoff
 now:=time.Now(); address:="192.0.2.1:553"
 b.refused(address,now)
 for i:=1;i<100;i++ {
  if ok,_:=b.begin(address,now.Add(time.Duration(i)*40*time.Millisecond));ok {t.Fatal("refusal storm not delayed")}
 }
 if ok,_:=b.begin("192.0.2.1:443",now);!ok {t.Fatal("unrelated port blocked")}
 ok,done:=b.begin(address,now.Add(5*time.Second));if !ok{t.Fatal("retry blocked")}
 b.refused(address,now.Add(5*time.Second));done()
 if !b.blocked(address,now.Add(14*time.Second)){t.Fatal("repeated refusal did not increase delay")}
 b.success(address)
 if b.blocked(address,now.Add(14*time.Second)){t.Fatal("success did not reset")}
}
