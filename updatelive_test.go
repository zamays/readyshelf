package main

// Builds two ReadyShelfs, installs the older one as each system would, and has
// it update itself to the newer one from a pretend GitHub, then go back.
// READYSHELF_E2E=1 is needed on Windows, where the setup program changes the
// registry and Start menu of the computer, and needs NSIS.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"readyshelf/internal/releasesig"
)

const oldVersion, newVersion = "0.5.0", "0.5.1"

func command(t *testing.T, name string, args ...string) {
	t.Helper()
	if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", name, err, out)
	}
}

// layout is how one system packages and installs ReadyShelf.
type layout struct {
	file string // the release file
	// pack makes the release file from a program.
	pack func(t *testing.T, program []byte) []byte
	// install puts the old program in place and returns its path.
	install func(t *testing.T, release []byte) string
}

func tarLayout() layout {
	name, _ := releaseFile(unpacked, runtime.GOARCH, newVersion)
	pack := func(t *testing.T, program []byte) []byte {
		var out bytes.Buffer
		z := gzip.NewWriter(&out)
		w := tar.NewWriter(z)
		for n, data := range map[string][]byte{"readyshelf": program, "kiwix-serve": []byte("reader")} {
			must(t, w.WriteHeader(&tar.Header{Name: "readyshelf-x/" + n, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}))
			w.Write(data)
		}
		must(t, w.Close())
		must(t, z.Close())
		return out.Bytes()
	}
	return layout{name, pack, func(t *testing.T, release []byte) string {
		dir := t.TempDir()
		archive := filepath.Join(dir, "a.tar.gz")
		must(t, os.WriteFile(archive, release, 0o644))
		app := filepath.Join(dir, "app")
		must(t, os.Mkdir(app, 0o755))
		must(t, untar(archive, app))
		return filepath.Join(app, "readyshelf")
	}}
}

func macLayout() layout {
	name, _ := releaseFile(macApp, runtime.GOARCH, newVersion)
	bundle := func(t *testing.T, dir string, program []byte) string {
		app := filepath.Join(dir, "ReadyShelf.app")
		macos := filepath.Join(app, "Contents", "MacOS")
		must(t, os.MkdirAll(macos, 0o755))
		must(t, os.WriteFile(filepath.Join(macos, "ReadyShelf"), program, 0o755))
		// macOS seals only real programs in that folder.
		must(t, os.WriteFile(filepath.Join(macos, "kiwix-serve"), program, 0o755))
		plist, err := os.ReadFile("packaging/Info.plist")
		must(t, err)
		// Not the real identifier, which macOS would remember.
		plist = bytes.ReplaceAll(plist, []byte("readyshelf</string>"), []byte("readyshelf.test</string>"))
		must(t, os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), plist, 0o644))
		// The menu bar icon, as packaging/build.sh makes it.
		menu := filepath.Join(app, "Contents", "Helpers", "ReadyShelfMenu.app", "Contents")
		must(t, os.MkdirAll(filepath.Join(menu, "MacOS"), 0o755))
		command(t, "clang", "-fobjc-arc", "-framework", "Cocoa", "-o", filepath.Join(menu, "MacOS", "ReadyShelfMenu"), "packaging/menubar.m")
		plist, err = os.ReadFile("packaging/Menu-Info.plist")
		must(t, err)
		plist = bytes.ReplaceAll(plist, []byte("readyshelf.menu</string>"), []byte("readyshelf.test.menu</string>"))
		must(t, os.WriteFile(filepath.Join(menu, "Info.plist"), plist, 0o644))
		command(t, "codesign", "--force", "--deep", "--sign", "-", app)
		return app
	}
	return layout{name, func(t *testing.T, program []byte) []byte {
		dir := t.TempDir()
		bundle(t, filepath.Join(dir, "image"), program)
		image := filepath.Join(dir, "a.dmg")
		command(t, "hdiutil", "create", "-quiet", "-volname", "ReadyShelf", "-srcfolder", filepath.Join(dir, "image"), "-format", "UDZO", image)
		data, err := os.ReadFile(image)
		must(t, err)
		return data
	}, func(t *testing.T, release []byte) string {
		dir := t.TempDir()
		image, mount := filepath.Join(dir, "a.dmg"), filepath.Join(dir, "disk")
		must(t, os.WriteFile(image, release, 0o644))
		command(t, "hdiutil", "attach", "-quiet", "-nobrowse", "-readonly", "-mountpoint", mount, image)
		defer exec.Command("hdiutil", "detach", "-quiet", "-force", mount).Run()
		must(t, copyTree(filepath.Join(mount, "ReadyShelf.app"), filepath.Join(dir, "ReadyShelf.app")))
		return filepath.Join(dir, "ReadyShelf.app", "Contents", "MacOS", "ReadyShelf")
	}}
}

func windowsLayout(t *testing.T) layout {
	if os.Getenv("READYSHELF_E2E") == "" {
		t.Skip("set READYSHELF_E2E=1 to run the real setup program")
	}
	nsis, err := exec.LookPath("makensis")
	if err != nil {
		nsis = `C:\Program Files (x86)\NSIS\makensis.exe`
	}
	name, _ := releaseFile(winSetup, runtime.GOARCH, newVersion)
	return layout{name, func(t *testing.T, program []byte) []byte {
		dir := t.TempDir()
		app, out := filepath.Join(dir, "app"), filepath.Join(dir, "setup.exe")
		must(t, os.Mkdir(app, 0o755))
		icon, err := os.ReadFile("packaging/readyshelf.ico")
		must(t, err)
		for n, data := range map[string][]byte{"readyshelf.exe": program, "kiwix-serve.exe": []byte("reader"), "readyshelf.ico": icon, "LICENSE": []byte("x")} {
			must(t, os.WriteFile(filepath.Join(app, n), data, 0o755))
		}
		script, err := filepath.Abs("packaging/windows.nsi")
		must(t, err)
		command(t, nsis, "/V2", "/DVERSION="+newVersion, "/DAPP="+app, "/DOUT="+out, script)
		data, err := os.ReadFile(out)
		must(t, err)
		return data
	}, func(t *testing.T, release []byte) string {
		dir := t.TempDir()
		installer, app := filepath.Join(dir, "setup.exe"), filepath.Join(dir, "Ready Shelf") // a space, as in many user names
		must(t, os.WriteFile(installer, release, 0o755))
		must(t, runSetup(installer, app))
		t.Cleanup(func() {
			exec.Command(filepath.Join(app, "uninstall.exe"), "/S").Run()
			time.Sleep(3 * time.Second)
		})
		return filepath.Join(app, "readyshelf.exe")
	}}
}

// twoPorts finds a free port whose neighbour is free too.
func twoPorts(t *testing.T) int {
	for range 50 {
		first, err := freePort()
		must(t, err)
		if l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(first+1)); err == nil {
			l.Close()
			return first
		}
	}
	t.Fatal("no two free ports")
	return 0
}

func TestUpdateForReal(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs ReadyShelf")
	}
	var lay layout
	switch runtime.GOOS {
	case "linux":
		lay = tarLayout()
	case "darwin":
		lay = macLayout()
	case "windows":
		lay = windowsLayout(t)
	default:
		t.Skip("no downloads for this system")
	}

	public, key, err := ed25519.GenerateKey(nil)
	must(t, err)
	// The pretend GitHub. What it offers is set once the programs are built.
	var (
		mu    sync.Mutex
		files map[string][]byte
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		offer := release{Tag: "v" + newVersion, Prerelease: true}
		for name := range files {
			offer.Assets = append(offer.Assets, releaseAsset{name, "http://" + r.Host + "/files/" + name})
		}
		switch {
		case r.URL.Path == "/releases":
			json.NewEncoder(w).Encode([]release{offer})
		case strings.HasPrefix(r.URL.Path, "/files/"):
			w.Write(files[strings.TrimPrefix(r.URL.Path, "/files/")])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	build := func(version string) []byte {
		out := filepath.Join(t.TempDir(), "readyshelf.exe")
		command(t, "go", "build", "-ldflags", "-X main.version="+version+" -X main.releaseAPI="+server.URL+
			" -X main.extraReleaseKey="+base64.StdEncoding.EncodeToString(public), "-o", out, ".")
		data, err := os.ReadFile(out)
		must(t, err)
		return data
	}
	older, newer := build(oldVersion), build(newVersion)
	// A program that starts and stops at once, as a bad release might.
	broken := func() []byte {
		dir := t.TempDir()
		src, out := filepath.Join(dir, "main.go"), filepath.Join(dir, "broken.exe")
		must(t, os.WriteFile(src, []byte("package main\n\nimport \"os\"\n\nfunc main() { os.Exit(3) }\n"), 0o644))
		command(t, "go", "build", "-o", out, src)
		data, err := os.ReadFile(out)
		must(t, err)
		return data
	}()
	publish := func(program []byte) {
		data := lay.pack(t, program)
		sums := []byte(sha(data) + "  " + lay.file + "\n")
		mu.Lock()
		defer mu.Unlock()
		files = map[string][]byte{lay.file: data, releasesig.SumsName: sums, releasesig.SignatureName: releasesig.Sign(key, sums)}
	}
	exe := lay.install(t, lay.pack(t, older))

	lib, port := t.TempDir(), twoPorts(t)
	must(t, os.WriteFile(filepath.Join(lib, settingsFile), []byte(`{"update_button":true,"no_search_index":true}`), 0o644))
	logPath := filepath.Join(t.TempDir(), "log")
	log, err := os.Create(logPath)
	must(t, err)
	t.Cleanup(func() {
		log.Close()
		if t.Failed() {
			text, _ := os.ReadFile(logPath)
			t.Logf("ReadyShelf said:\n%s", text)
		}
	})

	base := "http://localhost:" + strconv.Itoa(port)
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	page := func(path string) string {
		resp, err := client.Get(base + path)
		if err != nil {
			return ""
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return string(body)
	}
	version := func() string {
		resp, err := client.Get(base + "/ping")
		if err != nil {
			return ""
		}
		resp.Body.Close()
		return resp.Header.Get(versionHeader)
	}
	waitFor := func(what string, done func() bool) {
		t.Helper()
		for end := time.Now().Add(90 * time.Second); !done(); time.Sleep(200 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("waited too long for %s; the status page says:\n%s", what, page("/status"))
			}
		}
	}
	token := regexp.MustCompile(`name="token" value="([^"]+)"`)
	post := func(path string, form url.Values) {
		t.Helper()
		found := token.FindStringSubmatch(page("/settings"))
		if found == nil {
			t.Fatal("no token")
		}
		form.Set("token", found[1])
		req, err := http.NewRequest("POST", base+path, strings.NewReader(form.Encode()))
		must(t, err)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", base)
		resp, err := client.Do(req)
		must(t, err)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther && path != "/quit" {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("POST %s: %s\n%s", path, resp.Status, body)
		}
	}

	// The program that watched a change may not have looked for the last time
	// yet. It has no way to say so that is the same on every system.
	settle := func() { time.Sleep(2 * time.Second) }

	publish(broken) // the first try must fail safely
	cmd := exec.Command(exe, "--dir", lib, "--port", strconv.Itoa(port))
	// Marked, so that no browser is opened. Nothing but the pretend GitHub is
	// reached: the address for everything else leads nowhere.
	cmd.Env = append(os.Environ(), updatedMark+"=1", "HTTPS_PROXY=http://127.0.0.1:1")
	cmd.Stdout, cmd.Stderr = log, log
	must(t, cmd.Start())
	go cmd.Wait()
	t.Cleanup(func() {
		if version() != "" {
			post("/quit", url.Values{})
			time.Sleep(time.Second)
		}
		cmd.Process.Kill()
	})

	// The pages speak of the icon only once it is there.
	hasIcon := func() bool { return trayPlace == "" || strings.Contains(page("/"), "Quit ReadyShelf") }
	waitFor("the first start", func() bool { return version() == oldVersion && hasIcon() })
	waitFor("the button", func() bool { return strings.Contains(page("/"), `href="/update"`) })

	post("/update", url.Values{"version": {newVersion}})
	waitFor("the old version to come back", func() bool {
		return version() == oldVersion && strings.Contains(page("/"), "could not change to version "+newVersion)
	})

	publish(newer)
	waitFor("the button again", func() bool { return strings.Contains(page("/"), `href="/update"`) })
	post("/update", url.Values{"version": {newVersion}})
	waitFor("the new version", func() bool {
		return version() == newVersion && strings.Contains(page("/"), "ReadyShelf was updated")
	})
	waitFor("its icon", hasIcon)
	if !strings.Contains(page("/settings"), "Go back to version "+oldVersion) {
		t.Error("no way back")
	}

	settle()
	post("/update/back", url.Values{"version": {oldVersion}})
	waitFor("the previous version", func() bool { return version() == oldVersion })
	if !strings.Contains(page("/settings"), "Go back to version "+newVersion) {
		t.Error("no way forward again")
	}
	settle()
}

func sha(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
