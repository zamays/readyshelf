package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

const readerHelp = `ReadyShelf needs Kiwix's free reader, kiwix-serve (part of "kiwix-tools").
  Raspberry Pi, Debian, Ubuntu:  sudo apt install kiwix-tools
  Windows, macOS, other Linux:   download "kiwix-tools" for your system from
                                 https://download.kiwix.org/release/kiwix-tools/
                                 and unpack it in the same folder as readyshelf`

func findReader() (string, error) {
	if p := os.Getenv("READYSHELF_KIWIX_SERVE"); p != "" {
		return p, nil
	}
	name := "kiwix-serve"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if exe, err := os.Executable(); err == nil {
		// Beside the program (Windows, macOS, unpacked downloads), or in
		// ../lib/readyshelf (Linux packages).
		dir := filepath.Dir(exe)
		for _, d := range []string{dir, filepath.Join(dir, "..", "lib", "readyshelf")} {
			if p := readerNear(d, name); p != "" {
				return p, nil
			}
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	return "", errors.New(readerHelp)
}

// readerNear looks in dir and in an unpacked kiwix-tools folder inside it,
// including the doubled folder that Windows "Extract All" creates.
func readerNear(dir, name string) string {
	for _, pattern := range []string{name, "kiwix-tools*/" + name, "kiwix-tools*/kiwix-tools*/" + name} {
		found, _ := filepath.Glob(filepath.Join(dir, filepath.FromSlash(pattern)))
		if len(found) > 0 {
			return found[len(found)-1]
		}
	}
	return ""
}

// minReader is the oldest kiwix-serve that shows Kiwix's current maps.
// 3.3.0 and older list the map but cannot display it.
var minReader = [3]int{3, 4, 0}

var readerVersion = regexp.MustCompile(`kiwix-tools (\d+)\.(\d+)\.(\d+)`)

func oldReader(versionOutput string) (string, bool) {
	m := readerVersion.FindStringSubmatch(versionOutput)
	if m == nil {
		return "", false // unknown: do not alarm anyone
	}
	var v [3]int
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return strings.TrimPrefix(m[0], "kiwix-tools "), slices.Compare(v[:], minReader[:]) < 0
}

func readerWarning(ctx context.Context, reader string) string {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, reader, "--version").Output()
	if v, old := oldReader(string(out)); old {
		return fmt.Sprintf("Warning: your Kiwix reader is version %s. Maps need %d.%d.%d or newer.\nNewer versions: https://download.kiwix.org/release/kiwix-tools/", v, minReader[0], minReader[1], minReader[2])
	}
	return ""
}

func (a *App) installedFiles() ([]string, error) {
	l, err := a.LoadLibrary()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, b := range l.Books {
		if a.present(l, b) && !isPDF(b.File) { // the reader opens only ZIM files
			name, _ := a.locate(l, b)
			files = append(files, name)
		}
	}
	return files, nil
}

// signature changes when files are added, removed or replaced, even by a
// repaired copy with the same name.
func signature(files []string) string {
	var s strings.Builder
	for _, name := range files {
		if st, err := os.Stat(name); err == nil {
			fmt.Fprintln(&s, name, st.Size(), st.ModTime().UnixNano())
		}
	}
	return s.String()
}

// readerSteady is how long a restarted reader must run before the warning
// that it stopped is taken away.
const readerSteady = 3 * time.Second

// serve runs kiwix-serve on a private port until ctx ends. It restarts it when
// the library changes, including when another readyshelf command changes it,
// and when it stops by itself. The reader refuses to start if it cannot open
// one of the files, so such files are left out until the library changes.
func (a *App) serve(ctx context.Context, reader string, port int, report func(error)) {
	var current string
	var bad []string // files the reader refused
	failures := 0
	for ctx.Err() == nil {
		files, err := a.installedFiles()
		if now := signature(files); now != current {
			current, bad, failures = now, nil, 0
		}
		files = slices.DeleteFunc(files, func(f string) bool { return slices.Contains(bad, f) })
		if err != nil || len(files) == 0 {
			if err == nil {
				err = leftOut(bad)
			}
			report(err)
			a.waitForChange(ctx, current)
			continue
		}
		// --nodatealiases keeps bookmarks working after an update.
		args := []string{"--nodatealiases", "--address", "127.0.0.1", "--port", strconv.Itoa(port)}
		runCtx, stop := context.WithCancel(ctx)
		cmd := exec.CommandContext(runCtx, reader, append(args, files...)...)
		var errOut bytes.Buffer
		cmd.Stderr = &errOut
		changed := make(chan struct{})
		go func(was string) { a.waitForChange(runCtx, was); close(changed) }(current)

		note := leftOut(bad)
		if failures == 0 {
			report(note)
		}
		started := time.Now()
		steady := time.AfterFunc(readerSteady, func() { report(note) })
		exited := make(chan error, 1)
		if err := cmd.Start(); err != nil {
			exited <- err
		} else {
			go func() { exited <- cmd.Wait() }()
		}
		select {
		case err := <-exited:
			steady.Stop()
			if ctx.Err() != nil {
				break
			}
			if name := refused(errOut.String(), files); name != "" {
				bad = append(slices.Clone(bad), name)
				break
			}
			if time.Since(started) > time.Minute {
				failures = 0
			}
			failures++
			report(fmt.Errorf("The library cannot be opened right now. ReadyShelf keeps trying. The reader stopped (%v): %s", err, strings.TrimSpace(errOut.String())))
			select {
			case <-changed:
			case <-time.After(time.Second << min(failures-1, 6)): // up to a minute
			}
		case <-changed:
			steady.Stop()
			stop()
			<-exited
		}
		stop()
	}
}

// refused finds the file that the reader said it could not open. Only the name
// is compared, as the reader may write the rest of the path differently.
func refused(errOut string, files []string) string {
	for _, line := range strings.Split(errOut, "\n") {
		if !strings.Contains(line, "Unable to add") {
			continue
		}
		for _, f := range files {
			if name := filepath.Base(f); strings.Contains(line, "/"+name) || strings.Contains(line, `\`+name) {
				return f
			}
		}
	}
	return ""
}

// leftOut explains that files could not be opened, or is nil if there are none.
func leftOut(files []string) error {
	if len(files) == 0 {
		return nil
	}
	var names []string
	for _, f := range files {
		names = append(names, filepath.Base(f))
	}
	return fmt.Errorf("Some items cannot be opened and may be damaged: %s. Check files for damage to repair them.", strings.Join(names, ", "))
}

func (a *App) waitForChange(ctx context.Context, current string) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
		a.reconnect()
		files, err := a.installedFiles()
		if err == nil && signature(files) != current {
			return
		}
	}
}

func listen(port int, lan bool) (net.Listener, error) {
	host := "127.0.0.1"
	if lan {
		host = ""
	}
	l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("port %d is already in use; is ReadyShelf already running? Otherwise choose another with --port", port)
	}
	return l, nil
}

// freePort picks an unused port for the reader.
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// lanAddresses lists where other devices on the network can reach us.
func lanAddresses(port int) []string {
	var urls []string
	addrs, _ := net.InterfaceAddrs()
	for _, addr := range addrs {
		if n, ok := addr.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			urls = append(urls, fmt.Sprintf("http://%s:%d/", n.IP, port))
		}
	}
	return urls
}

// alreadyRunning reports whether ReadyShelf itself is on this port, and its
// version. Copies older than the header that carries it give "".
func (a *App) alreadyRunning(ctx context.Context, port int) (running bool, theirs string) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/ping", port), nil)
	if err != nil {
		return false, ""
	}
	// Never through an internet proxy.
	resp, err := (&http.Client{Transport: &http.Transport{}}).Do(req)
	if err != nil {
		return false, ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 32))
	return string(body) == pingReply, resp.Header.Get(versionHeader)
}

// otherCopy explains that a different ReadyShelf is in the way. Opening this
// one would only show that one again.
func otherCopy(theirs string) error {
	which := "An older copy of ReadyShelf"
	if theirs != "" {
		which = "A different version of ReadyShelf (" + theirs + ")"
	}
	return errors.New(which + " is still running. Press \"Close ReadyShelf\" at the bottom of its page, then open ReadyShelf again. If it starts with the computer, restart it instead.")
}

const (
	pingReply     = "readyshelf"
	versionHeader = "Readyshelf-Version"
)

func inMacApp() bool {
	exe, _ := os.Executable()
	return runtime.GOOS == "darwin" && strings.Contains(exe, ".app/Contents/MacOS/")
}

// showError puts up a message box for the Mac app, which has no terminal.
func showError(err error) {
	if !inMacApp() {
		return
	}
	// The message is passed as an argument, never as part of the script.
	exec.Command("osascript", "-e", "on run argv",
		"-e", `display alert "ReadyShelf could not start" message (item 1 of argv)`,
		"-e", "end run", err.Error()).Run()
}

func openBrowser(url string) {
	switch runtime.GOOS {
	case "windows":
		exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		exec.Command("open", url).Start()
	default:
		if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
			exec.Command("xdg-open", url).Start()
		}
	}
}
