package netpath

import (
	"syscall"
	"testing"
)

type fakeRaw struct{}

func (fakeRaw) Control(fn func(uintptr)) error    { fn(25); return nil }
func (fakeRaw) Read(fn func(uintptr) bool) error  { return nil }
func (fakeRaw) Write(fn func(uintptr) bool) error { return nil }

var _ syscall.RawConn = fakeRaw{}

func TestProtection(t *testing.T) {
	defer SetProtector(nil)
	calls := 0
	SetProtector(func(fd int) bool { calls++; return fd == 25 })
	d := Dialer()
	if err := d.Control("tcp4", "127.0.0.1:443", fakeRaw{}); err != nil || calls != 0 {
		t.Fatalf("loopback: %d %v", calls, err)
	}
	if err := d.Control("tcp4", "192.0.2.1:443", fakeRaw{}); err != nil || calls != 1 {
		t.Fatalf("remote: %d %v", calls, err)
	}
	SetProtector(func(int) bool { return false })
	if err := d.Control("udp4", "192.0.2.1:53", fakeRaw{}); err == nil {
		t.Fatal("unprotected socket accepted")
	}
}
