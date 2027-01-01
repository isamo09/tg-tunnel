package general

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestPendingSubscription(t *testing.T) {
	var p, q Proxy
	path := filepath.Join(t.TempDir(), "vpn")
	if err := p.LoadXray(path); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range 2 {
		v, e := p.ConfigureXray(ctx, XRequest{Action: "import", Value: "[link](https://example.org/private-token)"})
		if e != nil || v.Warning == "" || len(v.Pending) != 1 || v.Pending[0] != "example.org" {
			t.Fatal(e, v)
		}
		data, _ := json.Marshal(v)
		if strings.Contains(string(data), "private-token") {
			t.Fatal("exposed subscription")
		}
	}
	if e := q.LoadXray(path); e != nil {
		t.Fatal(e)
	}
	if v, e := q.ConfigureXray(ctx, XRequest{Action: "retry"}); e != nil || len(v.Pending) != 1 {
		t.Fatal(e, v)
	}
	if v, e := q.ConfigureXray(ctx, XRequest{Action: "forget"}); e != nil || len(v.Pending) != 0 {
		t.Fatal(e, v)
	}
}
