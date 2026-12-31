package general

import (
 "context"
 "io"
 "net"
 "net/netip"
 "strings"
 "sync/atomic"
 "syscall"
 "testing"
 "time"
)

// All destinations are fixtures. No request goes to a public network.
func TestDegradedLinkNoIPv6SharedAcrossServices(t *testing.T) {
 var a httpsAlternatives
 var attempts atomic.Int32
 a.web.noV6=a.missingV6
 ip:=netip.MustParseAddr
 dial:=func(_ context.Context,_,addr string)(net.Conn,error){
  attempts.Add(1)
  if !strings.HasPrefix(addr,"["){return nil,context.DeadlineExceeded}
  return nil,&net.OpError{Op:"dial",Net:"tcp6",Err:syscall.ENETUNREACH}
 }
 a.lookup=func(ctx context.Context,family,host string)([]netip.Addr,error){
  return []netip.Addr{ip("149.154.167.99"),ip("2001:db8::9")},nil
 }
 if c,_:=a.connect(context.Background(),dial,"t.me","149.154.167.99:443");c!=nil {t.Fatal("unreachable Telegram succeeded")}
 now:=time.Now()
 if attempts.Load()!=1 || !a.missingV6(now) || a.missingV6(now.Add(61*time.Second)) {t.Fatal(a.summary(),a.web.summary())}
 origin:=ip("192.0.2.1")
 ips:=[]netip.Addr{origin,ip("2001:db8::8"),ip("192.0.2.2"),ip("192.0.2.3")}
 for i:=0;i<76;i++ {
  candidates:=a.dualCandidates("youtubei.googleapis.com","443",origin,ips,now)
  if len(candidates)!=2 || candidates[0]!=ips[2] || candidates[1]!=ips[3] {t.Fatalf("lost IPv4 backup %v",candidates)}
 }
 if got:=a.dualCandidates("graph.facebook.com","443",origin,ips[:3],now);len(got)!=1||!got[0].Is4(){t.Fatal(got)}
 if got:=a.dualCandidates("graph.facebook.com","443",origin,ips[:3],now.Add(61*time.Second));len(got)!=2{t.Fatal(got)}
}

func TestDegradedLinkSilentPrimaryAndBackup(t *testing.T) {
 p,e:=New(0,Defaults())
 if e!=nil {t.Fatal(e)}
 if e=p.Start();e!=nil {t.Fatal(e)}
 defer p.Stop()
 var ipv4,ipv6 atomic.Int32
 p.run.httpsAlternative.lookup=func(ctx context.Context,family,host string)([]netip.Addr,error){
  ip:=netip.MustParseAddr
  return []netip.Addr{ip("192.0.2.1"),ip("192.0.2.2"),ip("2001:db8::9")},nil
 }
 p.SetTunnelDialer(func(ctx context.Context,network,addr string)(net.Conn,error){
  if strings.HasPrefix(addr,"[") {ipv6.Add(1);return nil,syscall.ENETUNREACH}
  // Both IPv4 servers accept the complete handshake but send no reply.
  if addr!="192.0.2.1:443" {time.Sleep(40*time.Millisecond)}
  ipv4.Add(1)
  c,server:=net.Pipe()
  go func(){defer server.Close();io.Copy(io.Discard,server)}()
  return c,nil
 })
 const origin="192.0.2.1:443"
 start:=time.Now()
 result:=checkHTTPS(context.Background(),"graph.facebook.com",func(_ context.Context,_,target string)(net.Conn,error){
  client,relay:=net.Pipe()
  go p.ForwardTCP(relay,target,true)
  return client,nil
 },origin,12*time.Second)
 log:=p.ErrorJournal()
 if !strings.HasPrefix(result,"TLS ") || !strings.Contains(log,"retry TLS") ||
 !strings.Contains(log,"192.0.2.2:443") || ipv4.Load()!=2 || ipv6.Load()!=1 ||
 p.Status().TLSRecovered!=0 || time.Since(start)>10*time.Second {
  t.Fatalf("unexpected result=%s IPv4=%d IPv6=%d journal=%s",result,ipv4.Load(),ipv6.Load(),log)
 }
}

func TestDegradedLinkSpareAfterTwoFailures(t *testing.T) {
 const host,origin="youtubei.googleapis.com","192.0.2.1:443"
 a:=httpsAlternatives{lookup:func(context.Context,string,string)([]netip.Addr,error){
  return []netip.Addr{netip.MustParseAddr("192.0.2.1"),netip.MustParseAddr("192.0.2.2"),
   netip.MustParseAddr("192.0.2.3"),netip.MustParseAddr("2001:db8::1")},nil
 }}
 a.invalidate(host,origin,origin)
 dial:=func(ctx context.Context,network,target string)(net.Conn,error){
  if target=="192.0.2.3:443" {time.Sleep(50*time.Millisecond)}
  c,peer:=net.Pipe()
  peer.Close()
  return c,nil
 }
 first,addr:=a.connect(context.Background(),dial,host,origin)
 if first==nil||addr!="192.0.2.2:443" {t.Fatal(addr)}
 first.Close()
 a.invalidate(host,origin,addr)
 second,next:=a.connect(context.Background(),dial,host,origin)
 if second==nil||next!="192.0.2.3:443" {t.Fatal("retried dead origin instead of spare",next)}
 second.Close()
 if a.preferred(host,origin,time.Now())!="" {t.Fatal("TCP-only candidate marked healthy")}
}

func TestDegradedLinkTelegramTCPTimeout(t *testing.T) {
 p,e:=New(0,Defaults())
 if e!=nil {t.Fatal(e)}
 if e=p.Start();e!=nil {t.Fatal(e)}
 defer p.Stop()
 p.run.httpsAlternative.lookup=func(ctx context.Context,family,host string)([]netip.Addr,error){
  return []netip.Addr{netip.MustParseAddr("149.154.167.99"),netip.MustParseAddr("2001:db8::9")},nil
 }
 p.SetTunnelDialer(func(ctx context.Context,network,addr string)(net.Conn,error){
  if strings.HasPrefix(addr,"[") {return nil,syscall.ENETUNREACH}
  <-ctx.Done()
  return nil,ctx.Err()
 })
 result:=checkHTTPS(context.Background(),"t.me",func(_ context.Context,_,target string)(net.Conn,error){
  client,relay:=net.Pipe()
  go p.ForwardTCP(relay,target,true)
  return client,nil
 },"149.154.167.99:443",8*time.Second)
 log:=p.ErrorJournal()
 if strings.Contains(result,"HTTP ")||!strings.Contains(log,"TCP не установлен")||p.Status().TCPDialTimeouts!=1||p.Status().TLSRetries!=0 {
  t.Fatalf("%s %s",result,log)
 }
}
