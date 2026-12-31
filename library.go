package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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
	// Folder identifies where the file is; empty means the library folder.
	Folder string `json:"folder,omitempty"`
}

func (i Installed) Key() string { return bookKey(i.Name, i.Edition) }

// Library is the saved state, kept in library.json in the library folder.
type Library struct {
	Books []Installed `json:"books"`
	// Obsolete lists files that could not be deleted yet: their drive is not
	// connected, or Windows will not delete a file the reader has open.
	Obsolete []string `json:"obsolete,omitempty"`
	// Pending lists the keys of chosen downloads that have not finished.
	Pending []string `json:"pending,omitempty"`
	// PendingFolders says where each of those goes, if not the library folder.
	PendingFolders map[string]string `json:"pending_folders,omitempty"`
	// Folders maps the ID of each other folder to where it was last seen.
	Folders map[string]string `json:"folders,omitempty"`
	// LastFolder is offered first for the next download.
	LastFolder string `json:"last_folder,omitempty"`
}

// addPending notes a chosen download and the folder it is for.
func (l *Library) addPending(key, folder string) {
	if !slices.Contains(l.Pending, key) {
		l.Pending = append(l.Pending, key)
	}
	delete(l.PendingFolders, key)
	if folder != "" {
		if l.PendingFolders == nil {
			l.PendingFolders = map[string]string{}
		}
		l.PendingFolders[key] = folder
	}
}

func (l *Library) dropPending(key string) {
	l.Pending = slices.DeleteFunc(l.Pending, func(k string) bool { return k == key })
	delete(l.PendingFolders, key)
}

// reassign moves everything recorded for one folder ID to another.
func (l *Library) reassign(from, to, dir string) {
	delete(l.Folders, from)
	if to != "" {
		l.Folders[to] = dir
	}
	for i := range l.Books {
		if l.Books[i].Folder == from {
			l.Books[i].Folder = to
		}
	}
	for key, id := range l.PendingFolders {
		if id == from {
			l.addPending(key, to)
		}
	}
	for i, f := range l.Obsolete {
		if id, name := splitEntry(f); id == from {
			l.Obsolete[i] = entry(to, name)
		}
	}
	if l.LastFolder == from {
		l.LastFolder = to
	}
}

// pruneFolders forgets folders that nothing refers to.
func (l *Library) pruneFolders() {
	used := map[string]bool{l.LastFolder: true}
	for _, b := range l.Books {
		used[b.Folder] = true
	}
	for _, id := range l.PendingFolders {
		used[id] = true
	}
	for _, f := range l.Obsolete {
		id, _ := splitEntry(f)
		used[id] = true
	}
	maps.DeleteFunc(l.Folders, func(id, _ string) bool { return !used[id] })
}

// An obsolete entry is a file name, after its folder's ID and a slash if it is
// not in the library folder. A name ending in partEntry stands for the
// unfinished downloads of a book.
const partEntry = ".part"

func entry(folder, name string) string {
	if folder == "" {
		return name
	}
	return folder + "/" + name
}

func splitEntry(s string) (folder, name string) {
	if folder, name, ok := strings.Cut(s, "/"); ok {
		return folder, filepath.Base(name)
	}
	return "", filepath.Base(s)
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
	a.describeFolders(l)
	l.pruneFolders()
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

// writeSynced replaces name with a new file holding data.
func writeSynced(name string, data []byte) error {
	// Never write into what is already there: on a drive someone else prepared
	// it could be a link to any file. O_EXCL refuses to follow one.
	if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// openPlain opens name for reading and writing, creating it if need be and
// keeping what it holds. A link or pipe found there is removed, not followed,
// because it could lead anywhere.
func openPlain(name string) (*os.File, error) {
	st, err := os.Lstat(name)
	if err == nil && st.Mode()&(os.ModeSymlink|os.ModeNamedPipe) != 0 {
		err = os.Remove(name)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o644)
}

// withLock runs fn while no other readyshelf process can change the library.
func (a *App) withLock(fn func() error) error {
	f, err := a.lockLibrary()
	if err != nil {
		return err
	}
	defer f.Close() // closing also releases the lock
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

// cleanObsolete deletes leftovers and reports whether all those within reach
// are gone. Those on a drive that is not connected wait for it.
func (a *App) cleanObsolete(l *Library) bool {
	var left []string
	all := true
	for _, f := range l.Obsolete {
		id, name := splitEntry(f)
		dir, ok := a.folder(l, id)
		if !ok {
			left = append(left, f)
			continue
		}
		if key, ok := strings.CutSuffix(name, partEntry); ok {
			removeParts(dir, key)
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			left, all = append(left, f), false
		}
	}
	l.Obsolete = left
	return all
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

var partSuffix = regexp.MustCompile(`^_\d{4}-\d{2}[a-z]?\.(?:zim|pdf)\.part$`)

// removeParts deletes unfinished downloads of any version of a book in dir.
func removeParts(dir, key string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if rest, ok := strings.CutPrefix(e.Name(), key); ok && partSuffix.MatchString(rest) {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// removeAllParts does so in every folder that is connected.
func (a *App) removeAllParts(l *Library, key string) {
	removeParts(a.dir, key)
	for id := range l.Folders {
		if dir, ok := a.folder(l, id); ok {
			removeParts(dir, key)
		}
	}
}

// discard forgets an unfinished download and deletes what was fetched, now or
// when its drive is next connected.
func (a *App) discard(l *Library, key string) {
	id := l.PendingFolders[key]
	if old := l.Find(key); old != nil {
		id = old.Folder
	}
	if _, ok := a.folder(l, id); !ok {
		l.Obsolete = append(l.Obsolete, entry(id, key+partEntry))
	}
	l.dropPending(key)
	a.removeAllParts(l, key)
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

// lockLibrary holds off other ReadyShelf commands until the file is closed.
func (a *App) lockLibrary() (*os.File, error) {
	if err := os.MkdirAll(a.dir, 0o755); err != nil {
		return nil, err
	}
	f, err := openPlain(a.path(".lock"))
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, errors.New("another readyshelf command is already changing this library; wait for it to finish")
	}
	return f, nil
}
