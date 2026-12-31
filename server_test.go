package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The tests start this program again in place of kiwix-serve.
const fakeReaderEnv = "READYSHELF_TEST_READER"

func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == readPDFCommand {
		os.Exit(readPDFChild(os.Args[2], os.Stdout))
	}
	if dir := os.Getenv(fakeReaderEnv); dir != "" {
		fakeReader(dir)
	}
	os.Exit(m.Run())
}

// fakeReader notes each start in dir, keeps its files open, refuses one that
// says "rot", and stops once if there is a file named crash in dir.
func fakeReader(dir string) {
	var names []string
	for _, arg := range os.Args[1:] {
		if !strings.HasSuffix(arg, ".zim") {
			continue
		}
		f, err := os.Open(arg)
		data := make([]byte, 3)
		if err == nil {
			io.ReadFull(f, data)
		}
		if err != nil || string(data) == "rot" {
			fmt.Fprintf(os.Stderr, "Unable to add '%s' to the internal library.\n", arg)
			os.Exit(1)
		}
		names = append(names, filepath.Base(arg))
	}
	log, _ := os.OpenFile(filepath.Join(dir, "log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	fmt.Fprintln(log, strings.Join(names, " "))
	log.Close()
	for os.Remove(filepath.Join(dir, "crash")) != nil {
		time.Sleep(20 * time.Millisecond)
	}
	os.Exit(1)
}

// startReader runs serve with the fake reader until the test ends. started
// waits for the reader's next start and gives the files it opened.
func startReader(t *testing.T, s *web) (dir string, started func() string) {
	dir = t.TempDir()
	t.Setenv(fakeReaderEnv, dir)
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { s.a.serve(ctx, os.Args[0], 1, s.reportReader); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	seen := 0
	return dir, func() string {
		t.Helper()
		for range 500 {
			data, _ := os.ReadFile(filepath.Join(dir, "log"))
			if lines := strings.Split(string(data), "\n"); len(lines) > seen+1 {
				seen++
				return lines[seen-1]
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("the reader did not start again; it had started %d time(s)", seen)
		return ""
	}
}

func (s *web) waitForWarning(t *testing.T, want string) {
	t.Helper()
	got := ""
	for range 500 {
		s.mu.Lock()
		got = s.readerError
		s.mu.Unlock()
		if want == "" && got == "" || want != "" && strings.Contains(got, want) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("warning = %q, want %q", got, want)
}

func TestReaderStartsAgainAfterStopping(t *testing.T) {
	_, a, _ := newFake(t, version1())
	must(t, a.installNames(ctx, []string{"en"}, ""))
	s := newWeb(a, 8090, 8091, false)
	dir, started := startReader(t, s)
	started()
	must(t, os.WriteFile(filepath.Join(dir, "crash"), nil, 0o644))
	s.waitForWarning(t, "keeps trying")
	started()
	s.waitForWarning(t, "")
}

func TestDamagedFileDoesNotStopTheRest(t *testing.T) {
	_, a, _ := newFake(t, version2(), water())
	must(t, a.installNames(ctx, []string{"en", waterKey}, ""))
	must(t, os.WriteFile(a.path(version2().file()), []byte("rot"), 0o644))
	s := newWeb(a, 8090, 8091, false)
	_, started := startReader(t, s)
	if got := started(); got != water().file() {
		t.Errorf("reader opened %q", got)
	}
	s.waitForWarning(t, version2().file())
	contains(t, s.page(t, "/"), "may be damaged")

	// Repairing it brings it back, though its name stays the same.
	s.submit(t, "/repair", url.Values{"item": {version2().asBook().Key()}})
	if got := started(); got != version2().file()+" "+water().file() {
		t.Errorf("after the repair the reader opened %q", got)
	}
	s.waitForWarning(t, "")
}

func (i item) asBook() Book { return Book{Name: i.name, Edition: i.edition} }

// Windows does not replace a file that the reader has open.
func TestRepairWhileReading(t *testing.T) {
	for _, stuck := range []bool{false, true} {
		t.Run(fmt.Sprintf("stuck=%v", stuck), func(t *testing.T) {
			_, a, _ := newFake(t, version2(), water())
			must(t, a.installNames(ctx, []string{"en", waterKey}, ""))
			before, err := a.LoadLibrary()
			must(t, err)
			final := a.path(version2().file())
			must(t, os.WriteFile(final, []byte("bad"), 0o644))
			a.deleteRetries = 20
			if stuck {
				a.deleteRetries = 1
			}
			a.rename = func(from, to string) error {
				l, err := a.LoadLibrary()
				if err != nil || stuck || l.Find(version2().asBook().Key()) != nil {
					return errors.New("in use")
				}
				return os.Rename(from, to)
			}
			s := newWeb(a, 8090, 8091, false)
			_, started := startReader(t, s)
			started()
			s.submit(t, "/repair", url.Values{"item": {version2().asBook().Key()}})
			if failed := s.jobs.snapshot().Error != ""; failed != stuck {
				t.Errorf("job = %+v", s.jobs.snapshot())
			}
			if !stuck {
				wantFiles(t, a, map[string][]byte{version2().file(): version2().data, water().file(): water().data})
			}
			after, err := a.LoadLibrary()
			must(t, err)
			if !slices.Equal(after.Books, before.Books) || len(after.Pending) != 0 {
				t.Errorf("library = %+v, want %+v", after, before)
			}
		})
	}
}

// stopSoon is stopped after it has been looked at once, which is while the file
// is being read.
type stopSoon struct {
	context.Context
	looks int
}

func (c *stopSoon) Err() error {
	if c.looks++; c.looks > 1 {
		return context.Canceled
	}
	return nil
}

func TestStopWhileCheckingUnfinishedDownload(t *testing.T) {
	_, a, _ := newFake(t)
	v := version2()
	must(t, os.WriteFile(a.path(v.file()+".part"), v.data, 0o644))
	err := a.download(&stopSoon{Context: ctx}, a.dir, Book{File: v.file()}, int64(len(v.data)), "", nil, nil)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(a.path(v.file() + ".part")); err != nil {
		t.Error("the unfinished download was not kept")
	}
}
