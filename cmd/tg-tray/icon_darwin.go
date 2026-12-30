//go:build desktop && darwin && !ios

package main

import (
 "unsafe"
 "github.com/webview/webview_go"
)
func prepareDesktopIcon() {}
func applyDesktopIcon(unsafe.Pointer) {}
func desktopHide(webview.WebView) func() {return nil}
