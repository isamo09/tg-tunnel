//go:build linux && !android

package main

import (
	"fmt"
	"github.com/isamo09/tg-tunnel/internal/general"
	tun "github.com/xjasonlyu/tun2socks/v2/core"
	"github.com/xjasonlyu/tun2socks/v2/core/adapter"
	"golang.org/x/sys/unix"
	"gvisor.dev/gvisor/pkg/tcpip/link/fdbased"
	"net"
	"strconv"
)

type serverHandler struct{ p *general.Proxy }

func (h serverHandler) HandleTCP(c adapter.TCPConn) {
	id := c.ID()
	go h.p.ForwardTCP(c, net.JoinHostPort(id.LocalAddress.String(), strconv.Itoa(int(id.LocalPort))), false)
}
func (h serverHandler) HandleUDP(c adapter.UDPConn) {
	id := c.ID()
	go h.p.ForwardUDP(c, net.JoinHostPort(id.LocalAddress.String(), strconv.Itoa(int(id.LocalPort))))
}
func startServerTUN(name string, p *general.Proxy) (func(), error) {
	if name == "" {
		return nil, fmt.Errorf("vpn mode requires an existing TUN interface; see docs/SERVER.md")
	}
	if _, e := net.InterfaceByName(name); e != nil {
		return nil, e
	}
	fd, e := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if e != nil {
		return nil, e
	}
	req, e := unix.NewIfreq(name)
	if e != nil {
		unix.Close(fd)
		return nil, e
	}
	req.SetUint16(unix.IFF_TUN | unix.IFF_NO_PI)
	if e = unix.IoctlIfreq(fd, unix.TUNSETIFF, req); e != nil {
		unix.Close(fd)
		return nil, e
	}
	d, e := fdbased.New(&fdbased.Options{FDs: []int{fd}, MTU: 1500, EthernetHeader: false})
	if e != nil {
		unix.Close(fd)
		return nil, e
	}
	s, e := tun.CreateStack(&tun.Config{LinkEndpoint: d, TransportHandler: serverHandler{p}})
	if e != nil {
		d.Close()
		unix.Close(fd)
		return nil, e
	}
	return func() { s.Close(); s.Wait(); unix.Close(fd) }, nil
}
