package general

import (
	"sync"
	"time"
)

// endpointBackoff is scoped to one running service. Repeated TCP connection
// timeouts to an identical IP:port temporarily suppress fresh attempts. A
// success or a service restart clears the history. No DNS, route or TLS change.
type endpointBackoff struct {
	mu sync.Mutex
	entries map[string]endpointFailure
 probing map[string]bool
}
type endpointFailure struct {
	count int
	last, until time.Time
}
func (b *endpointBackoff) blocked(address string, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return now.Before(b.entries[address].until)
}
func (b *endpointBackoff) timeout(address string, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.entries==nil {b.entries=make(map[string]endpointFailure)}
	e,exists:=b.entries[address]
	if !exists && len(b.entries)>=256 {
		for k:=range b.entries {delete(b.entries,k);break}
	}
	if now.Sub(e.last)>30*time.Second {e.count=0}
	// Concurrent failures already inside the window do not extend it.
	if !now.Before(e.until) {
		if e.count<4 {e.count++}
		if e.count>=2 {e.until=now.Add((3*time.Second)<<uint(e.count-2))}
	}
	e.last=now
	b.entries[address]=e
}
func (b *endpointBackoff) success(address string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.entries,address)
}

// begin permits only one live retry for an endpoint that has already timed
// out. Healthy endpoints have no artificial concurrency limit.
func (b *endpointBackoff) begin(address string,now time.Time)(bool,func()){
 b.mu.Lock()
 defer b.mu.Unlock()
 e:=b.entries[address]
 if now.Before(e.until)||b.probing[address]{return false,func(){}}
 if e.count==0||now.Sub(e.last)>30*time.Second{return true,func(){}}
 if b.probing==nil{b.probing=make(map[string]bool)}
 b.probing[address]=true
 return true,func(){b.mu.Lock();delete(b.probing,address);b.mu.Unlock()}
}

// A refused TCP connection on any port gets an endpoint-local cooldown.
// No alternate destination or protocol is selected.
func (b *endpointBackoff) refused(address string, now time.Time) {
 b.mu.Lock();defer b.mu.Unlock()
 if b.entries==nil{b.entries=make(map[string]endpointFailure)}
 if _, exists:=b.entries[address]; !exists && len(b.entries)>=256 {for k:=range b.entries{delete(b.entries,k);break}}
 e:=b.entries[address]
 if now.Before(e.until){return}
 if now.Sub(e.last)>30*time.Second {e.count=0}
 if e.count<4 {e.count++}
 e.last=now;e.until=now.Add((5*time.Second)<<uint(e.count-1))
 b.entries[address]=e
}
