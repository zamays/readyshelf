package main

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	getDiskFreeSpaceEx = kernel32.NewProc("GetDiskFreeSpaceExW")
	lockFileEx         = kernel32.NewProc("LockFileEx")
	getVolumePathName  = kernel32.NewProc("GetVolumePathNameW")
	getVolumeInfo      = kernel32.NewProc("GetVolumeInformationW")
)

func freeSpace(dir string) (int64, bool) {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0, false
	}
	var free uint64
	ok, _, _ := getDiskFreeSpaceEx.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&free)), 0, 0)
	return int64(free), ok != 0
}

func lockFile(f *os.File) error {
	const exclusive, failImmediately = 2, 1
	var o syscall.Overlapped
	ok, _, err := lockFileEx.Call(f.Fd(), exclusive|failImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&o)))
	if ok == 0 {
		return err
	}
	return nil
}

func isFAT32(dir string) bool {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return false
	}
	root := make([]uint16, 261)
	if ok, _, _ := getVolumePathName.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&root[0])), uintptr(len(root))); ok == 0 {
		return false
	}
	fs := make([]uint16, 32)
	ok, _, _ := getVolumeInfo.Call(uintptr(unsafe.Pointer(&root[0])), 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&fs[0])), uintptr(len(fs)))
	return ok != 0 && syscall.UTF16ToString(fs) == "FAT32"
}
