package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// A separate temporary watchdog does not lock the installed executable during updates.
func supervise() bool {
	if len(os.Args) > 1 && os.Args[1] == "--tg-worker" {
		os.Args = append(os.Args[:1], os.Args[2:]...)
		return false
	}
	if len(os.Args) > 2 && os.Args[1] == "--tg-watchdog" {
		target := os.Args[2]
		if !filepath.IsAbs(target) {
			return true
		}
		sum := sha256.Sum256([]byte(strings.ToLower(target)))
		name := str(fmt.Sprintf("Local\\TGTunnel-%x", sum[:16]))
		h, _, e := kernel.NewProc("CreateMutexW").Call(0, 0, ptr(name))
		if h == 0 {
			return true
		}
		defer func() {
			if h != 0 {
				call(kernel, "CloseHandle", h)
			}
		}()
		if e == syscall.Errno(183) {
			call(kernel, "CloseHandle", h)
			h = 0
			for i := 0; i < 40; i++ {
				time.Sleep(250 * time.Millisecond)
				hh, _, err := kernel.NewProc("CreateMutexW").Call(0, 0, ptr(name))
				if hh != 0 && err != syscall.Errno(183) {
					h = hh
					break
				}
				if hh != 0 {
					call(kernel, "CloseHandle", hh)
				}
			}
			if h == 0 {
				return true
			}
		}
		var failures []time.Time
		for {
			cmd := exec.Command(target, append([]string{"--tg-worker"}, os.Args[3:]...)...)
			// GUI worker needs its initial ShowWindow; do not pass SW_HIDE.
			if len(failures) > 0 {
				cmd.Env = append(os.Environ(), "TG_TUNNEL_RECOVERY=1")
			}
			started := time.Now()
			err := cmd.Run()
			if err == nil {
				return true
			}
			now := time.Now()
			if now.Sub(started) > 5*time.Minute {
				failures = nil
			}
			failures = append(failures, now)
			if dir, e := os.UserConfigDir(); e == nil {
				dir = filepath.Join(dir, "tg-tunnel")
				os.MkdirAll(dir, 0700)
				if f, e := os.OpenFile(filepath.Join(dir, "crashes.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); e == nil {
					fmt.Fprintf(f, "%s %v\n", now.Format(time.RFC3339), err)
					f.Close()
				}
			}
			if len(failures) >= 3 {
				return true
			}
			time.Sleep(time.Duration(len(failures)) * 2 * time.Second)
		}
	}
	target, e := os.Executable()
	if e != nil {
		return false
	}
	dir, e := os.MkdirTemp("", "tg-watchdog-")
	if e != nil {
		return false
	}
	helper := filepath.Join(dir, "watchdog.exe")
	src, e := os.Open(target)
	if e != nil {
		os.RemoveAll(dir)
		return false
	}
	dst, e := os.OpenFile(helper, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if e != nil {
		src.Close()
		os.RemoveAll(dir)
		return false
	}
	_, e = io.Copy(dst, src)
	src.Close()
	ce := dst.Close()
	if e != nil || ce != nil {
		os.RemoveAll(dir)
		return false
	}
	cmd := exec.Command(helper, append([]string{"--tg-watchdog", target}, os.Args[1:]...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if e = cmd.Start(); e != nil {
		os.RemoveAll(dir)
		return false
	}
	cmd.Process.Release()
	return true
}
