package main

import (
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
)

// fakeGuide offers data as a PDF guide from the fake server's mirror.
func fakeGuide(f *fakeKiwix, a *App, data []byte) Book {
	f.items = append(f.items, item{name: "served", version: "2020-09", data: data})
	g := Book{Name: "guide-are-you-ready", Title: "Are You Ready?", Version: "2020-09",
		File: "guide-are-you-ready_2020-09.pdf", URL: f.URL + "/good/served_2020-09.zim",
		Size: int64(len(data)), SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
	a.guides = []Book{g}
	return g
}

func TestGuideDownloadReadAndRemove(t *testing.T) {
	f, a, _ := newFake(t, version1())
	data := []byte("%PDF-1.4 a guide")
	g := fakeGuide(f, a, data)
	s := newWeb(a, 8090, 8091, false)
	if !strings.Contains(s.page(t, "/add"), `value="`+g.Name+`"`) {
		t.Fatal("the guide is not offered")
	}
	s.submit(t, "/download", url.Values{"item": {g.Name}})
	wantFiles(t, a, map[string][]byte{g.File: data})

	link := "/guides/" + g.Name + ".pdf"
	if !strings.Contains(s.page(t, "/"), "http://localhost:8091"+link) {
		t.Error("no link on the home page")
	}
	w := send(s.contentHandler(), "GET", here, "localhost:8091", link, "", nil)
	if w.Code != 200 || w.Body.String() != string(data) || w.Header().Get("Content-Type") != "application/pdf" {
		t.Errorf("GET %s: %d %v", link, w.Code, w.Header())
	}
	if files, err := a.installedFiles(); err != nil || len(files) != 0 {
		t.Errorf("the reader was given %v %v", files, err)
	}
	s.submit(t, "/verify", url.Values{})
	if st := s.jobs.snapshot(); len(st.Damaged) != 0 || st.Error != "" {
		t.Errorf("status %+v", st)
	}
	s.submit(t, "/remove", url.Values{"item": {g.Name}})
	wantFiles(t, a, nil)
	if w := send(s.contentHandler(), "GET", here, "localhost:8091", link, "", nil); w.Code != 404 {
		t.Errorf("still served: %d", w.Code)
	}
}

func TestChangedGuideIsRefused(t *testing.T) {
	f, a, out := newFake(t, version1())
	g := fakeGuide(f, a, []byte("%PDF-1.4 as reviewed"))
	f.items[len(f.items)-1].data = []byte("%PDF-1.4 now changed")
	if err := a.installNames(ctx, []string{g.Name}, ""); err == nil {
		t.Fatal("accepted a changed file")
	}
	if !strings.Contains(out.String(), "does not match") {
		t.Errorf("unhelpful message: %s", out)
	}
	if _, err := os.Stat(a.path(g.File)); !os.IsNotExist(err) {
		t.Errorf("kept the changed file: %v", err)
	}
}

func TestOnlyKnownGuidesAreTrusted(t *testing.T) {
	f, a, _ := newFake(t)
	g := fakeGuide(f, a, []byte("%PDF-1.4 a guide"))
	listed := Installed{Name: g.Name, Version: g.Version, File: g.File, SHA256: g.SHA256}
	if !a.safeBook(listed) {
		t.Error("refused our own guide")
	}
	other := listed
	other.SHA256 = strings.Repeat("0", 64)
	if a.safeBook(other) {
		t.Error("trusted another file under a guide's name")
	}
}

// Every built-in guide must be offered, and safe to read back from a drive.
func TestBuiltinGuides(t *testing.T) {
	a := &App{guides: builtinGuides}
	offered := map[string]bool{}
	for _, topic := range topics {
		for _, r := range topic.Resources {
			offered[r.Name] = true
		}
	}
	for _, g := range builtinGuides {
		m := fileNamePattern.FindStringSubmatch(g.File)
		if !offered[g.Name] || m == nil || m[1] != g.Version || !isPDF(g.File) ||
			!strings.HasPrefix(g.File, "guide-") || !sha256Pattern.MatchString(g.SHA256) ||
			!strings.HasPrefix(g.URL, "https://") || g.Size <= 0 {
			t.Errorf("check the entry for %s", g.Name)
		}
		if !a.safeBook(Installed{Name: g.Name, Version: g.Version, File: g.File, SHA256: g.SHA256}) {
			t.Errorf("%s is not trusted", g.Name)
		}
	}
}
