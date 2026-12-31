package main

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

// runsAlone gives the new program its own window, as a double-click would.
func runsAlone(cmd *exec.Cmd) {
	const newConsole = 0x10
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: newConsole}
	cmd.Stdout, cmd.Stderr = nil, nil // its window shows them
}

// interrupt ends a program and everything it started: Windows has no gentle
// way to ask a program in another window.
func interrupt(p *os.Process) {
	exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(p.Pid)).Run()
}

// runSetup installs quietly into dir. NSIS wants /D last and without quotes,
// even when the folder has spaces.
func runSetup(installer, dir string) error {
	cmd := exec.Command(installer)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + installer + `" /S /UPDATE /D=` + dir}
	return cmd.Run()
}

// setWindowsVersion corrects the version shown in Settings, Apps.
func setWindowsVersion(version string) {
	exec.Command("reg", "add", `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\ReadyShelf`,
		"/v", "DisplayVersion", "/d", version, "/f").Run()
}
