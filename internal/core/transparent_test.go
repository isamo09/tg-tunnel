package core

import (
	"bufio"
	"bytes"
	"context"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestTransparentWSSWithoutProxy(t *testing.T){
	packet:=[]byte{4,0,0,0,1,2,3,4}
	reply:=[]byte{4,0,0,0,5,6,7,8}
	serverErrors:=make(chan error,2)
	srv:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,q *http.Request){
		u:=websocket.Upgrader{Subprotocols:[]string{"binary"}}
		ws,e:=u.Upgrade(w,q,nil)
		if e!=nil {serverErrors<-e;return}
		defer ws.Close()
		_ = ws.SetReadDeadline(time.Now().Add(5*time.Second))
		_,h,e:=ws.ReadMessage()
		if e!=nil {serverErrors<-e;return}
		r,dec,enc,e:=acceptInit(h,nil)
		if e!=nil||r.dc!=4||r.tag!=0xee||r.media||r.test {serverErrors<-io.ErrUnexpectedEOF;return}
		_,data,e:=ws.ReadMessage()
		if e!=nil {serverErrors<-e;return}
		dec.XORKeyStream(data,data)
		if !bytes.Equal(data,packet){serverErrors<-io.ErrUnexpectedEOF;return}
		resp:=append([]byte{},reply...)
		enc.XORKeyStream(resp,resp)
		serverErrors<-ws.WriteMessage(websocket.BinaryMessage,resp)
	}))
	defer srv.Close()
	roots:=x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	p,e:=New(Config{})
	if e!=nil{t.Fatal(e)}
	p.connect=func(ctx context.Context,r route)(wire,string,error){
		w,e:=dialWSRoots(ctx,"wss"+strings.TrimPrefix(srv.URL,"https"),"",roots)
		return w,"wss",e
	}
	for _,obfuscated:=range []bool{false,true}{
		client,local:=net.Pipe()
		ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second)
		done:=make(chan bool,1)
		go func(){ok,_:=p.TryTransparent(ctx,local,bufio.NewReaderSize(local,16389),"149.154.167.92:443");local.Close();done<-ok}()
		_ = client.SetDeadline(time.Now().Add(5*time.Second))
		h:=[]byte{0xee,0xee,0xee,0xee}
		data:=append([]byte{},packet...)
		if obfuscated {
			// Random bytes at 60:62 are deliberately not a valid proxy DC ID.
			init,enc,dec:=testClientInit(t,nil,12345,0xee)
			h=init
			enc.XORKeyStream(data,data)
			if _,e=client.Write(h);e!=nil{t.Fatal(e)}
			if _,e=client.Write(data);e!=nil{t.Fatal(e)}
			got:=make([]byte,len(reply))
			if _,e=io.ReadFull(client,got);e!=nil{t.Fatal(e)}
			dec.XORKeyStream(got,got)
			if !bytes.Equal(got,reply){t.Fatalf("obfuscated reply: %x",got)}
		}else{
			if _,e=client.Write(append(h,data...));e!=nil{t.Fatal(e)}
			got:=make([]byte,len(reply))
			if _,e=io.ReadFull(client,got);e!=nil||!bytes.Equal(got,reply){t.Fatalf("plain reply %x %v",got,e)}
		}
		if e=<-serverErrors;e!=nil{t.Fatal(e)}
		client.Close();cancel()
		if !<-done {t.Fatal("not handled")}
	}
	if st:=p.Status();st.Running||st.WSS!=2 {t.Fatalf("unexpected transparent stats %+v",st)}
}
func TestTransparentPassesHTTPSAndUnknownDC(t *testing.T){
	a,b:=net.Pipe()
	defer a.Close()
	defer b.Close()
	p,e:=New(Config{})
	if e!=nil{t.Fatal(e)}
	r:=bufio.NewReader(b)
	if ok,e:=p.TryTransparent(context.Background(),b,r,"192.0.2.9:443");ok||e!=nil{t.Fatal("unknown address intercepted")}
	h:=[]byte{22,3,1,0,4}
	go a.Write(h)
	if ok,e:=p.TryTransparent(context.Background(),b,r,"149.154.167.92:443");ok||e!=nil{t.Fatal("HTTPS intercepted")}
	got:=make([]byte,len(h))
	if _,e=io.ReadFull(r,got);e!=nil||!bytes.Equal(h,got){t.Fatalf("HTTPS data lost %x %v",got,e)}
	if r,ok:=directRoute("[2001:67c:4e8:f004::b]:5222");!ok||r.dc!=4||!r.media{t.Fatal("IPv6 route incorrect")}
}

func TestDirectDC2Bootstrap(t *testing.T) {
 for _,ip:=range []string{"149.154.167.41","149.154.167.50","149.154.167.51"} {
  for _,port:=range []string{"80","443","5222"} {
   addr:=net.JoinHostPort(ip,port)
   if r,ok:=directRoute(addr);!ok||r.dc!=2||r.media||UnknownTelegramDC(addr){t.Fatalf("invalid DC2 route %s",addr)}
  }
 }
 if _,ok:=directRoute("149.154.167.99:443");ok{t.Fatal("unverified HTTPS address mapped to DC")}
}

func TestDirectDC2MediaEndpoint(t *testing.T) {
 r,ok:=directRoute("149.154.162.123:443")
 if !ok||r.dc!=2||!r.media{t.Fatal("DC2 media endpoint not recognized")}
 if UnknownTelegramDC("149.154.162.123:443"){t.Fatal("known media endpoint marked unknown")}
}
