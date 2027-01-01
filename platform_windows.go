package main

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	getDiskFreeSpaceEx = kernel32.NewProc("GetDiskFreeSpaceExW")
	lockFileEx         = kernel32.NewProc("LockFileEx")
	getVolumePathName  = kernel32.NewProc("GetVolumePathNameW")
	getVolumeInfo      = kernel32.NewProc("GetVolumeInformationW")
	getLogicalDrives   = kernel32.NewProc("GetLogicalDrives")
	getDriveType       = kernel32.NewProc("GetDriveTypeW")
)

// drives lists the drives plugged in, besides the one the system is on.
func drives() []string {
	const removable, fixed = 2, 3
	mask, _, _ := getLogicalDrives.Call()
	system := strings.ToUpper(os.Getenv("SystemDrive"))
	var out []string
	for i := range 26 {
		if mask&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, err := syscall.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		kind, _, _ := getDriveType.Call(uintptr(unsafe.Pointer(p)))
		if (kind == removable || kind == fixed) && root[:2] != system {
			out = append(out, root)
		}
	}
	return out
}

// writable cannot be told on Windows without trying; checkFolder tries.
func writable(string) bool { return true }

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

// runApart is only needed on a Mac.
func runApart() bool { return false }

// startLow starts a program that gives way to the others, without a window.
func startLow(cmd *exec.Cmd) error {
	const belowNormal = 0x4000
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: belowNormal}
	noWindow(cmd)
	return cmd.Start()
}
