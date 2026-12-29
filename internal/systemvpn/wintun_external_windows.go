//go:build windows && !wintunembed

package systemvpn

import (
	"fmt"
	"golang.zx2c4.com/wintun"
)

func prepareWintun() error {
	if wintun.Version() == "unknown" {
		return fmt.Errorf("wintun.dll not found: use official TG Tunnel release with embedded Wintun, or place architecture-matched Wintun next to executable")
	}
	return nil
}
