package selfupdate

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")
var user = syscall.NewLazyDLL("user32.dll")

func helperError(e error) {
	text, _ := syscall.UTF16PtrFromString(e.Error())
	title, _ := syscall.UTF16PtrFromString("TG Tunnel — update")
	user.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 0x10)
}
func apply(target, staged string, restart bool) error {
	dir, e := os.MkdirTemp("", "tg-updater-")
	if e != nil {
		return e
	}
	helper := filepath.Join(dir, "updater.exe")
	src, e := os.Open(target)
	if e != nil {
		os.RemoveAll(dir)
		return e
	}
	dst, e := os.OpenFile(helper, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0700)
	if e != nil {
		src.Close()
		os.RemoveAll(dir)
		return e
	}
	_, e = io.Copy(dst, src)
	src.Close()
	ce := dst.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		os.RemoveAll(dir)
		return e
	}
	args := []string{"--tg-apply-update", target, staged, strconv.Itoa(os.Getpid()), strconv.FormatBool(restart)}
	args = append(args, os.Args[1:]...)
	cmd := exec.Command(helper, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if e = cmd.Start(); e != nil {
		os.RemoveAll(dir)
		return e
	}
	cmd.Process.Release()
	return nil
}
func HandleHelper() bool {
	if len(os.Args) < 6 || os.Args[1] != "--tg-apply-update" {
		return false
	}
	target, stage := os.Args[2], os.Args[3]
	pid, e := strconv.Atoi(os.Args[4])
	restart, _ := strconv.ParseBool(os.Args[5])
	if e != nil || pid <= 0 || !filepath.IsAbs(target) || filepath.Dir(target) != filepath.Dir(stage) || !strings.HasPrefix(filepath.Base(stage), ".tg-update-") {
		helperError(fmt.Errorf("invalid update arguments"))
		return true
	}
	// Wait for the old process to release its executable; never kill it.
	h, _, _ := kernel.NewProc("OpenProcess").Call(0x00100000, 0, uintptr(pid))
	if h != 0 {
		r, _, _ := kernel.NewProc("WaitForSingleObject").Call(h, 30000)
		kernel.NewProc("CloseHandle").Call(h)
		if r != 0 {
			helperError(fmt.Errorf("old process did not exit"))
			return true
		}
	}
	backup := target + ".previous"
	os.Remove(backup)
	for i := 0; i < 20; i++ {
		e = os.Rename(target, backup)
		if e == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if e != nil {
		helperError(e)
		return true
	}
	if e = os.Rename(stage, target); e != nil {
		os.Rename(backup, target)
		helperError(e)
		return true
	}
	if restart {
		cmd := exec.Command(target, os.Args[6:]...)
		if e = cmd.Start(); e != nil {
			os.Remove(target)
			os.Rename(backup, target)
			helperError(e)
		} else {
			cmd.Process.Release()
		}
	}
	return true
}
