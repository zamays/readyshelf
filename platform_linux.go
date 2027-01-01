package main

import (
	"os"
	"syscall"
)

// drives lists the extra drives now mounted.
func drives() []string {
	mounts, _ := os.ReadFile("/proc/self/mounts")
	return mountedDrives(string(mounts))
}

func isFAT32(dir string) bool {
	var st syscall.Statfs_t
	const msdos = 0x4d44
	return syscall.Statfs(dir, &st) == nil && int64(st.Type) == msdos
}

// showError is not needed where there is a terminal or a log.
func showError(error) {}

// runApart is only needed on a Mac.
func runApart() bool { return false }
