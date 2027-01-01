package main

// The "Update now" button. Only the computer running ReadyShelf can use it,
// and only once it has been turned on in Settings.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

const (
	updateTitle = "Updating ReadyShelf"
	// restartPause gives the progress page time to learn of the restart.
	restartPause = 2 * time.Second
)

func (s *web) newerFound() *release {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.release.newer
}

func (s *web) pendingRestart() *pendingUpdate {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pending
}

// cannotUpdate says why the button cannot work for release r (nil: at all).
func (s *web) cannotUpdate(r *release) error {
	in, _, err := s.a.canUpdate(r)
	if err == nil && in.kind != linuxDeb && s.quit == nil {
		err = errors.New("ReadyShelf was started as a service or with --no-browser, so it cannot restart itself")
	}
	return err
}

// offersButton is whether this request should see "Update now".
func (s *web) offersButton(r *http.Request) bool { return local(r) && s.offersUpdate() }

func (s *web) offersUpdate() bool {
	newer := s.newerFound()
	return newer != nil && s.a.loadSettings().UpdateButton && s.cannotUpdate(newer) == nil
}

// updateSettings fills in the parts of Settings that only this computer sees.
func (s *web) updateSettings(r *http.Request, d *settingsData) {
	d.UpdateButton = s.a.loadSettings().UpdateButton
	if !s.a.checksReleases() {
		return
	}
	if err := s.cannotUpdate(nil); err != nil {
		d.CannotUpdate = err.Error()
	}
	if d.Release != nil {
		d.Release.Button = s.offersButton(r)
	}
	if in, err := s.a.thisInstallation(); err == nil && s.quit != nil {
		d.GoBack = s.a.previousVersion(in)
	}
}

func (s *web) beginUpload() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.updating || s.closing {
		return false
	}
	s.uploads++
	return true
}

func (s *web) endUpload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.uploads--
}

type updatePage struct {
	Name, Version string
	Back, Package bool // going back; a .deb, which is only downloaded

	release *release // the one asked about, unless going back
}

// updateQuestion is the page that asks before anything happens. It reports
// false, having answered, if there is nothing that can be done.
func (s *web) updateQuestion(w http.ResponseWriter, r *http.Request, back bool) (updatePage, bool) {
	p := updatePage{Back: back}
	refuse := func(why string) (updatePage, bool) {
		s.messageWith(w, r, http.StatusConflict, "Not possible", why, "/settings", "Open Settings")
		return p, false
	}
	if !local(r) {
		s.message(w, r, http.StatusForbidden, "Not allowed", "Update ReadyShelf on the computer that runs it.")
		return p, false
	}
	if back {
		in, err := s.a.thisInstallation()
		if err == nil {
			p.Version = s.a.previousVersion(in)
		}
		if p.Version == "" || s.quit == nil {
			return refuse("There is no previous version to go back to.")
		}
		p.Name = p.Version
		return p, true
	}
	newer := s.newerFound()
	if !s.a.loadSettings().UpdateButton || newer == nil {
		return refuse("Turn on the button in Settings, then press Check now.")
	}
	if err := s.cannotUpdate(newer); err != nil {
		return refuse("ReadyShelf cannot update itself here: " + err.Error() + ".")
	}
	in, _ := s.a.thisInstallation()
	p.release = newer
	p.Name, _ = releaseNotice(newer)
	p.Version, p.Package = plainVersion(newer.Tag), in.kind == linuxDeb
	return p, true
}

func (s *web) updateRoutes(mux *http.ServeMux) {
	for path, back := range map[string]bool{"/update": false, "/update/back": true} {
		mux.HandleFunc("GET "+path, s.managed(func(w http.ResponseWriter, r *http.Request) {
			if p, ok := s.updateQuestion(w, r, back); ok {
				s.render(w, r, 200, "update", "Update ReadyShelf", p)
			}
		}))
		s.change(mux, path, func(w http.ResponseWriter, r *http.Request) {
			p, ok := s.updateQuestion(w, r, back)
			if !ok {
				return
			}
			// The page that was agreed to named a version.
			if r.PostFormValue("version") != p.Version {
				http.Redirect(w, r, path, http.StatusSeeOther)
				return
			}
			s.startUpdate(w, r, p)
		})
	}
}

// startUpdate runs the update as the one job there can be, holding the lock on
// the library so that no other command downloads meanwhile.
func (s *web) startUpdate(w http.ResponseWriter, r *http.Request, p updatePage) {
	busy := func(why string) { s.message(w, r, http.StatusConflict, "Busy", why) }
	s.mu.Lock()
	free := !s.updating && s.uploads == 0
	if free {
		s.updating = true
	}
	s.mu.Unlock()
	if !free {
		busy("Files are still being added. Try again when they are in.")
		return
	}
	done := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.updating = false
	}
	lock, err := s.a.lockLibrary()
	if err != nil {
		done()
		busy("A download or check is still running. Wait for it to finish.")
		return
	}
	title := updateTitle
	if p.Back {
		title = "Going back to version " + p.Version
	}
	started := s.jobs.start(s.ctx, s.a, title, func(ctx context.Context, a *App) error {
		restart := false
		defer func() {
			if !restart {
				lock.Close()
				done()
			}
		}()
		s.jobs.set(func(j *jobs) { j.stopNote = "Stopped. Nothing was changed." })
		in, err := a.thisInstallation()
		if err != nil {
			return err
		}
		next := &pendingUpdate{staged: stagedUpdate{in: in, version: p.Version}, back: p.Back, lock: lock}
		if !p.Back {
			fmt.Fprintf(a.out, "Downloading ReadyShelf %s and checking that it is genuine\n", p.Version)
			if in.kind == linuxDeb {
				commands, err := a.fetchPackage(ctx, p.release)
				if err == nil {
					s.jobs.set(func(j *jobs) { j.status.Commands = commands })
				}
				return err
			}
			if next.staged, err = a.prepare(ctx, p.release); err != nil {
				return err
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		files, _ := a.installedFiles()
		s.mu.Lock()
		next.needReader = s.readerError == "" && len(files) > 0
		s.pending = next
		s.mu.Unlock()
		restart = true
		fmt.Fprintln(a.out, "Restarting ReadyShelf")
		s.jobs.set(func(j *jobs) { j.status.Restarting = true })
		select {
		case <-ctx.Done():
		case <-time.After(restartPause):
		}
		s.quit()
		return nil
	})
	if !started {
		lock.Close()
		done()
		busy(s.busyReason(busyText))
		return
	}
	http.Redirect(w, r, "/status", http.StatusSeeOther)
}
