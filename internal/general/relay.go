package general

import (
	"context"
	"io"
	"net"
	"sync/atomic"
	"time"
)

// Both directions share one monotonic clock. One-way media streams are active.
type flowActivity struct {
	start time.Time
	last atomic.Int64
}
func newFlowActivity() *flowActivity {return &flowActivity{start:time.Now()}}
func (a *flowActivity) touch(){a.last.Store(int64(time.Since(a.start)))}
func (a *flowActivity) remaining(idle time.Duration)time.Duration{return idle-(time.Since(a.start)-time.Duration(a.last.Load()))}
type activityWriter struct {io.Writer; activity *flowActivity}
func (w activityWriter) Write(b []byte)(int,error){n,e:=w.Writer.Write(b);if n>0{w.activity.touch()};return n,e}

// After a graceful half-close, bound idle drain rather than total download time.
func watchDrain(ctx context.Context, first,finished <-chan struct{}, activity *flowActivity, idle time.Duration, closeBoth func()){
	select {case <-first:case <-finished:return;case <-ctx.Done():closeBoth();return}
	activity.touch()
	for {
		left:=activity.remaining(idle)
		if left<=0 {closeBoth();return}
		t:=time.NewTimer(left)
		select {case <-finished:t.Stop();return;case <-ctx.Done():t.Stop();closeBoth();return;case <-t.C:}
	}
}

// A UDP flow expires only when neither direction has transferred data.
func relayDatagrams(ctx context.Context,client,remote net.Conn,idle time.Duration,up,down func(int64),onReply func()) bool {
	activity:=newFlowActivity()
	done:=make(chan struct{})
	var expired atomic.Bool
	relay:=func(dst,src net.Conn,count func(int64),reply func()){
		defer client.Close()
		defer remote.Close()
		buf:=make([]byte,65535)
		for ctx.Err()==nil{
			left:=activity.remaining(idle)
			if left<=0{expired.Store(true);return}
			_ = src.SetReadDeadline(time.Now().Add(left))
			n,e:=src.Read(buf)
			if e!=nil {
				if ne,ok:=e.(net.Error);ok&&ne.Timeout(){if activity.remaining(idle)>0{continue};expired.Store(true)}
				return
			}
			activity.touch()
			if reply!=nil{reply();reply=nil}
			_ = dst.SetWriteDeadline(time.Now().Add(idle))
			w,e:=dst.Write(buf[:n]);count(int64(w))
			if e!=nil||w!=n{return}
			activity.touch()
		}
	}
	go func(){defer close(done);relay(remote,client,up,nil)}()
	relay(client,remote,down,onReply)
	<-done
	return expired.Load()
}
