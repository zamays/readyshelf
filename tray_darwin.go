package main

// The menu bar icon is a small program of its own, packaging/menubar.m, kept
// inside the app. It is told what to show, one line of JSON at a time, and
// answers with what was chosen. It ends when ReadyShelf does, however that
// happens, because its input then ends.

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

const (
	trayPlace  = "in the menu bar at the top of the screen"
	trayHelper = "../Helpers/ReadyShelfMenu.app/Contents/MacOS/ReadyShelfMenu"
)

type macTray struct {
	in     io.WriteCloser
	lines  *json.Encoder
	cmd    *exec.Cmd
	exited chan struct{}
}

// newTray shows no icon for a program that is not in the Mac app.
func newTray(picked func(string)) (trayIcon, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	helper := filepath.Join(filepath.Dir(exe), trayHelper)
	if _, err := os.Stat(helper); err != nil {
		return nil, nil
	}
	return startHelper(helper, picked)
}

func startHelper(helper string, picked func(string)) (trayIcon, error) {
	cmd := exec.Command(helper)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // Ctrl+C is for ReadyShelf
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	t := &macTray{in, json.NewEncoder(in), cmd, make(chan struct{})}
	go func() {
		defer close(t.exited)
		for s := bufio.NewScanner(out); s.Scan(); {
			picked(s.Text())
		}
		cmd.Wait()
	}()
	return t, nil
}

// What cannot be told to the helper does not matter: it has then ended, which
// gone reports.
func (t *macTray) show(menu []menuItem) {
	t.lines.Encode(map[string]any{"menu": menu})
}

func (t *macTray) askQuit(question, why string) {
	t.lines.Encode(map[string]any{"ask": map[string]string{"question": question, "why": why}})
}

func (t *macTray) gone() <-chan struct{} { return t.exited }

func (t *macTray) close() {
	t.in.Close()
	select {
	case <-t.exited:
	case <-time.After(2 * time.Second):
		t.cmd.Process.Kill()
		<-t.exited
	}
}
