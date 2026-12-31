package general

import (
 "context"
 "encoding/binary"
 "io"
 "net"
 "testing"
)

func TestDNSFallbackSameResolver(t *testing.T) {
 p,err:=New(0,Defaults());if err!=nil{t.Fatal(err)}
 if err=p.Start();err!=nil{t.Fatal(err)}
 defer p.Stop()
 p.mu.Lock();r:=p.run;p.mu.Unlock()
 q:=[]byte{0x12,0x34,1,0,0,1,0,0,0,0,0,0,1,'a',3,'c','o','m',0,0,1,0,1}
 reply:=append([]byte(nil),q...);reply[2]=0x81;reply[3]=0x80
 c,peer:=net.Pipe();defer peer.Close()
 done:=make(chan error,1)
 go func(){
  var prefix [2]byte
  if _,e:=io.ReadFull(peer,prefix[:]);e!=nil{done<-e;return}
  b:=make([]byte,int(binary.BigEndian.Uint16(prefix[:])))
  if _,e:=io.ReadFull(peer,b);e!=nil{done<-e;return}
  if string(b)!=string(q){done<-io.ErrUnexpectedEOF;return}
  binary.BigEndian.PutUint16(prefix[:],uint16(len(reply)))
  done<-all(peer,append(prefix[:],reply...))
 }()
 got,err:=p.dnsTCPFallback(r,func(_ context.Context,network,addr string)(net.Conn,error){
  if network!="tcp"||addr!="192.168.1.1:53"{t.Fatalf("changed DNS server: %s %s",network,addr)}
  return c,nil
 },"192.168.1.1:53",q)
 if err!=nil||string(got)!=string(reply){t.Fatalf("fallback response: %x %v",got,err)}
 if err=<-done;err!=nil{t.Fatal(err)}
 update:=append([]byte(nil),q...);update[2]=0x28
 if dnsQuestionEnd(update)!=0{t.Fatal("DNS update eligible for retry")}
}
