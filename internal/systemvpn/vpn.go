//go:build (linux && !android) || windows || (darwin && !ios)

// Package systemvpn creates an opt-in, privileged local TUN. It never alters an
// existing default route, and only removes routes it successfully installed.
package systemvpn

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"runtime"
	"sync/atomic"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/isamo09/tg-tunnel/internal/general"
	"github.com/isamo09/tg-tunnel/internal/netpath"
	"github.com/isamo09/tg-tunnel/internal/procutil"
	"github.com/isamo09/tg-tunnel/internal/tunnel"
)

type command struct {
	bin  string
	args []string
}

func cmd(bin string, args ...string) command { return command{bin, args} }
func (c command) run() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	process := exec.CommandContext(ctx, c.bin, c.args...)
	procutil.HideConsole(process)
	b, e := process.CombinedOutput()
	if e != nil {
		return "", fmt.Errorf("%s %s: %w: %s", c.bin, strings.Join(c.args, " "), e, strings.TrimSpace(string(b)))
	}
	return strings.TrimSpace(string(b)), nil
}

type route struct{ add, del command }
type path struct{ v4, v6 *net.Interface }

func (p path) choose(network, address string) (*net.Interface, error) {
	host, _, _ := net.SplitHostPort(address)
	ip := net.ParseIP(host)
	if strings.HasSuffix(network, "6") || (ip != nil && ip.To4() == nil) {
		if p.v6 == nil {
			return nil, fmt.Errorf("no underlying IPv6 default route")
		}
		return p.v6, nil
	}
	if p.v4 == nil {
		return nil, fmt.Errorf("no underlying IPv4 default route")
	}
	return p.v4, nil
}

// Validate that the OS permits outbound interface binding before any
// capture route is installed. This opens only an unconnected UDP socket.
func preflight(p path) error {
	for _, family := range []string{"udp4", "udp6"} {
		iface := p.v4
		addr := "0.0.0.0:0"
		if family == "udp6" {
			iface = p.v6
			addr = "[::]:0"
			if iface == nil {
				continue
			}
		}
		lc := net.ListenConfig{Control: func(network, address string, raw syscall.RawConn) error {
			var e error
			if err := raw.Control(func(fd uintptr) { e = bind(int(fd), network, address, iface) }); err != nil {
				return err
			}
			return e
		}}
		c, e := lc.ListenPacket(context.Background(), family, addr)
		if e != nil {
			return fmt.Errorf("bind underlying %s: %w", iface.Name, e)
		}
		c.Close()
	}
	return nil
}

// bindingState retains the last known physical path and refreshes it on Windows
// in the background. Never fall back to an unbound socket while TUN routes exist.
type bindingSnapshot struct {
	path path
	source4 net.IP
}
type bindingState struct {
	current atomic.Pointer[bindingSnapshot]
	wake chan struct{}
	cancel context.CancelFunc
}
func snapshotFor(p path) *bindingSnapshot {
	s := &bindingSnapshot{path:p}
	if p.v4 != nil {
		if addrs, err := p.v4.Addrs(); err == nil {
			for _, addr := range addrs {
				ip, _, err := net.ParseCIDR(addr.String())
				if err != nil || ip.To4() == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() { continue }
				if s.source4 != nil { s.source4=nil; break } // OS chooses on multi-address interfaces
				s.source4=ip.To4()
			}
		}
	}
	return s
}
func newBindingState(p path, tunName string) *bindingState {
	ctx,cancel:=context.WithCancel(context.Background())
	s:= &bindingState{wake:make(chan struct{},1),cancel:cancel}
	s.current.Store(snapshotFor(p))
	if runtime.GOOS=="windows" {
		go func() {
			ticker:=time.NewTicker(20*time.Second)
			defer ticker.Stop()
			var last time.Time
			for {
				select { case <-ctx.Done(): return; case <-ticker.C: case <-s.wake: }
				if time.Since(last)<5*time.Second {continue}
				last=time.Now()
				next,e:=underlying()
				if e!=nil || next.v4==nil || next.v4.Name==tunName || (next.v6!=nil&&next.v6.Name==tunName) || ctx.Err()!=nil {continue}
				// Do not enable a new family until its capture routes are installed.
				if p.v6==nil {next.v6=nil}
				s.current.Store(snapshotFor(next))
			}
		}()
	}
	return s
}
func (s *bindingState) refresh() {
	if runtime.GOOS=="windows" {select {case s.wake<-struct{}{}:default:}}
}
func (s *bindingState) control(network,address string,fd int) error {
	iface,e:=s.current.Load().path.choose(network,address)
	if e!=nil {s.refresh();return e}
	if e=bind(fd,network,address,iface);e!=nil {
		s.refresh()
		return fmt.Errorf("bind %s on %s (index %d): %w",network,iface.Name,iface.Index,e)
	}
	return nil
}
// dialWindows pins the socket to one snapshot for both source IP and interface
// so a route refresh cannot mix two different adapters in the same connect.
func (s *bindingState) dialWindows(ctx context.Context, network,address string)(net.Conn,error) {
	snap:=s.current.Load()
	host,_,_:=net.SplitHostPort(address)
	ip:=net.ParseIP(host)
	if ip!=nil && ip.IsLoopback() {return (&net.Dialer{}).DialContext(ctx,network,address)}
	if ip!=nil && ip.To4()!=nil && (network=="tcp"||network=="udp") {network+="4"}
	iface,e:=snap.path.choose(network,address)
	if e!=nil {s.refresh();return nil,e}
	d:=net.Dialer{KeepAlive:30*time.Second,Control:func(n,a string,raw syscall.RawConn)error{
		var err error
		if e:=raw.Control(func(fd uintptr){err=bind(int(fd),n,a,iface)});e!=nil{return e}
		if err!=nil {s.refresh();return fmt.Errorf("bind %s on %s (index %d): %w",n,iface.Name,iface.Index,err)}
		return nil
	}}
	if snap.source4!=nil && ip!=nil && ip.To4()!=nil {
		if strings.HasPrefix(network,"tcp"){d.LocalAddr=&net.TCPAddr{IP:snap.source4}}else if strings.HasPrefix(network,"udp"){d.LocalAddr=&net.UDPAddr{IP:snap.source4}}
	}
	c,e:=d.DialContext(ctx,network,address)
	if e!=nil {
		// Winsock invalid argument / unavailable local address / unreachable network.
		for _,code:=range []syscall.Errno{10022,10049,10050,10051,10065} {
			if errors.Is(e,code){s.refresh();break}
		}
	}
	if e!=nil{return nil,fmt.Errorf("dial via %s (index %d): %w",iface.Name,iface.Index,e)}
	return c,nil
}

type Session struct {
	core   *tunnel.Session
	routes []route
	once   sync.Once
	binding *bindingState
	proxy *general.Proxy
}

var lifecycle sync.Mutex
var active bool

func Start(p *general.Proxy) (*Session, error) {
	lifecycle.Lock()
	defer lifecycle.Unlock()
	if active {
		return nil, fmt.Errorf("system VPN already running")
	}
	physical, e := underlying()
	if e != nil {
		return nil, e
	}
	if e = preflight(physical); e != nil {
		return nil, e
	}
	dev, name, e := newDevice()
	if e != nil {
		return nil, fmt.Errorf("create TUN (administrator rights required): %w", e)
	}
	if physical.v4.Name == name || (physical.v6 != nil && physical.v6.Name == name) {
		dev.Close()
		return nil, fmt.Errorf("TUN conflicts with underlying interface")
	}
	var routes []route
 privileged, elevated := dev.(interface{ configure(bool) error })
 if !elevated { routes, e = configure(name, physical.v6 != nil) }
	if e != nil {
		dev.Close()
		return nil, e
	}
	binding:=newBindingState(physical,name)
	netpath.SetControl(binding.control)
	if runtime.GOOS=="windows" {p.SetTunnelDialer(binding.dialWindows)}
	cleanupBinding:=func(){binding.cancel();netpath.SetControl(nil);if runtime.GOOS=="windows"{p.SetTunnelDialer(nil)}}
	core, e := tunnel.New(dev, p, 1500, nil)
	if e != nil {
		cleanupBinding()
		return nil, e
	}
	s := &Session{core: core,binding:binding,proxy:p}
 if elevated {
  if e=privileged.configure(physical.v6!=nil);e!=nil {core.CloseWithin(2*time.Second);cleanupBinding();return nil,e}
 }
	for _, r := range routes {
		if _, e = r.add.run(); e != nil {
			s.remove()
			core.CloseWithin(2 * time.Second)
			cleanupBinding()
			return nil, fmt.Errorf("install route: %w", e)
		}
		s.routes = append(s.routes, r)
	}
	active = true
	go func() { <-core.Done(); s.Close() }()
	return s, nil
}
func (s *Session) remove() {
	for i := len(s.routes) - 1; i >= 0; i-- {
		_, _ = s.routes[i].del.run()
	}
}
func (s *Session) Close() {
	s.once.Do(func() {
		lifecycle.Lock()
		defer lifecycle.Unlock()
		s.binding.cancel()
		s.remove()
		s.core.CloseWithin(2 * time.Second)
		netpath.SetControl(nil)
		if runtime.GOOS=="windows" {s.proxy.SetTunnelDialer(nil)}
		active = false
	})
}
func (s *Session) Packets() (int64, int64) { return s.core.Packets() }
func (s *Session) Error() string { return s.core.Error() }
func (s *Session) Running() bool {
	select {
	case <-s.core.Done():
		return false
	default:
		return true
	}
}
