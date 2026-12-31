package general

import (
 "context"
 "crypto/tls"
 "crypto/x509"
 "io"
 "net"
 "net/http"
 "net/http/httptest"
 "net/netip"
 "strings"
 "sync/atomic"
 "testing"
 "time"
)

// Local integration test. Only the outbound dialer and DNS answers are
// substituted. The real client and server must complete TLS and exchange HTTP.
func TestRecoverySilentUpstream(t *testing.T) {
 var requests atomic.Int32
 server:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  requests.Add(1)
  io.WriteString(w,"recovered")
 }))
 defer server.Close()
 roots:=x509.NewCertPool()
 roots.AddCert(server.Certificate())
 p,err:=New(0,Defaults())
 if err!=nil {t.Fatal(err)}
 if err=p.Start();err!=nil {t.Fatal(err)}
 defer p.Stop()
 const origin="192.0.2.10:443"
 const backup="192.0.2.20:443"
 var attempts atomic.Int32
 p.run.httpsAlternative.lookup=func(ctx context.Context,family,host string)([]netip.Addr,error){
  if host!="example.com" {return nil,io.ErrUnexpectedEOF}
  return []netip.Addr{netip.MustParseAddr("192.0.2.10"),netip.MustParseAddr("192.0.2.20")},nil
 }
 p.SetTunnelDialer(func(ctx context.Context,network,addr string)(net.Conn,error){
  attempts.Add(1)
  switch addr {
  case origin:
   local,peer:=net.Pipe()
   go func(){defer peer.Close();io.Copy(io.Discard,peer)}()
   return local,nil
  case backup:
   return (&net.Dialer{}).DialContext(ctx,"tcp",server.Listener.Addr().String())
  }
  return nil,io.ErrUnexpectedEOF
 })
 tr:=&http.Transport{
  TLSClientConfig:&tls.Config{RootCAs:roots,MinVersion:tls.VersionTLS12},
  DialContext:func(ctx context.Context,network,address string)(net.Conn,error){
   client,relay:=net.Pipe()
   go p.ForwardTCP(relay,origin,true)
   return client,nil
  },
 }
 defer tr.CloseIdleConnections()
 client:=&http.Client{Transport:tr,Timeout:12*time.Second}
 response,err:=client.Get("https://example.com/")
 if err!=nil {t.Fatalf("%v %s",err,p.ErrorJournal())}
 defer response.Body.Close()
 data,err:=io.ReadAll(response.Body)
 if err!=nil || string(data)!="recovered" || requests.Load()!=1 || attempts.Load()!=2 {
  t.Fatalf("reply=%q error=%v requests=%d attempts=%d",data,err,requests.Load(),attempts.Load())
 }
 journal:=p.ErrorJournal()
 if !strings.Contains(journal,"VPN TLS first byte") || !strings.Contains(journal,backup) || p.Status().TLSRecovered!=1 {
  t.Fatal(journal)
 }
}

func TestRecoveryDualStackOriginBinding(t *testing.T) {
 var a httpsAlternatives
 const name="youtubei.googleapis.com"
 ip:=netip.MustParseAddr
 origin,v6,private:=ip("192.0.2.1"),ip("2001:db8::1"),ip("fd00::1")
 now:=time.Now()
 for _,tc:=range []struct{name string;ips []netip.Addr;want int}{
  {name,[]netip.Addr{origin,private,v6},1},
  {name,[]netip.Addr{private,v6},0},
  {"youtube.com.example.org",[]netip.Addr{origin,v6},0},
 } {
  got:=a.dualCandidates(tc.name,"443",origin,tc.ips,now)
  if len(got)!=tc.want || len(got)>0 && got[0]!=v6 {t.Fatalf("%s: %v",tc.name,got)}
 }
 a.invalidate(name,"192.0.2.1:443","[2001:db8::1]:443")
 if got:=a.dualCandidates(name,"443",origin,[]netip.Addr{origin,v6},time.Now());len(got)!=0 {
  t.Fatal("failed IPv6 candidate reused",got)
 }
}

func TestRecoveryTelegramSlowAlias(t *testing.T) {
 w:=telegramWeb{host:"telegram.org"}
 ctx,cancel:=context.WithTimeout(context.Background(),3*time.Second)
 defer cancel()
 lookup:=func(ctx context.Context,family,name string)([]netip.Addr,error){
  switch name {
  case "telegram.org":return []netip.Addr{netip.MustParseAddr("149.154.167.99")},nil
  case "www.t.me":return []netip.Addr{netip.MustParseAddr("149.154.167.100")},nil
  default:<-ctx.Done();return nil,ctx.Err()
  }
 }
 target:=w.resolve(ctx,"149.154.167.99:443",lookup,func(ctx context.Context,target string)bool{
  return ctx.Err()==nil && target=="149.154.167.100:443"
 })
 if target=="" || ctx.Err()!=nil {t.Fatal(w.summary())}
 dial:=func(context.Context,string,string)(net.Conn,error){return nil,context.DeadlineExceeded}
 if w.verify(ctx,dial,target) || !strings.Contains(w.summary(),"TCP "+target) {t.Fatal(w.summary())}
}

func TestCheckRejectsUnknownCertificate(t *testing.T) {
 server:=httptest.NewTLSServer(nil)
 defer server.Close()
 report:=checkHTTPS(context.Background(),"example.com",func(ctx context.Context,network,addr string)(net.Conn,error){
  return (&net.Dialer{}).DialContext(ctx,"tcp",server.Listener.Addr().String())
 },"192.0.2.1:443",3*time.Second)
 if !strings.Contains(report,"сертификат отклонён")||!strings.Contains(report,"SHA-256") {t.Fatal(report)}
}
