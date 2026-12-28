//go:build !windows

package selfupdate

import (
	"os"
	"syscall"
)

func HandleHelper() bool { return false }
func apply(target, staged string, restart bool) error {
	info, e := os.Stat(target)
	if e != nil {
		return e
	}
	if e = os.Chmod(staged, info.Mode().Perm()); e != nil {
		return e
	}
	backup := target + ".previous"
	if e = os.Remove(backup); e != nil && !os.IsNotExist(e) {
		return e
	}
	if e = os.Link(target, backup); e != nil {
		return e
	}
	if e = os.Rename(staged, target); e != nil {
		return e
	}
	if restart {
		if e = syscall.Exec(target, append([]string{target}, os.Args[1:]...), os.Environ()); e != nil {
			os.Rename(backup, target)
			return e
		}
	}
	return nil
}
