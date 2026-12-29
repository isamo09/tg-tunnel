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
