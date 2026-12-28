//go:build !windows

package selfupdate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplacePreservesBackup(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "tg-tunnel")
	stage := filepath.Join(dir, ".tg-update-test")
	if e := os.WriteFile(target, []byte("old"), 0755); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(stage, []byte("new"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := apply(target, stage, false); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(target)
	if e != nil || string(b) != "new" {
		t.Fatal(e)
	}
	b, e = os.ReadFile(target + ".previous")
	if e != nil || string(b) != "old" {
		t.Fatal(e)
	}
	info, e := os.Stat(target)
	if e != nil || info.Mode().Perm() != 0755 {
		t.Fatal("mode not preserved", e)
	}
}
