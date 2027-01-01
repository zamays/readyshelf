package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeTray stands in for the icon.
type fakeTray struct {
	picked func(string)
	menus  chan []menuItem
	asked  chan string
	closed bool
	lost   chan struct{}
}

func (f *fakeTray) show(m []menuItem)     { f.menus <- m }
func (f *fakeTray) askQuit(q, why string) { f.asked <- q + " " + why }
func (f *fakeTray) gone() <-chan struct{} { return f.lost }
func (f *fakeTray) close()                { f.closed = true }

func menuText(menu []menuItem) string {
	var lines []string
	for _, i := range menu {
		lines = append(lines, i.Action+"|"+i.Title)
	}
	return strings.Join(lines, "\n")
}

func TestTrayMenuSaysWhatIsGoingOn(t *testing.T) {
	_, a, _ := newFake(t, version1())
	must(t, a.installNames(ctx, []string{"en"}, ""))
	s := newWeb(a, 8090, 8091, false)
	s.quit = func() {}
	if got, want := menuText(s.trayMenu()), "open|Open library\n|\n|ReadyShelf is running\n|\nquit|Quit ReadyShelf"; got != want {
		t.Errorf("menu:\n%s", got)
	}

	s.uploads = 1
	wantOn(t, menuText(s.trayMenu()), "|Adding manuals")
	finish := make(chan struct{})
	s.jobs.start(ctx, a, "Downloading", func(_ context.Context, a *App) error {
		a.onProgress(42, 100)
		<-finish
		return nil
	})
	for s.jobs.snapshot().Total == 0 {
		time.Sleep(time.Millisecond)
	}
	wantOn(t, menuText(s.trayMenu()), "|Downloading: 42%")
	close(finish)
	s.jobs.wg.Wait()
	s.uploads = 0
	s.index.waiting, s.index.labels = []string{"x"}, map[string]string{"x": strings.Repeat("é", 50)}
	wantOn(t, menuText(s.trayMenu()), "|Reading for search: "+strings.Repeat("é", 40)+"…")

	s.release.newer = &release{Tag: "v9.0.0"}
	s.books = []Book{{Name: "wikipedia_en_all", Edition: "nopic", Version: "2099-01"}}
	wantOn(t, menuText(s.trayMenu()), "update|ReadyShelf 9.0.0 is available", "open|1 newer download is available")
	// This copy was not installed, so it cannot update itself.
	if got := s.updateLink(); got != releasePage+"v9.0.0" {
		t.Error("link:", got)
	}

	s.beginClosing(true)
	if got := menuText(s.trayMenu()); got != "|ReadyShelf is closing" {
		t.Errorf("while closing:\n%s", got)
	}
}

func TestQuitFromTheTray(t *testing.T) {
	_, a, _ := newFake(t)
	s := newWeb(a, 8090, 8091, false)
	quit := make(chan struct{}, 1)
	s.quit = func() { quit <- struct{}{} }
	wantNone(t, s.page(t, "/"), "Quit ReadyShelf")
	f := &fakeTray{menus: make(chan []menuItem, 100), asked: make(chan string, 1)}
	stop := s.startTray(func(picked func(string)) (trayIcon, error) { f.picked = picked; return f, nil })
	<-f.menus
	if trayPlace != "" {
		wantOn(t, s.page(t, "/"), "Quit ReadyShelf", trayPlace)
	}

	finish := make(chan struct{})
	s.jobs.start(ctx, a, "Downloading", func(context.Context, *App) error { <-finish; return nil })
	s.mu.Lock()
	s.uploads = 1
	s.mu.Unlock()
	f.picked(pickQuit)
	wantOn(t, <-f.asked, "Quit ReadyShelf?", "Downloading is still in progress", "Manuals are still being added")
	select {
	case <-quit:
		t.Fatal("quit without asking")
	default:
	}
	f.picked(pickQuitSure)
	<-quit
	if s.beginUpload() {
		t.Error("an upload began while closing")
	}
	close(finish)
	stop()
	if !f.closed {
		t.Error("the icon stayed")
	}
}

func TestQuitFromTheTrayWhenIdle(t *testing.T) {
	_, a, _ := newFake(t)
	s := newWeb(a, 8090, 8091, false)
	closed := 0
	s.quit = func() { closed++ }
	s.pick(&fakeTray{}, pickQuit) // would block if it asked
	if closed != 1 {
		t.Error("not closed")
	}
}

func TestWorksWithoutATray(t *testing.T) {
	_, a, out := newFake(t)
	s := newWeb(a, 8090, 8091, false)
	s.startTray(func(func(string)) (trayIcon, error) { return nil, nil })()
	if s.iconPlace() != "" || out.Len() > 0 {
		t.Error("speaks of an icon that is not there")
	}
	s.startTray(func(func(string)) (trayIcon, error) { return nil, errors.New("no room") })()
	wantOn(t, out.String(), "icon cannot be shown: no room")
}

func TestLostTrayIsNoticed(t *testing.T) {
	_, a, out := newFake(t)
	s := newWeb(a, 8090, 8091, false)
	f := &fakeTray{menus: make(chan []menuItem, 100), lost: make(chan struct{})}
	stop := s.startTray(func(func(string)) (trayIcon, error) { return f, nil })
	close(f.lost)
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		s.mu.Lock()
		there := s.hasIcon
		s.mu.Unlock()
		if !there {
			break
		}
		if time.Now().After(end) {
			t.Fatal("not noticed")
		}
	}
	stop() // must still work
	wantOn(t, out.String(), "icon stopped")
}

// The real icon of this system, where there is one to try.
func TestRealTrayOpensAndCloses(t *testing.T) {
	picked := make(chan string, 1)
	for range 2 {
		icon, err := newTray(func(s string) { picked <- s })
		if err != nil {
			t.Fatal(err)
		}
		if icon == nil {
			t.Skip("no icon here")
		}
		icon.show([]menuItem{{pickOpen, "Open"}})
		icon.close()
	}
	if got := slices.Collect(func(yield func(string) bool) {
		for len(picked) > 0 && yield(<-picked) {
		}
	}); len(got) > 0 {
		t.Error("picked by itself:", got)
	}
}
