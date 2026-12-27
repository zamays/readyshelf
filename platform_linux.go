package main

import "syscall"

func isFAT32(dir string) bool {
	var st syscall.Statfs_t
	const msdos = 0x4d44
	return syscall.Statfs(dir, &st) == nil && int64(st.Type) == msdos
}
