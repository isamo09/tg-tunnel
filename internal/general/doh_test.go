package general

import (
 "bytes"
 "context"
 "encoding/binary"
 "errors"
 "io"
 "net"
 "net/http"
 "sync/atomic"
 "testing"
 "time"
)

type dohTestTransport func(*http.Request)(*http.Response,error)
func (f dohTestTransport) RoundTrip(r *http.Request)(*http.Response,error){return f(r)}

func testQuestion() []byte {
 return []byte{0x12,0x34,1,0,0,1,0,0,0,0,0,0,1,'a',3,'c','o','m',0,0,1,0,1}
}

func testDNSAnswer(q []byte)[]byte{
 end:=dnsQuestionEnd(q)
 ans:=append([]byte(nil),q[:end]...)
 ans[2]=0x81;ans[3]=0x80;ans[7]=1
 clear(ans[8:12])
 return append(ans,0xc0,12,0,1,0,1,0,0,0,60,0,4,192,0,2,7)
}

func mockDNS(t *testing.T,server func(int,[]byte)[]byte)*secureDNS{
 d:=new(secureDNS)
 for i,ep:=range dohServers {
  d.clients[i]=&http.Client{Transport:dohTestTransport(func(req *http.Request)(*http.Response,error){
   if req.Method!="POST" || req.URL.String()!="https://"+ep.host+"/dns-query" || req.Header.Get("Content-Type")!="application/dns-message" {t.Error("unexpected request",req.URL)}
   q,_:=io.ReadAll(req.Body);req.Body.Close()
   b:=server(i,q)
   if b==nil{return nil,errors.New("offline")}
   return &http.Response{StatusCode:200,Header:http.Header{"Content-Type":[]string{"application/dns-message"}},Body:io.NopCloser(bytes.NewReader(b))},nil
  })}
 }
 return d
}

func TestEncryptedDNSFailover(t *testing.T){
 for _,which:=range []string{"offline","servfail","mismatch","malformed"} {
  t.Run(which,func(t *testing.T){
   calls:=[2]int{}
   d:=mockDNS(t,func(i int,q []byte)[]byte{
    calls[i]++
    a:=testDNSAnswer(q)
    if i==0 {switch which{case "offline":return nil;case "servfail":a[3]=0x82;case "mismatch":a[13]='b';case "malformed":a=a[:len(a)-1]}}
    return a
   })
   for range 2 {
    reply,e:=d.query(context.Background(),testQuestion())
    if e!=nil||!bytes.Equal(reply,testDNSAnswer(testQuestion())){t.Fatal(reply,e)}
   }
   if calls!=[2]int{1,2}||*d.last.Load()!="Cloudflare" {t.Fatal(calls)}
  })
 }
}

func TestDoHInternalLookup(t *testing.T){
 var calls atomic.Int32
 d:=mockDNS(t,func(i int,q []byte)[]byte{calls.Add(1);return testDNSAnswer(q)})
 ctx,cancel:=context.WithTimeout(context.Background(),3*time.Second)
 defer cancel()
 got,e:=d.lookup(ctx,"ip4","unit-test.lannet.invalid")
 if e!=nil||len(got)!=1||got[0].String()!="192.0.2.7"||calls.Load()!=1 {t.Fatal(got,e,calls.Load())}
}

func TestTUNDNSNoCleartextFallback(t *testing.T){
 for _,tcp:=range []bool{false,true} {
  d:=newSecureDNS(func(_ context.Context,network,addr string)(net.Conn,error){
   if network!="tcp" || (addr!="8.8.8.8:443"&&addr!="1.1.1.1:443"){t.Errorf("unexpected upstream %s %s",network,addr)}
   return nil,errors.New("offline")
  })
  a,b:=net.Pipe()
  a.SetDeadline(time.Now().Add(3*time.Second))
  go func(){defer b.Close();d.relay(context.Background(),b,tcp,nil)}()
  q:=testQuestion()
  if tcp {q=append([]byte{0,byte(len(q))},q...)}
  if _,e:=a.Write(q);e!=nil{t.Fatal(e)}
  reply:=make([]byte,len(q))
  if _,e:=io.ReadFull(a,reply);e!=nil{t.Fatal(e)}
  if tcp {
   if int(binary.BigEndian.Uint16(reply))!=len(reply)-2{t.Fatal("length")}
   reply=reply[2:]
  }
  if reply[3]&15!=2 || !dnsResponseMatches(testQuestion(),reply){t.Fatal("expected SERVFAIL")}
  a.Close();d.close()
 }
 if managedDNS("192.168.1.1:853")||managedDNS("8.8.8.8:853")||!managedDNS("8.8.8.8:53")||!managedDNS("1.1.1.1:53"){t.Fatal("unexpected DNS interception")}
}

func TestAlternateResolversAfterNetworkFailure(t *testing.T) {
 for _,mode:=range []string{"different","duplicate","unavailable"} {
  t.Run(mode,func(t *testing.T){
   d:=mockDNS(t,func(i int,q []byte)[]byte{
    if i==0&&mode=="unavailable"{return nil}
    a:=testDNSAnswer(q)
    if i==1&&mode!="duplicate" {a[len(a)-1]=8}
    return a
   })
   ctx,cancel:=context.WithTimeout(context.Background(),3*time.Second)
   defer cancel()
   ips,e:=d.alternatives(ctx,"ip4","unit-test.lannet.invalid")
   if e!=nil{t.Fatal(e)}
   found:=map[string]bool{}
   for _,ip:=range ips{found[ip.String()]=true}
   if len(ips)!=len(found)||found["192.0.2.7"]!=(mode!="unavailable")||found["192.0.2.8"]!=(mode!="duplicate"){t.Fatal(ips)}
   if d.comparisons.Load()!=1||d.fallbacks.Load()==0{t.Fatal(d.summary())}
  })
 }
}
