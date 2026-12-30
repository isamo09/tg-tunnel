//go:build desktop && darwin && !ios

package main

import "unsafe"

func prepareDesktopIcon() {}
func applyDesktopIcon(unsafe.Pointer) {}
