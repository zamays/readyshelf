package main

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

// runsAlone separates the new program from this one's window. It can be given a
// window of its own; otherwise its icon shows that it is running.
func runsAlone(cmd *exec.Cmd, window bool) {
	const newConsole = 0x10
	flags := uint32(createNoWindow)
	if window {
		flags = newConsole
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags}
	cmd.Stdout, cmd.Stderr = nil, nil
}

// interrupt ends a program and everything it started: Windows has no gentle
// way to ask a program in another window.
func interrupt(p *os.Process) {
	cmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(p.Pid))
	noWindow(cmd)
	cmd.Run()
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
	cmd := exec.Command("reg", "add", `HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\ReadyShelf`,
		"/v", "DisplayVersion", "/d", version, "/f")
	noWindow(cmd)
	cmd.Run()
}
