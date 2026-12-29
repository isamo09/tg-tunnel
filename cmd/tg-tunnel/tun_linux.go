//go:build linux && !android

package main

import (
	"net"
	"time"

	"github.com/isamo09/tg-tunnel/internal/general"
	"github.com/isamo09/tg-tunnel/internal/systemvpn"
	"github.com/isamo09/tg-tunnel/internal/tunnel"
	"golang.org/x/sys/unix"
)

func startServerTUN(name string, p *general.Proxy) (func(), error) {
	if name == "" || name == "auto" {
		s, e := systemvpn.Start(p)
		if e != nil {
			return nil, e
		}
		return s.Close, nil
	}
	if _, e := net.InterfaceByName(name); e != nil {
		return nil, e
	}
	fd, e := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if e != nil {
		return nil, e
	}
	defer unix.Close(fd)
	req, e := unix.NewIfreq(name)
	if e != nil {
		return nil, e
	}
	req.SetUint16(unix.IFF_TUN | unix.IFF_NO_PI)
	if e = unix.IoctlIfreq(fd, unix.TUNSETIFF, req); e != nil {
		return nil, e
	}
	d, e := tunnel.NewFD(fd)
	if e != nil {
		return nil, e
	}
	s, e := tunnel.New(d, p, 1500, nil)
	if e != nil {
		return nil, e
	}
	return func() { s.CloseWithin(2 * time.Second) }, nil
}
