//go:build windows

package systemvpn

import (
	"fmt"
	"math/bits"
	"net"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
)

func ps(script string) command {
	return cmd("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "$ErrorActionPreference='Stop'; "+script)
}
func defaultInterface(prefix string) (*net.Interface, error) {
	out, e := ps("Get-NetRoute -PolicyStore ActiveStore | Where-Object { $_.DestinationPrefix -eq '" + prefix + "' } | Sort-Object RouteMetric | Select-Object -First 1 -ExpandProperty InterfaceIndex").run()
	if e != nil {
		return nil, e
	}
	i, e := strconv.Atoi(strings.TrimSpace(out))
	if e != nil {
		return nil, fmt.Errorf("no default route %s", prefix)
	}
	return net.InterfaceByIndex(i)
}
func underlying() (path, error) {
	// Wintun and route installation require an elevated token, not merely
	// membership in Administrators. Check before touching the network.
	if !windows.GetCurrentProcessToken().IsElevated() {
		return path{}, fmt.Errorf("Локальный VPN требует прав администратора Windows. Закройте TG Tunnel (включая трей), запустите EXE от имени администратора или отключите системный TUN для режима HTTP-прокси")
	}
	v4, e := defaultInterface("0.0.0.0/0")
	if e != nil {
		return path{}, e
	}
	v6, _ := defaultInterface("::/0")
	return path{v4, v6}, nil
}
// A missing prefix is the normal pre-install state. Filtering the complete
// route table avoids Get-NetRoute's CIM not-found error for an absent prefix.
func routeCount(prefix string) (int, error) {
	out, e := ps("@(Get-NetRoute -PolicyStore ActiveStore | Where-Object { $_.DestinationPrefix -eq '" + prefix + "' }).Count").run()
	if e != nil {
		return 0, e
	}
	return strconv.Atoi(strings.TrimSpace(out))
}
func configure(name string, v6 bool) ([]route, error) {
	iface, e := net.InterfaceByName(name)
	if e != nil {
		return nil, e
	}
	idx := strconv.Itoa(iface.Index)
	steps := []command{ps("New-NetIPAddress -InterfaceIndex " + idx + " -IPAddress '10.231.0.2' -PrefixLength 30 -PolicyStore ActiveStore | Out-Null")}
	if v6 {
		steps = append(steps, ps("New-NetIPAddress -InterfaceIndex "+idx+" -IPAddress 'fd82:7467:7475::2' -PrefixLength 64 -PolicyStore ActiveStore | Out-Null"))
	}
	for _, c := range steps {
		if _, e := c.run(); e != nil {
			return nil, e
		}
	}
	var routes []route
	for _, prefix := range []string{"0.0.0.0/1", "128.0.0.0/1", "::/1", "8000::/1"} {
		hop := "0.0.0.0"
		if strings.Contains(prefix, ":") {
			if !v6 {
				continue
			}
			hop = "::"
		}
		count, e := routeCount(prefix)
		if e != nil {
			return nil, fmt.Errorf("check route %s: %w", prefix, e)
		}
		if count > 0 {
			return nil, fmt.Errorf("existing route %s; stop other VPN first", prefix)
		}
		args := " -DestinationPrefix '" + prefix + "' -InterfaceIndex " + idx + " -NextHop '" + hop + "' -PolicyStore ActiveStore"
		routes = append(routes, route{ps("New-NetRoute" + args + " -RouteMetric 5 | Out-Null"), ps("Remove-NetRoute" + args + " -Confirm:$false")})
	}
	return routes, nil
}
func bind(fd int, network, address string, iface *net.Interface) error {
	host, _, _ := net.SplitHostPort(address)
	ip := net.ParseIP(host)
	// IP_UNICAST_IF and IPV6_UNICAST_IF both use optname 31. IPv4 index
	// is in network byte order; IPv6 index is host byte order.
	if strings.HasSuffix(network, "6") || (ip != nil && ip.To4() == nil) {
		return windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IPV6, 31, iface.Index)
	}
	return windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IP, 31, int(bits.ReverseBytes32(uint32(iface.Index))))
}
