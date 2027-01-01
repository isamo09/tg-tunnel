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

const maxAsset = 384 << 20

func checkAssetSize(n int64) error {
	if n > maxAsset {
		return fmt.Errorf("Обновление превышает лимит %d МиБ", maxAsset>>20)
	}
	if n <= 0 {
		return fmt.Errorf("Файл обновления пуст")
	}
	return nil
}

func downloadClient() *http.Client {
	return &http.Client{Timeout: 4 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		h := r.URL.Hostname()
		if r.URL.Scheme != "https" || len(via) > 5 || (h != "github.com" && h != "release-assets.githubusercontent.com" && h != "objects.githubusercontent.com") {
			return fmt.Errorf("unexpected download redirect")
		}
		return nil
	}}
}

type contentBody struct {
	io.ReadCloser
	length int64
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
	return &contentBody{res.Body, res.ContentLength}, nil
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
func Download(ctx context.Context, r Result, dir string, progress ...func(int64, int64)) (string, error) {
	if !r.Available {
		return "", fmt.Errorf("no applicable newer asset")
	}
	return DownloadCandidate(ctx, r, dir, progress...)
}

// DownloadCandidate is for an explicitly selected Android APK; the native
// package manager preflight must validate signer and versionCode before install.
func DownloadCandidate(ctx context.Context, r Result, dir string, progress ...func(int64, int64)) (string, error) {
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
	return download(ctx, downloadClient(), base, r.Asset, dir, progress...)
}
func download(ctx context.Context, c *http.Client, base, name, dir string, progress ...func(int64, int64)) (string, error) {
	sums, e := get(ctx, c, base+"SHA256SUMS.txt")
	if e != nil {
		return "", e
	}
	want, e := checksum(sums, name)
	sums.Close()
	if e != nil {
		return "", e
	}
	// The cache is keyed by the release's authenticated checksum, not its name.
	// Copy and rehash into a separate staged file: installers may consume that file.
	cacheDir := filepath.Join(dir, ".lannet-update-cache")
	if e := os.MkdirAll(cacheDir, 0700); e != nil {
		return "", e
	}
	cached := filepath.Join(cacheDir, want+".asset")
	if path, e := stageCached(cached, dir, want); e == nil {
		if len(progress) > 0 && progress[0] != nil {
			if info, e := os.Stat(path); e == nil {
				progress[0](info.Size(), info.Size())
			}
		}
		return path, nil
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
	total := int64(-1)
	if b, ok := body.(*contentBody); ok {
		total = b.length
		if total >= 0 {
			if err := checkAssetSize(total); err != nil {
				return "", err
			}
		}
	}
	w := io.Writer(io.MultiWriter(f, hash))
	var pw *progressWriter
	if len(progress) > 0 && progress[0] != nil {
		pw = &progressWriter{w: w, total: total, callback: progress[0]}
		w = pw
		pw.callback(0, total)
	}
	n, e := io.Copy(w, io.LimitReader(body, maxAsset+1))
	if pw != nil {
		pw.callback(n, total)
	}
	if e != nil {
		return "", e
	}
	if err := checkAssetSize(n); err != nil {
		return "", err
	}
	if total >= 0 && n != total {
		return "", fmt.Errorf("Неполная загрузка (%d из %d байт)", n, total)
	}
	if hex.EncodeToString(hash.Sum(nil)) != want {
		return "", fmt.Errorf("SHA-256 файла %s не совпадает с контрольной суммой", name)
	}
	if e = f.Sync(); e != nil {
		return "", e
	}
	if e = f.Close(); e != nil {
		return "", e
	}
	// Store only a completely verified asset. A separate stage is returned.
	if e = saveCache(path, cached); e != nil {
		return "", e
	}
	ok = true
	return path, nil
}

// Progress counts bytes transferred, not verification or installation.
type progressWriter struct {
	w        io.Writer
	total, n int64
	last     time.Time
	callback func(int64, int64)
}

func (w *progressWriter) Write(b []byte) (int, error) {
	n, e := w.w.Write(b)
	w.n += int64(n)
	if time.Since(w.last) >= 150*time.Millisecond {
		w.last = time.Now()
		w.callback(w.n, w.total)
	}
	return n, e
}
func ProgressText(n, total int64) string {
	if total > 0 {
		return fmt.Sprintf("Загрузка: %.1f / %.1f МиБ (%d%%)", float64(n)/1048576, float64(total)/1048576, n*100/total)
	}
	return fmt.Sprintf("Загрузка: %.1f МиБ", float64(n)/1048576)
}

// stageCached never trusts a cached file without checking its digest and size.
func stageCached(cached, dir, want string) (string, error) {
	src, e := os.Open(cached)
	if e != nil {
		return "", e
	}
	defer src.Close()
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
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, h), io.LimitReader(src, maxAsset+1))
	if e != nil {
		return "", e
	}
	if n == 0 || n > maxAsset || hex.EncodeToString(h.Sum(nil)) != want {
		return "", fmt.Errorf("cached asset SHA256 mismatch")
	}
	if e = f.Close(); e != nil {
		return "", e
	}
	ok = true
	return path, nil
}
func saveCache(staged, cached string) error {
	src, e := os.Open(staged)
	if e != nil {
		return e
	}
	defer src.Close()
	f, e := os.CreateTemp(filepath.Dir(cached), ".partial-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, e = io.Copy(f, src); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	// Windows cannot always rename over an existing file. Replace only a cache
	// entry with the same digest key; no installation files are affected.
	if e = os.Rename(f.Name(), cached); e != nil {
		if e = os.Remove(cached); e != nil && !os.IsNotExist(e) {
			return e
		}
		return os.Rename(f.Name(), cached)
	}
	return nil
}
