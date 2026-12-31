package general

import (
 "context"
 "encoding/binary"
 "fmt"
 "io"
 "net"
 "time"
)

// Only standard one-question DNS queries are retried. Never retry updates,
// responses, or DNS-over-TLS; the TCP connection goes to the same resolver.
func dnsQuestionEnd(q []byte) int {
 if len(q)<17 || q[2]&0xf8!=0 || binary.BigEndian.Uint16(q[4:6])!=1 {return 0}
 for i:=12;i<len(q); {
  n:=int(q[i]);i++
  if n==0 {if i+4<=len(q){return i+4};return 0}
  if n>63 || i+n>len(q){return 0}
  i+=n
 }
 return 0
}
func dnsResponseMatches(q,reply []byte) bool {
 return len(q)>=12 && len(reply)>=12 && reply[0]==q[0] && reply[1]==q[1] && reply[2]&0x80!=0 && reply[2]&0x78==q[2]&0x78
}
func (p *Proxy) dnsTCPFallback(r *running,dial dialFunc,address string,q []byte) ([]byte,error) {
 end:=dnsQuestionEnd(q)
 if end==0 || len(q)>65535 {return nil,fmt.Errorf("not a standard DNS question")}
 ctx,cancel:=context.WithTimeout(r.ctx,3*time.Second)
 defer cancel()
 c,err:=dial(ctx,"tcp",address)
 if err!=nil{return nil,err}
 defer c.Close()
 if !r.add(c){return nil,context.Canceled}
 defer r.remove(c)
 if d,ok:=ctx.Deadline();ok{_ = c.SetDeadline(d)}
 framed:=make([]byte,len(q)+2)
 binary.BigEndian.PutUint16(framed,uint16(len(q)))
 copy(framed[2:],q)
 if err=all(c,framed);err!=nil{return nil,err}
 var size [2]byte
 if _,err=io.ReadFull(c,size[:]);err!=nil{return nil,err}
 reply:=make([]byte,int(binary.BigEndian.Uint16(size[:])))
 if _,err=io.ReadFull(c,reply);err!=nil{return nil,err}
 if !dnsResponseMatches(q,reply){return nil,fmt.Errorf("invalid DNS response")}
 // Do not assume the client advertised EDNS or accepts a large UDP answer.
 // Return a valid truncated response so the client can use TCP itself.
 if len(reply)>512 {
  truncated:=append([]byte(nil),q[:end]...)
  copy(truncated[2:4],reply[2:4]);truncated[2]|=2
  for i:=6;i<12;i++{truncated[i]=0}
  return truncated,nil
 }
 return reply,nil
}

func (p *Proxy) relayDNS(r *running,client,remote net.Conn,dial dialFunc,address string) {
 query:=make([]byte,65535)
 response:=make([]byte,65535)
 for r.ctx.Err()==nil {
  _=client.SetReadDeadline(time.Now().Add(15*time.Second))
  n,err:=client.Read(query)
  if err!=nil{return}
  q:=query[:n]
  standard:=dnsQuestionEnd(q)>0
  _=remote.SetDeadline(time.Now().Add(2*time.Second))
  sent,sendErr:=remote.Write(q)
  p.up.Add(int64(sent))
  var reply []byte
  if sendErr==nil && sent==n {
   for {
    count,readErr:=remote.Read(response)
    if readErr!=nil{err=readErr;break}
    if !standard||dnsResponseMatches(q,response[:count]) {reply=response[:count];break}
   }
  } else {err=sendErr}
  if reply==nil && standard && r.ctx.Err()==nil {
   reply,err=p.dnsTCPFallback(r,dial,address,q)
  }
  if reply==nil {
   if r.ctx.Err()==nil {p.recordDNSError(fmt.Errorf("TUN DNS %s: no UDP reply / TCP fallback failed: %v",address,err))}
   continue
  }
  _=client.SetWriteDeadline(time.Now().Add(3*time.Second))
  count,err:=client.Write(reply)
  p.down.Add(int64(count))
  if err!=nil||count!=len(reply){return}
 }
}
