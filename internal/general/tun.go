package general

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"time"
)

// serverName reads the hostname only from a complete, ordinary TLS ClientHello.
// Unknown/encrypted names are not guessed.
func serverName(b []byte) string {
	if len(b) < 43 || b[0] != 22 || b[5] != 1 {
		return ""
	}
	p := b[9:]
	if len(p) < 35 {
		return ""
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
		return ""
	}
	if !skip(2+int(binary.BigEndian.Uint16(p[i:]))) || i >= len(p) {
		return ""
	}
	if !skip(1+int(p[i])) || i+2 > len(p) {
		return ""
	}
	end := i + 2 + int(binary.BigEndian.Uint16(p[i:]))
	i += 2
	if end > len(p) {
		return ""
	}
	for i+4 <= end {
		typ := binary.BigEndian.Uint16(p[i:])
		n := int(binary.BigEndian.Uint16(p[i+2:]))
		i += 4
		if i+n > end {
			return ""
		}
		if typ == 0 && n >= 5 && p[i+2] == 0 {
			l := int(binary.BigEndian.Uint16(p[i+3:]))
			if l > 0 && l <= n-5 {
				return string(p[i+5 : i+5+l])
			}
		}
		i += n
	}
	return ""
}
func (p *Proxy) tunnelSession(c net.Conn, address, network string, force bool) {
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
	_, port, _ := net.SplitHostPort(address)
	ctx, cancel := context.WithTimeout(r.ctx, 8*time.Second)
	remote, e := dial(ctx, network, address)
	cancel()
	if e != nil {
		if r.ctx.Err() == nil {
			err := fmt.Errorf("TUN %s dial %s: %w", network, address, e)
			if port == "53" || port == "853" {
				p.recordDNSError(err)
			} else {
				p.recordError(err)
			}
		}
		return
	}
	defer remote.Close()
	if !r.add(remote) {
		return
	}
	defer r.remove(remote)
	if network == "udp" {
		p.direct.Add(1)
		idle := 60 * time.Second
		if port == "53" {
			idle = 15 * time.Second
		} else if port == "443" {
			p.udp443.Add(1)
		}
		// Preserve datagram boundaries; expire idle flows in either direction.
		done := make(chan struct{})
		relay := func(dst, src net.Conn, counter func(int64)) {
			defer close(done)
			defer remote.Close()
			defer c.Close()
			buf := make([]byte, 65535)
			for {
				src.SetReadDeadline(time.Now().Add(idle))
				n, e := src.Read(buf)
				if e != nil {
					return
				}
				w, e := dst.Write(buf[:n])
				counter(int64(w))
				if e != nil {
					return
				}
			}
		}
		go relay(remote, c, func(n int64) { p.up.Add(n) })
		buf := make([]byte, 65535)
		replied := false
		for {
			remote.SetReadDeadline(time.Now().Add(idle))
			n, e := remote.Read(buf)
			if e != nil {
				break
			}
			if !replied {
				replied = true
				if port == "443" { p.udp443Replies.Add(1) }
			}
			w, e := c.Write(buf[:n])
			p.down.Add(int64(w))
			if e != nil {
				break
			}
		}
		c.Close()
		remote.Close()
		<-done
		return
	}
	done := make(chan struct{})
	probe := &tlsProbe{source: remote, routes: &p.routes}
	defer probe.finish()
	go func() {
		defer close(done)
		n, _ := io.Copy(c, probe)
		p.down.Add(n)
		// Bound a half-closed client even if the local stack lacks CloseWrite.
		c.SetReadDeadline(time.Now().Add(15 * time.Second))
		if w, ok := c.(interface{ CloseWrite() error }); ok {
			w.CloseWrite()
		}
	}()
	b := bufio.NewReaderSize(c, 16389)
	host, _, _ := net.SplitHostPort(address)
	selected := force || rules.Matches(host)
	// Give client-first protocols a short opportunity to identify the destination.
	c.SetReadDeadline(time.Now().Add(750 * time.Millisecond))
	// Non-TLS traffic needs no five-byte lookahead (short requests must flow).
	first, e := b.Peek(1)
	var h []byte
	completeHello := false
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
				if name := serverName(hello); name != "" {
					p.tlsNames.Add(1)
					host = name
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
	if selected && rules.Technique != "direct" && e == nil && b.Buffered() >= 5 {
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
					probe.begin(host, tech)
				} else {
					tech = "direct"
				}
			}
			count, modified, err := firstTLS(b, remote, tech)
			p.up.Add(int64(count))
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
	n, _ := io.Copy(remote, b)
	p.up.Add(n)
	if w, ok := remote.(interface{ CloseWrite() error }); ok {
		w.CloseWrite()
	}
	remote.SetReadDeadline(time.Now().Add(60 * time.Second))
	<-done
}
func (p *Proxy) ForwardTCP(c net.Conn, address string, force bool) {
	p.tunnelSession(c, address, "tcp", force)
}
func (p *Proxy) ForwardUDP(c net.Conn, address string) { p.tunnelSession(c, address, "udp", false) }
