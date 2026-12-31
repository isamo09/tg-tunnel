//go:build desktop && darwin && !ios

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
static void minimizeWindow(void *window) {
  [(NSWindow *)window miniaturize:nil];
}
*/
import "C"
import (
 "unsafe"
 "github.com/webview/webview_go"
)
func prepareDesktopIcon() {}
func applyDesktopIcon(unsafe.Pointer) {}
func desktopHide(w webview.WebView) func() {return func(){w.Dispatch(func(){C.minimizeWindow(w.Window())})}}
