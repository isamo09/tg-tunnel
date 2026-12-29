//go:build windows

package systemvpn

import "testing"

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
