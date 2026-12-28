package mobile

import (
	"net/http"
	"testing"
)

func TestLifecycle(t *testing.T) {
	defer Stop()
	u, e := Start(0, 0, "", false)
	if e != nil {
		t.Fatal(e)
	}
	if PanelAddress() != u {
		t.Fatal("URL mismatch")
	}
	r, e := http.Get(u + "api/status")
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	if r.StatusCode != 200 {
		t.Fatal(r.StatusCode)
	}
	Stop()
	if PanelAddress() != "" {
		t.Fatal("not stopped")
	}
}
