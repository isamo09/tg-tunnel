package general

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"time"
)

// Only use another public IP returned by the existing system resolver for the
// exact selected TLS SNI. No external DNS service, hostname change, TLS
// termination or payload replay. Rate limit DNS/dials per failed endpoint.
type httpsAlternatives struct {
	mu sync.Mutex
	next map[string]time.Time
	good map[string]cachedAlternative
}
type cachedAlternative struct {address string; until time.Time}
func alternativeIPs(original netip.Addr, ips []netip.Addr) []netip.Addr {
	var out []netip.Addr
	original=original.Unmap()
	for _,ip:=range ips {
		ip=ip.Unmap()
		if !ip.IsGlobalUnicast()||ip.IsPrivate()||ip.IsLoopback()||ip.IsLinkLocalUnicast()||ip==original||ip.Is4()!=original.Is4(){continue}
		duplicate:=false
		for _,old:=range out {if old==ip {duplicate=true;break}}
		if !duplicate {out=append(out,ip)}
		if len(out)>=2 {break}
	}
	return out
}
func (a *httpsAlternatives) connect(ctx context.Context,dial dialFunc,host,address string) (net.Conn,string) {
	dest,port,e:=net.SplitHostPort(address)
	if e!=nil{return nil,""}
	original,e:=netip.ParseAddr(dest)
	if e!=nil||!original.IsGlobalUnicast()||original.IsPrivate(){return nil,""}
	key:=host+"|"+address
	now:=time.Now()
	a.mu.Lock()
	if a.next==nil {a.next=make(map[string]time.Time);a.good=make(map[string]cachedAlternative)}
	if cached:=a.good[key];now.Before(cached.until) {
		a.mu.Unlock()
		attempt,done:=context.WithTimeout(ctx,2*time.Second)
		c,e:=dial(attempt,"tcp",cached.address)
		done()
		if e==nil{return c,cached.address}
		a.mu.Lock()
		delete(a.good,key)
		a.next[key]=now.Add(10*time.Second)
		a.mu.Unlock()
		return nil,""
	}
	if now.Before(a.next[key]){a.mu.Unlock();return nil,""}
	if len(a.next)>=256 {for k:=range a.next {delete(a.next,k);delete(a.good,k);break}}
	a.next[key]=now.Add(10*time.Second)
	a.mu.Unlock()
	query,cancel:=context.WithTimeout(ctx,2*time.Second)
	family:="ip6"
	if original.Unmap().Is4(){family="ip4"}
	ips,e:=net.DefaultResolver.LookupNetIP(query,family,host)
	cancel()
	if e!=nil{return nil,""}
 candidates:=alternativeIPs(original,ips)
 type outcome struct{c net.Conn;address string}
 results:=make(chan outcome,len(candidates))
 attempt,done:=context.WithTimeout(ctx,2*time.Second)
 defer done()
 for _,ip:=range candidates {
  address:=net.JoinHostPort(ip.String(),port)
  go func(){c,e:=dial(attempt,"tcp",address);if e!=nil {if c!=nil{c.Close()};c=nil};results<-outcome{c,address}}()
 }
 for remaining:=len(candidates);remaining>0;remaining--{
  res:=<-results
  if res.c==nil{continue}
  done()
  go func(n int){for i:=0;i<n;i++{if o:=<-results;o.c!=nil{o.c.Close()}}}(remaining-1)
  return res.c,res.address
 }
	return nil,""
}

// Cache only a different address which has returned a TLS handshake byte.
// A TCP connect alone is not evidence that the route works.
func (a *httpsAlternatives) confirm(host,original,target string,now time.Time) {
 if target=="" || target==original {return}
 key:=host+"|"+original
 a.mu.Lock();defer a.mu.Unlock()
 if _,ok:=a.next[key];ok {if a.good==nil{a.good=make(map[string]cachedAlternative)};a.good[key]=cachedAlternative{address:target,until:now.Add(30*time.Second)}}
}
func (a *httpsAlternatives) invalidate(host,original,target string) {
 key:=host+"|"+original
 a.mu.Lock();defer a.mu.Unlock()
 if a.good[key].address==target {delete(a.good,key)}
}

func (a *httpsAlternatives) preferred(host,original string,now time.Time) string {
 a.mu.Lock();defer a.mu.Unlock()
 candidate:=a.good[host+"|"+original]
 if now.Before(candidate.until){return candidate.address}
 return ""
}
