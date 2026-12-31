package general

import (
 "context"
 "errors"
 "io"
 "net"
 "sync/atomic"
 "testing"
 "time"
)

// Both runs use the same simulated unavailable TCP origin and a 100ms
// backup. Measure only connection scheduling, not real internet throughput.
func TestFirstWebLatency(t *testing.T) {
 ctx,cancel:=context.WithTimeout(context.Background(),8*time.Second)
 defer cancel()
 const origin="192.0.2.1:443"
 const backup="192.0.2.2:443"
 stall:=func(ctx context.Context,_,_ string)(net.Conn,error){
  <-ctx.Done()
  return nil,ctx.Err()
 }
 ready:=func(ctx context.Context)(net.Conn,string){
  select {
  case <-ctx.Done():return nil,""
  case <-time.After(100*time.Millisecond):
   c,peer:=net.Pipe()
   peer.Close()
   return c,backup
  }
 }
 start:=time.Now()
 attempt,stop:=context.WithTimeout(ctx,webDialTimeout)
 _,_=stall(attempt,"tcp",origin)
 stop()
 c,_:=ready(ctx)
 if c==nil {t.Fatal("baseline canceled")}
 c.Close()
 before:=time.Since(start)
 start=time.Now()
 c,target,e:=firstWebConnection(ctx,stall,origin,ready)
 after:=time.Since(start)
 if e!=nil || c==nil || target!=backup {t.Fatalf("fallback failed: %s %v",target,e)}
 c.Close()
 t.Logf("Sequential %v, staggered %v, saved %v",before.Round(time.Millisecond),after.Round(time.Millisecond),(before-after).Round(time.Millisecond))
 if after>=before || after<webHeadStart {t.Fatal("unexpected head start")}
}

func TestWebHealthyOriginAvoidsBackup(t *testing.T) {
 var count atomic.Int32
 client,peer:=net.Pipe()
 defer peer.Close()
 defer client.Close()
 c,target,e:=firstWebConnection(context.Background(),func(context.Context,string,string)(net.Conn,error){
  return client,nil
 },"origin",func(context.Context)(net.Conn,string){count.Add(1);return nil,""})
 if c!=client || target!="origin" || e!=nil || count.Load()!=0 {t.Fatal("healthy origin delayed")}
}

func TestWebFailedBackupKeepsPrimary(t *testing.T) {
 ready:=make(chan struct{})
 client,peer:=net.Pipe()
 defer peer.Close()
 defer client.Close()
 ctx,cancel:=context.WithTimeout(context.Background(),2*time.Second)
 defer cancel()
 c,_,e:=firstWebConnection(ctx,func(ctx context.Context,_,_ string)(net.Conn,error){
  select {case <-ready:return client,nil;case <-ctx.Done():return nil,ctx.Err()}
 },"origin",func(context.Context)(net.Conn,string){close(ready);return nil,""})
 if c!=client || e!=nil {t.Fatal("lost late origin",e)}
}

func TestWebCancellationClosesLateSocket(t *testing.T) {
 ctx,cancel:=context.WithCancel(context.Background())
 defer cancel()
 client,peer:=net.Pipe()
 defer peer.Close()
 defer client.Close()
 c,_,err:=firstWebConnection(ctx,func(context.Context,string,string)(net.Conn,error){
  cancel()
  return client,nil
 },"origin",func(context.Context)(net.Conn,string){return nil,""})
 if c!=nil || !errors.Is(err,context.Canceled){t.Fatal(c,err)}
 peer.SetReadDeadline(time.Now().Add(time.Second))
 if _,e:=peer.Read(make([]byte,1));!errors.Is(e,io.EOF){t.Fatal("leaked socket",e)}
}
