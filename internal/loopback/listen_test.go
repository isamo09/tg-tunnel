package loopback

import (
	"net"
	"testing"
)

func TestFallback(t *testing.T) {
	first, e := Listen(0)
	if e != nil {
		t.Fatal(e)
	}
	defer first.Close()
	port := first.Addr().(*net.TCPAddr).Port
	second, e := Listen(port)
	if e != nil {
		t.Fatal(e)
	}
	defer second.Close()
	a := second.Addr().(*net.TCPAddr)
	if a.Port == port || !a.IP.IsLoopback() {
		t.Fatalf("invalid fallback: %v", a)
	}
	if c, e := net.Dial("tcp", first.Addr().String()); e != nil {
		t.Fatal("first listener lost", e)
	} else {
		c.Close()
	}
}
func TestInvalid(t *testing.T) {
	for _, port := range []int{-1, 65536} {
		if l, e := Listen(port); e == nil {
			l.Close()
			t.Fatal("accepted invalid port")
		}
	}
}
