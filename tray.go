package main

// The icon that shows ReadyShelf is running: in the menu bar on a Mac, and
// beside the clock on Windows. tray_darwin.go and tray_windows.go draw it;
// what its menu says and does is decided here.

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// What can be chosen from the menu.
const (
	pickOpen     = "open"
	pickUpdate   = "update"
	pickQuit     = "quit"
	pickQuitSure = "quit-sure" // yes, although something is in progress
)

// menuItem is one line of the menu. Without an action it only says something,
// and without a title it is a dividing line.
type menuItem struct {
	Action string `json:"action,omitempty"`
	Title  string `json:"title,omitempty"`
}

// trayIcon is the icon on one system. It reports what is chosen by itself.
type trayIcon interface {
	show([]menuItem)
	// askQuit asks whether to quit all the same. Yes counts as pickQuitSure.
	askQuit(question, why string)
	// gone is closed once the icon is no longer there, for whatever reason.
	gone() <-chan struct{}
	close()
}

// trayEvery is how often the menu is brought up to date.
const trayEvery = 2 * time.Second

// startTray shows the icon, if this system has one, until stop is called. A
// ReadyShelf without its icon still works, so a problem is only noted.
func (s *web) startTray(start func(picked func(string)) (trayIcon, error)) (stop func()) {
	picks := make(chan string, 4)
	icon, err := start(func(action string) {
		select {
		case picks <- action:
		default: // someone is clicking faster than it can answer
		}
	})
	if err != nil {
		fmt.Fprintln(s.a.out, "The ReadyShelf icon cannot be shown:", err)
	}
	if icon == nil {
		return func() {}
	}
	s.setIcon(true)
	over, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		defer icon.close()
		tick := time.NewTicker(trayEvery)
		defer tick.Stop()
		var shown []menuItem
		for {
			if now := s.trayMenu(); !slices.Equal(now, shown) {
				icon.show(now)
				shown = now
			}
			select {
			case <-over:
				return
			case <-icon.gone():
				s.setIcon(false) // so that the pages stop speaking of it
				fmt.Fprintln(s.a.out, "The ReadyShelf icon stopped. Use the Close button on the pages instead.")
				return
			case action := <-picks:
				s.pick(icon, action)
			case <-tick.C:
			}
		}
	}()
	return func() { close(over); <-done }
}

// trayMenu is the menu as it should be now.
func (s *web) trayMenu() []menuItem {
	s.mu.Lock()
	closing := s.closing || s.ctx.Err() != nil
	s.mu.Unlock()
	if closing {
		return []menuItem{{Title: "ReadyShelf is closing"}}
	}
	menu := []menuItem{{pickOpen, "Open library"}, {}, {Title: s.activity()}}
	if r := s.newerFound(); r != nil {
		name, _ := releaseNotice(r)
		menu = append(menu, menuItem{pickUpdate, "ReadyShelf " + name + " is available"})
	}
	switch n := s.newerDownloads(); {
	case n == 1:
		menu = append(menu, menuItem{pickOpen, "1 newer download is available"})
	case n > 1:
		menu = append(menu, menuItem{pickOpen, fmt.Sprintf("%d newer downloads are available", n)})
	}
	return append(menu, menuItem{}, menuItem{pickQuit, "Quit ReadyShelf"})
}

// newerDownloads counts the updates that the home page would offer.
func (s *web) newerDownloads() int {
	books, _, _ := s.cached()
	if books == nil {
		return 0
	}
	l, err := s.a.LoadLibrary()
	if err != nil {
		return 0
	}
	return len(s.visibleUpdates(l, books))
}

// activity says in one line what ReadyShelf is doing.
func (s *web) activity() string {
	s.mu.Lock()
	uploads := s.uploads > 0
	s.mu.Unlock()
	job := s.jobs.snapshot()
	switch {
	case job.Running && job.Total > 0:
		return fmt.Sprintf("%s: %d%%", job.Title, min(100, 100*job.Done/job.Total))
	case job.Running:
		return job.Title
	case uploads:
		return "Adding manuals"
	}
	if x := s.indexState(); x.Now != "" {
		return "Reading for search: " + shortened(x.Now, 40)
	}
	return "ReadyShelf is running"
}

func shortened(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return strings.TrimSpace(string(r[:most])) + "…"
	}
	return s
}

func (s *web) pick(icon trayIcon, action string) {
	switch action {
	case pickOpen:
		openBrowser(s.homeURL())
	case pickUpdate:
		openBrowser(s.updateLink())
	case pickQuit, pickQuitSure:
		job, uploads, ok := s.beginClosing(action == pickQuitSure)
		if !ok {
			icon.askQuit("Quit ReadyShelf?", whyNotQuit(job, uploads))
			return
		}
		s.quit()
	}
}

// whyNotQuit says the same as web/quit.html.
func whyNotQuit(job string, uploads bool) string {
	var why []string
	if job != "" {
		why = append(why, job+" is still in progress. If you quit now, it stops. Unfinished downloads for your library keep what they have so far, and you can continue them next time.")
	}
	if uploads {
		why = append(why, "Manuals are still being added. If you quit now, you may have to add them again.")
	}
	return strings.Join(why, "\n\n")
}

func (s *web) homeURL() string { return fmt.Sprintf("http://localhost:%d/", s.port) }

// updateLink is the "Update now" page, or the download page when this copy
// does not update itself.
func (s *web) updateLink() string {
	if s.offersUpdate() {
		return s.homeURL() + "update"
	}
	if r := s.knownRelease(); r != nil {
		return r.Link
	}
	return s.homeURL()
}

func (s *web) setIcon(there bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hasIcon = there
}

// iconPlace says where the icon is, for the pages. Empty: there is none.
func (s *web) iconPlace() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hasIcon {
		return trayPlace
	}
	return ""
}
