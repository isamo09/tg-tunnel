package general

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"sort"
 "strings"
	"time"
)

// Use the VPN encrypted resolver for the selected TLS SNI. The Telegram
// web fallback also verifies its own candidates. No hostname change, TLS
// termination or payload replay. Rate limit DNS/dials per failed endpoint.
type httpsAlternatives struct {
 lookup webLookup
 web telegramWeb
	mu sync.Mutex
	next map[string]time.Time
	good map[string]cachedAlternative
	failed map[string]time.Time
 spare map[string]cachedAlternative
}
type cachedAlternative struct {address string; until time.Time}
func hostFamilyKey(host,address string) string {
 h,p,e:=net.SplitHostPort(address);if e!=nil{return ""}
 ip,e:=netip.ParseAddr(h);if e!=nil||!ip.IsGlobalUnicast()||ip.IsPrivate(){return ""}
 family:="6";if ip.Unmap().Is4(){family="4"}
 return host+"|family"+family+"|"+p
}
func dnsContainsOrigin(origin netip.Addr, answers []netip.Addr) bool {
 for _,ip:=range answers {
  if ip.Unmap()==origin.Unmap() {return true}
 }
 return false
}

func eligibleAlternativeIPs(original netip.Addr, ips []netip.Addr) []netip.Addr {
	var out []netip.Addr
	original=original.Unmap()
	for _,ip:=range ips {
		ip=ip.Unmap()
		if !ip.IsGlobalUnicast()||ip.IsPrivate()||ip.IsLoopback()||ip.IsLinkLocalUnicast()||ip==original||ip.Is4()!=original.Is4(){continue}
		duplicate:=false
		for _,old:=range out {if old==ip {duplicate=true;break}}
		if !duplicate {out=append(out,ip)}
	}
	return out
}
func alternativeIPs(original netip.Addr, ips []netip.Addr) []netip.Addr {
 out:=eligibleAlternativeIPs(original,ips)
 if len(out)>2 {out=out[:2]}
 return out
}

// Rotate recently unsuccessful destinations across all DNS answers. The
// cooldown is advisory: if every answer failed, a later probe may try again.
func (a *httpsAlternatives) candidates(host,port string,original netip.Addr,ips []netip.Addr,now time.Time) []netip.Addr {
 out:=eligibleAlternativeIPs(original,ips)
 a.mu.Lock()
 defer a.mu.Unlock()
 expiry:=func(ip netip.Addr) time.Time {t:=a.failed[host+"|"+net.JoinHostPort(ip.String(),port)];if !now.Before(t){return time.Time{}};return t}
 sort.SliceStable(out,func(i,j int)bool{return expiry(out[i]).Before(expiry(out[j]))})
 if len(out)>2 {out=out[:2]}
 // A known TLS timeout can still win a TCP race against a fresh address.
 if len(out)==2 && expiry(out[0]).IsZero() && !expiry(out[1]).IsZero() {out=out[:1]}
 return out
}

// Keep one unused answer for the elected TLS retry. A fresh TCP dial
// alone is not a successful TLS route. Never publish this as a preferred IP.
func (a *httpsAlternatives) saveSpare(host,original,winner,port string,ips []netip.Addr,now time.Time) {
 if !boundServiceName(host) {return}
 key:=host+"|"+original
 a.mu.Lock()
 defer a.mu.Unlock()
 delete(a.spare,key)
 for _,ip:=range ips {
  target:=net.JoinHostPort(ip.String(),port)
  if target==winner||target==original||now.Before(a.failed[host+"|"+target]) {continue}
  if a.spare==nil {a.spare=make(map[string]cachedAlternative)}
  if len(a.spare)>=256 {for k:=range a.spare {delete(a.spare,k);break}}
  a.spare[key]=cachedAlternative{target,now.Add(8*time.Second)}
  return
 }
}

func (a *httpsAlternatives) takeSpare(host,original,failed string,now time.Time) string {
 a.mu.Lock()
 defer a.mu.Unlock()
 key:=host+"|"+original
 v:=a.spare[key]
 delete(a.spare,key)
 if v.address==failed||!now.Before(v.until)||now.Before(a.failed[host+"|"+v.address]) {return ""}
 return v.address
}

func (a *httpsAlternatives) connect(ctx context.Context,dial dialFunc,host,address string) (net.Conn,string) {
	if a.lookup==nil{return nil,""}
 if host=="t.me" {return a.web.connect(ctx,dial,address,a.lookup)}
 dest,port,e:=net.SplitHostPort(address)
	if e!=nil{return nil,""}
	original,e:=netip.ParseAddr(dest)
	if e!=nil||!original.IsGlobalUnicast()||original.IsPrivate(){return nil,""}
	key:=host+"|"+address
	now:=time.Now()
	a.mu.Lock()
	if a.next==nil {a.next=make(map[string]time.Time);a.good=make(map[string]cachedAlternative)}
	cached:=a.good[key]
 if !boundServiceName(host) && !now.Before(cached.until) {cached=a.good[hostFamilyKey(host,address)]}
 if now.Before(cached.until)&&cached.address!=address {
		a.mu.Unlock()
		attempt,done:=context.WithTimeout(ctx,2*time.Second)
		c,e:=dial(attempt,"tcp",cached.address)
		done()
		if e==nil&&c!=nil{return c,cached.address}
		if c!=nil {c.Close()}
		a.invalidate(host,address,cached.address)
		a.mu.Lock()
		for k,v:=range a.good {if v.address==cached.address&&strings.HasPrefix(k,host+"|"){delete(a.good,k)}}
		a.next[key]=now.Add(10*time.Second)
		a.mu.Unlock()
		return nil,""
	}
	if now.Before(a.next[key]){a.mu.Unlock();return nil,""}
	if len(a.next)>=256 {for k:=range a.next {delete(a.next,k);delete(a.good,k);break}}
	cooldown:=10*time.Second
 if boundServiceName(host) {cooldown=3*time.Second}
 a.next[key]=now.Add(cooldown)
 a.mu.Unlock()
 query,cancel:=context.WithTimeout(ctx,4*time.Second)
	family:="ip6"
	if original.Unmap().Is4(){family="ip4"}
	ips,e:=a.lookup(query,family,host)
	cancel()
	if e!=nil{return nil,""}
 if boundServiceName(host) && !dnsContainsOrigin(original,ips) {return nil,""}
 candidates:=a.candidates(host,port,original,ips,time.Now())
 type outcome struct{c net.Conn;address string}
 results:=make(chan outcome,len(candidates))
 attempt,done:=context.WithTimeout(ctx,2*time.Second)
 defer done()
 for _,ip:=range candidates {
  address:=net.JoinHostPort(ip.String(),port)
  go func(){c,e:=dial(attempt,"tcp",address);if e!=nil {if c!=nil{c.Close()};c=nil;if attempt.Err()==nil {a.invalidate(host,address,address)}};results<-outcome{c,address}}()
 }
 for remaining:=len(candidates);remaining>0;remaining--{
  res:=<-results
  if res.c==nil{continue}
  done()
  go func(n int){for i:=0;i<n;i++{if o:=<-results;o.c!=nil{o.c.Close()}}}(remaining-1)
  a.saveSpare(host,address,res.address,port,candidates,time.Now())
  return res.c,res.address
 }
	return nil,""
}

// Cache only a different address which has returned a TLS handshake byte.
// A TCP connect alone is not evidence that the route works.
func (a *httpsAlternatives) confirm(host,original,target string,now time.Time) {
 if target=="" {return}
 key:=host+"|"+original
 a.mu.Lock();defer a.mu.Unlock()
 delete(a.failed,host+"|"+target)
 if target==original {return}
 family:=hostFamilyKey(host,original)
 if family==""||family!=hostFamilyKey(host,target){return}
 // An alternate confirmed through a previous exact-host DNS lookup may
 // also be used for other addresses of that hostname and address family.
 prior:=a.good[family]
 if _,ok:=a.next[key];ok || prior.address==target&&now.Before(prior.until) {
  if a.good==nil{a.good=make(map[string]cachedAlternative)}
  if len(a.good)>=512 {for k:=range a.good{delete(a.good,k);break}}
  candidate:=cachedAlternative{address:target,until:now.Add(30*time.Second)}
  a.good[key]=candidate
  if !boundServiceName(host) {a.good[family]=candidate}
 }
}
func (a *httpsAlternatives) invalidate(host,original,target string) {
 if host=="t.me" && original!=target {a.web.forget(target)}
 a.mu.Lock();defer a.mu.Unlock()
 if target!="" {
  if a.failed==nil {a.failed=make(map[string]time.Time)}
  if len(a.failed)>=512 {for k:=range a.failed {delete(a.failed,k);break}}
  key:=host+"|"+target
  if now:=time.Now();!now.Before(a.failed[key]) {a.failed[key]=now.Add(45*time.Second)}
 }
 for k,v:=range a.good {if v.address==target&&strings.HasPrefix(k,host+"|"){delete(a.good,k)}}
}

func (a *httpsAlternatives) preferred(host,original string,now time.Time) string {
 a.mu.Lock();defer a.mu.Unlock()
 candidate:=a.good[host+"|"+original]
 if !boundServiceName(host) && !now.Before(candidate.until){candidate=a.good[hostFamilyKey(host,original)]}
 if now.Before(candidate.until)&&candidate.address!=original{return candidate.address}
 return ""
}

func (a *httpsAlternatives) hasGood(now time.Time) bool {
 a.mu.Lock();defer a.mu.Unlock()
 for _,v:=range a.good {if now.Before(v.until){return true}}
 return false
}

// A failed original address is relevant even when no alternate has yet
// returned TLS. Do not wait for another full handshake just to learn this.
func (a *httpsAlternatives) recentlyFailed(host,address string,now time.Time) bool {
 a.mu.Lock();defer a.mu.Unlock()
 return now.Before(a.failed[host+"|"+address])
}
func (a *httpsAlternatives) hasHistory(now time.Time) bool {
 a.mu.Lock();defer a.mu.Unlock()
 for _,v:=range a.good {if now.Before(v.until){return true}}
 for _,v:=range a.failed {if now.Before(v){return true}}
 return false
}
