//go:build windows && wintunembed

package systemvpn

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wintun"
)

// CI verifies the official archive checksum before embedding the matching DLL.
//
//go:embed wintun.dll
var wintunDLL []byte

//go:embed wintun-license.txt
var wintunLicense string

var wintunOnce sync.Once
var wintunErr error

func prepareWintun() error {
	wintunOnce.Do(func() {
		if len(wintunDLL) < 100000 || len(wintunLicense) < 1000 {
			wintunErr = fmt.Errorf("incomplete embedded Wintun distribution")
			return
		}
		// Use a unique, user-private temporary directory and an absolute load path.
		// The loader retains the module for the process lifetime.
		dir, e := os.MkdirTemp("", "tg-tunnel-wintun-")
		if e != nil {
			wintunErr = e
			return
		}
		dll := filepath.Join(dir, "wintun.dll")
		if e = os.WriteFile(dll, wintunDLL, 0600); e != nil {
			os.RemoveAll(dir)
			wintunErr = e
			return
		}
		if _, e = windows.LoadLibraryEx(dll, 0, 0x00000100|0x00000800); e != nil {
			os.RemoveAll(dir)
			wintunErr = fmt.Errorf("embedded Wintun load: %w", e)
			return
		}
		// Verify that the WireGuard loader can resolve the same module by basename.
		if v := wintun.Version(); v == "unknown" {
			wintunErr = fmt.Errorf("embedded Wintun unavailable after load")
			return
		}
		_ = windows.MoveFileEx(windows.StringToUTF16Ptr(dll), nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
		_ = windows.MoveFileEx(windows.StringToUTF16Ptr(dir), nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
	})
	return wintunErr
}
