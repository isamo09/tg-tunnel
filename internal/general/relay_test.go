package general

import (
 "bytes"
	"context"
	"io"
	"net"
	"testing"
	"time"
)

func TestDatagramsKeepOneWayStreamAlive(t *testing.T) {
	a,client:=net.Pipe()
	remote,b:=net.Pipe()
	defer a.Close();defer b.Close()
	done:=make(chan struct{})
	noop:=func(int64){}
	go func(){defer close(done);relayDatagrams(context.Background(),client,remote,250*time.Millisecond,noop,noop,nil)}()
	a.SetDeadline(time.Now().Add(4*time.Second));b.SetDeadline(time.Now().Add(4*time.Second))
	for i:=0;i<8;i++ {
		if _,e:=b.Write([]byte{byte(i)});e!=nil{t.Fatal(e)}
		out:=make([]byte,1)
		if _,e:=io.ReadFull(a,out);e!=nil||out[0]!=byte(i){t.Fatalf("lost one-way packet %d: %v",i,e)}
		time.Sleep(50*time.Millisecond)
	}
	a.Close();b.Close()
	select{case <-done:case <-time.After(time.Second):t.Fatal("relay did not close")}
}
func TestHalfCloseDrainTracksActivity(t *testing.T) {
	activity:=newFlowActivity()
	first,finished,closed:=make(chan struct{},1),make(chan struct{}),make(chan struct{})
	first<-struct{}{}
	go watchDrain(context.Background(),first,finished,activity,250*time.Millisecond,func(){close(closed)})
	for i:=0;i<8;i++{
		activity.touch()
		time.Sleep(50*time.Millisecond)
		select{case <-closed:t.Fatal("active download closed");default:}
	}
	select{case <-closed:case <-time.After(time.Second):t.Fatal("idle drain did not close")}
	close(finished)
}

func TestPooledCopyPreservesStream(t *testing.T){
 data:=bytes.Repeat([]byte("0123456789abcdef"),32768)
 var out bytes.Buffer
 n,err:=copyStream(&out,bytes.NewReader(data))
 if err!=nil||n!=int64(len(data))||!bytes.Equal(out.Bytes(),data){t.Fatalf("copy failed: %d %v",n,err)}
}
