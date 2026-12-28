package version

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheck(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"tag_name":"v0.3.0-build.9"},{"tag_name":"v0.3.0-build.10","assets":[{"name":"tg-tunnel-windows-amd64.exe"}]},{"tag_name":"v9.0.0","draft":true},{"tag_name":"v0.2.0"}]`))
	}))
	defer s.Close()
	got, e := check(context.Background(), s.Client(), s.URL, "v0.3.0-build.9", "windows", "amd64")
	if e != nil || !got.Available || got.Latest != "v0.3.0-build.10" || got.Download != ReleasesURL+"/download/v0.3.0-build.10/tg-tunnel-windows-amd64.exe" {
		t.Fatalf("%+v %v", got, e)
	}
	got, e = check(context.Background(), s.Client(), s.URL, "v0.3.0", "android", "arm64")
	if e != nil || got.Available || got.Download != "" {
		t.Fatalf("%+v %v", got, e)
	}
}
