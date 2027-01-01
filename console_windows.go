package main

// Windows gives a program like this one a black window for its messages. That
// suits commands. ReadyShelf opened with a double-click shows an icon instead.
//
// From Windows 11 24H2, packaging/readyshelf.manifest keeps the window from
// appearing at all. Before that, it shows for a moment and is then let go.

import (
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

var (
	allocConsole            = kernel32.NewProc("AllocConsole")
	allocConsoleWithOptions = kernel32.NewProc("AllocConsoleWithOptions")
	freeConsole             = kernel32.NewProc("FreeConsole")
	getConsoleProcessList   = kernel32.NewProc("GetConsoleProcessList")
)

const createNoWindow = 0x08000000

// windowless is set once ReadyShelf has no window for messages.
var windowless bool

// consoleUsers is how many programs share this one's window; 0 is no window.
func consoleUsers() int {
	var ids [2]uint32
	n, _, _ := getConsoleProcessList.Call(uintptr(unsafe.Pointer(&ids[0])), uintptr(len(ids)))
	return int(n)
}

// dropConsole lets go of the window if it was made for ReadyShelf alone. In a
// terminal the shell uses it too, and it stays.
func dropConsole() {
	users := consoleUsers()
	if users > 1 {
		return
	}
	// Messages sent to a file still go there.
	lost := func(f *os.File) bool {
		var mode uint32
		kind, err := syscall.GetFileType(syscall.Handle(f.Fd()))
		return err != nil || kind == syscall.FILE_TYPE_UNKNOWN || syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode) == nil
	}
	in, out, errs := lost(os.Stdin), lost(os.Stdout), lost(os.Stderr)
	if users == 1 {
		freeConsole.Call()
	}
	windowless = true
	nowhere, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return
	}
	if in {
		os.Stdin = nowhere
	}
	if out {
		os.Stdout = nowhere
	}
	if errs {
		os.Stderr = nowhere
	}
}

// needConsole makes the window that the manifest held back, when a command is
// run from a shortcut. Programs that keep the output themselves get none.
func needConsole() {
	if allocConsoleWithOptions.Find() != nil || consoleUsers() > 0 {
		return // an older Windows, which holds nothing back, or there is one
	}
	if kind, err := syscall.GetFileType(syscall.Handle(os.Stdout.Fd())); err == nil && kind != syscall.FILE_TYPE_UNKNOWN {
		return
	}
	if ok, _, _ := allocConsole.Call(); ok == 0 {
		return
	}
	if f, err := os.OpenFile("CONIN$", os.O_RDWR, 0); err == nil {
		os.Stdin = f
	}
	if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		os.Stdout, os.Stderr = f, f
	}
}

// noWindow keeps a program that ReadyShelf runs from opening a black window of
// its own, which Windows does when there is none to share.
func noWindow(cmd *exec.Cmd) {
	if !windowless {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}

// showError puts up a message box when there is no window to say it in.
func showError(err error) {
	if windowless {
		messageBox(0, "ReadyShelf could not start", err.Error(), mbIconError)
	}
}
