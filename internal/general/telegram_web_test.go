package general

import (
 "context"
 "net"
 "net/http/httptest"
 "net/netip"
 "testing"
 "sync/atomic"
 "time"
)

func TestTelegramWebFallback(t *testing.T) {
 ip:=netip.MustParseAddr
 ctx:=context.Background()
 origin:="149.154.167.99:443"
 var calls atomic.Int32
 lookup:=func(ctx context.Context,family,host string)([]netip.Addr,error){
  calls.Add(1)
  switch host {
  case "t.me":return []netip.Addr{ip("149.154.167.99"),ip("2001:db8::1")},nil
  case "www.t.me","telegram.me":return []netip.Addr{ip("149.154.167.99"),ip("127.0.0.1"),ip("192.168.1.1"),ip("192.0.2.1")},nil
  case "telegram.org":return []netip.Addr{ip("149.154.167.100")},nil
  }
  t.Fatal("unexpected lookup");return nil,nil
 }
 var w telegramWeb
 candidates:=w.candidates(ctx,lookup,ip("149.154.167.99"))
 if len(candidates)!=2||candidates[0]!="[2001:db8::1]:443"||candidates[1]!="149.154.167.100:443" {t.Fatal(candidates)}
 verify:=func(_ context.Context,s string)bool{return s=="149.154.167.100:443"}
 if got:=w.resolve(ctx,origin,lookup,verify);got!="149.154.167.100:443"{t.Fatal(got)}
 n:=calls.Load()
 if got:=w.resolve(ctx,origin,lookup,verify);got==""||calls.Load()!=n{t.Fatal("verified endpoint not reused")}
 w.forget("149.154.167.100:443")
 if got:=w.resolve(ctx,origin,lookup,func(context.Context,string)bool{return false});got!=""{t.Fatal("unverified fallback",got)}
 if got:=w.resolve(ctx,"149.154.167.51:443",lookup,verify);got!=""{t.Fatal("mismatched origin",got)}
}

func TestTelegramWebCancellation(t *testing.T){
 var w telegramWeb
 ctx,cancel:=context.WithTimeout(context.Background(),time.Second)
 defer cancel()
 w.pending=make(chan struct{})
 cancel()
 if w.resolve(ctx,"149.154.167.99:443",nil,nil)!=""{t.Fatal("cancelled lookup returned target")}
}

func TestTelegramWebRejectsUntrustedTLS(t *testing.T) {
 srv:=httptest.NewTLSServer(nil)
 defer srv.Close()
 ctx,cancel:=context.WithTimeout(context.Background(),3*time.Second)
 defer cancel()
 dial:=func(ctx context.Context,network,address string)(net.Conn,error){
  return (&net.Dialer{}).DialContext(ctx,network,srv.Listener.Addr().String())
 }
 var w telegramWeb
 if w.verify(ctx,dial,"149.154.167.100:443"){t.Fatal("untrusted certificate accepted")}
 if w.certErrors.Load()!=1||w.tcpErrors.Load()!=0 {t.Fatal(w.summary())}
}

func TestOnlyOneIPv4TelegramWeb(t *testing.T) {
 ip:=netip.MustParseAddr
 w:=telegramWeb{edge:ip(telegramEdge),noV6:func(time.Time)bool{return true}}
 lookup:=func(_ context.Context,_,_ string)([]netip.Addr,error){
  return []netip.Addr{ip("149.154.167.99")},nil
 }
 candidates:=w.candidates(context.Background(),lookup,ip("149.154.167.99"))
 if len(candidates)!=1||candidates[0]!=telegramEdge+":443" {t.Fatal(candidates)}
 if got:=w.resolve(context.Background(),"149.154.167.99:443",lookup,func(context.Context,string)bool{return false});got!="" {
  t.Fatal("unverified edge used",got)
 }
}
