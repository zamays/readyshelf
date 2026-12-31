package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// testPDF has one page for each text. Text has no brackets or backslashes.
func testPDF(pages ...string) []byte {
	var b, kids strings.Builder
	b.WriteString("%PDF-1.4\n1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n3 0 obj << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> endobj\n")
	for i, p := range pages {
		page, text := "", 4+2*i
		for line := range strings.SplitSeq(p, "\n") {
			page += "(" + line + ") Tj T* "
		}
		page = "BT /F1 12 Tf 14 TL " + page + "ET"
		fmt.Fprintf(&kids, "%d 0 R ", text+1)
		fmt.Fprintf(&b, "%d 0 obj << /Length %d >> stream\n%s\nendstream endobj\n%d 0 obj << /Type /Page /Parent 2 0 R /Contents %d 0 R >> endobj\n", text, len(page), page, text+1, text)
	}
	fmt.Fprintf(&b, "2 0 obj << /Type /Pages /Kids [ %s] /Resources << /Font << /F1 3 0 R >> >> >> endobj\ntrailer << /Root 1 0 R >>\n", kids.String())
	return []byte(b.String())
}

// filler makes a page long enough not to look like a scan.
const filler = "\nRead all of these safety instructions before use and keep them near the machine so that everyone who works with it can find them again"

// testZIM lists the items, as a Kiwix download does. Their contents come from
// the reader.
func testZIM(items ...zimItem) []byte {
	le := binary.LittleEndian
	types := []string{"text/html", "application/pdf", "application/json", "video/webm", "image/png"}
	b := make([]byte, 80)
	le.PutUint32(b, 72173914)
	le.PutUint16(b[4:], 6)
	le.PutUint16(b[6:], 2)
	le.PutUint32(b[24:], uint32(len(items)))
	le.PutUint64(b[56:], 80)
	b = append(b, strings.Join(types, "\x00")+"\x00\x00"...)
	var list []byte
	for _, i := range items {
		list = le.AppendUint64(list, uint64(len(b)))
		head := make([]byte, 16)
		le.PutUint16(head, uint16(slices.Index(types, i.Type)))
		head[3] = 'C'
		b = append(append(b, head...), i.Path+"\x00"+i.Title+"\x00"...)
	}
	le.PutUint64(b[32:], uint64(len(b)))
	return append(b, list...)
}

func addManual(t *testing.T, a *App, name string, data []byte) {
	t.Helper()
	must(t, os.MkdirAll(a.path(manualsDir), 0o755))
	must(t, os.WriteFile(a.path(manualsDir+"/"+name), data, 0o644))
	old := time.Now().Add(-time.Hour) // not still being copied
	must(t, os.Chtimes(a.path(manualsDir+"/"+name), old, old))
}

func wantOn(t *testing.T, page string, wanted ...string) {
	t.Helper()
	for _, w := range wanted {
		if !strings.Contains(page, w) {
			t.Errorf("page lacks %q", w)
		}
	}
	if t.Failed() {
		t.Log(page)
	}
}

func wantNone(t *testing.T, page string, unwanted ...string) {
	t.Helper()
	for _, w := range unwanted {
		if strings.Contains(page, w) {
			t.Errorf("page has %q", w)
		}
	}
}

func TestManualsAreSearchedInside(t *testing.T) {
	_, a, _ := newFake(t)
	s := newWeb(a, 8090, 8091, true)
	addManual(t, a, "Well pump #2.pdf", testPDF("Contents"+filler, "Close the shut-off valve first. Replacing filters is easy."+filler, "Open the valve slowly to shut the bypass off"+filler))
	addManual(t, a, "Furnace.pdf", testPDF("Light the pilot <script>alert(1)</script>"+filler))
	addManual(t, a, "Scan.pdf", testPDF("", "", ""))
	addManual(t, a, "Broken.pdf", []byte("%PDF- nothing here"))
	wantOn(t, s.page(t, "/search?q=valve"), "Not ready yet, so results may be missing: Broken; Furnace; Scan; Well pump #2")
	if !s.updateIndex(ctx) {
		t.Fatal("not finished")
	}

	phoned := send(s.handler(), "GET", phone, lanHost, "/search?q=valves", "", nil).Body.String()
	wantOn(t, phoned, `href="http://192.168.1.5:8091/manuals/Well%20pump%20%232.pdf#page=2">Well pump #2, page 2</a>`,
		"shut-off <b>valve</b> first", "pdf#page=3", "The text of 2 of your manuals", "English only", "could be read in them: Broken; Scan")
	wantNone(t, phoned, "#page=1\"", "Not ready yet", a.dir)

	for query, want := range map[string]string{
		"filter":           "page=2", // other endings
		"replace":          "page=2",
		`"shut-off valve"`: "page=2",
		"“SHUT-OFF valve”": "page=2",
		"pump bypass":      "page=3", // the name of the manual counts for its pages
	} {
		page := s.page(t, "/search?q="+url.QueryEscape(query))
		if wantOn(t, page, "#"+want); strings.Count(page, "#page=") != 1 {
			t.Errorf("%s: other pages too", query)
		}
	}
	// Not in that order on any page.
	wantNone(t, s.page(t, "/search?q="+url.QueryEscape(`"valve shut"`)), "#page=")
	wantNone(t, s.page(t, "/search?q=pilot"), "<script>alert")

	// Results from one group, and the filter that chooses it.
	one := s.page(t, "/search?q=valve&book=my-manuals")
	wantOn(t, one, "1 to 2 of about 2 pages", "Search everything instead")

	// The pages for people who manage the library say what is wrong.
	wantOn(t, s.page(t, "/manuals"), "Searching inside it: its pages are pictures", "could not be read", "English only")
	wantOn(t, s.page(t, "/settings"), "Up to date", "Ready to search: 2 items, 4 pages", "Scan: its pages are pictures", "Only English is supported")
}

func TestTypingMistakes(t *testing.T) {
	_, a, _ := newFake(t)
	s := newWeb(a, 8090, 8091, false)
	addManual(t, a, "Honda.pdf", testPDF("Start the generator outdoors"+filler))
	s.updateIndex(ctx)
	wantOn(t, s.page(t, "/search?q=start+genrator"), "do not have <strong>start genrator</strong>", "for <strong>start generator</strong>", "the <b>generator</b>")
	for _, fine := range []string{"generators", "starting", "penicillin", "genX", "gen"} {
		wantNone(t, s.page(t, "/search?q="+fine), "do not have")
	}
	for _, tc := range []struct {
		a, b string
		far  int
	}{{"valve", "valve", 0}, {"vavle", "valve", 1}, {"valv", "valve", 1}, {"pump", "sump", 1}, {"water", "later", 1}, {"genrator", "generators", 2}, {"valve", "table", 2}} {
		if got := editDistance([]rune(tc.a), []rune(tc.b), 1); min(got, 2) != tc.far {
			t.Errorf("%s and %s: %d", tc.a, tc.b, got)
		}
	}
}

func TestIndexFollowsTheLibrary(t *testing.T) {
	_, a, _ := newFake(t)
	s := newWeb(a, 8090, 8091, false)
	addManual(t, a, "Pump.pdf", testPDF("Old words about gaskets"+filler))
	s.updateIndex(ctx)
	folders := func() int {
		e, _ := os.ReadDir(a.path(indexDir))
		return len(e)
	}
	wantOn(t, s.page(t, "/search?q=gasket"), "#page=1")

	// Replaced: the old text must not be used, even before it is read again.
	addManual(t, a, "Pump.pdf", testPDF("New words about impellers"+filler))
	wantNone(t, s.page(t, "/search?q=gasket"), "#page=1")
	s.updateIndex(ctx)
	wantNone(t, s.page(t, "/search?q=gasket"), "#page=1")
	wantOn(t, s.page(t, "/search?q=impeller"), "#page=1")

	// One that is still being copied waits.
	must(t, os.WriteFile(a.path(manualsDir+"/New.pdf"), testPDF("Flywheel"+filler), 0o644))
	if s.updateIndex(ctx) || strings.Contains(s.page(t, "/search?q=flywheel"), "#page=1") {
		t.Error("read a file that may not be complete")
	}

	// A new start finds what is there, and nothing is read twice.
	before, _ := os.Stat(a.indexPath("manual/Pump.pdf", partName(0)))
	s = newWeb(a, 8090, 8091, false)
	s.index.sources = a.loadIndex()
	s.updateIndex(ctx)
	if after, err := os.Stat(a.indexPath("manual/Pump.pdf", partName(0))); err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Error("read it again")
	}

	must(t, a.removeManual("Pump.pdf"))
	must(t, a.removeManual("New.pdf"))
	s.updateIndex(ctx)
	if n := folders(); n != 0 {
		t.Errorf("%d folders are left", n)
	}
}

func TestDamagedIndexIsMadeAgain(t *testing.T) {
	_, a, _ := newFake(t)
	addManual(t, a, "Pump.pdf", testPDF("Change the gasket"+filler))
	addManual(t, a, "Stove.pdf", testPDF("Clean the gasket"+filler))
	part, about := a.indexPath("manual/Pump.pdf", partName(0)), a.indexPath("manual/Pump.pdf", indexAbout)
	s := newWeb(a, 8090, 8091, false)
	s.updateIndex(ctx)
	good, err := os.ReadFile(part)
	must(t, err)
	end := bytes.Clone(good)
	end[len(end)-3] ^= 1
	for name, bad := range map[string][]byte{"empty": {}, "short": good[:len(good)-1], "words": bytes.Replace(good, []byte("\ngasket"), []byte("\ngaskex"), 1),
		"text": end, "numbers": append([]byte("ReadyShelf search text 1 -5 00000000 99999999999 00000000\n"), good...)} {
		must(t, os.WriteFile(part, bad, 0o644))
		wantOn(t, s.page(t, "/search?q=gasket"), "Stove, page 1") // the other one is not held up
		s.updateIndex(ctx)
		if wantOn(t, s.page(t, "/search?q=gasket"), "Stove, page 1", "Pump, page 1"); t.Failed() {
			t.Fatal(name)
		}
	}
	for _, bad := range []string{"", "{", `{"format":1,"id":"manual/Other.pdf"}`, `{"format":99,"id":"manual/Pump.pdf"}`, `{"format":1,"id":"manual/Pump.pdf","parts":-1}`} {
		must(t, os.WriteFile(about, []byte(bad), 0o644))
		s = newWeb(a, 8090, 8091, false)
		s.index.sources = a.loadIndex()
		s.updateIndex(ctx)
		if wantOn(t, s.page(t, "/search?q=gasket"), "Stove, page 1", "Pump, page 1"); t.Failed() {
			t.Fatal(bad)
		}
	}
	// Deleting all of it is allowed, also while ReadyShelf is open.
	must(t, os.RemoveAll(a.path(indexDir)))
	s.page(t, "/search?q=gasket")
	s.updateIndex(ctx)
	wantOn(t, s.page(t, "/search?q=gasket"), "Pump, page 1")
	// Nothing else that is in the folder is touched.
	must(t, os.WriteFile(a.path(indexDir+"/notes.txt"), nil, 0o644))
	must(t, os.Mkdir(a.path(indexDir+"/my folder"), 0o755))
	a.loadIndex()
	for _, name := range []string{"notes.txt", "my folder"} {
		if _, err := os.Stat(a.path(indexDir + "/" + name)); err != nil {
			t.Error(err)
		}
	}
}

func TestStopAndRebuild(t *testing.T) {
	_, a, _ := newFake(t)
	s := newWeb(a, 8090, 8091, true)
	must(t, a.saveSettings(settings{Prereleases: true}))
	addManual(t, a, "Pump.pdf", testPDF("Change the gasket"+filler))
	s.submit(t, "/index/stop", url.Values{})
	s.updateIndex(ctx)
	wantOn(t, s.page(t, "/settings"), "<strong>Stopped.</strong>", "Start reading again")
	page := s.page(t, "/search?q=gasket")
	wantOn(t, page, "Names only, not the text inside: Pump")
	wantNone(t, page, "#page=1", "in the background")

	// Saving the other choices keeps this one, and the other way round.
	s.submit(t, "/settings", url.Values{"auto": {"1"}, "prereleases": {"1"}})
	if got := a.loadSettings(); !got.NoIndex || !got.Prereleases {
		t.Errorf("%+v", got)
	}
	s.submit(t, "/index/start", url.Values{})
	if got := a.loadSettings(); got.NoIndex || !got.Prereleases {
		t.Errorf("%+v", got)
	}
	s.updateIndex(ctx)
	wantOn(t, s.page(t, "/search?q=gasket"), "#page=1")

	// What was read is kept and used after stopping.
	s.submit(t, "/index/stop", url.Values{})
	s.updateIndex(ctx)
	wantOn(t, s.page(t, "/search?q=gasket"), "#page=1")

	part := a.indexPath("manual/Pump.pdf", partName(0))
	must(t, os.WriteFile(part+".mark", nil, 0o644))
	s.submit(t, "/index/rebuild", url.Values{})
	s.updateIndex(ctx)
	if _, err := os.Stat(part + ".mark"); err == nil {
		t.Error("not made again")
	}
	wantOn(t, s.page(t, "/search?q=gasket"), "#page=1")

	for _, path := range []string{"/index/stop", "/index/start", "/index/rebuild"} {
		if w := send(s.handler(), "POST", phone, lanHost, path, "http://"+lanHost, url.Values{"token": {"x"}}); w.Code != 403 {
			t.Errorf("%s from another device: %d", path, w.Code)
		}
	}
	wantNone(t, send(s.handler(), "GET", phone, lanHost, "/settings", "", nil).Body.String(), "Search inside manuals")
}

func TestIndexNeedsSpace(t *testing.T) {
	_, a, _ := newFake(t)
	s := newWeb(a, 8090, 8091, false)
	addManual(t, a, "Pump.pdf", testPDF("Change the gasket"+filler))
	a.freeSpace = func(string) (int64, bool) { return indexSpace - 1, true }
	if s.updateIndex(ctx) {
		t.Error("finished without space")
	}
	wantOn(t, s.page(t, "/settings"), "too little space left")
	a.freeSpace = func(string) (int64, bool) { return 1 << 40, true }
	s.updateIndex(ctx)
	wantNone(t, s.page(t, "/settings"), "too little space left")
	wantOn(t, s.page(t, "/search?q=gasket"), "#page=1")
}

func TestReadPDFStops(t *testing.T) {
	name := filepath.Join(t.TempDir(), "a.pdf")
	must(t, os.WriteFile(name, testPDF("Words"+filler), 0o644))
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, _, err := readPDF(stopped, name); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if pages, problem, err := readPDF(ctx, name); len(pages) != 1 || problem != "" || err != nil {
		t.Error(pages, problem, err)
	}
	locked := bytes.Replace(testPDF("Words"), []byte("trailer <<"), []byte("trailer << /Encrypt << /Filter /Standard /V 1 /R 2 /O (x) /U (y) /P -4 >>"), 1)
	must(t, os.WriteFile(name, locked, 0o644))
	if _, problem, err := readPDF(ctx, name); problem != pdfLocked || err != nil {
		t.Error(problem, err)
	}
}

// collections has a library with one Kiwix download that Kiwix cannot search.
func unsearchable(t *testing.T, name string, items ...zimItem) (*web, *searchReader, string) {
	_, a, _ := newFake(t, item{name, "", "2026-01", "Trade books", testZIM(items...)})
	must(t, a.installNames(ctx, []string{name}, ""))
	s := newWeb(a, 8090, 8091, false)
	f := newSearchReader(t, s)
	stem := name + "_2026-01"
	f.entries[stem] = "eng _ftindex:no"
	return s, f, stem
}

func TestCollectionsAreSearchedInside(t *testing.T) {
	s, f, stem := unsearchable(t, "zimgit-water_en", zimItem{"files/Water (1).pdf", "", "application/pdf"},
		zimItem{"files/Water (2).pdf", "", "application/pdf"}, zimItem{"home", "Home", "text/html"})
	f.pages[stem+"/files/Water (1).pdf"] = string(testPDF("Cover"+filler, "Boil it for a minute"+filler))
	f.pages[stem+"/files/Water (2).pdf"] = string(testPDF("", ""))
	f.pages[stem+"/database.js"] = `var DATABASE = [ {'_id': '0', 'ti': 'A Farmer\'s Water', 'dsc': 'x', 'fp': ['Water (1).pdf']}, {'_id': '1', 'ti': 'Old Scan', 'fp': ['Water (2).pdf']} ];`
	if !s.updateIndex(ctx) {
		t.Fatal("not finished")
	}
	page := s.page(t, "/search?q=boiling")
	wantOn(t, page, `href="http://localhost:8091/content/zimgit-water_en/files/Water%20%281%29.pdf#page=2">A Farmer&#39;s Water, page 2</a>`,
		"could be read in them: Old Scan", "Everything in 1 download.")
	if left, _ := filepath.Glob(s.a.indexPath("kiwix/zimgit-water_en", "*.pdf")); len(left) > 0 {
		t.Errorf("left %v", left)
	}
	// The drive is taken away: no results from it, but the index is kept.
	l, err := s.a.LoadLibrary()
	must(t, err)
	file, _ := s.a.locate(l, l.Books[0])
	must(t, os.Rename(file, file+".away"))
	s.updateIndex(ctx)
	wantNone(t, s.page(t, "/search?q=boiling"), "#page=2")
	must(t, os.Rename(file+".away", file))
	f.asked = nil
	s.updateIndex(ctx)
	wantOn(t, s.page(t, "/search?q=boiling"), "#page=2")
}

func TestSitesAreSearchedInside(t *testing.T) {
	var items []zimItem
	for i := range indexPagesAt + 20 {
		items = append(items, zimItem{fmt.Sprintf("index/page_%d", i), fmt.Sprintf("Lesson %d", i), "text/html"},
			zimItem{fmt.Sprintf("content/page_content_%d.json", i), "", "application/json"})
	}
	s, f, stem := unsearchable(t, "libretexts.org_en_workforce", items...)
	last := indexPagesAt + 19
	add := func(i int, text string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.pages[fmt.Sprintf("%s/content/page_content_%d.json", stem, i)] = `{"htmlBody":"` + text + `"}`
	}
	for i := range last + 1 {
		add(i, "<p>Ordinary words</p>")
	}
	add(7, "<style>.hidden{}</style><p>Use a <b>multi</b>meter &amp; probe &lt;img src=x onerror=1&gt;</p><p>Safely</p>")
	add(last, "<p>Welding</p>")

	// The reader goes away after the first part: what was done is kept.
	port := s.readerPort
	stopped, stop := context.WithCancel(ctx)
	go func() {
		for stopped.Err() == nil {
			if src, _ := s.index.source("kiwix/libretexts.org_en_workforce"); src.Parts > 0 {
				stop()
			}
			time.Sleep(time.Millisecond)
		}
	}()
	if s.updateIndex(stopped) {
		t.Fatal("finished too soon")
	}
	stop()
	s = newWeb(s.a, 8090, 8091, false)
	s.readerPort = port
	s.index.sources = s.a.loadIndex()
	wantOn(t, s.page(t, "/search?q=multimeter"), fmt.Sprintf("(%d of %d done)", indexPagesAt, last+1))
	f.mu.Lock()
	f.asked = nil
	f.mu.Unlock()
	if !s.updateIndex(ctx) {
		t.Fatal("not finished")
	}
	page := s.page(t, "/search?q=multimeter")
	wantOn(t, page, `href="http://localhost:8091/viewer#libretexts.org_en_workforce/index/page_7">Lesson 7</a>`, "<b>multimeter</b> &amp; probe &lt;img", "Safely")
	wantNone(t, page, "<img src=x", "hidden{}")
	wantOn(t, s.page(t, "/search?q=welding"), fmt.Sprintf("Lesson %d</a>", last))
	if src, _ := s.index.source("kiwix/libretexts.org_en_workforce"); src.Parts != 2 || src.Pages != last+1 {
		t.Errorf("%+v", src)
	}
}

func TestManyResultsAndOddAddresses(t *testing.T) {
	_, a, _ := newFake(t)
	src := indexSource{Format: indexFormat, ID: "kiwix/x", Parts: 1, Pages: indexDepth + 100}
	var pages []indexPage
	for i := range src.Pages {
		pages = append(pages, indexPage{Path: fmt.Sprintf("A/It’s  %d", i), Title: "T", Text: "Water’s here"})
	}
	must(t, os.MkdirAll(a.indexPath(src.ID), 0o755))
	must(t, os.WriteFile(a.indexPath(src.ID, partName(0)), packPart(pages), 0o644))
	s := newWeb(a, 8090, 8091, false)
	own := ownIndex{groups: []searchGroup{{Key: "x"}}, shelf: []indexShelf{{src: src, group: "x", link: func(p indexPage) string { return p.Path }, title: pdfPageTitle("")}}}
	for start, want := range map[int]int{0: indexDepth + 100, indexDepth - 25: indexDepth} {
		groups, _, err := own.search(ctx, s, "water", start, 25, false)
		if err != nil || len(groups[0].Results) != 25 || groups[0].Total != want {
			t.Errorf("from %d: %d of %d, %v", start, len(groups[0].Results), groups[0].Total, err)
		} else if link := groups[0].Results[0].Link; link != fmt.Sprintf("A/It’s  %d", start) {
			t.Errorf("link %q", link)
		}
	}
}

// What cannot be searched inside still has its page titles searched.
func TestTitlesWhenNotIndexed(t *testing.T) {
	video := []zimItem{{"a", "Knots", "text/html"}, {"videos/a.webm", "", "video/webm"}}
	for name, tc := range map[string]struct {
		items    []zimItem
		language string
	}{"videos": {video, "eng"}, "French": {[]zimItem{{"a", "Knots", "text/html"}}, "fra"}, "nothing": {nil, "eng"}} {
		s, f, stem := unsearchable(t, "lrnselfreliance_en_all", tc.items...)
		f.entries[stem] = tc.language + " _ftindex:no"
		f.pages[stem+"/a"] = "<p>Some text</p>"
		f.titles[stem] = `[{"value":"Knots","kind":"path","path":"a"}]`
		if !s.updateIndex(ctx) {
			t.Errorf("%s: not finished", name)
		}
		wantOn(t, s.page(t, "/search?q=knots"), "Page titles only, not the text inside: ", ">Knots</a>")
	}
}

func TestDamagedDownloadList(t *testing.T) {
	good := testZIM(zimItem{"a", "A", "text/html"}, zimItem{"b.pdf", "", "application/pdf"})
	name := filepath.Join(t.TempDir(), "x.zim")
	for i := range len(good) {
		for _, c := range []byte{0, 0x7f, 0xff} {
			b := bytes.Clone(good)
			b[i] = c
			must(t, os.WriteFile(name, b, 0o644))
			zimItems(name) // must not fail badly or take all memory
		}
	}
	must(t, os.WriteFile(name, good, 0o644))
	if items, err := zimItems(name); err != nil || len(items) != 2 || items[1] != (zimItem{"b.pdf", "", "application/pdf"}) {
		t.Errorf("%v %v", items, err)
	}
}

// The background work finds changes by itself.
func TestKeepIndex(t *testing.T) {
	_, a, _ := newFake(t)
	s := newWeb(a, 8090, 8091, false)
	s.index.poll = 10 * time.Millisecond
	running, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { s.keepIndex(running); close(done) }()
	defer func() { stop(); <-done }()
	addManual(t, a, "Pump.pdf", testPDF("Change the gasket"+filler))
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(s.page(t, "/search?q=gasket"), "#page=1"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("never read")
		}
	}
	// A second copy of ReadyShelf leaves it alone.
	other := newWeb(a, 8092, 8093, false)
	also := make(chan struct{})
	go func() { other.keepIndex(running); close(also) }()
	defer func() { stop(); <-also }()
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(other.indexState().Problem, "another ReadyShelf"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("both are working")
		}
	}
}
