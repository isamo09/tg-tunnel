package general

import (
 "context"
 "crypto/tls"
 "net"
 "net/netip"
 "sync"
 "time"
)

// A t.me link is HTTPS. It cannot be forwarded as a Telegram DC stream.
// Share only the verified endpoint, never a socket or application data.
type telegramWeb struct {
 mu sync.Mutex
 pending chan struct{}
 origin, target string
 until time.Time
}

type webLookup func(context.Context,string,string)([]netip.Addr,error)

func telegramWebCandidates(ctx context.Context, lookup webLookup, origin netip.Addr) []string {
 answers,err:=lookup(ctx,"ip","t.me")
 if err!=nil || !dnsContainsOrigin(origin,answers) {return nil}
 var result []string
 seen:=map[netip.Addr]bool{origin.Unmap():true}
 add:=func(ips []netip.Addr,alias bool){
  for _,ip:=range ips {
   ip=ip.Unmap()
   if seen[ip] || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone()!="" {continue}
   // Alias answers must also be on the Telegram web network. Never use
   // these prefixes to guess a data centre or construct a destination.
   if alias && !netip.MustParsePrefix("149.154.160.0/20").Contains(ip) {continue}
   seen[ip]=true
   result=append(result,net.JoinHostPort(ip.String(),"443"))
   if len(result)>=4{return}
  }
 }
 add(answers,false)
 if !netip.MustParsePrefix("149.154.160.0/20").Contains(origin.Unmap()) {return result}
 for _,name:=range []string{"telegram.me","telegram.org"} {
  if len(result)>=4 || ctx.Err()!=nil {break}
  if ips,e:=lookup(ctx,"ip4",name);e==nil {add(ips,true)}
 }
 return result
}

func verifyTelegramWeb(ctx context.Context,dial dialFunc,target string) bool {
 c,e:=dial(ctx,"tcp",target)
 if e!=nil || c==nil {return false}
 defer c.Close()
 // Independent TLS probe, no HTTP request or client payload. The browser
 // establishes and authenticates its own TLS session on a fresh socket.
 probe:=tls.Client(c,&tls.Config{ServerName:"t.me",MinVersion:tls.VersionTLS12})
 return probe.HandshakeContext(ctx)==nil
}

func (w *telegramWeb) resolve(ctx context.Context,address string,lookup webLookup,verify func(context.Context,string)bool) string {
 h,port,e:=net.SplitHostPort(address)
 ip,e2:=netip.ParseAddr(h)
 if e!=nil||port!="443"||e2!=nil||!ip.IsGlobalUnicast()||ip.IsPrivate(){return ""}
 w.mu.Lock()
 if wait:=w.pending;wait!=nil {
  w.mu.Unlock()
  select {case <-ctx.Done():return "";case <-wait:}
  w.mu.Lock()
  defer w.mu.Unlock()
  if w.origin==address&&time.Now().Before(w.until){return w.target}
  return ""
 }
 if w.origin==address&&time.Now().Before(w.until){target:=w.target;w.mu.Unlock();return target}
 w.pending=make(chan struct{})
 w.mu.Unlock()
 probe,cancel:=context.WithTimeout(ctx,3500*time.Millisecond)
 defer cancel()
 candidates:=telegramWebCandidates(probe,lookup,ip)
 results:=make(chan string,len(candidates))
 for _,candidate:=range candidates {
  go func(target string){
   if verify(probe,target){results<-target}else{results<-""}
  }(candidate)
 }
 target:=""
 for range candidates {
  select {case target=<-results:case <-probe.Done():}
  if target!=""||probe.Err()!=nil {break}
 }
 cancel()
 w.mu.Lock()
 w.origin,w.target=address,target
 ttl:=30*time.Second
 if target=="" {ttl=5*time.Second}
 w.until=time.Now().Add(ttl)
 close(w.pending)
 w.pending=nil
 w.mu.Unlock()
 return target
}

func (w *telegramWeb) connect(ctx context.Context,dial dialFunc,address string)(net.Conn,string){
 target:=w.resolve(ctx,address,net.DefaultResolver.LookupNetIP,func(c context.Context,t string)bool{return verifyTelegramWeb(c,dial,t)})
 if target=="" {return nil,""}
 attempt,cancel:=context.WithTimeout(ctx,2*time.Second)
 defer cancel()
 c,e:=dial(attempt,"tcp",target)
 if e==nil&&c!=nil {return c,target}
 if c!=nil {c.Close()}
 w.forget(target)
 return nil,""
}
func (w *telegramWeb) forget(target string){
 w.mu.Lock()
 if w.target==target {w.until=time.Time{};w.target=""}
 w.mu.Unlock()
}
