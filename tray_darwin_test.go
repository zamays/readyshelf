package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A script stands in for the menu bar program: it notes what it is told and
// chooses Quit each time.
func TestHelperIsToldAndAnswers(t *testing.T) {
	dir := t.TempDir()
	helper, log := filepath.Join(dir, "helper"), filepath.Join(dir, "log")
	must(t, os.WriteFile(helper, []byte("#!/bin/sh\nwhile read -r line; do echo \"$line\" >>\""+log+"\"; echo quit; done\necho ended >>\""+log+"\"\n"), 0o755))
	picked := make(chan string, 2)
	icon, err := startHelper(helper, func(s string) { picked <- s })
	must(t, err)
	icon.show([]menuItem{{pickOpen, "Open library"}, {}, {Title: "Running"}})
	icon.askQuit("Quit?", "Busy & so on")
	for range 2 {
		select {
		case got := <-picked:
			if got != pickQuit {
				t.Errorf("picked %q", got)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no answer")
		}
	}
	select {
	case <-icon.gone():
		t.Error("gone while running")
	default:
	}
	icon.close()
	<-icon.gone()
	told, err := os.ReadFile(log)
	must(t, err)
	wantOn(t, string(told), `{"menu":[{"action":"open","title":"Open library"},{},{"title":"Running"}]}`, `"question":"Quit?"`, "ended")
}
