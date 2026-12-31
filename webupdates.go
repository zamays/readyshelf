package main

// The Settings page, and keeping the web pages informed of newer releases.

import (
	"context"
	"net/http"
	"time"
)

const (
	releaseLife  = 24 * time.Hour // between checks by a ReadyShelf left running
	releaseRetry = time.Hour      // after a check that failed
	releaseWait  = 1500 * time.Millisecond
)

type releaseState struct {
	newer    *release
	next     time.Time     // when to look again
	checking chan struct{} // closed when the check under way ends
	asked    int           // counts changes of preference, to drop stale answers
}

// lookForRelease asks GitHub in the background if it is time to, and returns a
// channel closed when the answer is in. It returns nil if there is nothing to
// wait for.
func (s *web) lookForRelease() <-chan struct{} {
	prefs := s.a.loadSettings()
	s.mu.Lock()
	defer s.mu.Unlock()
	if prefs.NoAutoCheck || !s.a.checksReleases() || s.ctx.Err() != nil {
		return nil
	}
	if s.release.checking != nil {
		return s.release.checking
	}
	if time.Now().Before(s.release.next) {
		return nil
	}
	done, asked := make(chan struct{}), s.release.asked
	s.release.checking = done
	go func() {
		defer close(done)
		s.checkRelease(s.ctx, prefs.Prereleases, asked)
	}()
	return done
}

func (s *web) checkRelease(ctx context.Context, prereleases bool, asked int) error {
	r, err := s.a.newerRelease(ctx, prereleases)
	s.mu.Lock()
	defer s.mu.Unlock()
	if asked != s.release.asked {
		return err
	}
	s.release.checking = nil
	if err != nil { // keep what is already known
		if ctx.Err() == nil { // not merely a caller who left
			s.release.next = time.Now().Add(releaseRetry)
		}
		return err
	}
	s.release.newer, s.release.next = r, time.Now().Add(releaseLife)
	return nil
}

// forgetRelease drops what was learned, for when the preference changes.
func (s *web) forgetRelease() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.release = releaseState{asked: s.release.asked + 1}
}

type releaseLink struct {
	Name, Link string
	Button     bool // offer "Update now" on this request
}

// knownRelease is the newer release found so far, or nil.
func (s *web) knownRelease() *releaseLink {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.release.newer == nil {
		return nil
	}
	name, link := releaseNotice(s.release.newer)
	return &releaseLink{Name: name, Link: link}
}

type settingsData struct {
	Choices        []displayChoice // under Display; the rest is for managers
	DisplaySaved   bool
	DisplayRefused bool // the browser does not keep cookies

	AutoCheck, Prereleases bool
	Skipped                []string // names of downloads with a skipped update
	Index                  indexState
	Saved                  bool

	Checked      bool // this is the answer to "Check now"
	TestBuild    bool
	Release      *releaseLink
	ReleaseError bool
	CatalogError bool
	Updates      int // downloads with a newer version

	// About updating ReadyShelf itself, on the computer running it only.
	UpdateButton bool
	CannotUpdate string // why the button cannot work here
	GoBack       string // the version that was here before
}

func (s *web) settingsData() (settingsData, error) {
	prefs := s.a.loadSettings()
	d := settingsData{Choices: displayChoices, AutoCheck: !prefs.NoAutoCheck, Prereleases: prefs.Prereleases, TestBuild: !s.a.checksReleases()}
	l, err := s.a.LoadLibrary()
	if err != nil {
		return d, err
	}
	for _, b := range l.Books {
		if b.Skipped != "" && b.Skipped > b.Version {
			d.Skipped = append(d.Skipped, s.installedLabel(b))
		}
	}
	d.Index = s.indexState()
	return d, nil
}

func (s *web) settingsPage(w http.ResponseWriter, r *http.Request, d settingsData, err error) {
	if err != nil {
		s.message(w, r, 500, "Problem", err.Error())
		return
	}
	if _, ok := s.guard.manager(r); ok && local(r) {
		s.updateSettings(r, &d)
	}
	s.render(w, r, 200, "settings", "Settings", d)
}

func (s *web) settingsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /settings", func(w http.ResponseWriter, r *http.Request) {
		d, err := settingsData{Choices: displayChoices}, error(nil)
		if _, ok := s.guard.manager(r); ok {
			d, err = s.settingsData()
			d.Saved = r.URL.Query().Has("saved")
		}
		if r.URL.Query().Has("display") {
			_, d.DisplaySaved = readDisplay(r)
			d.DisplayRefused = !d.DisplaySaved
		}
		s.settingsPage(w, r, d, err)
	})
	mux.HandleFunc("POST /display", s.saveDisplay)
	s.change(mux, "/settings", func(w http.ResponseWriter, r *http.Request) {
		if err := s.saveChoices(r); err != nil {
			s.message(w, r, 500, "Problem", err.Error())
			return
		}
		s.lookForRelease()
		http.Redirect(w, r, "/settings?saved=1", http.StatusSeeOther)
	})
	s.change(mux, "/unskip", func(w http.ResponseWriter, r *http.Request) {
		if s.jobs.snapshot().Running {
			s.message(w, r, http.StatusConflict, "Busy", busyText)
			return
		}
		err := s.a.changeLibrary(func(l *Library) {
			for i := range l.Books {
				l.Books[i].Skipped = ""
			}
		})
		if err != nil {
			s.message(w, r, 500, "Problem", err.Error())
			return
		}
		http.Redirect(w, r, "/settings?saved=1", http.StatusSeeOther)
	})
	s.change(mux, "/check-now", s.checkNow)
	s.change(mux, "/index/stop", func(w http.ResponseWriter, r *http.Request) { s.chooseIndex(w, r, true) })
	s.change(mux, "/index/start", func(w http.ResponseWriter, r *http.Request) { s.chooseIndex(w, r, false) })
	s.change(mux, "/index/rebuild", func(w http.ResponseWriter, r *http.Request) {
		s.rebuildIndex()
		s.chooseIndex(w, r, false)
	})
}

// saveChoices saves what is ticked on the Settings page.
func (s *web) saveChoices(r *http.Request) error {
	old := s.a.loadSettings()
	prefs := old // keeps what other forms change
	prefs.NoAutoCheck, prefs.Prereleases = r.PostFormValue("auto") == "", r.PostFormValue("prereleases") != ""
	if local(r) { // other devices cannot see this box, so must not clear it
		prefs.UpdateButton = r.PostFormValue("updatebutton") != ""
	}
	if err := s.a.saveSettings(prefs); err != nil {
		return err
	}
	// What was found earlier no longer applies.
	if prefs.Prereleases != old.Prereleases || prefs.NoAutoCheck && !old.NoAutoCheck {
		s.forgetRelease()
	}
	if old.NoAutoCheck && !prefs.NoAutoCheck {
		s.wakeKiwix()
	}
	return nil
}

// checkNow saves the ticks, so none is lost, then looks for everything at once,
// whatever the automatic setting says. Being asked, it also brings back the
// updates answered "not now".
func (s *web) checkNow(w http.ResponseWriter, r *http.Request) {
	if err := s.saveChoices(r); err != nil {
		s.message(w, r, 500, "Problem", err.Error())
		return
	}
	s.mu.Lock()
	s.release.asked++ // this answer replaces any check under way
	s.release.checking = nil
	asked := s.release.asked
	s.fetched = time.Time{} // and do not reuse an older list of downloads
	clear(s.dismissed)
	s.mu.Unlock()
	releaseErr := s.checkRelease(r.Context(), s.a.loadSettings().Prereleases, asked)
	books, catalogErr := s.catalog(r.Context(), true)

	d, err := s.settingsData()
	d.Checked, d.ReleaseError, d.CatalogError = true, releaseErr != nil, catalogErr != nil
	if releaseErr == nil {
		d.Release = s.knownRelease()
	}
	if l, lerr := s.a.LoadLibrary(); lerr == nil && catalogErr == nil {
		d.Updates = len(s.visibleUpdates(l, books))
	}
	s.settingsPage(w, r, d, err)
}
