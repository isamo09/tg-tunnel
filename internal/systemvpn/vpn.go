//go:build (linux && !android) || windows || (darwin && !ios)

// Package systemvpn creates an opt-in, privileged local TUN. It never alters an
// existing default route, and only removes routes it successfully installed.
package systemvpn

import (
	"context"
	"fmt"
	"net"
	"os/exec"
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

type Session struct {
	core   *tunnel.Session
	routes []route
	once   sync.Once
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
	routes, e := configure(name, physical.v6 != nil)
	if e != nil {
		dev.Close()
		return nil, e
	}
	netpath.SetControl(func(network, address string, fd int) error {
		iface, e := physical.choose(network, address)
		if e != nil {
			return e
		}
		return bind(fd, network, address, iface)
	})
	core, e := tunnel.New(dev, p, 1500, nil)
	if e != nil {
		netpath.SetControl(nil)
		return nil, e
	}
	s := &Session{core: core}
	for _, r := range routes {
		if _, e = r.add.run(); e != nil {
			s.remove()
			core.CloseWithin(2 * time.Second)
			netpath.SetControl(nil)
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
		s.remove()
		s.core.CloseWithin(2 * time.Second)
		netpath.SetControl(nil)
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
