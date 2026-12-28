package version

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxAsset = 200 << 20

func downloadClient() *http.Client {
	return &http.Client{Timeout: 4 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		h := r.URL.Hostname()
		if r.URL.Scheme != "https" || len(via) > 5 || (h != "github.com" && h != "release-assets.githubusercontent.com" && h != "objects.githubusercontent.com") {
			return fmt.Errorf("unexpected download redirect")
		}
		return nil
	}}
}
func get(ctx context.Context, c *http.Client, url string) (io.ReadCloser, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", url, nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("User-Agent", "TG-Tunnel/"+Current)
	res, e := c.Do(req)
	if e != nil {
		return nil, e
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		return nil, fmt.Errorf("download HTTP %d", res.StatusCode)
	}
	return res.Body, nil
}
func checksum(r io.Reader, name string) (string, error) {
	s := bufio.NewScanner(io.LimitReader(r, 1<<20))
	for s.Scan() {
		f := strings.Fields(s.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			b, e := hex.DecodeString(f[0])
			if e != nil || len(b) != 32 {
				return "", fmt.Errorf("invalid SHA256")
			}
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("SHA256 missing for %s", name)
}

// Download verifies the release SHA256SUMS.txt before returning a private staged file.
// This protects against corruption, not compromise of the publishing repository.
func Download(ctx context.Context, r Result, dir string) (string, error) {
	if !r.Available {
		return "", fmt.Errorf("no applicable newer asset")
	}
	return DownloadCandidate(ctx, r, dir)
}

// DownloadCandidate is for an explicitly selected Android APK; the native
// package manager preflight must validate signer and versionCode before install.
func DownloadCandidate(ctx context.Context, r Result, dir string) (string, error) {
	if r.Asset == "" || filepath.Base(r.Asset) != r.Asset {
		return "", fmt.Errorf("no applicable newer asset")
	}
	if _, ok := parse(r.Latest); !ok {
		return "", fmt.Errorf("invalid release tag")
	}
	base := ReleasesURL + "/download/" + r.Latest + "/"
	if r.Download != base+r.Asset {
		return "", fmt.Errorf("invalid asset URL")
	}
	return download(ctx, downloadClient(), base, r.Asset, dir)
}
func download(ctx context.Context, c *http.Client, base, name, dir string) (string, error) {
	sums, e := get(ctx, c, base+"SHA256SUMS.txt")
	if e != nil {
		return "", e
	}
	want, e := checksum(sums, name)
	sums.Close()
	if e != nil {
		return "", e
	}
	body, e := get(ctx, c, base+name)
	if e != nil {
		return "", e
	}
	defer body.Close()
	f, e := os.CreateTemp(dir, ".tg-update-*")
	if e != nil {
		return "", e
	}
	path := f.Name()
	ok := false
	defer func() {
		f.Close()
		if !ok {
			os.Remove(path)
		}
	}()
	hash := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, hash), io.LimitReader(body, maxAsset+1))
	if e != nil {
		return "", e
	}
	if n == 0 || n > maxAsset || hex.EncodeToString(hash.Sum(nil)) != want {
		return "", fmt.Errorf("asset SHA256 mismatch or invalid size")
	}
	if e = f.Sync(); e != nil {
		return "", e
	}
	if e = f.Close(); e != nil {
		return "", e
	}
	ok = true
	return path, nil
}
