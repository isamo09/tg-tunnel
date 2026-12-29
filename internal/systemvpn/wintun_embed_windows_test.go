//go:build windows && wintunembed

package systemvpn

import (
	"golang.zx2c4.com/wintun"
	"testing"
)

func TestEmbeddedWintunLoad(t *testing.T) {
	if len(wintunDLL) < 100000 || len(wintunLicense) < 1000 {
		t.Fatal("incomplete embedded driver")
	}
	if e := prepareWintun(); e != nil {
		t.Fatal(e)
	}
	if v := wintun.Version(); v != "0.14.1" {
		t.Fatalf("unexpected Wintun version %q", v)
	}
}
