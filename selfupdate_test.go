package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"readyshelf/internal/releasesig"
)

// signedFiles serves the files of a release and says where each one is.
type signedFiles struct {
	key    ed25519.PrivateKey
	public string
	files  map[string][]byte
	server *httptest.Server
}

func newSigned(t *testing.T, files map[string][]byte) *signedFiles {
	public, key, err := ed25519.GenerateKey(nil)
	must(t, err)
	s := &signedFiles{key: key, public: base64.StdEncoding.EncodeToString(public), files: files}
	sums := ""
	for name, data := range files {
		sums += fmt.Sprintf("%x  %s\n", sha256.Sum256(data), name)
	}
	s.files[releasesig.SumsName] = []byte(sums)
	s.files[releasesig.SignatureName] = releasesig.Sign(key, []byte(sums))
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := s.files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	}))
	t.Cleanup(s.server.Close)
	return s
}

func (s *signedFiles) release(tag string) release {
	r := release{Tag: tag}
	for name := range s.files {
		r.Assets = append(r.Assets, releaseAsset{name, s.server.URL + "/" + name})
	}
	return r
}

func TestOnlyASignedReleaseIsDownloaded(t *testing.T) {
	const name = "readyshelf-0.5.0-linux-amd64.tar.gz"
	try := func(change func(*signedFiles), tag string) error {
		s := newSigned(t, map[string][]byte{name: []byte("new program")})
		_, a, _ := newFake(t)
		a.client, a.releaseKeys = http.DefaultClient, s.public
		if change != nil {
			change(s)
		}
		r := s.release(tag)
		dir := t.TempDir()
		path, err := a.fetchRelease(ctx, &r, name, dir)
		left, _ := os.ReadDir(dir)
		if err != nil && len(left) != 0 {
			t.Errorf("a refused download was left behind: %v", left)
		}
		if err == nil {
			got, _ := os.ReadFile(path)
			if string(got) != "new program" {
				t.Errorf("downloaded %q", got)
			}
		}
		return err
	}
	must(t, try(nil, "v0.5.0"))
	_, other, _ := ed25519.GenerateKey(nil)
	for what, change := range map[string]func(*signedFiles){
		"no signature": func(s *signedFiles) { delete(s.files, releasesig.SignatureName) },
		"no checksums": func(s *signedFiles) { delete(s.files, releasesig.SumsName) },
		"another key": func(s *signedFiles) {
			s.files[releasesig.SignatureName] = releasesig.Sign(other, s.files[releasesig.SumsName])
		},
		"altered file": func(s *signedFiles) { s.files[name] = []byte("something else") },
		"altered list to match": func(s *signedFiles) {
			s.files[name] = []byte("x")
			s.files[releasesig.SumsName] = []byte(fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte("x")), name))
		},
		"a signed list from an older version": func(s *signedFiles) {
			sums := []byte(fmt.Sprintf("%x  readyshelf-0.3.0-linux-amd64.tar.gz\n", sha256.Sum256(s.files[name])))
			s.files[releasesig.SumsName], s.files[releasesig.SignatureName] = sums, releasesig.Sign(s.key, sums)
		},
	} {
		if err := try(change, "v0.5.0"); err == nil {
			t.Errorf("%s: accepted", what)
		}
	}
}

// tree writes files under a new folder.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		must(t, os.MkdirAll(filepath.Dir(p), 0o755))
		must(t, os.WriteFile(p, []byte(text), 0o755))
	}
	return dir
}

func wantText(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if want == "" {
		if err == nil {
			t.Errorf("%s should not be there", path)
		}
		return
	}
	if string(got) != want {
		t.Errorf("%s holds %q, not %q (%v)", path, got, want, err)
	}
}

func TestHowThisCopyWasInstalled(t *testing.T) {
	dir := tree(t, map[string]string{
		"setup/readyshelf.exe": "x", "setup/uninstall.exe": "x",
		"tar/readyshelf": "x", "tar/kiwix-serve": "x",
		"loose/readyshelf": "x",
	})
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	for _, c := range []struct{ goos, exe, want string }{
		{"windows", at("setup/readyshelf.exe"), winSetup},
		{"windows", at("loose/readyshelf"), ""},
		{"linux", at("tar/readyshelf"), unpacked},
		{"linux", at("loose/readyshelf"), ""},
		{"linux", "/usr/bin/readyshelf", linuxDeb},
		{"darwin", "/Applications/ReadyShelf.app/Contents/MacOS/ReadyShelf", macApp},
		{"darwin", "/private/var/folders/x/AppTranslocation/y/d/ReadyShelf.app/Contents/MacOS/ReadyShelf", ""},
		{"darwin", "/usr/local/bin/readyshelf", ""},
	} {
		in, err := findInstallation(c.goos, c.exe)
		got := in.kind
		if err != nil {
			got = ""
		}
		if got != c.want {
			t.Errorf("%s %s: %q, not %q (%v)", c.goos, c.exe, got, c.want, err)
		}
	}
	for _, c := range []struct{ kind, arch, want string }{
		{macApp, "arm64", "readyshelf-0.5.0-mac-apple.dmg"},
		{macApp, "amd64", "readyshelf-0.5.0-mac-intel.dmg"},
		{winSetup, "amd64", "readyshelf-0.5.0-windows-setup.exe"},
		{unpacked, "arm", "readyshelf-0.5.0-linux-armhf.tar.gz"},
		{linuxDeb, "arm64", "readyshelf_0.5.0_arm64.deb"},
		{winSetup, "arm64", ""},
	} {
		if got, _ := releaseFile(c.kind, c.arch, "0.5.0"); got != c.want {
			t.Errorf("%s %s: %q", c.kind, c.arch, got)
		}
	}
}

func TestSwapKeepsTheOldVersionAndCanUndo(t *testing.T) {
	t.Run("unpacked", func(t *testing.T) {
		root := tree(t, map[string]string{"readyshelf": "old", "kiwix-serve": "old reader", "mine.txt": "keep", "update/readyshelf": "new", "update/kiwix-serve": "new reader", "update/NEW": "added"})
		in := installation{kind: unpacked, root: root, exe: filepath.Join(root, "readyshelf")}
		at := func(p string) string { return filepath.Join(root, filepath.FromSlash(p)) }
		undo, err := swap(stagedUpdate{in: in, path: at("update")}, nil)
		must(t, err)
		wantText(t, at("readyshelf"), "new")
		wantText(t, at("previous/readyshelf"), "old")
		wantText(t, at("mine.txt"), "keep")
		must(t, undo())
		wantText(t, at("readyshelf"), "old")
		wantText(t, at("kiwix-serve"), "old reader")
		wantText(t, at("NEW"), "")
	})
	t.Run("unpacked, then back", func(t *testing.T) {
		root := tree(t, map[string]string{"readyshelf": "new", "previous/readyshelf": "old"})
		in := installation{kind: unpacked, root: root}
		undo, err := swapBack(in)
		must(t, err)
		wantText(t, filepath.Join(root, "readyshelf"), "old")
		wantText(t, filepath.Join(root, "previous", "readyshelf"), "new")
		must(t, undo())
		wantText(t, filepath.Join(root, "readyshelf"), "new")
		wantText(t, filepath.Join(root, "previous", "readyshelf"), "old")
	})
	t.Run("mac", func(t *testing.T) {
		dir := tree(t, map[string]string{"ReadyShelf.app/v": "old", ".ReadyShelf-update/ReadyShelf.app/v": "new"})
		in := installation{kind: macApp, root: filepath.Join(dir, "ReadyShelf.app")}
		v := filepath.Join(in.root, "v")
		undo, err := swap(stagedUpdate{in: in, path: filepath.Join(in.stagingDir(), "ReadyShelf.app")}, nil)
		must(t, err)
		wantText(t, v, "new")
		wantText(t, filepath.Join(in.previousDir(), "v"), "old")
		must(t, undo())
		wantText(t, v, "old")

		must(t, os.MkdirAll(in.previousDir(), 0o755))
		must(t, os.WriteFile(filepath.Join(in.previousDir(), "v"), []byte("earlier"), 0o644))
		_, err = swapBack(in)
		must(t, err)
		wantText(t, v, "earlier")
		wantText(t, filepath.Join(in.previousDir(), "v"), "old")
	})
	windows := func(t *testing.T, setup func(installer, dir string) error) (string, func() error, error) {
		root := tree(t, map[string]string{"readyshelf.exe": "old", "uninstall.exe": "old", "a.dll": "old", "notes.doc": "mine", "update/setup.exe": "setup"})
		in := installation{kind: winSetup, root: root, exe: filepath.Join(root, "readyshelf.exe")}
		undo, err := swap(stagedUpdate{in: in, path: filepath.Join(root, "update", "setup.exe")}, setup)
		return root, undo, err
	}
	install := func(_, dir string) error {
		for _, name := range []string{"readyshelf.exe", "b.dll"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("new"), 0o755); err != nil {
				return err
			}
		}
		return nil
	}
	t.Run("windows", func(t *testing.T) {
		root, undo, err := windows(t, install)
		must(t, err)
		wantText(t, filepath.Join(root, "readyshelf.exe"), "new")
		wantText(t, filepath.Join(root, "previous", "readyshelf.exe"), "old")
		must(t, undo())
		wantText(t, filepath.Join(root, "readyshelf.exe"), "old")
		wantText(t, filepath.Join(root, "a.dll"), "old")
		wantText(t, filepath.Join(root, "b.dll"), "")
		wantText(t, filepath.Join(root, "notes.doc"), "mine")
	})
	t.Run("windows setup that fails", func(t *testing.T) {
		root, _, err := windows(t, func(i, dir string) error {
			install(i, dir)
			return os.ErrPermission
		})
		if err == nil {
			t.Fatal("no error")
		}
		wantText(t, filepath.Join(root, "readyshelf.exe"), "old")
		wantText(t, filepath.Join(root, "b.dll"), "")
	})
}

// updatable is a web that has found a signed release it can install.
func updatable(t *testing.T) (*web, string) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("no downloads for this system")
	}
	var exe string
	switch runtime.GOOS {
	case "darwin":
		exe = "ReadyShelf.app/Contents/MacOS/ReadyShelf"
	default:
		exe = "readyshelf"
	}
	dir := tree(t, map[string]string{exe: "x", filepath.ToSlash(filepath.Join(filepath.Dir(exe), "kiwix-serve")): "x", "uninstall.exe": "x"})
	kind := map[string]string{"linux": unpacked, "darwin": macApp, "windows": winSetup}[runtime.GOOS]
	name, err := releaseFile(kind, runtime.GOARCH, "0.5.0")
	if err != nil {
		t.Skip(err)
	}
	files := newSigned(t, map[string][]byte{name: []byte("new")})
	_, a, _ := newFake(t)
	newGitHub(t, a, files.release("v0.5.0"))
	a.releaseKeys, a.exe = files.public, filepath.Join(dir, filepath.FromSlash(exe))
	s := newWeb(a, 8090, 8091, true)
	s.quit = func() {}
	s.found()
	return s, files.public
}

func (s *web) post(from, host, path, token string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	form.Set("token", token)
	return send(s.handler(), "POST", from, host, path, "http://"+host, form, cookies...)
}

// found waits for a look at the releases, if one is due.
func (s *web) found() {
	if done := s.lookForRelease(); done != nil {
		<-done
	}
}

func TestWhoIsOfferedUpdateNow(t *testing.T) {
	s, _ := updatable(t)
	const button = `href="/update"`
	agree := url.Values{"version": {"0.5.0"}}
	if strings.Contains(s.page(t, "/"), button) {
		t.Error("offered before it was turned on")
	}
	if w := s.post(here, "localhost:8090", "/update", s.guard.localToken, agree); w.Code != http.StatusConflict {
		t.Errorf("updating while it is off: %d", w.Code)
	}
	s.submit(t, "/settings", url.Values{"auto": {"1"}, "updatebutton": {"1"}})
	s.found()
	if !strings.Contains(s.page(t, "/"), button) {
		t.Fatalf("no button: %v", s.cannotUpdate(s.newerFound()))
	}
	if !strings.Contains(s.page(t, "/update"), "Update now") {
		t.Error("no question first")
	}

	// Another device, even signed in, may manage downloads but not this.
	must(t, s.a.setPassword("long enough"))
	cookie, ok := s.guard.signInWith("long enough")
	if !ok {
		t.Fatal("could not sign in")
	}
	const lan = "192.168.1.5:8090"
	for _, path := range []string{"/", "/settings"} {
		w := send(s.handler(), "GET", phone, lan, path, "", nil, cookie)
		if strings.Contains(w.Body.String(), button) || strings.Contains(w.Body.String(), "updatebutton") {
			t.Errorf("%s offers it to another device", path)
		}
	}
	token := s.guard.sessions[cookie.Value].token
	for _, path := range []string{"/update", "/update/back"} {
		if w := s.post(phone, lan, path, token, agree, cookie); w.Code != http.StatusForbidden {
			t.Errorf("%s from another device: %d", path, w.Code)
		}
	}
	if w := send(s.handler(), "GET", phone, lan, "/update", "", nil, cookie); w.Code != http.StatusForbidden {
		t.Errorf("question shown to another device: %d", w.Code)
	}
	if w := s.post(phone, lan, "/settings", token, url.Values{"auto": {"1"}}, cookie); w.Code != http.StatusSeeOther {
		t.Fatalf("saving from another device: %d", w.Code)
	}
	if !s.a.loadSettings().UpdateButton {
		t.Error("another device turned the button off")
	}
	if s.jobs.snapshot().Title != "" || s.pendingRestart() != nil {
		t.Error("something was started")
	}
}

func TestNoUpdateWhileBusy(t *testing.T) {
	s, _ := updatable(t)
	must(t, s.a.saveSettings(settings{UpdateButton: true}))
	try := func(what string) {
		t.Helper()
		w := s.post(here, "localhost:8090", "/update", s.guard.localToken, url.Values{"version": {"0.5.0"}})
		if w.Code != http.StatusConflict {
			t.Errorf("%s: %d %s", what, w.Code, w.Body)
		}
	}
	lock, err := s.a.lockLibrary() // as "readyshelf install" holds it
	must(t, err)
	try("a command downloading")
	lock.Close()

	if !s.beginUpload() {
		t.Fatal("cannot add a file")
	}
	try("a file being added")
	s.endUpload()

	release := make(chan struct{})
	s.jobs.start(ctx, s.a, "Downloading", waitFor(release))
	try("a download running")
	close(release)
	s.jobs.wg.Wait()
	if !s.beginUpload() {
		t.Error("a refused update still blocks adding files")
	}
}

func TestSavedResultIsOnlyShownWhileTrue(t *testing.T) {
	_, a, _ := newFake(t)
	a.version = "0.5.0"
	a.saveResult("0.5.0", nil)
	if r := a.lastUpdate(); r == nil || !r.OK {
		t.Errorf("result %+v", r)
	}
	a.version = "0.4.0"
	if a.lastUpdate() != nil {
		t.Error("says it updated, but this is the old version")
	}
	a.saveResult("0.5.0", os.ErrInvalid)
	if r := a.lastUpdate(); r == nil || r.OK {
		t.Errorf("result %+v", r)
	}
}

func waitFor(release chan struct{}) func(context.Context, *App) error {
	return func(context.Context, *App) error { <-release; return nil }
}

// A debian package is never unpacked over: nothing may be made beside
// /usr/bin/readyshelf before that is said.
func TestPackageIsNotPrepared(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux has the package")
	}
	s, _ := updatable(t)
	a := s.a
	a.exe = debBinary
	file, err := releaseFile(linuxDeb, runtime.GOARCH, "9.9.9")
	must(t, err)
	// Offered properly, so that only the kind of installation stands in the way.
	_, err = a.prepare(t.Context(), &release{Tag: "v9.9.9", Assets: []releaseAsset{
		{Name: file, URL: "x"}, {Name: releasesig.SumsName, URL: "x"}, {Name: releasesig.SignatureName, URL: "x"}}})
	if err == nil || !strings.Contains(err.Error(), "with a command") {
		t.Errorf("prepare: %v", err)
	}
}

func TestHomePageThatFailsIsNotAStart(t *testing.T) {
	c := &childProcess{exited: make(chan error, 1)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ping" {
			w.Header().Set(versionHeader, "9.9.9")
			io.WriteString(w, pingReply)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		c.exited <- nil // it then closes without an error
	}))
	defer server.Close()
	_, text, err := net.SplitHostPort(server.Listener.Addr().String())
	must(t, err)
	port, err := strconv.Atoi(text)
	must(t, err)
	a := &App{}
	p := &pendingUpdate{staged: stagedUpdate{version: "9.9.9"}}
	if a.waitUntilStarted(t.Context(), c, p, port) == nil {
		t.Error("counted as started")
	}
}

func TestFailedSwapKeepsTheEarlierVersion(t *testing.T) {
	root := tree(t, map[string]string{"readyshelf": "now", "previous/readyshelf": "before"})
	in := installation{kind: unpacked, root: root, exe: filepath.Join(root, "readyshelf")}
	if _, err := swap(stagedUpdate{in: in, path: filepath.Join(root, "nothing-there")}, nil); err == nil {
		t.Fatal("swapped nothing")
	}
	wantText(t, filepath.Join(root, "readyshelf"), "now")
	wantText(t, filepath.Join(root, "previous", "readyshelf"), "before")
}
