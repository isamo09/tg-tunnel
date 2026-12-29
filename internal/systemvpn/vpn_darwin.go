//go:build darwin && !ios

package systemvpn

import (
	"fmt"
	"net"
	"strings"

	"golang.org/x/sys/unix"
)

func defaultInterface(family string) (*net.Interface, error) {
	out, e := cmd("/sbin/route", "-n", "get", family, "default").run()
	if e != nil {
		return nil, e
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "interface:" {
			return net.InterfaceByName(f[1])
		}
	}
	return nil, fmt.Errorf("no %s default interface", family)
}
func underlying() (path, error) {
	v4, e := defaultInterface("-inet")
	if e != nil {
		return path{}, e
	}
	v6, _ := defaultInterface("-inet6")
	return path{v4, v6}, nil
}
func configure(name string, v6 bool) ([]route, error) {
	steps := []command{cmd("/sbin/ifconfig", name, "inet", "10.231.0.2", "10.231.0.1", "netmask", "255.255.255.252", "up")}
	if v6 {
		steps = append(steps, cmd("/sbin/ifconfig", name, "inet6", "fd82:7467:7475::2", "prefixlen", "64"))
	}
	for _, c := range steps {
		if _, e := c.run(); e != nil {
			return nil, e
		}
	}
	var routes []route
	for _, prefix := range []string{"0.0.0.0/1", "128.0.0.0/1", "::/1", "8000::/1"} {
		family := "-inet"
		if strings.Contains(prefix, ":") {
			if !v6 {
				continue
			}
			family = "-inet6"
		}
		// add (not change) fails on an existing same-prefix route.
		routes = append(routes, route{cmd("/sbin/route", "-n", "add", family, "-net", prefix, "-interface", name), cmd("/sbin/route", "-n", "delete", family, "-net", prefix, "-interface", name)})
	}
	return routes, nil
}
func bind(fd int, network, address string, iface *net.Interface) error {
	host, _, _ := net.SplitHostPort(address)
	ip := net.ParseIP(host)
	if strings.HasSuffix(network, "6") || (ip != nil && ip.To4() == nil) {
		return unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_BOUND_IF, iface.Index)
	}
	return unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_BOUND_IF, iface.Index)
}
