//go:build darwin && !ios

package systemvpn

import (
	"os"
	"strings"
	"testing"
)

func TestNativeUTUNDevice(t *testing.T) {
	if os.Getenv("TG_TEST_UTUN") != "1" {
		t.Skip("requires explicit privileged test")
	}
	dev, name, e := newDevice()
	if e != nil {
		t.Fatal(e)
	}
	defer dev.Close()
	if !strings.HasPrefix(name, "utun") {
		t.Fatalf("unexpected interface %q", name)
	}
}
