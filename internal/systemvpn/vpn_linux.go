//go:build linux && !android

package systemvpn

import (
	"fmt"
 "errors"
	"net"
	"os"
	"strings"
 "sync/atomic"

	"github.com/isamo09/tg-tunnel/internal/tunnel"
	"golang.org/x/sys/unix"
)

func defaultInterface(family string) (*net.Interface, error) {
	out, e := cmd("ip", family, "route", "show", "default").run()
	if e != nil {
		return nil, e
	}
	fields := strings.Fields(out)
	for i, f := range fields {
		if f == "dev" && i+1 < len(fields) {
			return net.InterfaceByName(fields[i+1])
		}
	}
	return nil, fmt.Errorf("no %s default route", family)
}
func underlying() (path, error) {
	v4, e := defaultInterface("-4")
	if e != nil {
		return path{}, e
	}
	v6, _ := defaultInterface("-6")
	return path{v4, v6}, nil
}
var tunSequence atomic.Uint32

func newDevice() (tunnel.Device, string, error) {
	name := fmt.Sprintf("tgtun%d", (os.Getpid()+int(tunSequence.Add(1)-1))%1000000)
	fd, e := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if e != nil {
		return nil, "", e
	}
	defer unix.Close(fd)
	req, e := unix.NewIfreq(name)
	if e != nil {
		return nil, "", e
	}
	req.SetUint16(unix.IFF_TUN | unix.IFF_NO_PI | unix.IFF_TUN_EXCL)
	if e = unix.IoctlIfreq(fd, unix.TUNSETIFF, req); e != nil {
		if errors.Is(e,unix.EPERM) || errors.Is(e,unix.EACCES) { return elevatedDevice(name) }
		return nil, "", e
	}
	d, e := tunnel.NewFD(fd)
	return d, name, e
}
func configure(name string, v6 bool) ([]route, error) {
	steps := []command{cmd("ip", "addr", "add", "10.231.0.2/30", "dev", name), cmd("ip", "link", "set", "dev", name, "mtu", "1500", "up")}
	if v6 {
		steps = append(steps, cmd("ip", "-6", "addr", "add", "fd82:7467:7475::2/64", "dev", name))
	}
	for _, c := range steps {
		if _, e := c.run(); e != nil {
			return nil, e
		}
	}
	var routes []route
	for _, prefix := range []string{"0.0.0.0/1", "128.0.0.0/1", "::/1", "8000::/1"} {
		family := "-4"
		if strings.Contains(prefix, ":") {
			if !v6 {
				continue
			}
			family = "-6"
		}
		out, e := cmd("ip", family, "route", "show", "exact", prefix).run()
		if e != nil {
			return nil, e
		}
		if out != "" {
			return nil, fmt.Errorf("existing route %s; stop other VPN first", prefix)
		}
		routes = append(routes, route{cmd("ip", family, "route", "add", prefix, "dev", name), cmd("ip", family, "route", "del", prefix, "dev", name)})
	}
	return routes, nil
}
func bind(fd int, _, _ string, iface *net.Interface) error {
	return unix.SetsockoptString(fd, unix.SOL_SOCKET, unix.SO_BINDTODEVICE, iface.Name)
}
