//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// runsAlone lets the new program carry on when this one ends.
func runsAlone(cmd *exec.Cmd, _ bool) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// interrupt asks a program to close, so that it stops its reader too.
func interrupt(p *os.Process) { p.Signal(os.Interrupt) }

func runSetup(string, string) error { return errors.New("the setup program is only for Windows") }

func setWindowsVersion(string) {}
