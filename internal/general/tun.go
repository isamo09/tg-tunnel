package general

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
 "github.com/isamo09/tg-tunnel/internal/core"
	"io"
	"net"
	"strings"
 "syscall"
	"time"
)

// serverName reads the hostname only from a complete, ordinary TLS ClientHello.
// Unknown/encrypted names are not guessed.
func serverName(b []byte) string {
	name, _ := serverNameOffset(b)
	return name
}

// Return the hostname and its exact byte offset in the record.
func serverNameOffset(b []byte) (string, int) {
 name, offset, _ := clientHelloInfo(b)
 return name, offset
}

// An ECH outer SNI is not proof of the real destination. Never resolve it to
// a substitute address. GREASE ECH is treated conservatively too.
func clientHelloInfo(b []byte) (string, int, bool) {
	if len(b) < 43 || b[0] != 22 || b[1] != 3 || b[5] != 1 || !singleClientHello(b) {
		return "", 0, true
	}
	p := b[9:]
	if len(p) < 35 {
		return "", 0, true
	}
	i := 34
	skip := func(n int) bool {
		if n < 0 || i+n > len(p) {
			return false
		}
		i += n
		return true
	}
	if !skip(1+int(p[i])) || i+2 > len(p) {
		return "", 0, true
	}
	if !skip(2+int(binary.BigEndian.Uint16(p[i:]))) || i >= len(p) {
		return "", 0, true
	}
	if !skip(1+int(p[i])) || i+2 > len(p) {
		return "", 0, true
	}
	end := i + 2 + int(binary.BigEndian.Uint16(p[i:]))
	i += 2
	if end > len(p) {
		return "", 0, true
	}
	name, offset, ech := "", 0, false
	for i+4 <= end {
		typ := binary.BigEndian.Uint16(p[i:])
		n := int(binary.BigEndian.Uint16(p[i+2:]))
		i += 4
		if i+n > end {
			return "", 0, true
		}
		if typ == 0xfe0d { ech = true }
		if typ == 0 && n >= 5 && p[i+2] == 0 {
			l := int(binary.BigEndian.Uint16(p[i+3:]))
			if l > 0 && l <= n-5 {
				name, offset = string(p[i+5 : i+5+l]), 9+i+5
			}
		}
		i += n
	}
	if i != end { return "", 0, true }
	return name, offset, ech
}
// After an unsuccessful TCP dial the client's first record is usually already
// queued. A short bounded read identifies the failed HTTPS destination without
// doing reverse DNS or changing the destination address.
func failedDialName(c net.Conn) string {
	return failedDialNameBuffered(c,bufio.NewReaderSize(c,16389))
}

// A client can advertise GREASE ECH alongside its normal visible name.
// Only recognize specific public services, never generic ECH cover names.
// For these hosts connect also validates the original IP against DNS.
func youtubeEndpoint(name string) bool {
 for _, suffix := range []string{"youtube.com", "youtubei.googleapis.com", "youtube.googleapis.com", "googlevideo.com", "ytimg.com", "yt3.ggpht.com", "youtube-nocookie.com"} {
  if match(name,suffix) {return true}
 }
 return false
}

// Only use a visible service name with ECH for address selection if the
// resolver also binds the original IP to that name. Never infer a DC from it.
func boundServiceName(name string) bool {
 return youtubeEndpoint(name) || name=="t.me" || name=="www.t.me" || name=="telegram.me" || name=="telegram.org"
}

func routingName(hello []byte) string {
 raw,_,ech:=clientHelloInfo(hello)
 name:=strings.ToLower(raw)
 if !validDomain(name) || net.ParseIP(name)!=nil || (ech && !boundServiceName(name)) {return ""}
 return name
}

func failedDialNameBuffered(c net.Conn,b *bufio.Reader) string {
	_ = c.SetReadDeadline(time.Now().Add(350*time.Millisecond))
	defer c.SetReadDeadline(time.Time{})
	h,err := b.Peek(5)
	if err!=nil || h[0]!=22 || h[1]!=3 {return ""}
	n:=int(binary.BigEndian.Uint16(h[3:5]))
	if n<8 || n>16384 {return ""}
	hello,err:=b.Peek(n+5)
	if err!=nil {return ""}
	return routingName(hello)
}
// App routing already selected Xray. Let its outbound resolve the video CDN
// rather than pinning a local edge. Keep opaque and unrelated traffic intact.
func videoTarget(c net.Conn, b *bufio.Reader, address string) string {
 ip,port,err:=net.SplitHostPort(address)
 if err!=nil || b==nil || port!="443" {return address}
 dst:=net.ParseIP(ip)
 if dst==nil || !dst.IsGlobalUnicast() || dst.IsPrivate(){return address}
 name:=failedDialNameBuffered(c,b)
 if !youtubeEndpoint(name){return address}
 header,_:=b.Peek(5)
 hello,_:=b.Peek(5+int(binary.BigEndian.Uint16(header[3:5])))
 if _,_,ech:=clientHelloInfo(hello);ech{return address}
 return net.JoinHostPort(name,port)
}

// App routes override domain rules. 0 inherits, -1 is explicitly direct.
func (p *Proxy) ForwardApp(c net.Conn,address,network string,route int){
 p.tunnelApp(c,address,network,route==1,route)
}
func (p *Proxy) tunnelSession(c net.Conn,address,network string,force bool){
 p.tunnelApp(c,address,network,force,0)
}
func (p *Proxy) tunnelApp(c net.Conn, address, network string, force bool,route int) {
	p.mu.Lock()
	r := p.run
	rules := p.rules
	dial := p.tunDial
	p.mu.Unlock()
	if r == nil {
		c.Close()
		return
	}
	defer c.Close()
	if !r.add(c) {
		return
	}
	defer r.remove(c)
	pool := p.tunTCP
	if network == "udp" {
		pool = p.tunUDP
	}
	// UDP/DNS and TCP must not starve each other behind long-lived flows.
	select {
	case pool <- struct{}{}:
		defer func() { <-pool }()
	case <-r.ctx.Done():
		return
	default:
		p.recordError(fmt.Errorf("TUN %s connection limit", network))
		return
	}
	p.active.Add(1)
	p.total.Add(1)
	defer p.active.Add(-1)
	if managedDNS(address) {
  p.selected.Add(1)
  r.dns.relay(r.ctx,c,network=="tcp",p)
  return
 }
	ip, port, _ := net.SplitHostPort(address)
	var b *bufio.Reader
	if network=="tcp" {
		b=bufio.NewReaderSize(c,16389)
		}
 if route==-1{rules=Rules{Technique:"direct"}}
 if route==2 && p.xray.configured(){
  address=videoTarget(c,b,address)
  p.selected.Add(1)
  p.relayXray(r,c,b,network,address)
  return
 }
 if route==0 && p.xray.enabled(){
  if network=="tcp" && contains(rules.XrayGroups,"Telegram") && core.TelegramEndpoint(address){
   p.selected.Add(1)
   p.relayXray(r,c,b,network,address)
   return
  }
  name:=r.dns.xcache.lookup(ip)
  if b!=nil && (port=="443"||port=="8443"||name!=""){
   if sni:=failedDialNameBuffered(c,b);sni!=""{
    name=sni
   }else if name=="" && b.Buffered()>0{
    // An ECH cover name may select the proxy but must not replace the destination.
    hello,_:=b.Peek(b.Buffered())
    if cover:=serverName(hello);p.xray.matches(cover){
     p.selected.Add(1)
     p.relayXray(r,c,b,network,address)
     return
    }
   }
  }
  if name==""{name=ip}
  if p.xray.matches(name){
   p.selected.Add(1)
   p.relayXray(r,c,b,network,net.JoinHostPort(name,port))
   return
  }
 }
 if network=="tcp"{
  if (contains(rules.Groups,"Telegram")||rules.AllTraffic||force) && p.telegram!=nil {
			if handled,err:=p.telegram.TryTransparent(r.ctx,c,b,address);handled {
				p.selected.Add(1)
				if err!=nil && r.ctx.Err()==nil && !errors.Is(err,io.EOF) && !errors.Is(err,net.ErrClosed) {p.telegramFailed.Add(1);p.recordError(fmt.Errorf("TUN Telegram WSS: %w",err))}
				return
			}
		}
	}
	blocked:=false
 releaseProbe:=func(){}
 if network=="tcp" {var allowed bool;allowed,releaseProbe=r.dialBackoff.begin(address,time.Now());blocked=!allowed}
 defer func(){releaseProbe()}()
	var remote net.Conn
 var e error
 var failedHost string
 recovered:=false
 effectiveAddress:=address
 if network=="tcp" && port=="443" && r.ctx.Err()==nil && (core.UnknownTelegramDC(address) || r.httpsAlternative.hasHistory(time.Now())) {
  // Look only at already-buffered data, or wait briefly for a client-first
  // hello. A confirmed per-name alternative avoids the original TCP timeout.
  failedHost=failedDialNameBuffered(c,b)
  if failedHost!=""&&(force||rules.Matches(failedHost)){
   if target:=r.httpsAlternative.preferred(failedHost,address,time.Now());target!=""{
    ctx,cancel:=context.WithTimeout(r.ctx,2*time.Second)
    remote,e=dial(ctx,"tcp",target);cancel()
    if e==nil&&remote!=nil{recovered=true;blocked=false;effectiveAddress=target;p.httpsRecovered.Add(1)}else{
     if remote!=nil{remote.Close()};remote=nil;e=nil;r.httpsAlternative.invalidate(failedHost,address,target)
    }
   }
  }
 }
 // The original address may accept TCP but repeatedly blackhole TLS.
 // Use the existing rate-limited exact-name resolver before re-dialing it.
 if network=="tcp" && port=="443" && !recovered && failedHost!="" &&
  (force||rules.Matches(failedHost)) && r.httpsAlternative.recentlyFailed(failedHost,address,time.Now()) {
  if alt,target:=r.httpsAlternative.connect(r.ctx,dial,failedHost,address);alt!=nil {
   remote=alt;e=nil;blocked=false;recovered=true;effectiveAddress=target;p.httpsRecovered.Add(1)
  }
 }
 racedWeb:=false
 if !blocked && !recovered {
  if network=="tcp" && port=="443" && (failedHost=="t.me"||failedHost=="telegram.org") && (force||rules.Matches(failedHost)) {
   racedWeb=true
   remote,effectiveAddress,e=firstWebConnection(r.ctx,dial,address,func(ctx context.Context)(net.Conn,string){
    return r.httpsAlternative.connect(ctx,dial,failedHost,address)
   })
   if remote!=nil && effectiveAddress!=address {
    recovered=true
    p.httpsRecovered.Add(1)
    r.httpsAlternative.invalidate(failedHost,address,address)
   }
  } else {
   ctx,cancel:=context.WithTimeout(r.ctx,8*time.Second)
   remote,e=dial(ctx,network,address)
   cancel()
  }
 }
 if network=="tcp" && port=="443" && !racedWeb && (blocked||e!=nil) && r.ctx.Err()==nil {
  if failedHost==""{failedHost=failedDialNameBuffered(c,b)}
		if failedHost!="" && (force||rules.Matches(failedHost)) {
			if alt,target:=r.httpsAlternative.connect(r.ctx,dial,failedHost,address);alt!=nil {
				// A fresh TCP connection only; ClientHello is still buffered.
                if failedHost=="t.me"||failedHost=="telegram.org" {r.httpsAlternative.invalidate(failedHost,address,address)}
				if e!=nil {var ne net.Error;if errors.As(e,&ne)&&ne.Timeout(){p.tcpDialTimeouts.Add(1);r.dialBackoff.timeout(address,time.Now())}}
				remote=alt;e=nil;blocked=false;recovered=true;effectiveAddress=target;p.httpsRecovered.Add(1)
			}
		}
	}
	if blocked {
		p.tcpDialDeferred.Add(1)
  checkFailure(c,"TCP",fmt.Errorf("повтор для %s временно отложен",address))
  if port=="53"||port=="853" {return}
		select {case <-r.ctx.Done():case <-time.After(time.Second):}
		return
	}
	if e != nil {
		if r.ctx.Err() == nil {
			err := fmt.Errorf("TUN %s dial %s: %w", network, address, e)
			if network == "tcp" {
				var ne net.Error
				if errors.As(e,&ne) && ne.Timeout() {
					p.tcpDialTimeouts.Add(1)
					r.dialBackoff.timeout(address,time.Now())
					if port=="443" {
						if failedHost!="" {
       err=fmt.Errorf("%s: %w",failedHost,err)
       if (failedHost=="t.me"||failedHost=="telegram.org") && (force||rules.Matches(failedHost)) {
        err=fmt.Errorf("%w; нет доступного резервного HTTPS-адреса с проверенным сертификатом %s",err,failedHost)
       }
       // Remember TCP failures too, so the next connection can look up
       // a verified alternative before waiting another eight seconds.
       if boundServiceName(failedHost)&&(force||rules.Matches(failedHost)) {
        r.httpsAlternative.invalidate(failedHost,address,address)
       }
      }
					}
					if port=="443"{err=fmt.Errorf("%w (TCP не установлен; TLS ещё не отправлен)",err)}else{err=fmt.Errorf("%w (TCP не установлен; данные приложения ещё не отправлены)",err)}
     if (contains(rules.Groups,"Telegram")||rules.AllTraffic||force) && failedHost=="" && core.UnknownTelegramDC(address){err=fmt.Errorf("%w; Telegram: точный DC неизвестен, WSS не выбран",err)}
					msg:=err.Error()
					p.lastTCPTimeout.Store(&msg)
				}
			}
			if network=="tcp" && errors.Is(e,syscall.ECONNREFUSED) {
     r.dialBackoff.refused(address,time.Now())
     if port=="853" {err=fmt.Errorf("%w; сервер отклонил DNS-over-TLS. Проверьте настройки частного DNS. Переход на открытый DNS отключён",err)}
    }
    if network=="tcp" && (errors.Is(e,syscall.EHOSTUNREACH)||errors.Is(e,syscall.ENETUNREACH)){
     r.dialBackoff.refused(address,time.Now())
    }
    if dst:=net.ParseIP(ip);dst!=nil && dst.IsPrivate() && port!="53" && port!="853"{
     err=fmt.Errorf("%w (частная сеть, проверьте доступность хоста и маршрут локальной сети)",err)
    }
    if network=="tcp" {checkFailure(c,"TCP",err)}
    if port == "53" || port == "853" {
    p.recordDNSError(err)
			} else {
				p.recordError(err)
			}
		}
		return
	}
	if network=="tcp" && !recovered {r.dialBackoff.success(address)}
 releaseProbe()
 releaseProbe=func(){}
	defer func() { remote.Close(); r.remove(remote) }()
	if !r.add(remote) {
		return
	}
	if network == "udp" {
		p.direct.Add(1)
		idle := 60 * time.Second
        if port == "53" {
            p.relayDNS(r,c,remote,dial,address)
            return
        } else if port == "443" {
			p.udp443.Add(1)
		}
        relayDatagrams(r.ctx,c,remote,idle,func(n int64){p.up.Add(n)},func(n int64){p.down.Add(n)},func(){if port=="443"{p.udp443Replies.Add(1)}})

		return
	}
	done := make(chan struct{})
	firstHalf:=make(chan struct{},2)
	finished:=make(chan struct{})
	defer close(finished)
	activity:=newFlowActivity()
	closeBoth:=func(){c.Close();remote.Close()}
	var probe *tlsProbe
	startRelay := func(prefix []byte) {
		go watchDrain(r.ctx,firstHalf,finished,activity,60*time.Second,closeBoth)
		probe = &tlsProbe{source: remote, routes: &p.routes,onResult:func(name string,success bool){
            if success {r.httpsAlternative.confirm(name,address,effectiveAddress,time.Now())} else {r.httpsAlternative.invalidate(name,address,effectiveAddress)}
        }}
		go func() {
			defer close(done)
			defer func(){firstHalf<-struct{}{}}()
			if len(prefix)>0 {
				n, err := activityWriter{c,activity}.Write(prefix)
				p.down.Add(int64(n))
				if err!=nil || n!=len(prefix) {closeBoth();return}
			}
			n, err := copyStream(activityWriter{c,activity}, probe)
			p.down.Add(n)
			if failedHost := probe.failedBeforeResponse(); failedHost!="" && r.ctx.Err()==nil {
                r.httpsAlternative.invalidate(failedHost,address,effectiveAddress)
				if err==nil {err=io.EOF}
				probe.mu.Lock()
                technique,elapsed:=probe.choice,time.Since(probe.began).Round(time.Millisecond)
                probe.mu.Unlock()
                checkFailure(c,"TLS",err)
                p.recordTLSFailure(fmt.Errorf("TUN TLS first response %s (%s, %s → %s, %v): %v",failedHost,technique,address,effectiveAddress,elapsed,err))
			}
			if err!=nil {closeBoth();return}
			if w, ok := c.(interface{ CloseWrite() error }); ok {
				_ = w.CloseWrite()
			} else {c.Close()}
		}()
	}
	defer func(){if probe!=nil{probe.finish()}}()
	// In auto HTTPS mode only, defer downstream relay until a complete
	// ClientHello can be tested. All other protocols retain server-first relay.
	retryEligible := port == "443" && rules.Technique == "auto"
	if !retryEligible {startRelay(nil)}

	host, _, _ := net.SplitHostPort(address)
	selected := force || rules.Matches(host)
	// Give client-first protocols a short opportunity to identify the destination.
	c.SetReadDeadline(time.Now().Add(750 * time.Millisecond))
	// Non-TLS traffic needs no five-byte lookahead (short requests must flow).
	first, e := b.Peek(1)
	var h []byte
	completeHello := false
 allowAlternate := false
	if e == nil && first[0] == 22 {
		// Slow or split TLS handshakes need more time; only TLS candidates wait.
		c.SetReadDeadline(time.Now().Add(2 * time.Second))
		h, e = b.Peek(5)
	}
	if e == nil && len(h) == 5 && h[1] == 3 {
		n := int(binary.BigEndian.Uint16(h[3:5]))
		if n >= 8 && n <= 16384 {
			if hello, e := b.Peek(n + 5); e == nil {
				completeHello = hello[5] == 1
				name := routingName(hello)
                if youtubeEndpoint(name){r.youtubeLocal.Add(1)}
    allowAlternate = name != ""
    if allowAlternate {
					p.tlsNames.Add(1)
					host = strings.ToLower(name)
				}
				selected = selected || rules.Matches(host)
			}
		}
	}
	c.SetReadDeadline(time.Time{})
	if selected {
		p.selected.Add(1)
		if !completeHello { p.selectedNoTLS.Add(1) }
		if rules.Technique == "direct" {
			p.routes.manual("direct")
		}
	} else {
		p.direct.Add(1)
	}
	handled := false
	if retryEligible {
		var prefix []byte
		if selected && completeHello && b.Buffered() >= 5 {
			header,_ := b.Peek(5)
			size := int(binary.BigEndian.Uint16(header[3:5]))
			if size >= 8 && size <= 16384 && b.Buffered() >= size+5 {
				hello,_ := b.Peek(size+5)
				if singleClientHello(hello) {
                    // A previously observed TLS response on another DNS address
                    // is useful to other flows, not merely the elected retry.
                    // Do not change destination when only TCP was confirmed.
                    if allowAlternate && effectiveAddress==address {
                        if target:=r.httpsAlternative.preferred(host,address,time.Now());target!="" {
                            ctx,cancel:=context.WithTimeout(r.ctx,2*time.Second)
                            alt,err:=dial(ctx,"tcp",target)
                            cancel()
                            if err==nil && alt!=nil && r.add(alt) {
                                remote.Close();r.remove(remote);remote=alt;effectiveAddress=target
                                p.httpsRecovered.Add(1)
                            } else {
                                if alt!=nil{alt.Close()}
                                r.httpsAlternative.invalidate(host,address,target)
                            }
                        }
                    }
                    p.routes.pick(host)
					token:=p.routes.claimProbe(host,time.Now())
					if token==0 {
						p.tlsRetrySuppressed.Add(1)
					} else {
					// No other TLS record, early data, or HTTP bytes are sent
					// until a response arrives. Only this initial handshake
					// record may be repeated on a fresh upstream socket.
					record := append([]byte(nil),hello...)
					_,_ = b.Discard(len(record))
					var err error
					remote,prefix,err = p.retryHello(r,remote,dial,effectiveAddress,address,host,record,token,allowAlternate)
					if err!=nil {
						checkFailure(c,"TLS",err)
                        if r.ctx.Err()==nil {p.recordTLSFailure(fmt.Errorf("TUN TLS first response %s: %w",host,err))}
						return
					}
					handled = true
					activity.touch()
					}
				}
			}
		}
		startRelay(prefix)
	}

	if !handled && selected && rules.Technique != "direct" && e == nil && b.Buffered() >= 5 {
		// Do not wait again on an incomplete record.
		h, _ := b.Peek(5)
		n := int(binary.BigEndian.Uint16(h[3:5]))
		if h[0] == 22 && h[1] == 3 && n >= 8 && n <= 16384 && b.Buffered() >= n+5 {
			tech := rules.Technique
			if tech != "auto" {
				p.routes.manual(tech)
			}
			if tech == "auto" {
				hello, _ := b.Peek(n + 5)
				if hello[5] == 1 {
					tech = p.routes.pick(host)
					if retryEligible && singleClientHello(hello) {
						tech = p.routes.concurrentChoice(host, tech)
					}
					probe.begin(host, tech)
				} else {
					tech = "direct"
				}
			}
			count, modified, err := firstTLS(b, remote, tech)
			p.up.Add(int64(count))
			if count>0{activity.touch()}
			if modified {
				p.modified.Add(1)
			}
			if err != nil {
				remote.Close()
				c.Close()
				<-done
				return
			}
		}
	}
	n, err := copyStream(activityWriter{remote,activity}, b)
	p.up.Add(n)
	if err!=nil {closeBoth()} else if w, ok := remote.(interface{ CloseWrite() error }); ok {
		_ = w.CloseWrite()
	} else {remote.Close()}
	firstHalf<-struct{}{}
	<-done
}
func (p *Proxy) ForwardTCP(c net.Conn, address string, force bool) {
	p.tunnelSession(c, address, "tcp", force)
}
func (p *Proxy) ForwardUDP(c net.Conn, address string) { p.tunnelSession(c, address, "udp", false) }

// Xray owns the transport. Never retry a selected connection on the local path.
func(p *Proxy) relayXray(r *running,c net.Conn,b *bufio.Reader,network,address string){
 ctx,cancel:=context.WithCancel(r.ctx);defer cancel()
 host,_,_:=net.SplitHostPort(address)
 video:=youtubeEndpoint(host)
 if !video && network=="udp" && r.dns!=nil {video=youtubeEndpoint(r.dns.xcache.lookup(host))}
 if video {
  if network=="udp"{r.youtubeUDP.Add(1)}else{r.youtubeTCP.Add(1)}
 }
 remote,e:=p.xray.dial(ctx,network,address)
 if e!=nil{if ctx.Err()==nil{p.recordError(errors.New("Xray: ошибка запуска исходящего соединения"))};return}
 defer remote.Close()
 if !r.add(remote){return};defer r.remove(remote)
 if network=="udp"{
  relayDatagrams(ctx,c,remote,time.Minute,func(n int64){p.up.Add(n)},func(n int64){p.down.Add(n)},func(){if video{r.youtubeUDPReply.Add(1)}})
  return
 }
 done:=make(chan struct{})
 go func(){
  defer close(done)
  n,_:=copyStream(c,remote);p.down.Add(n)
  if n==0&&ctx.Err()==nil && xrayUnanswered(remote){p.recordError(fmt.Errorf("Xray: нет ответа от %s",address))}
  c.Close()
 }()
 n,_:=copyStream(remote,b);p.up.Add(n)
 cancel();remote.Close();<-done
}
