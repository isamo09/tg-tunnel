//go:build linux && !android

package systemvpn

import (
	"os"
	"strings"
	"testing"

	"github.com/isamo09/tg-tunnel/internal/general"
)

// Run only inside an isolated test network namespace with its own dummy default
// interface. Never change the routes of a developer's ordinary host.
func TestRealTUNRoutes(t *testing.T) {
	if os.Getenv("TG_TEST_TUN_NAMESPACE") != "1" {
		t.Skip("requires isolated privileged network namespace")
	}
	before, e := cmd("ip", "-4", "route", "show", "default").run()
	if e != nil || !strings.Contains(before, "tgtestphys") {
		t.Fatal("not an isolated test namespace", before, e)
	}
	if _, e = os.Stat("/dev/net/tun"); e != nil {
		t.Skip("TUN device not exposed on CI runner")
	}
	p, e := general.New(0, general.Defaults())
	if e != nil {
		t.Fatal(e)
	}
	if e = p.Start(); e != nil {
		t.Fatal(e)
	}
	defer p.Stop()
	s, e := Start(p)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	for _, prefix := range []string{"0.0.0.0/1", "128.0.0.0/1"} {
		out, e := cmd("ip", "-4", "route", "show", "exact", prefix).run()
		if e != nil || !strings.Contains(out, "tgtun") {
			t.Fatalf("missing TUN route %s: %s %v", prefix, out, e)
		}
	}
	s.Close()
	for _, prefix := range []string{"0.0.0.0/1", "128.0.0.0/1"} {
		out, e := cmd("ip", "-4", "route", "show", "exact", prefix).run()
		if e != nil || out != "" {
			t.Fatalf("route left after close %s: %s %v", prefix, out, e)
		}
	}
	after, e := cmd("ip", "-4", "route", "show", "default").run()
	if e != nil || after != before {
		t.Fatal("default route changed", before, after, e)
	}
}
