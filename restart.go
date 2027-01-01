package main

// Restarting into another version. The old program stays until the new one has
// answered properly, and puts itself back if it does not.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const (
	// updatedMark is set for a program started by an update: it opens no new
	// browser tab and puts up no message box.
	updatedMark = "READYSHELF_UPDATED"
	resultFile  = "update.json"
	startLimit  = 2 * time.Minute // a virus scanner may look first
	resultLife  = time.Hour       // how long the pages say how it went
)

// pendingUpdate is what to do once the pages and the reader have closed.
type pendingUpdate struct {
	staged     stagedUpdate // for going back, only staged.in and staged.version
	back       bool
	needReader bool     // the reader worked, so it must work afterwards
	lock       *os.File // on the library, so that nothing downloads meanwhile
}

// updateResult is what the pages say after a restart.
type updateResult struct {
	Version string    `json:"version"` // the one hoped for
	OK      bool      `json:"ok"`
	Problem string    `json:"problem,omitempty"`
	When    time.Time `json:"when"`
}

func (a *App) saveResult(version string, problem error) {
	r := updateResult{Version: version, OK: problem == nil, When: time.Now()}
	if problem != nil {
		r.Problem = problem.Error()
	}
	if err := a.writeJSON(resultFile, r); err != nil {
		fmt.Fprintln(a.out, err)
	}
}

// lastUpdate is the result to show, if it is recent and still true.
func (a *App) lastUpdate() *updateResult {
	var r updateResult
	data, err := os.ReadFile(a.path(resultFile))
	if err != nil || json.Unmarshal(data, &r) != nil || time.Since(r.When) > resultLife || r.OK && r.Version != a.version {
		return nil
	}
	return &r
}

// restart swaps the versions, starts the other one and watches it. Either way
// a ReadyShelf is running when it returns.
func (a *App) restart(ctx context.Context, p *pendingUpdate, port int) error {
	in := p.staged.in
	setup := a.runSetup
	if setup == nil {
		setup = runSetup
	}
	var undo func() error
	var err error
	if p.back {
		undo, err = swapBack(in)
	} else {
		undo, err = swap(p.staged, setup)
	}
	p.lock.Close() // the new program needs the library
	if err != nil {
		a.saveResult(p.staged.version, err)
		fmt.Fprintln(a.out, "ReadyShelf could not be updated:", err)
		_, err := a.startProgram(in.exe, false)
		return err
	}
	previous := a.version
	// Written first: the new program's first page reads them.
	a.saveResult(p.staged.version, nil)
	if err := a.keepPrevious(in, previous); err != nil {
		fmt.Fprintln(a.out, err)
	}
	child, err := a.startProgram(in.exe, p.back)
	if err == nil {
		err = a.waitUntilStarted(ctx, child, p, port)
		if err != nil {
			child.stop()
		}
	}
	if err == nil {
		fmt.Fprintf(a.out, "ReadyShelf %s has started.\n", p.staged.version)
		if in.kind == winSetup {
			setWindowsVersion(p.staged.version)
		}
		return os.RemoveAll(in.stagingDir())
	}
	fmt.Fprintf(a.out, "ReadyShelf %s did not start properly (%v). Going back.\n", p.staged.version, err)
	a.saveResult(p.staged.version, fmt.Errorf("the new version did not start properly: %w", err))
	if err := undo(); err != nil {
		return fmt.Errorf("could not put the old version back; download ReadyShelf again: %w", err)
	}
	if p.back { // it is still kept, so can be tried again
		a.keepPrevious(in, p.staged.version)
	} else {
		os.Remove(a.path(previousFile))
	}
	if in.kind == winSetup {
		setWindowsVersion(previous)
	}
	_, err = a.startProgram(in.exe, false)
	return err
}

type childProcess struct {
	cmd    *exec.Cmd
	exited chan error
}

// startProgram runs the program with the options this one was given. Versions
// before the icon need a window on Windows, or nothing would show them running.
func (a *App) startProgram(exe string, window bool) (*childProcess, error) {
	cmd := exec.Command(exe, a.argv...)
	cmd.Env = append(os.Environ(), updatedMark+"=1")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	runsAlone(cmd, window)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &childProcess{cmd, make(chan error, 1)}
	go func() { c.exited <- cmd.Wait() }()
	return c, nil
}

// stop ends the new program and the reader it started.
func (c *childProcess) stop() {
	select {
	case <-c.exited:
		return
	default:
	}
	interrupt(c.cmd.Process)
	select {
	case <-c.exited:
	case <-time.After(10 * time.Second):
		c.cmd.Process.Kill()
		<-c.exited
	}
}

// waitUntilStarted returns once the new program answers with the version
// expected, shows its home page and, if this one could, runs the reader.
func (a *App) waitUntilStarted(ctx context.Context, c *childProcess, p *pendingUpdate, port int) error {
	limit := startLimit
	if a.startLimit > 0 {
		limit = a.startLimit
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	client := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second} // never through a proxy
	get := func(port int, path string) (status int, version, body string) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), nil)
		if err != nil {
			return 0, "", ""
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, "", ""
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
		return resp.StatusCode, resp.Header.Get(versionHeader), string(data)
	}
	problem := errors.New("it did not answer")
	answered := false // as the version expected
	for {
		select {
		case err := <-c.exited:
			c.exited <- err
			if err == nil && answered {
				return nil // someone pressed "Close ReadyShelf"
			}
			return fmt.Errorf("it stopped: %v", cmp.Or(err, errors.New("it closed at once")))
		case <-ctx.Done():
			return problem
		case <-time.After(300 * time.Millisecond):
		}
		_, version, body := get(port, "/ping")
		if body != pingReply {
			continue
		}
		if version != p.staged.version {
			problem = fmt.Errorf("it says it is version %s", version)
			continue
		}
		if status, _, _ := get(port, "/"); status != http.StatusOK {
			problem = errors.New("its home page does not open")
			continue
		}
		answered = true // closing it from here on is someone's choice
		if status, _, _ := get(port+1, "/"); p.needReader && (status == 0 || status >= 500) {
			problem = errors.New("the library reader did not start")
		} else {
			return nil
		}
	}
}

// startedByUpdate reads the mark once, so that programs started later by this
// one do not have it.
var startedByUpdate = func() bool {
	on := os.Getenv(updatedMark) != ""
	os.Unsetenv(updatedMark)
	return on
}()

// selfUpdate is the command for a computer with no screen. It downloads and
// checks a .deb and says how to install it.
func (a *App) selfUpdate(ctx context.Context) error {
	if !a.checksReleases() {
		return errors.New("this is a test build, so it does not check for a newer ReadyShelf")
	}
	r, err := a.newerRelease(ctx, a.loadSettings().Prereleases)
	if err != nil {
		return fmt.Errorf("could not check for a newer ReadyShelf: %w", err)
	}
	if r == nil {
		fmt.Fprintln(a.out, "ReadyShelf is up to date.")
		return nil
	}
	in, _, err := a.canUpdate(r)
	if err != nil || in.kind != linuxDeb {
		name, link := releaseNotice(r)
		fmt.Fprintf(a.out, "ReadyShelf %s is available: %s\n", name, link)
		if err == nil {
			fmt.Fprintln(a.out, "This command installs only the Linux package. Use \"Update now\" in ReadyShelf (turn it on in Settings), or download it.")
			return nil
		}
		return err
	}
	fmt.Fprintln(a.out, "Downloading ReadyShelf", plainVersion(r.Tag), "...")
	commands, err := a.fetchPackage(ctx, r)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Checked. To install it, run:\n\n  %s\n", strings.Join(commands, "\n  "))
	return nil
}

// fetchPackage downloads the .deb into the library folder and returns the
// commands that install it. ReadyShelf never runs sudo itself.
func (a *App) fetchPackage(ctx context.Context, r *release) ([]string, error) {
	_, file, err := a.canUpdate(r)
	if err != nil {
		return nil, err
	}
	dir := a.path("updates")
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	deb, err := a.fetchRelease(ctx, r, file, dir)
	if err != nil {
		return nil, err
	}
	commands := []string{"sudo apt install " + shellQuote(deb)}
	if runtime.GOOS == "linux" {
		commands = append(commands, "sudo systemctl try-restart 'readyshelf@*'")
	}
	return commands, nil
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
