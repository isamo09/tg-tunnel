//go:build linux && !android

package tunnel

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/isamo09/tg-tunnel/internal/general"
	"golang.org/x/sys/unix"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
)

// A real client TCP/IP stack and datagram socketpair emulate a TUN fd, not just
// net.Pipe connections. Traffic crosses the packet endpoint in both directions.
func TestPacketRoundTripAndStop(t *testing.T) {
	host := net.IPv4(127, 0, 0, 1)
	target := net.IP{192, 0, 2, 10}
	p, e := general.New(0, general.Defaults())
	if e != nil {
		t.Fatal(e)
	}
	p.SetTunnelDialer(func(ctx context.Context, network, address string) (net.Conn, error) {
		_, port, e := net.SplitHostPort(address)
		if e != nil {
			return nil, e
		}
		return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(host.String(), port))
	})
	if e = p.Start(); e != nil {
		t.Fatal(e)
	}
	defer p.Stop()
	fds, e := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer unix.Close(fds[0])
	defer unix.Close(fds[1])
	d, e := NewFD(fds[0])
	if e != nil {
		t.Fatal(e)
	}
	peer, e := NewFD(fds[1])
	if e != nil {
		t.Fatal(e)
	}
	defer peer.Close()
	sess, e := New(d, p, 1500, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer sess.CloseWithin(2 * time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ep := channel.New(128, 1500, "")
	client := stack.New(stack.Options{NetworkProtocols: []stack.NetworkProtocolFactory{ipv4.NewProtocol}, TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol}})
	if er := client.CreateNIC(1, ep); er != nil {
		t.Fatal(er)
	}
	if er := client.AddProtocolAddress(1, tcpip.ProtocolAddress{Protocol: header.IPv4ProtocolNumber, AddressWithPrefix: tcpip.AddressWithPrefix{Address: tcpip.AddrFrom4([4]byte{10, 231, 0, 2}), PrefixLen: 24}}, stack.AddressProperties{}); er != nil {
		t.Fatal(er)
	}
	client.SetRouteTable([]tcpip.Route{{Destination: header.IPv4EmptySubnet, NIC: 1}})
	defer func() { cancel(); peer.Close(); ep.Close(); client.Destroy() }()
	go func() {
		for {
			pkt := ep.ReadContext(ctx)
			if pkt == nil {
				return
			}
			v := pkt.ToView()
			pkt.DecRef()
			_, e := peer.Write(v.AsSlice())
			v.Release()
			if e != nil {
				return
			}
		}
	}()
	go func() {
		b := make([]byte, 1600)
		for {
			n, e := peer.Read(b)
			if e != nil {
				return
			}
			pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(append([]byte(nil), b[:n]...))})
			ep.InjectInbound(header.IPv4ProtocolNumber, pkt)
			pkt.DecRef()
		}
	}()
	l, e := net.ListenTCP("tcp4", &net.TCPAddr{IP: host})
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	go func() {
		c, e := l.Accept()
		if e == nil {
			defer c.Close()
			b := make([]byte, 5)
			if _, e = io.ReadFull(c, b); e == nil {
				c.Write(b)
			}
		}
	}()
	addr := tcpip.FullAddress{NIC: 1, Addr: tcpip.AddrFromSlice(target), Port: uint16(l.Addr().(*net.TCPAddr).Port)}
	dialCtx, dc := context.WithTimeout(ctx, 5*time.Second)
	defer dc()
	c, e := gonet.DialTCPWithBind(dialCtx, client, tcpip.FullAddress{}, addr, header.IPv4ProtocolNumber)
	if e != nil {
		t.Fatalf("TCP packet handshake: %v, device: %s", e, sess.Error())
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(4 * time.Second))
	if _, e = c.Write([]byte("hello")); e != nil {
		t.Fatal(e)
	}
	b := make([]byte, 5)
	if _, e = io.ReadFull(c, b); e != nil || string(b) != "hello" {
		t.Fatalf("TCP echo: %q %v", b, e)
	}
	// Run a real TLS/HTTP handshake over the packet device, with an explicit
	// test trust root and TLS record processing enabled for the certificate name.
	https := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "https-ok") }))
	defer https.Close()
	cert := https.Certificate()
	if len(cert.DNSNames) == 0 {
		t.Fatal("test certificate has no DNS name")
	}
	name := cert.DNSNames[0]
	rules := general.Defaults()
	// Explicit record mode exercises the transformation; auto starts direct.
	rules.Technique = "records"
	rules.Custom = append(rules.Custom, name)
	if e = p.SetRules(rules); e != nil {
		t.Fatal(e)
	}
	addr.Port = uint16(https.Listener.Addr().(*net.TCPAddr).Port)
	hc, e := gonet.DialTCPWithBind(dialCtx, client, tcpip.FullAddress{}, addr, header.IPv4ProtocolNumber)
	if e != nil {
		t.Fatal(e)
	}
	defer hc.Close()
	hc.SetDeadline(time.Now().Add(4 * time.Second))
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	tlsConn := tls.Client(hc, &tls.Config{RootCAs: roots, ServerName: name})
	defer tlsConn.Close()
	req, _ := http.NewRequest("GET", "https://"+name+"/", nil)
	if e = req.Write(tlsConn); e != nil {
		t.Fatalf("TLS request: %v", e)
	}
	resp, e := http.ReadResponse(bufio.NewReader(tlsConn), req)
	if e != nil {
		t.Fatal(e)
	}
	body, e := io.ReadAll(resp.Body)
	resp.Body.Close()
	if e != nil || string(body) != "https-ok" {
		t.Fatalf("HTTPS: %q %v", body, e)
	}
	if p.Status().Modified == 0 {
		t.Fatal("TLS rule was not exercised")
	}
    // The same HTTPS request must work with no matching host/IP rule and
    // must not increase the modified counter.
    modified := p.Status().Modified
    if e = p.SetRules(general.Rules{Technique:"auto"}); e != nil { t.Fatal(e) }
    directCtx, directCancel := context.WithTimeout(ctx,5*time.Second)
    defer directCancel()
    directTCP,e:=gonet.DialTCPWithBind(directCtx,client,tcpip.FullAddress{},addr,header.IPv4ProtocolNumber)
    if e!=nil { t.Fatal(e) }
    defer directTCP.Close()
    directTCP.SetDeadline(time.Now().Add(4*time.Second))
    directTLS:=tls.Client(directTCP,&tls.Config{RootCAs:roots,ServerName:name})
    defer directTLS.Close()
    if e=req.Write(directTLS);e!=nil { t.Fatalf("unlisted TLS request: %v",e) }
    directResp,e:=http.ReadResponse(bufio.NewReader(directTLS),req)
    if e!=nil { t.Fatal(e) }
    directBody,e:=io.ReadAll(directResp.Body)
    directResp.Body.Close()
    if e!=nil || string(directBody)!="https-ok" { t.Fatalf("unlisted HTTPS: %q %v",directBody,e) }
    if p.Status().Modified!=modified { t.Fatal("unlisted TLS was modified") }
	u, e := net.ListenUDP("udp4", &net.UDPAddr{IP: host})
	if e != nil {
		t.Fatal(e)
	}
	defer u.Close()
	go func() {
		b := make([]byte, 64)
		n, a, e := u.ReadFromUDP(b)
		if e == nil {
			u.WriteToUDP(b[:n], a)
		}
	}()
	addr.Port = uint16(u.LocalAddr().(*net.UDPAddr).Port)
	uc, e := gonet.DialUDP(client, nil, &addr, header.IPv4ProtocolNumber)
	if e != nil {
		t.Fatal(e)
	}
	defer uc.Close()
	uc.SetDeadline(time.Now().Add(4 * time.Second))
	if _, e = uc.Write([]byte("dns-packet")); e != nil {
		t.Fatal(e)
	}
	b = make([]byte, 64)
	n, e := uc.Read(b)
	if e != nil || string(b[:n]) != "dns-packet" {
		t.Fatalf("UDP roundtrip: %q %v", b[:n], e)
	}
	rx, tx := sess.Packets()
	if rx < 2 || tx < 2 {
		t.Fatalf("packet counters %d/%d", rx, tx)
	}
	if !sess.CloseWithin(2 * time.Second) {
		t.Fatal("VPN stop blocked with open TCP/UDP flows")
	}
}


// Verify the opt-in rejection crosses the actual emulated packet device and
// does not reach the remote UDP dialer.
func TestPacketPreferTCP(t *testing.T) {
	rules := general.Defaults()
	rules.PreferTCP = true
	p, e := general.New(0, rules)
	if e != nil { t.Fatal(e) }
	fds, e := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if e != nil { t.Fatal(e) }
	defer unix.Close(fds[0])
	defer unix.Close(fds[1])
	d, e := NewFD(fds[0])
	if e != nil { t.Fatal(e) }
	sess, e := New(d,p,1500,nil)
	if e != nil { t.Fatal(e) }
	defer sess.CloseWithin(2*time.Second)
	packet := make([]byte,28)
	packet[0],packet[8],packet[9]=0x45,64,17
	binary.BigEndian.PutUint16(packet[2:4],28)
	copy(packet[12:16],[]byte{10,231,0,2})
	copy(packet[16:20],[]byte{192,0,2,10})
	binary.BigEndian.PutUint16(packet[20:22],12345)
	binary.BigEndian.PutUint16(packet[22:24],443)
	binary.BigEndian.PutUint16(packet[24:26],8)
	if _,e=unix.Write(fds[1],packet);e!=nil { t.Fatal(e) }
	poll:=[]unix.PollFd{{Fd:int32(fds[1]),Events:unix.POLLIN}}
	if n,e:=unix.Poll(poll,2000);e!=nil||n==0 { t.Fatalf("no TUN reply: %d %v",n,e) }
	reply:=make([]byte,1280)
	n,e:=unix.Read(fds[1],reply)
	if e!=nil||n<28||reply[20]!=3||reply[21]!=3 { t.Fatalf("unexpected TUN reply: %d %v",n,e) }
	if st:=p.Status();st.TCPFallbackPackets!=1||st.UDP443!=0 { t.Fatalf("unexpected counters: %+v",st) }
}
