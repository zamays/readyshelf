package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Installed is one downloaded book.
type Installed struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Edition string `json:"edition"`
	Version string `json:"version"`
	File    string `json:"file"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256,omitempty"`
	Skipped string `json:"skipped_version,omitempty"`
}

func (i Installed) Key() string { return bookKey(i.Name, i.Edition) }

// Library is the saved state, kept in library.json beside the books.
type Library struct {
	Books []Installed `json:"books"`
	// Obsolete lists files that could not be deleted yet. Windows refuses to
	// delete a file while the reader has it open.
	Obsolete []string `json:"obsolete,omitempty"`
	// Pending lists the keys of chosen downloads that have not finished.
	Pending []string `json:"pending,omitempty"`
}

func (l *Library) dropPending(key string) {
	l.Pending = slices.DeleteFunc(l.Pending, func(k string) bool { return k == key })
}

func (l *Library) Find(key string) *Installed {
	for i := range l.Books {
		if l.Books[i].Key() == key {
			return &l.Books[i]
		}
	}
	return nil
}

func (a *App) path(name string) string { return filepath.Join(a.dir, name) }
func (a *App) libraryPath() string     { return a.path("library.json") }

func (a *App) LoadLibrary() (*Library, error) {
	data, err := os.ReadFile(a.libraryPath())
	if errors.Is(err, os.ErrNotExist) {
		return &Library{}, nil
	}
	if err != nil {
		return nil, err
	}
	var l Library
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, fmt.Errorf("%s is damaged: %w", a.libraryPath(), err)
	}
	return &l, nil
}

// saveLibrary replaces library.json in one step, so a crash cannot leave a
// half-written file.
func (a *App) saveLibrary(l *Library) error {
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	tmp := a.libraryPath() + ".tmp"
	// Flush to the disk before renaming, or a power cut could leave the new
	// name pointing at an empty file.
	if err := writeSynced(tmp, append(data, '\n')); err != nil {
		return err
	}
	// Windows briefly refuses the rename while another part of ReadyShelf is
	// reading the old file.
	for try := 0; ; try++ {
		err = os.Rename(tmp, a.libraryPath())
		if err == nil || try == 20 {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func writeSynced(name string, data []byte) error {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// withLock runs fn while no other readyshelf process can change the library.
func (a *App) withLock(fn func() error) error {
	if err := os.MkdirAll(a.dir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(a.path(".lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close() // closing also releases the lock
	if err := lockFile(f); err != nil {
		return errors.New("another readyshelf command is already changing this library; wait for it to finish")
	}
	return fn()
}

// retire records a file as no longer needed and tries to delete it. The
// running reader needs a moment to let go of it, hence the retries.
func (a *App) retire(l *Library, file string) error {
	l.Obsolete = append(l.Obsolete, file)
	if err := a.saveLibrary(l); err != nil {
		return err
	}
	for try := 0; ; try++ {
		if a.cleanObsolete(l) || try == a.deleteRetries {
			return a.saveLibrary(l)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// cleanObsolete deletes leftovers and reports whether none remain.
func (a *App) cleanObsolete(l *Library) bool {
	var left []string
	for _, f := range l.Obsolete {
		if err := os.Remove(a.path(filepath.Base(f))); err != nil && !errors.Is(err, os.ErrNotExist) {
			left = append(left, f)
		}
	}
	l.Obsolete = left
	return len(left) == 0
}

// changeLibrary applies one change to the saved library.
func (a *App) changeLibrary(change func(l *Library)) error {
	return a.withLock(func() error {
		l, err := a.LoadLibrary()
		if err != nil {
			return err
		}
		change(l)
		return a.saveLibrary(l)
	})
}

var partSuffix = regexp.MustCompile(`^_\d{4}-\d{2}[a-z]?\.zim\.part$`)

// removeParts deletes unfinished downloads of any version of a book.
func (a *App) removeParts(key string) {
	entries, _ := os.ReadDir(a.dir)
	for _, e := range entries {
		if rest, ok := strings.CutPrefix(e.Name(), key); ok && partSuffix.MatchString(rest) {
			os.Remove(a.path(e.Name()))
		}
	}
}

// Update pairs an installed book with a newer one from the catalog.
type Update struct {
	Old     Installed
	New     Book
	Skipped bool
}

// findUpdates also returns installed books that the catalog no longer lists.
func findUpdates(l *Library, books []Book) (updates []Update, missing []Installed) {
	byKey := map[string]Book{}
	for _, b := range books {
		byKey[b.Key()] = b
	}
	for _, old := range l.Books {
		b, ok := byKey[old.Key()]
		if !ok {
			missing = append(missing, old)
		} else if b.Version > old.Version {
			updates = append(updates, Update{Old: old, New: b, Skipped: old.Skipped == b.Version})
		}
	}
	return updates, missing
}
