//go:build linux || darwin

package main

import (
	"os"
	"os/exec"
	"syscall"
)

func freeSpace(dir string) (int64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, false
	}
	return int64(st.Bavail) * int64(st.Bsize), true
}

// writable reports whether files can be made in dir, without making one.
func writable(dir string) bool {
	const write = 2
	return syscall.Access(dir, write) == nil
}

func lockFile(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}

// Only Windows gives programs a window for their messages.
func dropConsole()       {}
func needConsole()       {}
func noWindow(*exec.Cmd) {}

// startLow starts a program that gives way to the others.
func startLow(cmd *exec.Cmd) error {
	err := cmd.Start()
	if err == nil {
		syscall.Setpriority(syscall.PRIO_PROCESS, cmd.Process.Pid, 10)
	}
	return err
}
