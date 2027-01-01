package core

import (
	"bufio"
	"bytes"
	"context"
	"crypto/cipher"
	"net"
	"net/netip"
	"time"
)

// Exact known DC IPs only; do not infer a DC from a /24 or the random
// bytes 60..61 of a direct (non-MTProxy) obfuscation header.
// Sources: Telegram Desktop bootstrap list and gotd/td production DC list.
var directDCs = map[string]route{
	"149.154.175.50":{dc:1}, "149.154.175.52":{dc:1}, "149.154.175.53":{dc:1},
	"149.154.167.41":{dc:2}, "149.154.167.50":{dc:2}, "149.154.167.51":{dc:2}, "95.161.76.100":{dc:2},
	"149.154.167.222":{dc:2,media:true}, "149.154.162.123":{dc:2,media:true}, // tg-ws-proxy observed media endpoint
	"149.154.175.100":{dc:3},
	"149.154.167.91":{dc:4}, "149.154.167.92":{dc:4}, "149.154.166.120":{dc:4,media:true},
	"149.154.171.5":{dc:5}, "91.108.56.130":{dc:5}, "91.108.56.191":{dc:5},
	"2001:b28:f23d:f001::a":{dc:1},
	"2001:67c:4e8:f002::a":{dc:2}, "2001:67c:4e8:f002::b":{dc:2,media:true},
	"2001:b28:f23d:f003::a":{dc:3},
	"2001:67c:4e8:f004::a":{dc:4}, "2001:67c:4e8:f004::b":{dc:4,media:true},
	"2001:b28:f23f:f005::a":{dc:5},
}
func directRoute(address string)(route,bool) {
	host,port,e:=net.SplitHostPort(address)
	if e!=nil||(port!="80"&&port!="443"&&port!="5222"){return route{},false}
	ip,e:=netip.ParseAddr(host)
	if e!=nil{return route{},false}
	r,ok:=directDCs[ip.Unmap().String()]
	return r,ok
}

// TryTransparent handles only recognized direct MTProto. Bytes remain in b
// when the protocol is not supported. No listener or client proxy secret is
// required; the existing WSS relay preserves the encrypted MTProto payload.
func (p *Proxy) TryTransparent(ctx context.Context,c net.Conn,b *bufio.Reader,address string)(bool,error) {
	r,ok:=directRoute(address)
	if !ok{return false,nil}
	_ = c.SetReadDeadline(time.Now().Add(1500*time.Millisecond))
	defer c.SetReadDeadline(time.Time{})
	first,e:=b.Peek(1)
	if e!=nil{return false,nil}
	var in,out cipher.Stream
	n:=0
	if first[0]==0xef {
		r.tag=0xef;n=1
	} else {
		h,e:=b.Peek(4)
		if e!=nil{return false,nil}
		if h[0]==22&&h[1]==3 || bytes.Equal(h,[]byte("GET ")) || bytes.Equal(h,[]byte("POST")) || bytes.Equal(h,[]byte("HEAD")) {return false,nil}
		if bytes.Equal(h,[]byte{0xee,0xee,0xee,0xee}) || bytes.Equal(h,[]byte{0xdd,0xdd,0xdd,0xdd}) {
			r.tag=h[0];n=4
		} else {
			init,e:=b.Peek(64)
			if e!=nil{return false,nil}
			// No secret is used for ordinary obfuscated TCP.
			dec:=stream(init,nil,false)
			clear:=make([]byte,64)
			dec.XORKeyStream(clear,init)
			tag:=clear[56]
			if (tag!=0xdd&&tag!=0xee&&tag!=0xef)||!bytes.Equal(clear[56:60],bytes.Repeat([]byte{tag},4)){return false,nil}
			r.tag=tag;in=dec;out=stream(init,nil,true);n=64
		}
	}
	_,_ = b.Discard(n)
	_ = c.SetReadDeadline(time.Time{})
	p.active.Add(1);p.total.Add(1)
	defer p.active.Add(-1)
	return true,p.relay(ctx,c,b,r,in,out)
}

// UnknownTelegramDC recognizes the registered Telegram network without
// assigning an unverified address to a DC. Do not use this for routing.
func UnknownTelegramDC(address string) bool {
 if _,ok:=directRoute(address);ok{return false}
 host,port,e:=net.SplitHostPort(address)
 if e!=nil||(port!="80"&&port!="443"&&port!="5222"){return false}
 ip,e:=netip.ParseAddr(host);if e!=nil{return false}
 return netip.MustParsePrefix("149.154.160.0/20").Contains(ip.Unmap())
}

// TelegramEndpoint identifies TCP destinations for an explicitly selected
// Telegram proxy rule. It never infers a DC or changes the destination.
func TelegramEndpoint(address string) bool {
 if _,ok:=directRoute(address);ok{return true}
 host,port,e:=net.SplitHostPort(address)
 if e!=nil || (port!="80" && port!="443" && port!="5222"){return false}
 ip,e:=netip.ParseAddr(host)
 if e!=nil{return false}
 ip=ip.Unmap()
 return netip.MustParsePrefix("149.154.160.0/20").Contains(ip) || netip.MustParsePrefix("91.108.56.0/22").Contains(ip)
}
