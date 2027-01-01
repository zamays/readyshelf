package main

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// drives lists the drives plugged in, besides the one the system is on.
func drives() []string {
	entries, _ := os.ReadDir("/Volumes")
	var out []string
	for _, e := range entries {
		// The system drive appears here as a link, so it is not a directory.
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, "/Volumes/"+e.Name())
		}
	}
	return out
}

func isFAT32(dir string) bool {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return false
	}
	var name []byte
	for _, c := range st.Fstypename {
		if c == 0 {
			break
		}
		name = append(name, byte(c))
	}
	return string(name) == "msdos"
}

// showError puts up a message box for the Mac app, which has no terminal.
func showError(err error) {
	if !inMacApp() {
		return
	}
	// The message is passed as an argument, never as part of the script.
	exec.Command("osascript", "-e", "on run argv",
		"-e", `display alert "ReadyShelf could not start" message (item 1 of argv)`,
		"-e", "end run", err.Error()).Run()
}

// runApart starts ReadyShelf again as a separate program when Finder opened the
// app, and reports whether it did. macOS will not start an app that is still
// running, so this one must end for the app to open the page again next time.
func runApart() bool {
	const mark = "READYSHELF_APART"
	if !inMacApp() || os.Getppid() != 1 || os.Getenv(mark) != "" {
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Env = append(os.Environ(), mark+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // or macOS ends it too
	return cmd.Start() == nil
}
