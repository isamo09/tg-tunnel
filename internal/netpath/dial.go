// Package netpath supplies the optional Android socket-protection hook.
// On desktop the hook is nil and dialers behave like the Go standard library.
package netpath

import (
	"fmt"
	"net"
	"sync"
	"syscall"
	"time"
)

var protector struct {
	sync.RWMutex
	fn func(int) bool
}

func SetProtector(fn func(int) bool) { protector.Lock(); protector.fn = fn; protector.Unlock() }
func Dialer() *net.Dialer {
	return &net.Dialer{KeepAlive: 30 * time.Second, Control: func(network, address string, raw syscall.RawConn) error {
		host, _, _ := net.SplitHostPort(address)
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return nil
		}
		protector.RLock()
		fn := protector.fn
		protector.RUnlock()
		if fn == nil {
			return nil
		}
		var e error
		if err := raw.Control(func(fd uintptr) {
			if !fn(int(fd)) {
				e = fmt.Errorf("VPN socket protection failed")
			}
		}); err != nil {
			return err
		}
		return e
	}}
}
