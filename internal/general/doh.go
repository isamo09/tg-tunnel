package general

import (
 "bytes"
 "context"
 "crypto/tls"
 "encoding/binary"
 "errors"
 "fmt"
 "io"
 "mime"
 "net"
 "net/http"
 "net/netip"
 "strings"
 "sync/atomic"
 "time"

 "golang.org/x/net/dns/dnsmessage"
)

// Only the DNS endpoints advertised by lanNet are intercepted. Custom DNS,
// including user-configured DoT, must never be silently redirected.
func managedDNS(address string) bool {
 return address=="8.8.8.8:53" || address=="1.1.1.1:53"
}

type dohEndpoint struct {
 name,host,ip string
}
var dohServers = [2]dohEndpoint{
 {"Google","dns.google","8.8.8.8"},
 {"Cloudflare","cloudflare-dns.com","1.1.1.1"},
}

type secureDNS struct {
 xcache xCache
 clients [2]*http.Client
 retryGoogle atomic.Int64
 last atomic.Pointer[string]
 fallbacks atomic.Int64
 google atomic.Int64
 failures [2]atomic.Int64
 comparisons atomic.Int64
}

func newSecureDNS(dial dialFunc) *secureDNS {
 d:=new(secureDNS)
 for i,server:=range dohServers {
  // Dial literal IPs via the VPN's protected socket path. The HTTPS hostname
  // is still used for SNI and normal system trust/hostname verification.
  transport:=&http.Transport{
   DialContext:func(ctx context.Context,_,_ string)(net.Conn,error){
    return dial(ctx,"tcp",net.JoinHostPort(server.ip,"443"))
   },
   TLSClientConfig:&tls.Config{ServerName:server.host,MinVersion:tls.VersionTLS12},
   ForceAttemptHTTP2:true,IdleConnTimeout:45*time.Second,MaxIdleConnsPerHost:4,
   MaxConnsPerHost:8,MaxResponseHeaderBytes:16384,
  }
  d.clients[i]=&http.Client{Transport:transport,Timeout:1800*time.Millisecond,
   CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
 }
 return d
}

func (d *secureDNS) close(){
 for _,c:=range d.clients {c.CloseIdleConnections()}
}

func validDNSAnswer(q,answer []byte) error {
 if !dnsResponseMatches(q,answer)||len(answer)>65535||answer[2]&2!=0||binary.BigEndian.Uint16(answer[4:6])!=1 {
  return errors.New("invalid DNS header")
 }
 var src,dst dnsmessage.Parser
 if _,e:=src.Start(q);e!=nil{return e}
 question,e:=src.Question();if e!=nil{return e}
 h,e:=dst.Start(answer);if e!=nil{return e}
 got,e:=dst.Question()
 if e!=nil||got.Type!=question.Type||got.Class!=question.Class||!strings.EqualFold(got.Name.String(),question.Name.String()){
  return errors.New("DNS question mismatch")
 }
 if h.RCode!=dnsmessage.RCodeSuccess&&h.RCode!=dnsmessage.RCodeNameError{return fmt.Errorf("DNS %v",h.RCode)}
 if e=dst.SkipAllQuestions();e!=nil{return e}
 if e=dst.SkipAllAnswers();e!=nil{return e}
 if e=dst.SkipAllAuthorities();e!=nil{return e}
 return dst.SkipAllAdditionals()
}

func (d *secureDNS) exchange(ctx context.Context,i int,q []byte)([]byte,error){
 req,err:=http.NewRequestWithContext(ctx,http.MethodPost,"https://"+dohServers[i].host+"/dns-query",bytes.NewReader(q))
 if err!=nil{return nil,err}
 req.Header.Set("Accept","application/dns-message")
 req.Header.Set("Content-Type","application/dns-message")
 res,err:=d.clients[i].Do(req)
 if err!=nil{return nil,err}
 defer res.Body.Close()
 if res.StatusCode!=http.StatusOK{return nil,fmt.Errorf("HTTP %d",res.StatusCode)}
 typ,_,err:=mime.ParseMediaType(res.Header.Get("Content-Type"))
 if err!=nil||typ!="application/dns-message"{return nil,errors.New("invalid DoH content type")}
 reply,err:=io.ReadAll(io.LimitReader(res.Body,65536))
 if err!=nil{return nil,err}
 if err=validDNSAnswer(q,reply);err!=nil{return nil,err}
 return reply,nil
}

func (d *secureDNS) ask(ctx context.Context,i int,q []byte)([]byte,error){
 reply,err:=d.exchange(ctx,i,q)
 if err!=nil{
  if ctx.Err()==nil {d.failures[i].Add(1)}
  return nil,err
 }
 if i==0 {d.google.Add(1)} else {d.fallbacks.Add(1)}
 d.last.Store(&dohServers[i].name)
 return reply,nil
}

func (d *secureDNS) summary() string {
 return fmt.Sprintf("DoH (ответы / ошибки): Google %d / %d, Cloudflare %d / %d, сравнений после сбоя: %d",
  d.google.Load(),d.failures[0].Load(),d.fallbacks.Load(),d.failures[1].Load(),d.comparisons.Load())
}

func (d *secureDNS) query(ctx context.Context,q []byte)([]byte,error){
 if dnsQuestionEnd(q)==0||len(q)>65535{return nil,errors.New("invalid DNS question")}
 order:=[2]int{0,1}
 if time.Now().UnixNano()<d.retryGoogle.Load(){order=[2]int{1,0}}
 var failures []error
 for _,i:=range order {
  if ctx.Err()!=nil{return nil,ctx.Err()}
  reply,err:=d.ask(ctx,i,q)
  if err==nil{
   if i==0 {d.retryGoogle.Store(0)}
   return reply,nil
  }
  if ctx.Err()!=nil{return nil,ctx.Err()}
  if i==0 {d.retryGoogle.Store(time.Now().Add(30*time.Second).UnixNano())}
  failures=append(failures,fmt.Errorf("%s: %w",dohServers[i].name,err))
 }
 return nil,errors.Join(failures...)
}

// Respect EDNS, with a conservative cap to avoid fragmented UDP responses.
func dnsUDPLimit(q []byte) int {
 var parser dnsmessage.Parser
 if _,e:=parser.Start(q);e!=nil{return 512}
 if parser.SkipAllQuestions()!=nil||parser.SkipAllAnswers()!=nil||parser.SkipAllAuthorities()!=nil{return 512}
 h,e:=parser.AdditionalHeader()
 if e!=nil||h.Type!=dnsmessage.TypeOPT{return 512}
 return min(1232,max(512,int(h.Class)))
}

func (d *secureDNS) relay(ctx context.Context,c net.Conn,tcp bool,p *Proxy){
 d.serve(ctx,c,tcp,p,-1)
}
func (d *secureDNS) serve(ctx context.Context,c net.Conn,tcp bool,p *Proxy,provider int){
 var size [2]byte
 buf:=make([]byte,65535)
 for ctx.Err()==nil {
  c.SetReadDeadline(time.Now().Add(15*time.Second))
  var n int
  var err error
  if tcp {
   if _,err=io.ReadFull(c,size[:]);err!=nil{return}
   n=int(binary.BigEndian.Uint16(size[:]))
   _,err=io.ReadFull(c,buf[:n])
  }else{n,err=c.Read(buf)}
  if err!=nil{return}
  q:=buf[:n]
  end:=dnsQuestionEnd(q)
  if end==0{return}
  if p!=nil {p.up.Add(int64(n))}
  var reply []byte
  if provider<0 {reply,err=d.query(ctx,q)} else {reply,err=d.ask(ctx,provider,q)}
  if ctx.Err()!=nil{return}
  if err!=nil {
   if p!=nil {p.recordDNSError(fmt.Errorf("DNS-over-HTTPS: %w",err))}
   // SERVFAIL: no retry over cleartext.
   reply=append([]byte(nil),q[:end]...)
   reply[2]=0x80|q[2]&1
   reply[3]=0x82
   clear(reply[6:12])
  }
  if err==nil && p!=nil {d.xcache.remember(reply,&p.xray)}
  c.SetWriteDeadline(time.Now().Add(3*time.Second))
  if tcp {
   binary.BigEndian.PutUint16(size[:],uint16(len(reply)))
   if all(c,size[:])!=nil||all(c,reply)!=nil{return}
  }else{
   if len(reply)>dnsUDPLimit(q) {
    truncated:=append([]byte(nil),q[:end]...)
    copy(truncated[2:4],reply[2:4])
    truncated[2]|=2
    clear(truncated[6:12])
    reply=truncated
   }
   if n,err=c.Write(reply);err!=nil||n!=len(reply){return}
  }
  if p!=nil {p.down.Add(int64(len(reply)))}
 }
}

// Reuse Go's DNS parser, CNAME handling and dual-stack selection without
// a second lookup via the system router. net.Pipe uses TCP DNS framing.
func (d *secureDNS) lookup(ctx context.Context,family,host string)([]netip.Addr,error){
 return d.lookupVia(ctx,family,host,-1)
}
func (d *secureDNS) lookupVia(ctx context.Context,family,host string,provider int)([]netip.Addr,error){
 resolver:=net.Resolver{PreferGo:true,Dial:func(_ context.Context,_,_ string)(net.Conn,error){
  local,peer:=net.Pipe()
  go func(){defer peer.Close();d.serve(ctx,peer,true,nil,provider)}()
  return local,nil
 }}
 return resolver.LookupNetIP(ctx,family,strings.TrimSuffix(host,".")+".")
}

// A valid answer can point to an unreachable CDN. Only after a connection
// failure, compare both providers for this exact name. Include each provider
// early in the result because the dialer considers at most two alternatives.
func (d *secureDNS) alternatives(ctx context.Context,family,host string)([]netip.Addr,error){
 d.comparisons.Add(1)
 ctx,cancel:=context.WithTimeout(ctx,2100*time.Millisecond)
 defer cancel()
 type result struct {ips []netip.Addr;err error}
 replies:=make(chan result,2)
 for i:=range dohServers {
  go func(){
   ips,e:=d.lookupVia(ctx,family,host,i)
   replies<-result{ips,e}
  }()
 }
 var first,second result
 select{case first=<-replies:case <-ctx.Done():return nil,ctx.Err()}
 // A stalled second resolver must not delay a usable answer for seconds.
 var grace <-chan time.Time
 if len(first.ips)>0 {grace=time.After(350*time.Millisecond)}
 select{
 case second=<-replies:
 case <-grace:return first.ips,nil
 case <-ctx.Done():
  if len(first.ips)>0{return first.ips,nil}
  return nil,ctx.Err()
 }
 if len(first.ips)==0 && len(second.ips)==0{return nil,errors.Join(first.err,second.err)}
 seen:=make(map[netip.Addr]bool)
 var out []netip.Addr
 for j:=0;j<max(len(first.ips),len(second.ips));j++ {
  for _,answers:=range [][]netip.Addr{first.ips,second.ips}{
   if j>=len(answers){continue}
   ip:=answers[j].Unmap()
   if !seen[ip]{seen[ip]=true;out=append(out,ip)}
  }
 }
 return out,nil
}
