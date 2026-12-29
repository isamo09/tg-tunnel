//go:build windows || (darwin && !ios)

package systemvpn

import (
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/isamo09/tg-tunnel/internal/tunnel"
	wtun "golang.zx2c4.com/wireguard/tun"
)

type nativeDevice struct{ tun wtun.Device }

func newDevice() (tunnel.Device, string, error) {
	if e := prepareWintun(); e != nil {
		return nil, "", e
	}
	name := fmt.Sprintf("TG Tunnel %d", os.Getpid())
	if runtime.GOOS == "darwin" {
		name = "utun"
	}
	d, e := wtun.CreateTUN(name, 1500)
	if e != nil {
		return nil, "", e
	}
	actual, e := d.Name()
	if e != nil {
		d.Close()
		return nil, "", e
	}
	return &nativeDevice{d}, actual, nil
}
func (d *nativeDevice) Read(b []byte) (int, error) {
	buf := make([]byte, len(b)+4)
	sizes := []int{0}
	n, e := d.tun.Read([][]byte{buf}, sizes, 4)
	if e != nil {
		return 0, e
	}
	if n == 0 {
		return 0, nil
	}
	if sizes[0] > len(b) || sizes[0] < 0 {
		return 0, fmt.Errorf("invalid TUN read size")
	}
	return copy(b, buf[4:4+sizes[0]]), nil
}
func (d *nativeDevice) Write(b []byte) (int, error) {
	buf := make([]byte, len(b)+4)
	copy(buf[4:], b)
	n, e := d.tun.Write([][]byte{buf}, 4)
	if e != nil {
		return 0, e
	}
	if n != 1 {
		return 0, io.ErrShortWrite
	}
	return len(b), nil
}
func (d *nativeDevice) Close() error { return d.tun.Close() }
