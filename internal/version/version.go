// Package version checks GitHub releases, including experimental builds.
package version

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Set by -ldflags at release build time.
var Current = "v0.7.0-dev"

// Flavor is desktop for the Windows tray app, server otherwise.
var Flavor = "server"

const ReleasesURL = "https://github.com/isamo09/tg-tunnel/releases"
const endpoint = "https://api.github.com/repos/isamo09/tg-tunnel/releases?per_page=30"

type Result struct {
	Channel   string `json:"channel"`
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	URL       string `json:"url"`
	Download  string `json:"download,omitempty"`
	Asset     string `json:"asset,omitempty"`
	CheckedAt string `json:"checkedAt,omitempty"`
}
type release struct {
	Tag        string `json:"tag_name"`
	Prerelease bool   `json:"prerelease"`
	Draft      bool   `json:"draft"`
	Assets     []struct {
		Name string `json:"name"`
	} `json:"assets"`
}

var pattern = regexp.MustCompile(`^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$`)

type revision struct {
	core [3]uint64
	pre  []string
}

func parse(s string) (revision, bool) {
	var v revision
	m := pattern.FindStringSubmatch(s)
	if m == nil {
		return v, false
	}
	for i := 0; i < 3; i++ {
		n, e := strconv.ParseUint(m[i+1], 10, 64)
		if e != nil {
			return v, false
		}
		v.core[i] = n
	}
	if m[4] != "" {
		v.pre = strings.Split(m[4], ".")
	}
	return v, true
}
func newer(a, b revision) bool {
	for i := range a.core {
		if a.core[i] != b.core[i] {
			return a.core[i] > b.core[i]
		}
	}
	if len(a.pre) == 0 {
		return len(b.pre) > 0
	}
	if len(b.pre) == 0 {
		return false
	}
	if len(a.pre) == 1 && a.pre[0] == "dev" {
		return false
	}
	if len(b.pre) == 1 && b.pre[0] == "dev" {
		return true
	}
	for i := 0; i < len(a.pre) && i < len(b.pre); i++ {
		x, y := a.pre[i], b.pre[i]
		if x == y {
			continue
		}
		xn, xe := strconv.ParseUint(x, 10, 64)
		yn, ye := strconv.ParseUint(y, 10, 64)
		if xe == nil && ye == nil {
			return xn > yn
		}
		if xe == nil {
			return false
		}
		if ye == nil {
			return true
		}
		return x > y
	}
	return len(a.pre) > len(b.pre)
}
func assetName(goos, arch string) string {
	switch goos {
	case "android":
		return "tg-tunnel-debug.apk"
	case "ios":
		return "tg-tunnel-ios-library.zip"
	case "windows":
		if Flavor == "desktop" {
			return "tg-tunnel-windows-" + arch + ".exe"
		}
		return "tg-tunnel-server-windows-" + arch + ".exe"
	case "linux", "darwin":
		if Flavor == "desktop" {
			return "tg-tunnel-desktop-" + goos + "-" + arch
		}
		return "tg-tunnel-" + goos + "-" + arch
	}
	return ""
}
// Prefer canonical release names, while accepting older releases during migration.
func assetNames(goos,arch string) []string {
 old:=assetName(goos,arch)
 if old==""{return nil}
 if goos=="android"{return []string{"lanNet-android.apk","lanNet-debug.apk",old}}
 canonical:="lanNet-"+strings.ReplaceAll(strings.TrimPrefix(old,"tg-tunnel-"),"darwin","macos")
 return []string{canonical,old,"lanNet-"+strings.TrimPrefix(old,"tg-tunnel-")}
}
func IsAndroidAsset(asset string) bool {
 for _,name:=range assetNames("android",""){if asset==name{return true}}
 return false
}
func DefaultChannel() string {
	if strings.Contains(Current, "-") {
		return "prerelease"
	}
	return "stable"
}
func NormalizeChannel(s string) (string, error) {
	if s == "" {
		return DefaultChannel(), nil
	}
	if s != "stable" && s != "prerelease" {
		return "", fmt.Errorf("invalid channel %q", s)
	}
	return s, nil
}
func check(ctx context.Context, client *http.Client, url, current, goos, arch, channel string) (Result, error) {
	out := Result{Current: current, URL: ReleasesURL, Channel: channel}
	cv, ok := parse(current)
	if !ok {
		return out, fmt.Errorf("unknown version %q", current)
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if e != nil {
		return out, e
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("User-Agent", "TG-Tunnel/"+current)
	resp, e := client.Do(req)
	if e != nil {
		return out, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return out, fmt.Errorf("GitHub HTTP %d", resp.StatusCode)
	}
	var releases []release
	if e = json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&releases); e != nil {
		return out, e
	}
	var best revision
	found := false
	for _, r := range releases {
		if r.Draft || (channel == "stable" && r.Prerelease) {
			continue
		}
		v, ok := parse(r.Tag)
		if !ok || found && !newer(v, best) {
			continue
		}
		found = true
		best = v
		out.Latest = r.Tag
		out.URL = ReleasesURL + "/tag/" + r.Tag
		out.Asset = ""
		out.Download = ""
		for _,want:=range assetNames(goos,arch) {
            for _,a:=range r.Assets {
                if a.Name==want {
                    out.Asset=want
                    out.Download=ReleasesURL+"/download/"+r.Tag+"/"+want
                    break
                }
            }
            if out.Asset!="" {break}
        }
	}
	if !found {
		return out, nil
	}
	out.Available = newer(best, cv)
	return out, nil
}

type cached struct {
	at     time.Time
	result Result
	err    error
}

var cache = struct {
	sync.Mutex
	items map[string]cached
}{items: map[string]cached{}}

func Check(ctx context.Context) (Result, error) { return CheckChannel(ctx, DefaultChannel()) }

// CheckChannel selects stable releases only, or all releases including prereleases.
func CheckChannel(ctx context.Context, channel string) (Result, error) {
	return checkChannel(ctx, channel, false)
}

// CheckChannelFresh bypasses the in-process cache for explicit user actions.
func CheckChannelFresh(ctx context.Context, channel string) (Result, error) {
	return checkChannel(ctx, channel, true)
}
func checkChannel(ctx context.Context, channel string, force bool) (Result, error) {
	channel, e := NormalizeChannel(channel)
	if e != nil {
		return Result{}, e
	}
	return checkCached(channel, force, func() (Result, error) {
		client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if r.URL.Scheme != "https" || !strings.EqualFold(r.URL.Host, "api.github.com") || len(via) > 3 {
				return fmt.Errorf("unexpected redirect")
			}
			return nil
		}}
		return check(ctx, client, endpoint, Current, runtime.GOOS, runtime.GOARCH, channel)
	})
}
func checkCached(channel string, force bool, fetch func() (Result, error)) (Result, error) {
	cache.Lock()
	defer cache.Unlock()
	item := cache.items[channel]
	ttl := 15 * time.Minute
	if item.err != nil {
		ttl = time.Minute
	}
	if !force && time.Since(item.at) < ttl {
		return item.result, item.err
	}
	result, e := fetch()
	now := time.Now()
	if e == nil {
		result.CheckedAt = now.UTC().Format(time.RFC3339)
	}
	cache.items[channel] = cached{now, result, e}
	return result, e
}
