package main

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	enKey    = "wikipedia_en_all_nopic"
	waterKey = "zimgit-water_en"
)

func water() item { return item{waterKey, "", "2024-08", "Water", []byte("water")} }

// stick makes a pretend external drive and names a download folder on it.
func stick(t *testing.T) (drive, dir string) {
	drive = filepath.Join(t.TempDir(), "STICK")
	must(t, os.Mkdir(drive, 0o755))
	return drive, filepath.Join(drive, "ReadyShelf")
}

// unplug takes a pretend drive away and returns the way to plug it back in.
func unplug(t *testing.T, drive string) (replug func()) {
	away := drive + ".away"
	must(t, os.Rename(drive, away))
	return func() {
		os.Remove(drive) // an empty mount point, if a test left one
		must(t, os.Rename(away, drive))
	}
}

func installTo(t *testing.T, a *App, dir string, names ...string) {
	t.Helper()
	a.saveTo = dir
	must(t, a.installNames(ctx, names, ""))
	a.saveTo = ""
}

// filesIn checks the downloads in one folder.
func filesIn(t *testing.T, dir string, want ...item) {
	t.Helper()
	files := map[string][]byte{}
	for _, i := range want {
		files[i.file()] = i.data
	}
	wantFiles(t, &App{dir: dir}, files)
}

func wantInstalled(t *testing.T, a *App, want ...string) {
	t.Helper()
	got, err := a.installedFiles()
	must(t, err)
	if !slices.Equal(got, want) {
		t.Errorf("readable files = %q, want %q", got, want)
	}
}

func contains(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("missing %q in:\n%s", w, text)
		}
	}
}

func TestDownloadToChosenFolder(t *testing.T) {
	_, a, _ := newFake(t, version1(), water())
	_, dir := stick(t)
	installTo(t, a, dir, "en")
	must(t, a.installNames(ctx, []string{waterKey}, "")) // the choice is remembered

	filesIn(t, a.dir)
	filesIn(t, dir, version1(), water())
	wantInstalled(t, a, filepath.Join(dir, version1().file()), filepath.Join(dir, water().file()))
	info, err := readFolderInfo(dir)
	must(t, err)
	if len(info.Books) != 2 {
		t.Errorf("folder lists %d books", len(info.Books))
	}
	contains(t, newWeb(a, 8090, 8091, false).page(t, "/"), "In "+dir)

	// Choosing the library folder again goes back to it.
	must(t, a.remove([]string{waterKey}))
	installTo(t, a, a.dir, waterKey)
	filesIn(t, a.dir, water())
}

func TestUnpluggedDrive(t *testing.T) {
	f, a, out := newFake(t, version1())
	drive, dir := stick(t)
	installTo(t, a, dir, "en")
	replug := unplug(t, drive)

	wantInstalled(t, a)
	s := newWeb(a, 8090, 8091, false)
	home := s.page(t, "/")
	contains(t, home, "Not connected", "Find it")
	if strings.Contains(home, "viewer#"+enKey) || strings.Contains(home, "File is missing") {
		t.Error("offered to read, or called missing, a file on an unplugged drive")
	}

	out.Reset()
	must(t, a.installNames(ctx, []string{"en"}, ""))
	contains(t, out.String(), "already installed on a drive that is not connected")
	f.items = []item{version2()}
	out.Reset()
	must(t, a.updateNames(ctx, nil))
	contains(t, out.String(), "was not updated")
	out.Reset()
	must(t, a.verify(ctx, nil))
	contains(t, out.String(), "not checked, its drive is not connected")
	filesIn(t, a.dir)

	// An empty folder where the drive was is not the drive.
	must(t, os.MkdirAll(dir, 0o755))
	wantInstalled(t, a)
	must(t, os.RemoveAll(drive))

	contains(t, s.page(t, "/remove?item="+enKey), "Its drive is not connected")
	must(t, a.remove([]string{"en"}))
	a.reconnect()
	replug()
	filesIn(t, dir, version1())
	a.reconnect()
	filesIn(t, dir)
	l, err := a.LoadLibrary()
	must(t, err)
	if len(l.Obsolete) != 0 {
		t.Errorf("still waiting to delete %q", l.Obsolete)
	}
}

func TestUpdateStaysInItsFolder(t *testing.T) {
	f, a, _ := newFake(t, version1(), water())
	_, dir := stick(t)
	installTo(t, a, dir, "en")
	installTo(t, a, a.dir, waterKey) // the last choice is now elsewhere

	f.items = []item{version2(), water()}
	must(t, a.updateNames(ctx, nil))
	filesIn(t, dir, version2())
	filesIn(t, a.dir, water())
}

func TestLastFolderNotConnected(t *testing.T) {
	_, a, _ := newFake(t, version1(), water())
	drive, dir := stick(t)
	installTo(t, a, dir, "en")
	unplug(t, drive)

	if err := a.installNames(ctx, []string{waterKey}, ""); err == nil {
		t.Fatal("downloaded without the drive")
	}
	filesIn(t, a.dir)
	if _, err := os.Stat(drive); err == nil {
		t.Error("made folders where the drive was")
	}
}

func TestMistypedFolderIsNotCreated(t *testing.T) {
	_, a, _ := newFake(t, version1())
	drive, _ := stick(t)
	for _, dir := range []string{filepath.Join(drive+"X", "ReadyShelf"), "relative"} {
		a.saveTo = dir
		if a.installNames(ctx, []string{"en"}, "") == nil {
			t.Errorf("saved to %q", dir)
		}
	}
	if _, err := os.Stat(drive + "X"); err == nil {
		t.Error("made the mistyped drive")
	}
}

func TestDriveUnderAnotherName(t *testing.T) {
	_, a, _ := newFake(t, version1())
	drive, dir := stick(t)
	installTo(t, a, dir, "en")
	renamed := drive + " 1"
	must(t, os.Rename(drive, renamed))
	a.drives = func() []string { return []string{renamed} }

	a.reconnect()
	wantInstalled(t, a, filepath.Join(renamed, "ReadyShelf", version1().file()))
}

func TestFindMovedFolder(t *testing.T) {
	_, a, _ := newFake(t, version1())
	drive, dir := stick(t)
	installTo(t, a, dir, "en")
	moved := filepath.Join(drive, "moved")
	must(t, os.Rename(dir, moved))
	wantInstalled(t, a)

	s := newWeb(a, 8090, 8091, false)
	l, err := a.LoadLibrary()
	must(t, err)
	id := l.Books[0].Folder
	contains(t, s.page(t, "/folder?id="+id), dir)

	form := url.Values{"id": {id}, "other": {drive}, "token": {s.guard.localToken}}
	w := send(s.handler(), "POST", here, "localhost:8090", "/folder", "http://localhost:8090", form)
	contains(t, w.Body.String(), "does not hold these downloads")

	s.submit(t, "/folder", url.Values{"id": {id}, "other": {`"` + moved + `"`}})
	wantInstalled(t, a, filepath.Join(moved, version1().file()))
}

func TestAddFolderFromAnotherComputer(t *testing.T) {
	_, first, _ := newFake(t, version1())
	drive, dir := stick(t)
	installTo(t, first, dir, "en")

	// Someone could have edited the list on the drive.
	info, err := readFolderInfo(dir)
	must(t, err)
	outside := info.Books[0]
	outside.Name, outside.File = "evil", "../evil_2026-08.zim"
	must(t, os.WriteFile(filepath.Join(drive, "evil_2026-08.zim"), bytes.Repeat([]byte("x"), int(outside.Size)), 0o644))
	info.Books = append(info.Books, outside)
	must(t, writeFolderInfo(dir, info))

	_, second, _ := newFake(t)
	second.drives = func() []string { return []string{drive} }
	s := newWeb(second, 8090, 8091, false)
	contains(t, s.page(t, "/folder"), dir)
	s.submit(t, "/folder", url.Values{"folder": {dir}})
	wantInstalled(t, second, filepath.Join(dir, version1().file()))
	filesIn(t, dir, version1())

	added, err := second.addFolder(dir)
	must(t, err)
	if added != 0 {
		t.Errorf("added %d again", added)
	}
}

func TestSharedDriveKeepsBothLists(t *testing.T) {
	_, first, _ := newFake(t, version1())
	_, second, _ := newFake(t, water())
	_, dir := stick(t)
	installTo(t, first, dir, "en")
	installTo(t, second, dir, waterKey)

	listed := func() (files []string) {
		info, err := readFolderInfo(dir)
		must(t, err)
		for _, b := range info.Books {
			files = append(files, b.File)
		}
		slices.Sort(files)
		return files
	}
	if got, want := listed(), []string{version1().file(), water().file()}; !slices.Equal(got, want) {
		t.Errorf("listed %q, want %q", got, want)
	}
	must(t, second.remove([]string{waterKey}))
	if got, want := listed(), []string{version1().file()}; !slices.Equal(got, want) {
		t.Errorf("after removing, listed %q, want %q", got, want)
	}
}

func TestForgetOnUnpluggedDrive(t *testing.T) {
	f, a, _ := newFake(t, version2())
	f.badHash = true
	drive, dir := stick(t)
	a.saveTo = dir
	if a.installNames(ctx, []string{"en"}, "") == nil {
		t.Fatal("expected failure")
	}
	a.saveTo = ""
	part := filepath.Join(dir, version2().file()+".part")
	must(t, os.WriteFile(part, []byte("half"), 0o644))
	replug := unplug(t, drive)

	s := newWeb(a, 8090, 8091, false)
	s.submit(t, "/forget", url.Values{"item": {enKey}})
	replug()
	a.reconnect()
	if _, err := os.Stat(part); err == nil {
		t.Error("unfinished download left on the drive")
	}
}

func TestWebChooseFolder(t *testing.T) {
	_, a, _ := newFake(t, version1())
	a.out = io.Discard
	drive, dir := stick(t)
	a.drives = func() []string { return []string{drive} }
	s := newWeb(a, 8090, 8091, false)
	review := s.page(t, "/review?item="+enKey)
	contains(t, review, "Save to", "Drive "+driveName(drive), `value="`+dir+`"`, "Start downloading")

	post := func(form url.Values) string {
		t.Helper()
		form.Set("item", enKey)
		form.Set("token", s.guard.localToken)
		w := send(s.handler(), "POST", here, "localhost:8090", "/download", "http://localhost:8090", form)
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	typed := filepath.Join(drive, "typed")
	contains(t, post(url.Values{"folder": {a.dir}, "shown": {a.dir}, "other": {typed}}), "Typed folder", "Nothing has been downloaded yet")
	contains(t, post(url.Values{"folder": {dir}, "shown": {a.dir}}), "Nothing has been downloaded yet")
	contains(t, post(url.Values{"folder": {dir}, "shown": {dir}, "check": {"1"}}), "Start downloading")
	contains(t, post(url.Values{"other": {filepath.Join(drive, "no", "such")}}), "cannot be used")
	filesIn(t, a.dir)
	if _, err := os.Stat(dir); err == nil {
		t.Error("made a folder before the download was confirmed")
	}

	s.submit(t, "/download", url.Values{"item": {enKey}, "folder": {dir}, "shown": {dir}})
	filesIn(t, dir, version1())
}

func TestOnlyThisComputerChoosesFolders(t *testing.T) {
	_, a, _ := newFake(t, version1())
	a.out = io.Discard
	must(t, a.setPassword("correct horse"))
	_, dir := stick(t)
	s := newWeb(a, 8090, 8091, true)
	cookie, ok := s.guard.signInWith("correct horse")
	if !ok {
		t.Fatal("cannot sign in")
	}
	const lan, origin = "192.168.1.5:8090", "http://192.168.1.5:8090"
	review := send(s.handler(), "GET", phone, lan, "/review?item="+enKey, "", nil, cookie)
	contains(t, review.Body.String(), "Start downloading")
	if strings.Contains(review.Body.String(), "Save to") {
		t.Error("offered folders to another device")
	}
	r := httptest.NewRequest("GET", origin, nil)
	r.RemoteAddr = phone
	r.AddCookie(cookie)
	token, _ := s.guard.manager(r)
	for path, form := range map[string]url.Values{
		"/download": {"item": {enKey}, "other": {dir}},
		"/folder":   {"other": {dir}},
	} {
		form.Set("token", token)
		if w := send(s.handler(), "POST", phone, lan, path, origin, form, cookie); w.Code != http.StatusForbidden {
			t.Errorf("POST %s: %d %s", path, w.Code, w.Body)
		}
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("folder was made")
	}
}

func TestMountedDrives(t *testing.T) {
	mounts := "/dev/root / ext4 rw 0 0\n" +
		"/dev/sda1 /media/pi/MY\\040STICK vfat rw 0 0\n" +
		"/dev/sdb1 /run/media/me/disk exfat rw 0 0\n" +
		"/dev/sdc1 /mnt/backup ext4 rw 0 0\n" +
		"proc /proc proc rw 0 0\n"
	want := []string{"/media/pi/MY STICK", "/run/media/me/disk", "/mnt/backup"}
	if got := mountedDrives(mounts); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

// link plants a shortcut at name that leads to a file of the user's, and
// returns a check that the file was left alone.
func link(t *testing.T, name string) (untouched func()) {
	t.Helper()
	victim := filepath.Join(t.TempDir(), "victim")
	must(t, os.WriteFile(victim, []byte("mine"), 0o644))
	if err := os.Symlink(victim, name); err != nil {
		t.Skip("cannot make links here:", err) // Windows without permission
	}
	return func() {
		t.Helper()
		got, err := os.ReadFile(victim)
		must(t, err)
		if string(got) != "mine" {
			t.Errorf("a file outside the folder was changed to %q", got)
		}
		if st, err := os.Lstat(name); err == nil && st.Mode()&os.ModeSymlink != 0 {
			t.Errorf("%s is still a link", name)
		}
	}
}

func TestAddedFolderCannotOverwriteThroughALink(t *testing.T) {
	_, a, _ := newFake(t)
	_, dir := stick(t)
	must(t, os.Mkdir(dir, 0o755))
	// The listed download is missing, so the list is rewritten when added.
	must(t, os.WriteFile(filepath.Join(dir, folderFile),
		[]byte(`{"id":"0123456789abcdef","books":[{"name":"gone"}]}`), 0o644))
	untouched := link(t, filepath.Join(dir, folderFile+".tmp"))

	_, err := a.addFolder(dir)
	must(t, err)

	untouched()
	info, err := readFolderInfo(dir)
	must(t, err)
	if len(info.Books) != 0 {
		t.Errorf("folder lists %d books", len(info.Books))
	}
}

func TestDownloadDoesNotWriteThroughALink(t *testing.T) {
	_, a, _ := newFake(t, version1())
	_, dir := stick(t)
	must(t, os.Mkdir(dir, 0o755))
	untouched := link(t, filepath.Join(dir, version1().file()+".part"))

	installTo(t, a, dir, "en")

	untouched()
	filesIn(t, dir, version1())
}

func TestOwnFilesAreNotWrittenThroughLinks(t *testing.T) {
	for _, write := range []func(name string) error{
		func(name string) error { return writeSynced(name, []byte("new")) },
		func(name string) error {
			f, err := openPlain(name)
			if err != nil {
				return err
			}
			_, err = f.WriteString("new")
			return errors.Join(err, f.Close())
		},
	} {
		name := filepath.Join(t.TempDir(), "file")
		untouched := link(t, name)
		must(t, write(name))
		untouched()
		got, err := os.ReadFile(name)
		must(t, err)
		if string(got) != "new" {
			t.Errorf("wrote %q", got)
		}
	}
}
