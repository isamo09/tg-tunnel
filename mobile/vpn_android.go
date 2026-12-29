package mobile

import (
	"fmt"
	"github.com/isamo09/tg-tunnel/internal/general"
	tun "github.com/xjasonlyu/tun2socks/v2/core"
	"github.com/xjasonlyu/tun2socks/v2/core/adapter"
	"golang.org/x/sys/unix"
	"gvisor.dev/gvisor/pkg/tcpip/link/fdbased"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"net"
	"strconv"
	"sync"
)

// AppMatcher is implemented by Android's active VPN service.
type AppMatcher interface {
	MatchApp(source string, sourcePort int, destination string, destinationPort int) bool
}
type vpnHandler struct {
	p       *general.Proxy
	matcher AppMatcher
}

func (h *vpnHandler) HandleTCP(c adapter.TCPConn) {
	go func() {
		id := c.ID()
		dst := id.LocalAddress.String()
		src := id.RemoteAddress.String()
		force := h.matcher != nil && h.matcher.MatchApp(src, int(id.RemotePort), dst, int(id.LocalPort))
		h.p.ForwardTCP(c, net.JoinHostPort(dst, strconv.Itoa(int(id.LocalPort))), force)
	}()
}
func (h *vpnHandler) HandleUDP(c adapter.UDPConn) {
	id := c.ID()
	go h.p.ForwardUDP(c, net.JoinHostPort(id.LocalAddress.String(), strconv.Itoa(int(id.LocalPort))))
}

var vpnMu sync.Mutex
var vpnStack *stack.Stack
var vpnFD = -1

func StartVPN(fd int, matcher AppMatcher) error {
	vpnMu.Lock()
	defer vpnMu.Unlock()
	if vpnStack != nil {
		return nil
	}
	mu.Lock()
	m := proxy
	mu.Unlock()
	if m == nil || m.Status().Mode != "general" || !m.Status().Running {
		return fmt.Errorf("general proxy not running")
	}
	duplicate, e := unix.Dup(fd)
	if e != nil {
		return e
	}
	d, e := fdbased.New(&fdbased.Options{FDs: []int{duplicate}, MTU: 1500, EthernetHeader: false})
	if e != nil {
		unix.Close(duplicate)
		return e
	}
	s, e := tun.CreateStack(&tun.Config{LinkEndpoint: d, TransportHandler: &vpnHandler{m.General, matcher}})
	if e != nil {
		d.Close()
		unix.Close(duplicate)
		return e
	}
	vpnStack = s
	vpnFD = duplicate
	return nil
}
func StopVPN() {
	vpnMu.Lock()
	defer vpnMu.Unlock()
	if vpnStack == nil {
		return
	}
	vpnStack.Close()
	vpnStack.Wait()
	unix.Close(vpnFD)
	vpnStack = nil
	vpnFD = -1
}
