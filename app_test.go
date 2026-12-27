package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type item struct {
	name, edition, version, title string
	data                          []byte
}

func (i item) file() string { return bookKey(i.name, i.edition) + "_" + i.version + ".zim" }

// fakeKiwix imitates the catalog, the metalinks and two mirrors.
type fakeKiwix struct {
	*httptest.Server
	items   []item
	badHash bool
	goodHit func(w http.ResponseWriter, r *http.Request, data []byte)
}

func newFake(t *testing.T, items ...item) (*fakeKiwix, *App, *bytes.Buffer) {
	f := &fakeKiwix{items: items}
	f.goodHit = func(w http.ResponseWriter, r *http.Request, data []byte) {
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	}
	f.Server = httptest.NewTLSServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.Close)
	out := &bytes.Buffer{}
	return f, &App{dir: t.TempDir(), catalogURL: f.URL, client: f.Client(), out: out, retryDelay: time.Millisecond,
		freeSpace: func(string) (int64, bool) { return 1 << 50, true }, isFAT32: func(string) bool { return false }}, out
}

func (f *fakeKiwix) handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/entries" {
		fmt.Fprint(w, `<feed xmlns="http://www.w3.org/2005/Atom">`)
		for _, i := range f.items {
			fmt.Fprintf(w, `<entry><title>%s</title><name>%s</name><flavour>%s</flavour><language>eng</language>
			<link type="application/x-zim" href="%s/dl/%s" length="%d"/></entry>`, i.title, i.name, i.edition, f.URL, i.file(), len(i.data))
		}
		fmt.Fprint(w, `</feed>`)
		return
	}
	for _, i := range f.items {
		switch r.URL.Path {
		case "/dl/" + i.file() + ".meta4":
			sum := sha256.Sum256(i.data)
			if f.badHash {
				sum[0]++
			}
			fmt.Fprintf(w, `<metalink xmlns="urn:ietf:params:xml:ns:metalink"><file name="x"><size>%d</size>
			<hash type="md5">zz</hash><hash type="sha-256">%x</hash><pieces><hash>aa</hash></pieces>
			<url>%s/broken/%s</url><url>%s/good/%s</url></file></metalink>`, len(i.data), sum, f.URL, i.file(), f.URL, i.file())
			return
		case "/good/" + i.file():
			f.goodHit(w, r, i.data)
			return
		}
	}
	http.NotFound(w, r)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantFiles(t *testing.T, a *App, want map[string][]byte) {
	t.Helper()
	entries, err := os.ReadDir(a.dir)
	must(t, err)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".zim") {
			if _, ok := want[e.Name()]; !ok {
				t.Errorf("unexpected file %s", e.Name())
			}
		}
	}
	for name, data := range want {
		if got, err := os.ReadFile(a.path(name)); err != nil || !bytes.Equal(got, data) {
			t.Errorf("%s: wrong content (err %v)", name, err)
		}
	}
}

func version1() item {
	return item{"wikipedia_en_all", "nopic", "2026-08", "Wikipedia", []byte("old text")}
}
func version2() item {
	return item{"wikipedia_en_all", "nopic", "2026-12", "Wikipedia", bytes.Repeat([]byte("new"), 1<<20)}
}

var ctx = context.Background()

func TestInstallThenUpdateReplacesOldFile(t *testing.T) {
	f, a, _ := newFake(t, version1())
	must(t, a.installNames(ctx, []string{"en"}, "")) // also covers falling back from the broken mirror
	wantFiles(t, a, map[string][]byte{version1().file(): version1().data})

	f.items = []item{version2()}
	must(t, a.updateNames(ctx, nil))
	wantFiles(t, a, map[string][]byte{version2().file(): version2().data})
	l, err := a.LoadLibrary()
	must(t, err)
	if len(l.Books) != 1 || l.Books[0].Version != "2026-12" || len(l.Obsolete) != 0 {
		t.Errorf("library = %+v", l)
	}
}

func TestDamagedUpdateKeepsOldVersion(t *testing.T) {
	f, a, _ := newFake(t, version1())
	must(t, a.installNames(ctx, []string{"en"}, ""))
	f.items, f.badHash = []item{version2()}, true
	if err := a.updateNames(ctx, nil); err == nil {
		t.Fatal("damaged download was accepted")
	}
	wantFiles(t, a, map[string][]byte{version1().file(): version1().data})
}

func TestResume(t *testing.T) {
	v := version2()
	for name, part := range map[string][]byte{
		"partial":  v.data[:1000],
		"complete": v.data,
		"too long": append(append([]byte{}, v.data...), "extra"...),
	} {
		t.Run(name, func(t *testing.T) {
			f, a, _ := newFake(t, v)
			var ranges []string
			serve := f.goodHit
			f.goodHit = func(w http.ResponseWriter, r *http.Request, d []byte) {
				ranges = append(ranges, r.Header.Get("Range"))
				serve(w, r, d)
			}
			must(t, os.WriteFile(a.path(v.file()+".part"), part, 0o644))
			must(t, a.installNames(ctx, []string{"en"}, ""))
			wantFiles(t, a, map[string][]byte{v.file(): v.data})
			want := map[string]string{"partial": "[bytes=1000-]", "complete": "[]", "too long": "[]"}[name]
			if got := fmt.Sprint(ranges); got != want {
				t.Errorf("ranges = %s, want %s", got, want)
			}
		})
	}
}

func TestDroppedConnectionContinues(t *testing.T) {
	v := version2()
	f, a, _ := newFake(t, v)
	serve, drops := f.goodHit, 0
	f.goodHit = func(w http.ResponseWriter, r *http.Request, d []byte) {
		if drops++; drops <= 2 && r.Header.Get("Range") == "" {
			w.Header().Set("Content-Length", fmt.Sprint(len(d)))
			w.Write(d[:500000])
			panic(http.ErrAbortHandler)
		}
		serve(w, r, d)
	}
	f.Config.ErrorLog = nil
	must(t, a.installNames(ctx, []string{"en"}, ""))
	wantFiles(t, a, map[string][]byte{v.file(): v.data})
}

func TestMirrorIgnoringRangeIsNotAppended(t *testing.T) {
	v := version2()
	f, a, _ := newFake(t, v)
	f.goodHit = func(w http.ResponseWriter, r *http.Request, d []byte) { w.Write(d) }
	must(t, os.WriteFile(a.path(v.file()+".part"), v.data[:1000], 0o644))
	if err := a.installNames(ctx, []string{"en"}, ""); err == nil {
		t.Fatal("expected an error")
	}
	if got, _ := os.ReadFile(a.path(v.file() + ".part")); len(got) != 1000 {
		t.Errorf("part is now %d bytes", len(got))
	}
}

// launch simulates the update prompt shown when the app opens.
func launch(a *App, answers string) {
	a.in = newInput(strings.NewReader(answers))
	a.offerUpdates(ctx)
}

func TestLaunchOnlyUpdatesWhenTold(t *testing.T) {
	for _, tc := range []struct {
		answer  string
		updated bool
		asks    int // prompts over two launches
	}{{"", false, 2}, {"\n", false, 2}, {"n\n", false, 2}, {"s\n", false, 1}, {"u\n", true, 1}} {
		t.Run(fmt.Sprintf("%q", tc.answer), func(t *testing.T) {
			f, a, out := newFake(t, version1())
			must(t, a.installNames(ctx, []string{"en"}, ""))
			f.items = []item{version2()}
			launch(a, tc.answer)
			launch(a, "")
			want := version1()
			if tc.updated {
				want = version2()
			}
			wantFiles(t, a, map[string][]byte{want.file(): want.data})
			if got := strings.Count(out.String(), "[u]pdate"); got != tc.asks {
				t.Errorf("asked %d times, want %d", got, tc.asks)
			}
		})
	}
}

func TestLaunchOffline(t *testing.T) {
	f, a, out := newFake(t, version1())
	must(t, a.installNames(ctx, []string{"en"}, ""))
	f.Close()
	launch(a, "u\n")
	if !strings.Contains(out.String(), "still works offline") {
		t.Error("no offline message")
	}
}

func TestSetup(t *testing.T) {
	en := version1()
	water := item{"zimgit-water_en", "", "2024-08", "Water", []byte("water")}
	canada := item{"maps_en_canada", "", "2026-06", "Canada", []byte("map")}
	world := item{"maps_en_all", "", "2026-06", "World", []byte("globe")}
	_, a, out := newFake(t, en, water, canada, world)
	a.in = newInput(strings.NewReader("xx\nen\n1\n1\nn\nCanada\n1\nn\ny\n"))
	must(t, a.setup(ctx))
	wantFiles(t, a, map[string][]byte{en.file(): en.data, water.file(): water.data, canada.file(): canada.data})
	if t.Failed() {
		t.Log(out.String())
	}
}

func TestSetupWorldMap(t *testing.T) {
	canada := item{"maps_en_canada", "", "2026-06", "Canada", []byte("map")}
	world := item{"maps_en_all", "", "2026-06", "World", []byte("globe")}
	_, a, _ := newFake(t, canada, world)
	a.in = newInput(strings.NewReader("\ny\nn\ny\n")) // no Wikipedia, yes world, no PDFs, start
	must(t, a.setup(ctx))
	wantFiles(t, a, map[string][]byte{world.file(): world.data})
}

func TestSetupDownloadsNothingWithoutYes(t *testing.T) {
	_, a, _ := newFake(t, version1())
	a.in = newInput(strings.NewReader("en\n1\n\nn\nn\n"))
	must(t, a.setup(ctx))
	wantFiles(t, a, nil)
}

func TestRemove(t *testing.T) {
	_, a, _ := newFake(t, version1())
	must(t, a.installNames(ctx, []string{"en"}, ""))
	must(t, a.remove([]string{"en"}))
	wantFiles(t, a, nil)
}

func TestLockBlocksSecondCommand(t *testing.T) {
	_, a, _ := newFake(t, version1())
	must(t, a.withLock(func() error {
		if a.withLock(func() error { return nil }) == nil {
			t.Error("second lock succeeded")
		}
		return nil
	}))
	must(t, a.withLock(func() error { return nil }))
}

func TestCatalogRejectsUnsafeEntries(t *testing.T) {
	feed := `<feed>`
	for _, href := range []string{"http://x/a_2026-01.zim", "https://x/..%5Ca_2026-01.zim", "https://x/a.zim", "https://x/a%00_2026-01.zim"} {
		feed += `<entry><name>a</name><link type="application/x-zim" length="5" href="` + href + `"/></entry>`
	}
	if books, err := parseCatalog(strings.NewReader(feed + `</feed>`)); err == nil {
		t.Errorf("accepted %+v", books)
	}
}

func TestSuggestionsAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, topic := range topics {
		for _, r := range topic.Resources {
			if k := bookKey(r.Name, r.Edition); seen[k] || r.About == "" {
				t.Errorf("bad suggestion %s", k)
			} else {
				seen[k] = true
			}
		}
	}
}

func TestPlanIsNotOverwritten(t *testing.T) {
	_, a, _ := newFake(t)
	must(t, a.savePlan())
	must(t, os.WriteFile(a.path(planFile), []byte("filled in"), 0o644))
	must(t, a.savePlan())
	if got, _ := os.ReadFile(a.path(planFile)); string(got) != "filled in" {
		t.Error("the filled-in plan was overwritten")
	}
}

func TestReaderNear(t *testing.T) {
	for _, sub := range []string{"", "kiwix-tools_win-x86_64-4.0.0", "kiwix-tools_x/kiwix-tools_x"} {
		dir := t.TempDir()
		if got := readerNear(dir, "kiwix-serve"); got != "" {
			t.Errorf("found %s in an empty folder", got)
		}
		want := filepath.Join(dir, filepath.FromSlash(sub), "kiwix-serve")
		must(t, os.MkdirAll(filepath.Dir(want), 0o755))
		must(t, os.WriteFile(want, nil, 0o755))
		if got := readerNear(dir, "kiwix-serve"); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestInterruptedSetupIsOffered(t *testing.T) {
	en := version2()
	water := item{"zimgit-water_en", "", "2024-08", "Water", []byte("water")}
	for answer, wantPending := range map[string]int{"c\n": 0, "n\n": 1, "": 1, "f\n": 0} {
		t.Run(fmt.Sprintf("%q", answer), func(t *testing.T) {
			f, a, _ := newFake(t, water, en)
			stopCtx, stop := context.WithCancel(ctx)
			serve := f.goodHit
			f.goodHit = func(w http.ResponseWriter, r *http.Request, d []byte) {
				if len(d) < 100 {
					serve(w, r, d)
					return
				}
				w.Header().Set("Content-Length", fmt.Sprint(len(d)))
				w.Write(d[:500000])
				w.(http.Flusher).Flush()
				time.Sleep(50 * time.Millisecond)
				stop() // the user presses Ctrl+C
				<-r.Context().Done()
			}
			if err := a.installNames(stopCtx, []string{"zimgit-water_en", "en"}, ""); err == nil {
				t.Fatal("expected an interruption")
			}
			f.goodHit = serve
			l, err := a.LoadLibrary()
			must(t, err)
			if fmt.Sprint(l.Pending) != "[wikipedia_en_all_nopic]" || len(l.Books) != 1 {
				t.Fatalf("after interruption: %+v", l)
			}
			a.in = newInput(strings.NewReader(answer))
			must(t, a.offerPending(ctx, l.Pending))
			l, err = a.LoadLibrary()
			must(t, err)
			if len(l.Pending) != wantPending {
				t.Errorf("pending = %v", l.Pending)
			}
			want := map[string][]byte{water.file(): water.data}
			switch answer {
			case "c\n":
				want[en.file()] = en.data
			case "n\n", "":
				want[en.file()+".part"] = en.data[:500000]
			}
			wantFiles(t, a, want)
		})
	}
}
