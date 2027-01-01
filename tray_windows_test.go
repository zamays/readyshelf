package main

import (
	"testing"
	"unsafe"
)

// Windows refuses these if they are not the size it expects.
func TestWindowsStructures(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("sizes are for 64 bits")
	}
	if got := unsafe.Sizeof(notifyIcon{}); got != 976 {
		t.Error("NOTIFYICONDATAW:", got)
	}
	if got := unsafe.Sizeof(windowClass{}); got != 80 {
		t.Error("WNDCLASSEXW:", got)
	}
	if got := unsafe.Sizeof(windowMessage{}); got != 48 {
		t.Error("MSG:", got)
	}
}
