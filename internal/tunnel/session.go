// Package tunnel connects a packet device to the local TCP/UDP forwarder.
// Packet I/O is owned by this session, not by gVisor's fd dispatcher.
package tunnel

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/isamo09/tg-tunnel/internal/general"
	core "github.com/xjasonlyu/tun2socks/v2/core"
	"github.com/xjasonlyu/tun2socks/v2/core/adapter"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
)

// Device must unblock Read and Write when closed. Each operation transfers one IP packet.
type Device interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	Close() error
}
type Match func(source string, sourcePort int, destination string, destinationPort int, protocol int) int

type handler struct {
	p     *general.Proxy
	match Match
}

func (h handler) HandleTCP(c adapter.TCPConn) {
	id := *c.ID()
	go func() {
		dst := id.LocalAddress.String()
		route:=0
  if h.match!=nil{route=h.match(id.RemoteAddress.String(),int(id.RemotePort),dst,int(id.LocalPort),6)}
  h.p.ForwardApp(c,net.JoinHostPort(dst,strconv.Itoa(int(id.LocalPort))),"tcp",route)
	}()
}
func (h handler) HandleUDP(c adapter.UDPConn) {
	id := *c.ID()
	go func(){
  dst:=id.LocalAddress.String()
  route:=0
  if h.match!=nil{route=h.match(id.RemoteAddress.String(),int(id.RemotePort),dst,int(id.LocalPort),17)}
  h.p.ForwardApp(c,net.JoinHostPort(dst,strconv.Itoa(int(id.LocalPort))),"udp",route)
 }()
}

type Session struct {
	dev     Device
	p       *general.Proxy
	writeMu sync.Mutex
	ep      *channel.Endpoint
	stack   *stack.Stack
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	once    sync.Once
	detached chan struct{}
	done    chan struct{}
	failure atomic.Pointer[string]
	rx, tx  atomic.Int64
}

func New(dev Device, p *general.Proxy, mtu int, match Match) (*Session, error) {
	if dev == nil || p == nil || mtu < 1280 || mtu > 65535 {
		if dev != nil {
			dev.Close()
		}
		return nil, fmt.Errorf("invalid TUN device/proxy/MTU")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Session{dev: dev, p: p, ep: channel.New(1024, uint32(mtu), ""), ctx: ctx, cancel: cancel, detached: make(chan struct{}), done: make(chan struct{})}
	st, err := core.CreateStack(&core.Config{LinkEndpoint: s.ep, TransportHandler: handler{p, match}})
	if err != nil {
		cancel()
		s.ep.Close()
		dev.Close()
		return nil, fmt.Errorf("create TCP/IP stack: %w", err)
	}
	s.stack = st
	s.wg.Add(2)
	go s.readLoop(mtu)
	go s.writeLoop()
	return s, nil
}
func (s *Session) fail(err error) {
	if s.ctx.Err() == nil {
		msg := err.Error()
		s.failure.CompareAndSwap(nil, &msg)
		// Never close from a packet worker; Close waits for those workers.
		go s.Close()
	}
}
func (s *Session) readLoop(mtu int) {
	defer s.wg.Done()
	data := make([]byte, mtu+64)
	for s.ctx.Err() == nil {
		n, e := s.dev.Read(data)
		if e != nil {
			s.fail(fmt.Errorf("TUN read: %w", e))
			return
		}
		if n == 0 {
			continue
		}
		if n < 1 || n > len(data) {
			s.fail(fmt.Errorf("TUN invalid packet size %d", n))
			return
		}
		var protocol tcpip.NetworkProtocolNumber
		switch header.IPVersion(data[:n]) {
		case header.IPv4Version:
			protocol = header.IPv4ProtocolNumber
		case header.IPv6Version:
			protocol = header.IPv6ProtocolNumber
		default:
			continue
		}
		if s.p.PreferTCP() {
			if reply := rejectUDP443(data[:n]); reply != nil {
				s.rx.Add(1)
				s.p.RecordTCPFallback()
				if !s.writePacket(reply) { return }
				continue
			}
		}
		// Copy: the device reuses data on the next packet read.
		pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(append([]byte(nil), data[:n]...))})
		s.rx.Add(1)
		s.ep.InjectInbound(protocol, pkt)
		pkt.DecRef()
	}
}
func (s *Session) writeLoop() {
	defer s.wg.Done()
	for s.ctx.Err() == nil {
		pkt := s.ep.ReadContext(s.ctx)
		if pkt == nil {
			return
		}
		v := pkt.ToView()
		pkt.DecRef()
		ok := s.writePacket(v.AsSlice())
		v.Release()
		if !ok { return }
	}
}

// Serialize ordinary forwarded packets and locally generated ICMP.
func (s *Session) writePacket(packet []byte) bool {
	s.writeMu.Lock()
	n, e := s.dev.Write(packet)
	s.writeMu.Unlock()
	if e != nil {
		s.fail(fmt.Errorf("TUN write: %w", e))
		return false
	}
	if n != len(packet) {
		s.fail(fmt.Errorf("TUN short packet write: %d/%d", n, len(packet)))
		return false
	}
	s.tx.Add(1)
	return true
}

// Close first stops the device, then the IP stack. Waiting before closing the
// packet device can deadlock on a blocked read. No main/UI thread waits here.
func (s *Session) Close() {
	s.once.Do(func() {
		s.cancel()
		s.dev.Close()
		close(s.detached)
		s.wg.Wait()
		s.ep.Close()
		s.stack.Close()
		s.stack.Wait()
		close(s.done)
	})
}
// Detach releases the device before returning. Stack workers may still be
// draining connections, which the proxy stop immediately following this closes.
func (s *Session) Detach() {
 go s.Close()
 <-s.detached
}
func (s *Session) Done() <-chan struct{} { return s.done }
func (s *Session) Error() string {
	if v := s.failure.Load(); v != nil {
		return *v
	}
	return ""
}
func (s *Session) Packets() (int64, int64) { return s.rx.Load(), s.tx.Load() }

// CloseWithin lets a UI command finish even if an OS-specific stack cleanup
// stalls; the device is closed before the potentially slow stack wait.
func (s *Session) CloseWithin(d time.Duration) bool {
	go s.Close()
	select {
	case <-s.done:
		return true
	case <-time.After(d):
		return false
	}
}
