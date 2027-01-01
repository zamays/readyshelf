package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// line is an internet connection to the fake catalog that can be cut.
type line struct {
	to    http.RoundTripper
	down  atomic.Bool
	asked atomic.Int32  // requests for the list of downloads
	hold  chan struct{} // if set, requests wait until it is closed
}

func (l *line) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path == "/entries" {
		l.asked.Add(1)
	}
	if l.hold != nil {
		select {
		case <-l.hold:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	}
	if l.down.Load() {
		return nil, errors.New("no internet")
	}
	return l.to.RoundTrip(r)
}

func cutLine(a *App) *line {
	l := &line{to: a.client.Transport}
	a.client = &http.Client{Transport: l}
	return l
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("never happened: " + what)
}

func (s *web) listed() (fetched, offline bool) {
	books, _, offline := s.cached()
	return books != nil, offline
}

// watch runs the background loop until stop is called or the test ends.
func watch(t *testing.T, s *web) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { s.watchKiwix(ctx); close(done) }()
	stop = func() {
		t.Helper()
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("the loop did not stop")
		}
	}
	t.Cleanup(stop)
	return stop
}

func TestRunningReadyShelfKeepsLookingForUpdates(t *testing.T) {
	_, a, _ := newFake(t, version1())
	net := cutLine(a)
	net.down.Store(true)
	port := func() int {
		p, err := freePort()
		must(t, err)
		return p
	}
	s := newWeb(a, port(), port(), false)
	s.kiwix.retry, s.kiwix.poll = 20*time.Millisecond, 5*time.Millisecond

	ctx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- s.run(ctx, os.Args[0], func(string) {}) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			must(t, err)
		case <-time.After(10 * time.Second):
			t.Error("ReadyShelf did not stop")
		}
	}()

	eventually(t, "a second try after a failure", func() bool { return net.asked.Load() > 1 })
	net.down.Store(false)
	eventually(t, "the list arriving", func() bool {
		fetched, offline := s.listed()
		return fetched && !offline
	})

	// A day later it looks again.
	asked := net.asked.Load()
	s.mu.Lock()
	s.fetched = time.Now().Add(-releaseLife)
	s.mu.Unlock()
	eventually(t, "the daily look", func() bool { return net.asked.Load() > asked })
}

func TestBackgroundLookDoesNotRepeatItself(t *testing.T) {
	_, a, out := newFake(t, version1())
	must(t, a.installNames(ctx, []string{"en"}, ""))
	out.Reset()
	net := cutLine(a)
	net.down.Store(true)
	s := newWeb(a, 8090, 8091, false)
	s.kiwix.retry, s.kiwix.poll = time.Millisecond, time.Millisecond
	stop := watch(t, s)
	eventually(t, "several tries", func() bool { return net.asked.Load() > 3 })
	stop()
	if got := strings.Count(out.String(), offlineNote); got != 1 {
		t.Errorf("said it %d times: %s", got, out)
	}
}

func TestBackgroundLookObeysTheSetting(t *testing.T) {
	_, a, _ := newFake(t, version1())
	net := cutLine(a)
	must(t, a.saveSettings(settings{NoAutoCheck: true}))
	s := newWeb(a, 8090, 8091, false)
	s.kiwix.poll = time.Millisecond
	watch(t, s)
	time.Sleep(50 * time.Millisecond)
	if n := net.asked.Load(); n != 0 {
		t.Fatalf("%d requests although turned off", n)
	}
	// Changed by another copy of the program, so nothing wakes the loop.
	must(t, a.saveSettings(settings{}))
	eventually(t, "noticing the new setting", func() bool { return net.asked.Load() > 0 })
}

// Windows refuses to replace a file while it is being read.
func TestSettingsAreSavedWhileBeingRead(t *testing.T) {
	_, a, _ := newFake(t)
	must(t, a.saveSettings(settings{}))
	f, err := os.Open(a.path(settingsFile))
	must(t, err)
	go func() {
		time.Sleep(100 * time.Millisecond)
		f.Close()
	}()
	must(t, a.saveSettings(settings{NoAutoCheck: true}))
	if !a.loadSettings().NoAutoCheck {
		t.Error("not saved")
	}
}

func TestTurningChecksOnLooksAtOnce(t *testing.T) {
	_, a, _ := newFake(t, version1())
	net := cutLine(a)
	net.hold = make(chan struct{})
	must(t, a.saveSettings(settings{NoAutoCheck: true}))
	s := newWeb(a, 8090, 8091, false)
	s.kiwix.poll = time.Hour
	watch(t, s)
	time.Sleep(50 * time.Millisecond) // let it see that checks are off

	// The answer does not wait for Kiwix, which is not answering yet.
	s.submit(t, "/settings", url.Values{"auto": {"1"}})
	eventually(t, "asking Kiwix", func() bool { return net.asked.Load() == 1 })
	close(net.hold)
	eventually(t, "the list arriving", func() bool { fetched, _ := s.listed(); return fetched })
}

func TestCheckNowCountsWhatHomeShows(t *testing.T) {
	f, a, _ := newFake(t, version1(), water())
	must(t, a.installNames(ctx, []string{"en", waterKey}, ""))
	newer := water()
	newer.version = "2099-01"
	f.items = []item{version2(), newer}
	must(t, a.changeLibrary(func(l *Library) { // its drive is not connected
		l.Find(newer.asBook().Key()).Folder = "unplugged"
	}))
	s := newWeb(a, 8090, 8091, false)
	s.submit(t, "/later", url.Values{"item": {"wikipedia_en_all_nopic"}, "version": {"2026-12"}})

	w := send(s.handler(), "POST", here, "localhost:8090", "/check-now", "http://localhost:8090",
		url.Values{"token": {s.guard.localToken}, "auto": {"1"}})
	if !strings.Contains(w.Body.String(), "(1)") {
		t.Errorf("count: %d %s", w.Code, w.Body)
	}
	if got := strings.Count(s.page(t, "/"), "has a newer version"); got != 1 {
		t.Errorf("Home shows %d updates", got)
	}
}

func TestLeavingAPageIsNotBeingOffline(t *testing.T) {
	_, a, _ := newFake(t, version1())
	newGitHub(t, a, full("v0.5.0"))
	a.catalogURL = a.releaseURL // never reached: the caller has already left
	s := newWeb(a, 8090, 8091, false)
	left, cancel := context.WithCancel(ctx)
	cancel()

	if _, err := s.catalog(left, true); err == nil {
		t.Fatal("expected the request to be cancelled")
	}
	if _, offline := s.listed(); offline {
		t.Error("taken to be offline")
	}
	if err := s.checkRelease(left, false, 0); err == nil {
		t.Fatal("expected the check to be cancelled")
	}
	if !s.release.next.IsZero() {
		t.Error("the next automatic check was put off")
	}

	// A request that fails by itself, or takes too long, still counts.
	a.client = &http.Client{Transport: cannot{context.DeadlineExceeded}}
	if _, err := s.catalog(ctx, true); err == nil {
		t.Fatal("expected a timeout")
	}
	if _, offline := s.listed(); !offline {
		t.Error("a timeout did not count as offline")
	}
	s.checkRelease(ctx, false, 0)
	if s.release.next.IsZero() {
		t.Error("a failed check is not tried again later")
	}
}

type cannot struct{ err error }

func (c cannot) RoundTrip(*http.Request) (*http.Response, error) { return nil, c.err }

func TestShowingSkippedUpdatesWaitsForADownload(t *testing.T) {
	_, a, _ := newFake(t, version1())
	s := newWeb(a, 8090, 8091, false)
	finish := make(chan struct{})
	s.jobs.start(ctx, a, "Downloading", func(context.Context, *App) error { <-finish; return nil })
	w := send(s.handler(), "POST", here, "localhost:8090", "/unskip", "http://localhost:8090",
		url.Values{"token": {s.guard.localToken}})
	close(finish)
	s.jobs.wg.Wait()
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), busyText) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	w = send(s.handler(), "POST", here, "localhost:8090", "/unskip", "http://localhost:8090",
		url.Values{"token": {s.guard.localToken}})
	if to := w.Header().Get("Location"); to != "/settings?saved=1" {
		t.Errorf("after the download: %d %q", w.Code, to)
	}
}
