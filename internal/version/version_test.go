package version

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestChannels(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"tag_name":"v0.4.0-build.9","prerelease":true},{"tag_name":"v0.4.0-build.10","prerelease":true,"assets":[{"name":"tg-tunnel-server-windows-amd64.exe"}]},{"tag_name":"v9.0.0","draft":true},{"tag_name":"v0.3.0","assets":[{"name":"tg-tunnel-debug.apk"}]}]`))
	}))
	defer s.Close()
	got, e := check(context.Background(), s.Client(), s.URL, "v0.4.0-build.9", "windows", "amd64", "prerelease")
	if e != nil || !got.Available || got.Latest != "v0.4.0-build.10" || got.Download != ReleasesURL+"/download/v0.4.0-build.10/tg-tunnel-server-windows-amd64.exe" {
		t.Fatalf("%+v %v", got, e)
	}
	got, e = check(context.Background(), s.Client(), s.URL, "v0.4.0-build.9", "android", "arm64", "stable")
	if e != nil || got.Available || got.Latest != "v0.3.0" || got.Asset != "tg-tunnel-debug.apk" {
		t.Fatalf("%+v %v", got, e)
	}
	got, e = check(context.Background(), s.Client(), s.URL, "v0.2.0", "android", "arm64", "stable")
	if e != nil || !got.Available || got.Latest != "v0.3.0" {
		t.Fatalf("%+v %v", got, e)
	}
}
