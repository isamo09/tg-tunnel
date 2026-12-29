//go:build linux

package tunnel

import (
	"io"
	"sync"
	"sync/atomic"

	"golang.org/x/sys/unix"
)

// FD owns a nonblocking duplicate. Poll is bounded so close reliably releases
// a blocked TUN read on Android/Linux without relying on gVisor eventfds.
type FD struct {
	fd     int
	closed atomic.Bool
	mu     sync.RWMutex
}

func NewFD(fd int) (*FD, error) {
	n, e := unix.FcntlInt(uintptr(fd), unix.F_DUPFD_CLOEXEC, 0)
	if e != nil {
		return nil, e
	}
	if e = unix.SetNonblock(n, true); e != nil {
		unix.Close(n)
		return nil, e
	}
	return &FD{fd: n}, nil
}
func (d *FD) transfer(b []byte, write bool) (int, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	for !d.closed.Load() {
		events := int16(unix.POLLIN)
		if write {
			events = unix.POLLOUT
		}
		p := []unix.PollFd{{Fd: int32(d.fd), Events: events}}
		n, e := unix.Poll(p, 100)
		if e == unix.EINTR {
			continue
		}
		if e != nil {
			return 0, e
		}
		if n == 0 {
			continue
		}
		if p[0].Revents&events == 0 {
			return 0, io.ErrClosedPipe
		}
		if write {
			n, e = unix.Write(d.fd, b)
		} else {
			n, e = unix.Read(d.fd, b)
		}
		if e == unix.EINTR || e == unix.EAGAIN {
			continue
		}
		if n == 0 && e == nil && !write {
			return 0, io.EOF
		}
		return n, e
	}
	return 0, io.ErrClosedPipe
}
func (d *FD) Read(b []byte) (int, error)  { return d.transfer(b, false) }
func (d *FD) Write(b []byte) (int, error) { return d.transfer(b, true) }
func (d *FD) Close() error {
	if !d.closed.CompareAndSwap(false, true) {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return unix.Close(d.fd)
}
