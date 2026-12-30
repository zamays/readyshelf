package main

// Downloads can be saved in any folder, often on an external drive. Each folder
// holds a small file that identifies it and lists its contents, so it can be
// told apart from another drive, and recognised if it comes back elsewhere.

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const folderFile = "readyshelf-folder.json"

type folderInfo struct {
	ID    string      `json:"id"`
	Books []Installed `json:"books"`
}

var folderIDPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

func newFolderID() string {
	var b [8]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func readFolderInfo(dir string) (folderInfo, error) {
	var info folderInfo
	f, err := os.Open(filepath.Join(dir, folderFile))
	if err != nil {
		return info, err
	}
	defer f.Close()
	if err := json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&info); err != nil {
		return info, err
	}
	if !folderIDPattern.MatchString(info.ID) {
		return info, errors.New("not a ReadyShelf folder")
	}
	return info, nil
}

func writeFolderInfo(dir string, info folderInfo) error {
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	name := filepath.Join(dir, folderFile)
	if old, err := os.ReadFile(name); err == nil && bytes.Equal(old, data) {
		return nil // do not wake a drive for nothing
	}
	if err := writeSynced(name+".tmp", data); err != nil {
		return err
	}
	return os.Rename(name+".tmp", name)
}

// folder returns where the folder with this ID is, and whether it is connected.
// The empty ID is the library folder.
func (a *App) folder(l *Library, id string) (string, bool) {
	if id == "" {
		return a.dir, true
	}
	dir := l.Folders[id]
	if dir == "" {
		return "", false
	}
	if info, err := readFolderInfo(dir); err == nil {
		return dir, info.ID == id
	}
	// Someone may have deleted the small file. The downloads are proof enough.
	// An empty folder is not: it may be where an unplugged drive was.
	return dir, slices.ContainsFunc(l.Books, func(b Installed) bool { return b.Folder == id && holds(dir, b) })
}

// holds reports whether dir has the whole of this download.
func holds(dir string, b Installed) bool {
	st, err := os.Stat(filepath.Join(dir, filepath.Base(b.File)))
	return err == nil && st.Size() == b.Size
}

// locate returns an item's full path and whether its folder is connected.
func (a *App) locate(l *Library, b Installed) (string, bool) {
	dir, ok := a.folder(l, b.Folder)
	return filepath.Join(dir, filepath.Base(b.File)), ok
}

func (a *App) present(l *Library, b Installed) bool {
	name, ok := a.locate(l, b)
	if !ok {
		return false
	}
	_, err := os.Stat(name)
	return err == nil
}

func (a *App) notConnected(l *Library, key, id string) error {
	return fmt.Errorf("%s belongs in %s, which is not connected; connect that drive and try again", key, l.Folders[id])
}

// describeFolders brings the small file in each connected folder up to date.
// library.json is the record that counts, so a failure here is not one.
func (a *App) describeFolders(l *Library) {
	ids := []string{""}
	for id := range l.Folders {
		ids = append(ids, id)
	}
	for _, id := range ids {
		dir, ok := a.folder(l, id)
		if !ok {
			continue
		}
		old, err := readFolderInfo(dir)
		info := folderInfo{ID: id, Books: []Installed{}}
		if id == "" {
			if err == nil {
				info.ID = old.ID
			} else {
				info.ID = newFolderID()
			}
		}
		for _, b := range l.Books {
			if b.Folder == id {
				b.Folder, b.Skipped = "", ""
				info.Books = append(info.Books, b)
			}
		}
		// Downloads that another computer put here stay on the list.
		for _, b := range old.Books {
			listed := slices.ContainsFunc(info.Books, func(x Installed) bool { return x.File == b.File })
			if !listed && a.safeBook(b) && holds(dir, b) && !slices.Contains(l.Obsolete, entry(id, b.File)) {
				info.Books = append(info.Books, b)
			}
		}
		writeFolderInfo(dir, info)
	}
}

func sameFolder(x, y string) bool {
	if filepath.Clean(x) == filepath.Clean(y) {
		return true
	}
	a, errA := os.Stat(x)
	b, errB := os.Stat(y)
	return errA == nil && errB == nil && os.SameFile(a, b)
}

// cleanPath tidies a folder name typed or pasted by a person.
func cleanPath(s string) string {
	s = strings.TrimSpace(s)
	// Windows "Copy as path" adds quotes.
	if len(s) > 1 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		s = s[1 : len(s)-1]
	}
	if rest, ok := strings.CutPrefix(s, "~"); ok && (rest == "" || os.IsPathSeparator(rest[0])) {
		if home, err := os.UserHomeDir(); err == nil {
			s = home + rest
		}
	}
	if s == "" {
		return ""
	}
	return filepath.Clean(s)
}

// existing is dir, or the nearest folder above it that is there.
func existing(dir string) string {
	for {
		if _, err := os.Stat(dir); err == nil {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			return dir
		}
		dir = up
	}
}

// checkFolder says why downloads cannot be saved in dir. One new folder may be
// made inside one that exists, but no more, so that a mistyped drive name does
// not fill up this computer instead.
func checkFolder(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("type the whole path of the folder, starting with the drive")
	}
	st, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) {
		dir = filepath.Dir(dir)
		if st, err = os.Stat(dir); errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s does not exist; check that the drive is connected", dir)
		}
	}
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	f, err := os.CreateTemp(dir, ".readyshelf-*")
	if err != nil {
		return fmt.Errorf("cannot save in %s: %w", dir, err)
	}
	f.Close()
	return os.Remove(f.Name())
}

// useFolder makes dir ready for downloads and returns its ID.
func (a *App) useFolder(l *Library, dir string) (string, error) {
	if sameFolder(dir, a.dir) {
		return "", nil
	}
	if err := checkFolder(dir); err != nil {
		return "", err
	}
	if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	for id, known := range l.Folders {
		if _, ok := a.folder(l, id); ok && sameFolder(known, dir) {
			return id, nil
		}
	}
	info, err := readFolderInfo(dir)
	if err == nil && l.Folders[info.ID] != "" {
		if _, inUse := a.folder(l, info.ID); inUse {
			err = os.ErrExist // a copy of another folder needs its own ID
		}
	}
	if err != nil {
		info.ID = newFolderID()
		if info.Books == nil {
			info.Books = []Installed{}
		}
		if err := writeFolderInfo(dir, info); err != nil {
			return "", err
		}
	}
	if l.Folders == nil {
		l.Folders = map[string]string{}
	}
	l.Folders[info.ID] = dir
	return info.ID, nil
}

// relocate looks on the connected drives for folders that are not where they
// were, for example because a drive was given another letter.
func (a *App) relocate(l *Library) (moved bool) {
	var roots []string
	for id, old := range l.Folders {
		if _, ok := a.folder(l, id); ok {
			continue
		}
		if roots == nil {
			roots = a.drives()
		}
		parts := strings.Split(filepath.ToSlash(old[len(filepath.VolumeName(old)):]), "/")
		if found := searchDrives(id, roots, parts); found != "" {
			l.Folders[id], moved = found, true
		}
	}
	return moved
}

// searchDrives tries the end of a folder's old path on each drive.
func searchDrives(id string, roots, parts []string) string {
	for _, root := range roots {
		for i := 0; i <= len(parts); i++ {
			dir := filepath.Join(root, filepath.Join(parts[i:]...))
			if info, err := readFolderInfo(dir); err == nil && info.ID == id {
				return dir
			}
		}
	}
	return ""
}

// reconnect catches up after a drive is plugged in: it finds folders that have
// moved and finishes deletions that were waiting.
func (a *App) reconnect() {
	l, err := a.LoadLibrary()
	if err != nil {
		return
	}
	waiting := slices.ContainsFunc(l.Obsolete, func(f string) bool {
		id, _ := splitEntry(f)
		_, ok := a.folder(l, id)
		return id != "" && ok
	})
	if !a.relocate(l) && !waiting {
		return
	}
	a.withLock(func() error {
		l, err := a.LoadLibrary()
		if err != nil {
			return err
		}
		before := len(l.Obsolete)
		moved := a.relocate(l)
		a.cleanObsolete(l)
		if !moved && len(l.Obsolete) == before {
			return nil
		}
		return a.saveLibrary(l)
	})
}

// moveFolder records that the downloads of one folder are now in dir.
func (a *App) moveFolder(id, dir string) error {
	return a.withLock(func() error {
		l, err := a.LoadLibrary()
		if err != nil {
			return err
		}
		if l.Folders[id] == "" {
			return errors.New("there is nothing to look for any more")
		}
		info, err := readFolderInfo(dir)
		marked := err == nil
		if !(marked && info.ID == id) && !slices.ContainsFunc(l.Books, func(b Installed) bool { return b.Folder == id && holds(dir, b) }) {
			return fmt.Errorf("%s does not hold these downloads", dir)
		}
		to := id
		switch {
		case sameFolder(dir, a.dir):
			to = ""
		case marked && info.ID != id:
			if other := l.Folders[info.ID]; other != "" && !sameFolder(other, dir) {
				return fmt.Errorf("%s is a copy of %s, which ReadyShelf already uses", dir, other)
			}
			to = info.ID
		}
		l.reassign(id, to, dir)
		a.cleanObsolete(l)
		return a.saveLibrary(l)
	})
}

var safeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
var sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// safeBook accepts only what ReadyShelf itself would have written, since the
// list may come from a drive that someone else prepared.
func (a *App) safeBook(b Installed) bool {
	if isPDF(b.File) {
		return a.knownGuide(b)
	}
	m := fileNamePattern.FindStringSubmatch(b.File)
	return m != nil && m[1] == b.Version && safeName.MatchString(b.Name) &&
		(b.Edition == "" || safeName.MatchString(b.Edition)) &&
		(b.SHA256 == "" || sha256Pattern.MatchString(b.SHA256))
}

// addFolder adds the downloads listed in a folder, such as a drive filled by
// another computer. It reads the drive and deletes nothing from it.
func (a *App) addFolder(dir string) (added int, err error) {
	err = a.withLock(func() error {
		l, err := a.LoadLibrary()
		if err != nil {
			return err
		}
		if sameFolder(dir, a.dir) {
			return errors.New("that is the folder ReadyShelf already uses")
		}
		info, err := readFolderInfo(dir)
		if err != nil {
			return fmt.Errorf("no ReadyShelf downloads were found in %s (it has no %s file)", dir, folderFile)
		}
		if other := l.Folders[info.ID]; other != "" && !sameFolder(other, dir) {
			if _, inUse := a.folder(l, info.ID); inUse {
				return fmt.Errorf("%s is a copy of %s, which ReadyShelf already uses", dir, other)
			}
		}
		if l.Folders == nil {
			l.Folders = map[string]string{}
		}
		l.Folders[info.ID] = dir
		a.cleanObsolete(l) // what was removed here does not come back
		for _, b := range info.Books {
			if !a.safeBook(b) || !holds(dir, b) {
				continue
			}
			b.Folder, b.Skipped = info.ID, ""
			switch old := l.Find(b.Key()); {
			case old == nil:
				l.Books = append(l.Books, b)
			case !a.present(l, *old) && b.Version >= old.Version:
				*old = b
			default:
				continue
			}
			l.dropPending(b.Key())
			added++
		}
		return a.saveLibrary(l)
	})
	return added, err
}

// driveName is what people call a drive: its label, or its letter on Windows.
func driveName(root string) string {
	if v := filepath.VolumeName(root); v != "" {
		return v
	}
	return filepath.Base(root)
}

// mountedDrives picks out, from Linux's list of mounts, the places where extra
// drives are usually put.
func mountedDrives(mounts string) []string {
	unescape := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	var out []string
	for _, line := range strings.Split(mounts, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		dir := unescape.Replace(f[1])
		if strings.HasPrefix(dir, "/media/") || strings.HasPrefix(dir, "/run/media/") || strings.HasPrefix(dir, "/mnt/") {
			out = append(out, dir)
		}
	}
	return out
}
