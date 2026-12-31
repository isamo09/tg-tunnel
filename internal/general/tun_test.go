package general

import (
	"crypto/tls"
	"bytes"
	"bufio"
	"context"
 "encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

func TestServerName(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	go tls.Client(a, &tls.Config{ServerName: "github.com"}).Handshake()
	b.SetReadDeadline(time.Now().Add(time.Second))
	h := make([]byte, 5)
	if _, e := io.ReadFull(b, h); e != nil {
		t.Fatal(e)
	}
	n := int(h[3])<<8 | int(h[4])
	p := make([]byte, n)
	if _, e := io.ReadFull(b, p); e != nil {
		t.Fatal(e)
	}
	if name := serverName(append(h, p...)); name != "github.com" {
		t.Fatal(name)
	}
}
func TestTunnelTCPDirect(t *testing.T) {
	p, e := New(0, Defaults())
	if e != nil {
		t.Fatal(e)
	}
	if e = p.Start(); e != nil {
		t.Fatal(e)
	}
	defer p.Stop()
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	go func() {
		c, e := l.Accept()
		if e == nil {
			defer c.Close()
			b := make([]byte, 5)
			io.ReadFull(c, b)
			c.Write(b)
		}
	}()
	a, b := net.Pipe()
	defer a.Close()
	go p.ForwardTCP(b, l.Addr().String(), false)
	a.SetDeadline(time.Now().Add(2 * time.Second))
	if _, e = a.Write([]byte("hello")); e != nil {
		t.Fatal(e)
	}
	buf := make([]byte, 5)
	if _, e = io.ReadFull(a, buf); e != nil || string(buf) != "hello" {
		t.Fatalf("%q %v", buf, e)
	}
}

func TestTunnelUDPDirect(t *testing.T) {
	p, e := New(0, Defaults())
	if e != nil {
		t.Fatal(e)
	}
	if e = p.Start(); e != nil {
		t.Fatal(e)
	}
	defer p.Stop()
	u, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	defer u.Close()
	go func() {
		b := make([]byte, 128)
		n, a, e := u.ReadFromUDP(b)
		if e == nil {
			_, _ = u.WriteToUDP(b[:n], a)
		}
	}()
	a, b := net.Pipe()
	defer a.Close()
	go p.ForwardUDP(b, u.LocalAddr().String())
	a.SetDeadline(time.Now().Add(2 * time.Second))
	if _, e = a.Write([]byte("dns-test")); e != nil {
		t.Fatal(e)
	}
	data := make([]byte, 8)
	if _, e = io.ReadFull(a, data); e != nil || string(data) != "dns-test" {
		t.Fatalf("UDP echo: %q %v", data, e)
	}
}

// A short non-TLS request must not be held waiting for a TLS header.
func TestTunnelShortDirectRequest(t *testing.T) {
 p, e := New(0, Defaults())
 if e != nil { t.Fatal(e) }
 if e = p.Start(); e != nil { t.Fatal(e) }
 defer p.Stop()
 l, e := net.Listen("tcp", "127.0.0.1:0")
 if e != nil { t.Fatal(e) }
 defer l.Close()
 go func() {
  c, e := l.Accept()
  if e != nil { return }
  defer c.Close()
  b := make([]byte, 1)
  if _, e = io.ReadFull(c,b); e==nil { _,_ = c.Write(b) }
 }()
 a,b:=net.Pipe()
 defer a.Close()
 go p.ForwardTCP(b,l.Addr().String(),false)
 a.SetDeadline(time.Now().Add(650*time.Millisecond))
 if _,e=a.Write([]byte("x"));e!=nil { t.Fatal(e) }
 data:=make([]byte,1)
 if _,e=io.ReadFull(a,data);e!=nil || string(data)!="x" { t.Fatalf("direct short request: %q %v",data,e) }
 if st:=p.Status();st.Direct!=1 || st.Modified!=0 { t.Fatalf("unexpected direct stats: %+v",st) }
}


// UDP/443 is deliberately forwarded unchanged; it must not inflate TLS stats.
func TestTunnelUDP443Diagnostic(t *testing.T) {
	p, e := New(0, Defaults())
	if e != nil { t.Fatal(e) }
	if e = p.Start(); e != nil { t.Fatal(e) }
	defer p.Stop()
	remote, echo := net.Pipe()
	defer echo.Close()
	p.SetTunnelDialer(func(context.Context, string, string) (net.Conn, error) { return remote, nil })
	go func() {
		b := make([]byte, 4)
		if _, e := io.ReadFull(echo, b); e == nil { _, _ = echo.Write(b) }
	}()
	a, b := net.Pipe()
	defer a.Close()
	go p.ForwardUDP(b, "192.0.2.1:443")
	a.SetDeadline(time.Now().Add(2*time.Second))
	if _, e = a.Write([]byte("test")); e != nil { t.Fatal(e) }
	got := make([]byte,4)
	if _, e = io.ReadFull(a,got); e != nil || string(got)!="test" { t.Fatalf("UDP echo: %q %v",got,e) }
	st := p.Status()
	if st.UDP443 != 1 || st.UDP443Replies != 1 || st.Direct != 1 || st.Modified != 0 || st.TLSNames != 0 { t.Fatalf("unexpected stats: %+v",st) }
}

// The first connection closes without responding. The alternative sees only
// the ClientHello; queued application data must wait for a server response.
func TestTunnelAutoRetriesOnlyHello(t *testing.T) {
	p, err := New(0, Defaults())
	if err != nil {t.Fatal(err)}
	if err = p.Start(); err != nil {t.Fatal(err)}
	defer p.Stop()

	// A synthetic complete ClientHello is sufficient to exercise record framing.
	hello := []byte{22,3,1,0,8,1,0,0,4,10,11,12,13}
	trailing := []byte{23,3,3,0,3,5,6,7}
	first,firstPeer:=net.Pipe()
	second,secondPeer:=net.Pipe()
	defer firstPeer.Close()
	defer secondPeer.Close()
	dials:=0
	p.SetTunnelDialer(func(context.Context,string,string)(net.Conn,error){
		dials++
		switch dials {case 1:return first,nil;case 2:return second,nil}
		return nil,io.ErrUnexpectedEOF
	})
	peerResult:=make(chan error,1)
	go func(){
		defer firstPeer.Close()
		b:=make([]byte,len(hello))
		_,e:=io.ReadFull(firstPeer,b)
		if e!=nil {peerResult<-e;return}
		if string(b)!=string(hello){peerResult<-io.ErrUnexpectedEOF;return}
	}()
	go func(){
		defer secondPeer.Close()
		// Record splitting increases the wire size by five bytes.
		b:=make([]byte,len(hello)+5)
		if _,e:=io.ReadFull(secondPeer,b);e!=nil {peerResult<-e;return}
		if b[0]!=22 || b[9]!=22 {peerResult<-io.ErrUnexpectedEOF;return}
		// A deadline confirms the queued application record was not sent.
		secondPeer.SetReadDeadline(time.Now().Add(40*time.Millisecond))
		var early [1]byte
		if n,_:=secondPeer.Read(early[:]);n!=0 {peerResult<-io.ErrUnexpectedEOF;return}
		secondPeer.SetReadDeadline(time.Time{})
		if _,e:=secondPeer.Write([]byte{22});e!=nil {peerResult<-e;return}
		b=make([]byte,len(trailing))
		if _,e:=io.ReadFull(secondPeer,b);e!=nil {peerResult<-e;return}
		if string(b)!=string(trailing){peerResult<-io.ErrUnexpectedEOF;return}
		peerResult<-nil
	}()
	a,b:=net.Pipe()
	defer a.Close()
	go p.ForwardTCP(b,"192.0.2.1:443",true)
	a.SetDeadline(time.Now().Add(3*time.Second))
	if _,err=a.Write(append(append([]byte(nil),hello...),trailing...));err!=nil {t.Fatal(err)}
	var reply [1]byte
	if _,err=io.ReadFull(a,reply[:]);err!=nil||reply[0]!=22 {t.Fatalf("reply %v %v",reply,err)}
	select {case err=<-peerResult:if err!=nil{t.Fatal(err)};case <-time.After(time.Second):t.Fatal("peer timed out")}
	st:=p.Status()
	if st.TLSRetries!=1||st.TLSRecovered!=1||st.Route.Last!="records" {t.Fatalf("unexpected retry stats: %+v",st)}
}
func TestSingleClientHello(t *testing.T){
	h:=[]byte{22,3,1,0,8,1,0,0,4,10,11,12,13}
	if !singleClientHello(h)||singleClientHello(h[:len(h)-1])||singleClientHello(append(h,1)) {t.Fatal("wrong TLS record boundary")}
	h[8]=3
	if singleClientHello(h){t.Fatal("accepted partial handshake")}
}

func TestFailedTCPDialName(t *testing.T) {
	a,b:=net.Pipe()
	defer a.Close()
	defer b.Close()
	go tls.Client(a,&tls.Config{ServerName:"www.youtube.com"}).Handshake()
	if name:=failedDialName(b);name!="www.youtube.com"{t.Fatalf("unexpected name: %q",name)}
}

func TestTLSCutInsideRealServerName(t *testing.T) {
	a,b:=net.Pipe()
	defer a.Close()
	defer b.Close()
	go tls.Client(a,&tls.Config{ServerName:"www.youtube.com"}).Handshake()
	b.SetReadDeadline(time.Now().Add(time.Second))
	h:=make([]byte,5)
	if _,err:=io.ReadFull(b,h);err!=nil {t.Fatal(err)}
	n:=int(h[3])<<8|int(h[4])
	payload:=make([]byte,n)
	if _,err:=io.ReadFull(b,payload);err!=nil{t.Fatal(err)}
	record:=append(h,payload...)
	name,off:=serverNameOffset(record)
	if name!="www.youtube.com"||off<5||off+len(name)>len(record)||string(record[off:off+len(name)])!=name{
		t.Fatalf("invalid hostname offset %q %d",name,off)
	}
	for _,tech:=range []string{"records","records+split"} {
		var out bytes.Buffer
		_,modified,err:=firstTLS(bufio.NewReader(bytes.NewReader(record)),&out,tech)
		if err!=nil||!modified {t.Fatalf("%s: %v %v",tech,modified,err)}
		wire:=out.Bytes()
		cut:=int(wire[3])<<8|int(wire[4])
		if cut+5<=off||cut+5>=off+len(name){t.Fatalf("%s split not inside name: %d",tech,cut+5)}
		joined:=append(append([]byte(nil),wire[5:5+cut]...),wire[10+cut:]...)
		if !bytes.Equal(joined,payload){t.Fatalf("%s altered handshake bytes",tech)}
	}
}

func helloWithECH(t *testing.T,host string) []byte {
 a,b:=net.Pipe();defer a.Close();defer b.Close()
 go tls.Client(a,&tls.Config{ServerName:host}).Handshake()
 _=b.SetReadDeadline(time.Now().Add(time.Second))
 header:=make([]byte,5);if _,err:=io.ReadFull(b,header);err!=nil{t.Fatal(err)}
 payload:=make([]byte,int(binary.BigEndian.Uint16(header[3:5])));if _,err:=io.ReadFull(b,payload);err!=nil{t.Fatal(err)}
 record:=append(header,payload...)
 // Insert ECH after SNI; the extension parser must scan the whole list.
 i:=9+34;i+=1+int(record[i]);i+=2+int(binary.BigEndian.Uint16(record[i:i+2]));i+=1+int(record[i])
 n:=binary.BigEndian.Uint16(record[i:i+2]);record=append(record,0xfe,0x0d,0,1,0)
 binary.BigEndian.PutUint16(record[i:i+2],n+5)
 binary.BigEndian.PutUint16(record[3:5],uint16(len(record)-5))
 h:=len(record)-9;record[6]=byte(h>>16);record[7]=byte(h>>8);record[8]=byte(h)
 return record
}

func TestECHOuterNameNotUsedForAlternate(t *testing.T) {
 record:=helloWithECH(t,"cloudflare-ech.com")
 name,_,ech:=clientHelloInfo(record)
 if name!="cloudflare-ech.com"||!ech {t.Fatalf("incorrect ECH recognition: %q %v",name,ech)}
 c,d:=net.Pipe();defer c.Close();defer d.Close()
 go c.Write(record)
 if got:=failedDialName(d);got!=""{t.Fatalf("outer name used for alternate: %s",got)}
}

func TestYouTubeWithECHRouting(t *testing.T) {
 for _,host:=range []string{"youtubei.googleapis.com","redirector.googlevideo.com","i.ytimg.com","yt3.ggpht.com"} {
  record:=helloWithECH(t,host)
  if got:=failedDialNameBufferedForTest(record);got!=host {t.Fatalf("missing route for %s: %q",host,got)}
 }
 for _,host:=range []string{"cloudflare-ech.com","notyoutube.com","youtube.com.example.org","other.googleapis.com"} {
  if routingName(helloWithECH(t,host))!="" {t.Fatalf("unexpected ECH route for %s",host)}
 }
}

func failedDialNameBufferedForTest(record []byte) string {
 a,b:=net.Pipe()
 defer a.Close()
 defer b.Close()
 go a.Write(record)
 return failedDialName(b)
}

func TestTelegramHTTPSWithECH(t *testing.T) {
 for _,host:=range []string{"t.me","www.t.me","telegram.org","telegram.me"} {
  if got:=failedDialNameBufferedForTest(helloWithECH(t,host));got!=host {t.Fatalf("missing HTTPS name %s: %q",host,got)}
 }
 for _,host:=range []string{"t.me.example.org","nottelegram.org","cloudflare-ech.com"} {
  if got:=routingName(helloWithECH(t,host));got!="" {t.Fatalf("accepted unrelated name %q",got)}
 }
}

func TestSmallRecordsExactHandshake(t *testing.T) {
 b:=make([]byte,2053)
 copy(b,[]byte{22,3,1,8,0,1,0,7,252})
 for i:=9;i<len(b);i++{b[i]=byte(i)}
 var out bytes.Buffer
 _,changed,err:=firstTLS(bufio.NewReader(bytes.NewReader(b)),&out,"small-records")
 if err!=nil || !changed {t.Fatal(err)}
 var joined []byte
 for out.Len()>0 {
  header:=out.Next(5)
  if len(header)!=5 || !bytes.Equal(header[:3],b[:3]) {t.Fatal("header")}
  n:=int(binary.BigEndian.Uint16(header[3:]))
  if n==0||n>512||n>out.Len(){t.Fatal("invalid TLS record",n)}
  joined=append(joined,out.Next(n)...)
 }
 if !bytes.Equal(joined,b[5:]){t.Fatal("ClientHello changed")}
}
