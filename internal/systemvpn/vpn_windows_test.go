//go:build windows

package systemvpn

import (
	"testing"
	"net"
	"context"
	"syscall"
)

func TestRouteCountMissing(t *testing.T) {
	// Documentation-only addresses; query is read-only and never installs a route.
	for _, prefix := range []string{"192.0.2.123/32", "198.51.100.234/32", "203.0.113.231/32"} {
		n, err := routeCount(prefix)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
	t.Skip("all test prefixes already have routes")
}

func TestConnectedDefaultInterface(t *testing.T) {
	n, err := routeCount("0.0.0.0/0")
	if err != nil { t.Fatal(err) }
	if n == 0 { t.Skip("no IPv4 default route") }
	iface, err := defaultInterface("0.0.0.0/0")
	if err != nil || iface == nil { t.Fatalf("default interface: %v %v", iface, err) }
}

// Exercise real TCP socket binding on the CI runner without connecting to any
// external server or altering its routing table.
func TestWindowsTCPSourceBinding(t *testing.T) {
	iface, err := defaultInterface("0.0.0.0/0")
	if err != nil {t.Skipf("no connected route: %v",err)}
	snap:=snapshotFor(path{v4:iface})
	if snap.source4==nil {t.Skip("interface has no unique IPv4 source")}
	lc:=net.ListenConfig{Control:func(n,a string,raw syscall.RawConn)error{
		var e error
		if err:=raw.Control(func(fd uintptr){e=bind(int(fd),n,a,iface)});err!=nil{return err}
		return e
	}}
	l,e:=lc.Listen(context.Background(),"tcp4",net.JoinHostPort(snap.source4.String(),"0"))
	if e!=nil{t.Fatalf("Windows TCP/interface source binding: %v",e)}
	l.Close()
}
