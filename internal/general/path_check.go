package general

import (
 "context"
 "crypto/tls"
 "crypto/sha256"
 "errors"
 "fmt"
 "net"
 "net/http"
 "net/http/httptrace"
 "strings"
 "sync"
 "time"
)

// Attribute failures to the specific local test connection, not the last
// failure on the device. Background apps may use the same hostname.
type checkRelay struct {
 net.Conn
 failure chan string
}

func checkFailure(c net.Conn,stage string,err error) {
 if relay,ok:=c.(*checkRelay);ok {
  select {case relay.failure<-fmt.Sprintf("%s · %v",stage,err):default:}
 }
}

func (p *Proxy) checkForwarded(ctx context.Context,host,addr string,limit time.Duration) string {
 failure:=make(chan string,1)
 result:=checkHTTPS(ctx,host,func(ctx context.Context,network,target string)(net.Conn,error){
  client,relay:=net.Pipe()
  go p.ForwardTCP(&checkRelay{relay,failure},target,false)
  return client,nil
 },addr,limit)
 select {case reason:=<-failure:return reason;default:return result}
}

// CheckPaths compares the same DNS answer over the protected physical
// dialer and the normal VPN forwarding engine. No redirects, cookies or
// stored credentials. Triggered only by an explicit action in the app.
func (p *Proxy) CheckPaths() string {
 p.mu.Lock()
 r,dial:=p.run,p.tunDial
 p.mu.Unlock()
 if r==nil {return "VPN остановлен"}
 ctx,cancel:=context.WithTimeout(r.ctx,20*time.Second)
 defer cancel()
 hosts:=[]string{"t.me","youtubei.googleapis.com","graph.facebook.com","grpc.chat.signal.org"}
 lines:=make([]string,len(hosts))
 var wg sync.WaitGroup
 for i,host:=range hosts {
  wg.Add(1)
  go func(){
   defer wg.Done()
   answers,err:=r.dns.lookup(ctx,"ip4",host)
   if err!=nil {lines[i]=fmt.Sprintf("%s DoH: %v",host,err);return}
   for _,ip:=range answers {
    if !ip.IsGlobalUnicast() || ip.IsPrivate() || !ip.Is4(){continue}
    addr:=net.JoinHostPort(ip.String(),"443")
    direct:=checkHTTPS(ctx,host,dial,addr,6*time.Second)
    via:=p.checkForwarded(ctx,host,addr,12*time.Second)
    lines[i]=fmt.Sprintf("%s · %s\nНапрямую: %s\nЧерез ядро VPN: %s",host,ip,direct,via)
    return
   }
   lines[i]=host+" · DoH без публичного IPv4"
  }()
 }
 wg.Wait()
 result:=strings.Join(lines,"\n\n")
 for _,line:=range lines {p.journal.Add("VPN check",line)}
 return result
}

func checkHTTPS(ctx context.Context,host string,dial dialFunc,addr string,limit time.Duration) string {
 start:=time.Now()
 tr:=&http.Transport{
  DisableKeepAlives:true,
  TLSClientConfig:&tls.Config{MinVersion:tls.VersionTLS12},
  DialContext:func(ctx context.Context,_,_ string)(net.Conn,error){
   return dial(ctx,"tcp",addr)
  },
 }
 defer tr.CloseIdleConnections()
 client:=&http.Client{Transport:tr,Timeout:limit,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
 var mu sync.Mutex
 stage:="TCP"
 trace:=&httptrace.ClientTrace{
  TLSHandshakeStart:func(){mu.Lock();stage="TLS";mu.Unlock()},
  TLSHandshakeDone:func(_ tls.ConnectionState,e error){if e==nil {mu.Lock();stage="HTTP";mu.Unlock()}},
 }
 req,e:=http.NewRequestWithContext(httptrace.WithClientTrace(ctx,trace),"HEAD","https://"+host+"/",nil)
 if e!=nil {return e.Error()}
 resp,e:=client.Do(req)
 elapsed:=time.Since(start).Round(time.Millisecond)
 if e!=nil {
  var cert *tls.CertificateVerificationError
  if errors.As(e,&cert) && len(cert.UnverifiedCertificates)>0 {
   leaf:=cert.UnverifiedCertificates[0]
   return fmt.Sprintf("TLS %v · сертификат отклонён (%v), издатель %q, SHA-256 %x",elapsed,cert.Err,leaf.Issuer.CommonName,sha256.Sum256(leaf.Raw))
  }
  mu.Lock()
  defer mu.Unlock()
  return fmt.Sprintf("%s %v · %v",stage,elapsed,e)
 }
 resp.Body.Close()
 return fmt.Sprintf("HTTP %d · %v",resp.StatusCode,elapsed)
}
