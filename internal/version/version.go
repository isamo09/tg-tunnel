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
var Current = "v0.3.0-dev"

const ReleasesURL = "https://github.com/isamo09/tg-tunnel/releases"
const endpoint = "https://api.github.com/repos/isamo09/tg-tunnel/releases?per_page=30"

type Result struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	URL       string `json:"url"`
	Download  string `json:"download,omitempty"`
	Asset     string `json:"asset,omitempty"`
}
type release struct {
	Tag    string `json:"tag_name"`
	Draft  bool   `json:"draft"`
	Assets []struct {
		Name string `json:"name"`
	} `json:"assets"`
}

var pattern = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)(?:-(dev|build\.(\d+)))?$`)

func parse(s string) ([5]int64, bool) {
	var v [5]int64
	m := pattern.FindStringSubmatch(s)
	if m == nil {
		return v, false
	}
	for i := 0; i < 3; i++ {
		n, e := strconv.ParseInt(m[i+1], 10, 64)
		if e != nil {
			return v, false
		}
		v[i] = n
	}
	switch {
	case m[4] == "":
		v[3] = 2
	case m[4] == "dev":
		v[3] = 0
	default:
		v[3] = 1
		n, e := strconv.ParseInt(m[5], 10, 64)
		if e != nil {
			return v, false
		}
		v[4] = n
	}
	return v, true
}
func newer(a, b [5]int64) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}
func assetName(goos, arch string) string {
	switch goos {
	case "android":
		return "tg-tunnel-debug.apk"
	case "ios":
		return "tg-tunnel-ios-library.zip"
	case "windows":
		return "tg-tunnel-windows-" + arch + ".exe"
	case "linux", "darwin":
		return "tg-tunnel-" + goos + "-" + arch
	}
	return ""
}
func check(ctx context.Context, client *http.Client, url, current, goos, arch string) (Result, error) {
	out := Result{Current: current, URL: ReleasesURL}
	cv, ok := parse(current)
	if !ok {
		return out, fmt.Errorf("unknown version %q", current)
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if e != nil {
		return out, e
	}
	req.Header.Set("Accept", "application/vnd.github+json")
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
	var best [5]int64
	found := false
	for _, r := range releases {
		if r.Draft {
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
		for _, a := range r.Assets {
			if want := assetName(goos, arch); want != "" && a.Name == want {
				out.Asset = want
				out.Download = ReleasesURL + "/download/" + r.Tag + "/" + want
				break
			}
		}
	}
	if !found {
		return out, fmt.Errorf("no published releases found")
	}
	out.Available = newer(best, cv)
	return out, nil
}

var cache struct {
	sync.Mutex
	at     time.Time
	result Result
	err    error
}

// Check is serialized and cached to avoid GitHub API rate limits. No installation occurs.
func Check(ctx context.Context) (Result, error) {
	cache.Lock()
	defer cache.Unlock()
	ttl := 15 * time.Minute
	if cache.err != nil {
		ttl = time.Minute
	}
	if time.Since(cache.at) < ttl {
		return cache.result, cache.err
	}
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || !strings.EqualFold(r.URL.Host, "api.github.com") || len(via) > 3 {
			return fmt.Errorf("unexpected redirect")
		}
		return nil
	}}
	cache.result, cache.err = check(ctx, client, endpoint, Current, runtime.GOOS, runtime.GOARCH)
	cache.at = time.Now()
	return cache.result, cache.err
}
