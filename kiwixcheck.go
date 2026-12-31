package main

// Looking for newer downloads while ReadyShelf runs, and which of them are
// offered.

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"time"
)

// kiwixSchedule says when to ask Kiwix for its list again. The waits are zero
// for the usual ones; tests make them short.
type kiwixSchedule struct {
	failed      time.Time     // when Kiwix last could not be reached; guarded by web.mu
	wake        chan struct{} // asks for a look now; made by kiwixWake
	retry, poll time.Duration
}

func (s *web) kiwixWake() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kiwix.wake == nil {
		s.kiwix.wake = make(chan struct{}, 1)
	}
	return s.kiwix.wake
}

// wakeKiwix has the background loop look now, without waiting for it.
func (s *web) wakeKiwix() {
	select {
	case s.kiwixWake() <- struct{}{}:
	default: // it has been asked already
	}
}

// kiwixDue is true a day after the list was fetched, or an hour after Kiwix
// could not be reached.
func (s *web) kiwixDue() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.offline {
		return time.Since(s.kiwix.failed) >= cmp.Or(s.kiwix.retry, releaseRetry)
	}
	return time.Since(s.fetched) >= releaseLife
}

// watchKiwix looks for newer downloads at once, and then as they fall due,
// until ctx ends. It does nothing while automatic checks are off.
func (s *web) watchKiwix(ctx context.Context) {
	wake := s.kiwixWake()
	tick := time.NewTicker(cmp.Or(s.kiwix.poll, time.Minute))
	defer tick.Stop()
	said, now := "", true
	for ctx.Err() == nil {
		if (now || s.kiwixDue()) && !s.a.loadSettings().NoAutoCheck {
			said = s.checkKiwix(ctx, said)
		}
		select {
		case <-ctx.Done():
		case <-wake:
			now = true
		case <-tick.C:
			now = false
		}
	}
}

// checkKiwix fetches the list and reports in the terminal, unless that would
// repeat what was said last. It returns what has now been said.
func (s *web) checkKiwix(ctx context.Context, said string) string {
	books, err := s.catalog(ctx, true)
	l, lerr := s.a.LoadLibrary()
	if ctx.Err() != nil || lerr != nil || len(l.Books) == 0 {
		return said
	}
	var note bytes.Buffer
	if err != nil {
		fmt.Fprintln(&note, offlineNote)
	} else {
		a := *s.a
		a.out = &note
		a.reportUpdates(l, books)
	}
	if note.String() != said {
		s.a.out.Write(note.Bytes())
	}
	return note.String()
}

// visibleUpdates are the updates the Home page offers: not those skipped or
// answered "not now", nor those on a drive that is not connected.
func (s *web) visibleUpdates(l *Library, books []Book) (visible []Update) {
	updates, _ := findUpdates(l, books)
	for _, u := range updates {
		if _, ok := s.a.folder(l, u.Old.Folder); !ok {
			continue // nothing can be done until its drive is connected
		}
		s.mu.Lock()
		later := s.dismissed[u.New.Key()+" "+u.New.Version]
		s.mu.Unlock()
		if !u.Skipped && !later {
			visible = append(visible, u)
		}
	}
	return visible
}
