package version

import (
	"context"
	"fmt"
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

// A preview user should graduate to a stable version of the same or newer core,
// but must never downgrade just because a stable release is published later.
func TestPreviewIncludesStable(t *testing.T) {
	for _, tt := range []struct {
		name, releases, current, channel, latest string
		available                                bool
	}{
		{"stable supersedes same-version preview", `[{"tag_name":"v0.6.3-build.99","prerelease":true},{"tag_name":"v0.6.3","assets":[{"name":"tg-tunnel-debug.apk"}]}]`, "v0.6.3-build.99", "prerelease", "v0.6.3", true},
		{"newer stable supersedes older preview", `[{"tag_name":"v0.6.4"},{"tag_name":"v0.6.3-build.100","prerelease":true}]`, "v0.6.3-build.100", "prerelease", "v0.6.4", true},
		{"newer preview wins over older stable", `[{"tag_name":"v0.6.3"},{"tag_name":"v0.6.4-build.1","prerelease":true}]`, "v0.6.3", "prerelease", "v0.6.4-build.1", true},
		{"stable ignores newer preview", `[{"tag_name":"v0.6.3"},{"tag_name":"v0.6.4-build.1","prerelease":true}]`, "v0.6.2", "stable", "v0.6.3", true},
		{"no downgrade to older stable", `[{"tag_name":"v0.6.3"},{"tag_name":"v0.6.4-build.1","prerelease":true}]`, "v0.6.4-build.2", "prerelease", "v0.6.4-build.1", false},
		{"draft excluded", `[{"tag_name":"v9.0.0","draft":true},{"tag_name":"v0.6.3"}]`, "v0.6.2", "prerelease", "v0.6.3", true},
		{"no prereleases required", `[{"tag_name":"v0.6.3"}]`, "v0.6.2", "prerelease", "v0.6.3", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(tt.releases)) }))
			defer s.Close()
			got, e := check(context.Background(), s.Client(), s.URL, tt.current, "android", "arm64", tt.channel)
			if e != nil || got.Latest != tt.latest || got.Available != tt.available || got.Channel != tt.channel {
				t.Fatalf("got %+v (%v), want %s available=%t channel=%s", got, e, tt.latest, tt.available, tt.channel)
			}
		})
	}
}

func TestManualCheckBypassesCache(t *testing.T) {
	channel := "test-manual"
	calls := 0
	fetch := func() (Result, error) { calls++; return Result{Latest: fmt.Sprintf("v0.7.0-build.%d", calls)}, nil }
	a, e := checkCached(channel, false, fetch)
	if e != nil || a.CheckedAt == "" {
		t.Fatal(a, e)
	}
	b, e := checkCached(channel, false, fetch)
	if e != nil || b.Latest != a.Latest || calls != 1 {
		t.Fatal(b, e, calls)
	}
	c, e := checkCached(channel, true, fetch)
	if e != nil || c.Latest == a.Latest || calls != 2 {
		t.Fatal(c, e, calls)
	}
}

func TestCanonicalAssetMigration(t *testing.T) {
 oldFlavor:=Flavor
 defer func(){Flavor=oldFlavor}()
 Flavor="desktop"
 for _,tc:=range []struct{os,arch,want string}{
  {"windows","amd64","lanNet-windows-amd64.exe"},
  {"linux","arm64","lanNet-desktop-linux-arm64"},
  {"darwin","amd64","lanNet-desktop-macos-amd64"},
  {"android","arm64","lanNet-android.apk"},
 }{
  got:=assetNames(tc.os,tc.arch)
  if len(got)<2||got[0]!=tc.want{t.Fatal(got)}
  s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
   fmt.Fprintf(w,`[{"tag_name":"v1.0.5","assets":[{"name":%q},{"name":%q}]}]`,got[1],got[0])
  }))
  result,err:=check(context.Background(),s.Client(),s.URL,"v1.0.4",tc.os,tc.arch,"stable")
  s.Close()
  if err!=nil||result.Asset!=tc.want||!result.Available{t.Fatal(result,err)}
 }
}
