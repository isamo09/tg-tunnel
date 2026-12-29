// Package selfupdate stages verified release assets and replaces the running executable.
package selfupdate

import (
	"context"
	"fmt"
	"github.com/isamo09/tg-tunnel/internal/version"
	"os"
	"path/filepath"
)

func Prepare(ctx context.Context, r version.Result, progress ...func(int64, int64)) (string, error) {
	target, e := os.Executable()
	if e != nil {
		return "", e
	}
	target, e = filepath.EvalSymlinks(target)
	if e != nil {
		return "", e
	}
	return version.Download(ctx, r, filepath.Dir(target), progress...)
}

// Apply installs a previously verified staged file. On success the caller must exit
// promptly (Windows) or is replaced by exec (Unix, when restart is true).
func Apply(staged string, restart bool) error {
	target, e := os.Executable()
	if e != nil {
		return e
	}
	target, e = filepath.EvalSymlinks(target)
	if e != nil {
		return e
	}
	if filepath.Dir(staged) != filepath.Dir(target) {
		return fmt.Errorf("invalid staged path")
	}
	return apply(target, staged, restart)
}
