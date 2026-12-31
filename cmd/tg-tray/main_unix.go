//go:build desktop && (linux || darwin)

package main

import (
	"github.com/isamo09/tg-tunnel/internal/desktop"
	"github.com/isamo09/tg-tunnel/internal/selfupdate"
	"github.com/webview/webview_go"
	"log"
	"runtime"
)

func main() {
	if selfupdate.HandleHelper() {
		return
	}
	runtime.LockOSThread()
	prepareDesktopIcon()
	w := webview.New(false)
	if w == nil || w.Window() == nil {
		log.Fatal("native WebView unavailable")
	}
	defer w.Destroy()
	applyDesktopIcon(w.Window())
	a, e := desktop.New(desktopHide(w), func() { w.Terminate() })
	if e != nil {
		log.Fatal(e)
	}
	defer a.Close()
	w.SetTitle("lanNet")
	width, height := a.WindowSize()
	w.SetSize(width, height, webview.HintNone)
	w.SetSize(350, 480, webview.HintMin)
	w.Navigate(a.Panel.URL)
	if desktop.StartMinimized(){desktopHide(w)()}
	a.StartChecks()
	w.Run()
}
