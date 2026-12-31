package general

import (
 "context"
 "crypto/tls"
 "crypto/x509"
 "errors"
 "fmt"
 "sync/atomic"
 "net"
 "net/netip"
 "sync"
 "time"
)

// A t.me link is HTTPS. It cannot be forwarded as a Telegram DC stream.
// Share only the verified endpoint, never a socket or application data.
type telegramWeb struct {
 tcpErrors,tlsErrors,certErrors,noTargets,verified atomic.Int64
 mu sync.Mutex
 pending chan struct{}
 trace []string
 host string
 edge netip.Addr
 noV6 func(time.Time)bool
 origin, target string
 until time.Time
}

type webLookup func(context.Context,string,string)([]netip.Addr,error)

func (w *telegramWeb) name() string {
 if w.host=="" {return "t.me"}
 return w.host
}

func (w *telegramWeb) log(stage, target string, start time.Time, err error) {
 result:="OK"
 if err!=nil {result=err.Error()}
 entry:=fmt.Sprintf("%s %s %s %dms %s",start.UTC().Format("15:04:05Z"),stage,target,time.Since(start).Milliseconds(),result)
 w.mu.Lock()
 defer w.mu.Unlock()
 if len(w.trace)>=8 {w.trace=w.trace[1:]}
 w.trace=append(w.trace,entry)
}

func (w *telegramWeb) candidates(ctx context.Context, lookup webLookup, origin netip.Addr) []string {
 query:=func(family,name string) ([]netip.Addr,error) {
  start:=time.Now()
  ips,e:=lookup(ctx,family,name)
  w.log("DoH",fmt.Sprintf("%s (%d)",name,len(ips)),start,e)
  return ips,e
 }
 family:="ip"
 if origin.Unmap().Is4() && w.noV6!=nil && w.noV6(time.Now()) {family="ip4"}
 answers,err:=query(family,w.name())
 if err!=nil {return nil}
 if !dnsContainsOrigin(origin,answers) {w.log("DNS",w.name(),time.Now(),errors.New("исходный IP отсутствует в ответе"));return nil}
 var result []string
 seen:=map[netip.Addr]bool{origin.Unmap():true}
 add:=func(ips []netip.Addr,alias bool){
  for _,ip:=range ips {
   ip=ip.Unmap()
   if family=="ip4" && !ip.Is4() {continue}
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
 // Bound all aliases together, reserving time for TCP and certificate checks.
 aliases,cancel:=context.WithTimeout(ctx,850*time.Millisecond)
 defer cancel()
 replies:=make(chan []netip.Addr,3)
 for _,name:=range []string{"telegram.me","telegram.org","t.me","www.t.me"} {
  if name==w.name(){continue}
  go func(){
   start:=time.Now()
   ips,e:=lookup(aliases,"ip4",name)
   w.log("DoH",fmt.Sprintf("%s (%d)",name,len(ips)),start,e)
   if e!=nil {ips=nil}
   replies<-ips
  }()
 }
 for i:=0;i<3 && len(result)<4;i++ {
  select {
  case ips:=<-replies: add(ips,true)
  case <-aliases.Done():return result
  }
 }
 // The configured Telegram edge is only a candidate, never a DC
 // mapping. Require the exact web name's chain before forwarding.
 if len(result)<4 && w.edge.IsValid() {
  add([]netip.Addr{w.edge},true)
 }
 return result
}

func (w *telegramWeb) summary() string {
 w.mu.Lock()
 defer w.mu.Unlock()
 msg:=fmt.Sprintf("%s (резерв): нет кандидатов %d, ошибки TCP %d, TLS %d, сертификата %d, проверено успешно %d",
 w.name(),w.noTargets.Load(),w.tcpErrors.Load(),w.tlsErrors.Load(),w.certErrors.Load(),w.verified.Load())
 for _,line:=range w.trace {msg+="\n  "+line}
 return msg
}

func (w *telegramWeb) verify(ctx context.Context,dial dialFunc,target string) bool {
 if w.edge.IsValid() && target==netip.AddrPortFrom(w.edge,443).String() {
  var cancel context.CancelFunc
  ctx,cancel=context.WithTimeout(ctx,2200*time.Millisecond)
  defer cancel()
 }
 start:=time.Now()
 c,e:=dial(ctx,"tcp",target)
 if ctx.Err()!=context.Canceled {w.log("TCP",target,start,e)}
 if e!=nil || c==nil {
  if c!=nil {c.Close()}
  if !errors.Is(ctx.Err(),context.Canceled){w.tcpErrors.Add(1)}
  return false
 }
 defer c.Close()
 // Independent TLS probe, no HTTP request or client payload. The browser
 // establishes and authenticates its own TLS session on a fresh socket.
 probe:=tls.Client(c,&tls.Config{ServerName:w.name(),MinVersion:tls.VersionTLS12})
 start=time.Now()
 e=probe.HandshakeContext(ctx)
 if ctx.Err()!=context.Canceled {w.log("TLS",target,start,e)}
 if e!=nil {
  if errors.Is(ctx.Err(),context.Canceled){return false}
  var cert *tls.CertificateVerificationError
  var hostname x509.HostnameError
  if errors.As(e,&cert)||errors.As(e,&hostname){w.certErrors.Add(1)}else{w.tlsErrors.Add(1)}
  return false
 }
 w.verified.Add(1)
 return true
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
 probe,cancel:=context.WithTimeout(ctx,5*time.Second)
 defer cancel()
 candidates:=w.candidates(probe,lookup,ip)
 if len(candidates)==0 && ctx.Err()==nil {w.noTargets.Add(1)}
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
 if ctx.Err()==nil {
 w.origin,w.target=address,target
 ttl:=30*time.Second
 if target=="" {ttl=5*time.Second}
 w.until=time.Now().Add(ttl)
 }
 close(w.pending)
 w.pending=nil
 w.mu.Unlock()
 return target
}

func (w *telegramWeb) connect(ctx context.Context,dial dialFunc,address string,lookup webLookup)(net.Conn,string){
 target:=w.resolve(ctx,address,lookup,func(c context.Context,t string)bool{return w.verify(c,dial,t)})
 if target=="" {return nil,""}
 attempt,cancel:=context.WithTimeout(ctx,2*time.Second)
 defer cancel()
 start:=time.Now()
 c,e:=dial(attempt,"tcp",target)
 w.log("TCP relay",target,start,e)
 if e==nil&&c!=nil {return c,target}
 if c!=nil {c.Close()}
 if ctx.Err()==nil {w.forget(target)}
 return nil,""
}
func (w *telegramWeb) forget(target string){
 w.mu.Lock()
 if w.target==target {w.until=time.Time{};w.target=""}
 w.mu.Unlock()
}

// Give a healthy origin a head start. Race sockets only, before any client
// bytes are consumed. The fallback must return a fresh socket to an endpoint
// that passed the independent hostname and certificate check.
const webHeadStart = 250 * time.Millisecond
const webDialTimeout = 2500 * time.Millisecond

func firstWebConnection(parent context.Context, dial dialFunc, address string,
 fallback func(context.Context)(net.Conn,string)) (net.Conn,string,error) {
 ctx,cancel:=context.WithCancel(parent)
 defer cancel()
 type result struct {
  conn net.Conn
  target string
  err error
  primary bool
 }
 results:=make(chan result)
 send:=func(r result){
  select {
  case results<-r:
  case <-ctx.Done():
   if r.conn!=nil {r.conn.Close()}
  }
 }
 go func(){
  attempt,stop:=context.WithTimeout(ctx,webDialTimeout)
  defer stop()
  c,e:=dial(attempt,"tcp",address)
  send(result{c,address,e,true})
 }()
 timer:=time.NewTimer(webHeadStart)
 defer timer.Stop()
 started:=false
 startBackup:=func(){
  if started{return}
  started=true
  go func(){
   c,target:=fallback(ctx)
   send(result{conn:c,target:target})
  }()
 }
 var primaryErr error
 for pending:=2;pending>0; {
  select {
  case <-ctx.Done():return nil,address,ctx.Err()
  case <-timer.C:startBackup()
  case res:=<-results:
   pending--
   if res.conn!=nil {
    if res.err==nil && ctx.Err()==nil {return res.conn,res.target,nil}
    res.conn.Close()
   }
   if res.primary {
    primaryErr=res.err
    startBackup()
   }
  }
 }
 if ctx.Err()!=nil {return nil,address,ctx.Err()}
 if primaryErr==nil {primaryErr=errors.New("нет соединения с веб-узлом Telegram")}
 return nil,address,primaryErr
}
