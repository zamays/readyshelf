package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// searchReader answers as kiwix-serve 4.0.0 does.
type searchReader struct {
	mu      sync.Mutex
	entries map[string]string // languages and tags by file name without .zim
	items   map[string]string // the <item> elements for a search
	titles  map[string]string // the JSON for a title search
	pages   map[string]string // what is at /content/, by path
	hang    map[string]bool
	asked   []string
}

const rssItem = `<item><title>%s</title><link>%s</link><description>...%s......</description><wordCount>1,644</wordCount></item>`

func newSearchReader(t *testing.T, s *web) *searchReader {
	f := &searchReader{entries: map[string]string{}, items: map[string]string{}, titles: map[string]string{}, pages: map[string]string{}, hang: map[string]bool{}}
	done := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		stem := q.Get("books.name") + q.Get("content")
		f.mu.Lock()
		f.asked = append(f.asked, r.URL.Path+" "+stem+" "+q.Get("pattern")+q.Get("term")+" "+q.Get("start"))
		entry, items, titles, hang := f.entries[stem], f.items[stem], f.titles[stem], f.hang[stem]
		f.mu.Unlock()
		if hang {
			select {
			case <-r.Context().Done():
			case <-done:
			}
			return
		}
		if name, ok := strings.CutPrefix(r.URL.Path, "/content/"); ok {
			f.mu.Lock()
			page, ok := f.pages[name]
			f.mu.Unlock()
			if !ok {
				http.NotFound(w, r)
			}
			fmt.Fprint(w, page)
			return
		}
		switch r.URL.Path {
		case "/catalog/v2/entries":
			fmt.Fprint(w, `<feed>`)
			for stem, e := range f.entries {
				language, tags, _ := strings.Cut(e, " ")
				fmt.Fprintf(w, `<entry><language>%s</language><tags>%s</tags><link type="image/png" href="/x"/><link type="text/html" href="/content/%s"/></entry>`, language, tags, stem)
			}
			fmt.Fprint(w, `</feed>`)
		case "/search":
			if language, _, _ := strings.Cut(entry, " "); entry == "" || strings.Contains(language, ",") {
				http.Error(w, "confusion-of-tongues", 400)
				return
			}
			fmt.Fprintf(w, `<?xml version="1.0"?><rss xmlns:opensearch="x"><channel><opensearch:totalResults>1,040</opensearch:totalResults>%s</channel></rss>`, items)
		case "/suggest":
			if titles == "" {
				titles = "[]"
			}
			fmt.Fprint(w, titles)
		}
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { close(done) })
	_, port := hostOnly(strings.TrimPrefix(server.URL, "http://"))
	s.readerPort, _ = strconv.Atoi(port)
	return f
}

// searchLibrary has one download of each kind that is searched differently.
func searchLibrary(t *testing.T) (*web, *searchReader) {
	_, a, _ := newFake(t, version1(),
		item{"nhs.uk_en_medicines", "", "2026-09", "NHS", []byte("n")},
		item{"zimgit-water_en", "", "2024-08", "Water", []byte("w")},
		item{"owasp.org_mul_top10", "", "2026-12", "OWASP Top 10", []byte("o")},
		item{"ekopedia_fr_all", "maxi", "2021-03", "Ekopedia", []byte("e")},
		item{"maps_en_canada", "", "2026-06", "Canada", []byte("m")})
	must(t, a.installNames(ctx, []string{"en", "nhs.uk_en_medicines", "zimgit-water_en", "owasp.org_mul_top10", "ekopedia_fr_all_maxi", "maps_en_canada"}, ""))
	s := newWeb(a, 8090, 8091, true)
	f := newSearchReader(t, s)
	f.entries = map[string]string{
		"wikipedia_en_all_nopic_2026-08": "eng wikipedia;_ftindex:yes",
		"nhs.uk_en_medicines_2026-09":    "eng medical;_ftindex:yes",
		"zimgit-water_en_2024-08":        "eng _ftindex:no",
		"owasp.org_mul_top10_2026-12":    "eng,fra _ftindex:yes",
		"ekopedia_fr_all_maxi_2021-03":   "fra _ftindex:yes",
		"maps_en_canada_2026-06":         "eng maps",
	}
	return s, f
}

func one(stem, title, text string) string {
	return fmt.Sprintf(rssItem, title, "/content/"+stem+"/A/"+url.PathEscape(title), text)
}

func TestSearchCoversEveryDownload(t *testing.T) {
	s, f := searchLibrary(t)
	f.items["wikipedia_en_all_nopic_2026-08"] = one("wikipedia_en_all_nopic_2026-08", "Rain", "clean <b>water</b> falls")
	f.items["nhs.uk_en_medicines_2026-09"] = one("nhs.uk_en_medicines_2026-09", "Drinking water", "<b>Water</b> &amp; salt")
	f.titles["owasp.org_mul_top10_2026-12"] = `[{"value":"L&apos;eau #1","label":"&lt;b&gt;x&lt;/b&gt;","kind":"path","path":"-/a b/L&apos;eau?#1"},{"value":"water ","label":"containing","kind":"pattern"}]`
	must(t, os.MkdirAll(s.a.path(manualsDir), 0o755))
	must(t, os.WriteFile(s.a.path(manualsDir+"/Water pump.pdf"), []byte("%PDF"), 0o644))

	w := send(s.handler(), "GET", phone, lanHost, "/search?q=water", "", nil) // anyone who can read may search
	page := w.Body.String()
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, page)
	}
	for _, want := range []string{
		`href="http://192.168.1.5:8091/viewer#nhs.uk_en_medicines/A/Drinking%20water">Drinking water</a>`, // without the date
		`<b>Water</b> &amp; salt`, "about 1040 pages",
		`href="http://192.168.1.5:8091/viewer#owasp.org_mul_top10/-/a%20b/L%27eau%3F%231">L&#39;eau #1</a>`,
		"/manuals/Water%20pump.pdf", `href="/radio"`,
		"Everything in 3 downloads", // Wikipedia, NHS and Ekopedia
		"Page titles only, not the text inside: ", "; OWASP Top 10",
		"Water pump. ReadyShelf is reading them in the background",
		`viewer#zimgit-water_en">Collecting`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	// A title about the words comes before Wikipedia.
	if strings.Index(page, "Drinking water</a>") > strings.Index(page, "Rain</a>") {
		t.Error("the better title is not first")
	}
	if strings.Contains(page, s.a.dir) || strings.Contains(page, s.guard.localToken) {
		t.Error("tells another device too much")
	}
	for _, asked := range f.asked {
		if strings.Contains(asked, "maps_en") {
			t.Errorf("asked about a map: %s", asked)
		}
	}
}

func TestSearchFilters(t *testing.T) {
	s, f := searchLibrary(t)
	stem := "ekopedia_fr_all_maxi_2021-03"
	for i := range searchPage {
		f.items[stem] += one(stem, fmt.Sprintf("Eau %d", i), "<b>eau</b>")
	}
	for _, tc := range []struct{ query, only string }{
		{"language=fra", "ekopedia|owasp"},
		{"topic=" + url.QueryEscape("Health and first aid"), "nhs"},
		{"book=ekopedia_fr_all_maxi&start=25", "ekopedia"},
		{"book=ekopedia_fr_all_maxi&topic=Wikipedia", "^$"},
	} {
		f.asked = nil
		page := s.page(t, "/search?q=eau&"+tc.query)
		searched := 0
		for _, a := range f.asked {
			if strings.HasPrefix(a, "/catalog") {
				continue
			}
			searched++
			if !regexp.MustCompile(tc.only).MatchString(a) {
				t.Errorf("%s asked %q", tc.query, a)
			}
		}
		if (tc.only == "^$") != (searched == 0) || !strings.Contains(page, " selected>") {
			t.Errorf("%s: %d searches", tc.query, searched)
		}
	}
	page := s.page(t, "/search?q=eau&book=ekopedia_fr_all_maxi&start=25")
	for _, want := range []string{"26 to 50 of about 1040", "start=0", "start=50", "Search everything instead"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
}

func TestSearchNeverPassesOnMarkup(t *testing.T) {
	s, f := searchLibrary(t)
	stem := "wikipedia_en_all_nopic_2026-08"
	f.items[stem] = one(stem, "&lt;img src=t&gt;", `a <b onclick="x">b</b> <script>alert(1)</script> &lt;img src=e onerror=alert(2)&gt; <b>hit</b>`) +
		fmt.Sprintf(rssItem, "Elsewhere", "javascript:alert(4)", "x") +
		fmt.Sprintf(rssItem, "Other download", "/content/nhs.uk_en_medicines_2026-09/x", "x") +
		fmt.Sprintf(rssItem, "Off site", "//evil.example/", "x")
	page := s.page(t, "/search?q="+url.QueryEscape(`<img src=q onerror=1>"><script>`))
	for _, bad := range []string{"<img src=t", "<img src=e", "<img src=q", "<script>", "onclick=", "javascript:", "evil.example", "Other download"} {
		if strings.Contains(page, bad) {
			t.Errorf("page has %q", bad)
		}
	}
	if !strings.Contains(page, "<b>hit</b>") {
		t.Error("lost the highlighting")
	}
	for _, a := range f.asked {
		if strings.ContainsAny(a, "<>") {
			t.Errorf("angle brackets reached the reader: %q", a)
		}
	}
	if got := cleanQuery("a\x00\x01b\xff <c>\n " + strings.Repeat("é", 500)); strings.ContainsAny(got, "\x00\x01<>\n") || len([]rune(got)) > searchLongest {
		t.Errorf("query %q", got)
	}
}

func TestExcerpt(t *testing.T) {
	text := func(ps []piece) string {
		var b strings.Builder
		for _, p := range ps {
			if p.Hit {
				b.WriteString("[" + p.Text + "]")
			} else {
				b.WriteString(p.Text)
			}
		}
		return b.String()
	}
	for raw, want := range map[string]string{
		"...<b>Ibuprofen</b> is\n for......": "[Ibuprofen] is for…",
		"":                                   "",
		"x <svg/onload=alert(3)>y":           "x y…",
		"plain":                              "plain…",
		"a <b>b":                             "a [b]…",
		"a < b":                              "a…",
		"<<b>>x</b>":                         ">x…",
		"l&apos;eau &amp;amp; caf&eacute;":   "l'eau &amp; café…",
	} {
		if got := text(excerpt(raw)); got != want {
			t.Errorf("%q gave %q, want %q", raw, got, want)
		}
	}
	if got := []rune(text(excerpt(strings.Repeat("été <b>mot</b> ", 200)))); len(got) > excerptLongest*2 {
		t.Errorf("%d characters", len(got))
	}
}

func TestSlowDownloadDoesNotHideTheRest(t *testing.T) {
	s, f := searchLibrary(t)
	s.patience = 300 * time.Millisecond
	f.items["nhs.uk_en_medicines_2026-09"] = one("nhs.uk_en_medicines_2026-09", "Found", "<b>x</b>")
	f.hang["wikipedia_en_all_nopic_2026-08"] = true
	page := s.page(t, "/search?q=found")
	if !strings.Contains(page, ">Found</a>") || !strings.Contains(page, "took too long") ||
		!strings.Contains(page, `href="/search?book=wikipedia_en_all_nopic&amp;q=found"`) {
		t.Errorf("no partial results: %s", page)
	}
}

func TestSearchWithoutTheReader(t *testing.T) {
	s, _ := searchLibrary(t)
	s.readerPort = 1 // nothing listens there
	page := s.page(t, "/search?q=canada")
	if !strings.Contains(page, "could not be searched") || !strings.Contains(page, "viewer#maps_en_canada") {
		t.Error("names are not searched, or nothing says why the rest is missing")
	}
	if page := s.page(t, "/search?q=zzz"); !strings.Contains(page, "in what could be searched") {
		t.Error("sounds as if everything was searched")
	}
	if page := s.page(t, "/search?q="); strings.Contains(page, "Nothing found") {
		t.Error("an empty search found nothing")
	}
}

// A reader that refuses to look inside a download can still give its titles.
func TestRefusedSearchFallsBackToTitles(t *testing.T) {
	s, f := searchLibrary(t)
	delete(f.entries, "nhs.uk_en_medicines_2026-09") // not open: the reader refused the file
	f.titles["owasp.org_mul_top10_2026-12"] = `[{"value":"T","kind":"path","path":"T"}]`
	b := readable{"owasp.org_mul_top10", "OWASP", "owasp.org_mul_top10", "owasp.org_mul_top10_2026-12", true}
	g, err := s.searchOne(ctx, "http://localhost:8091", b, "t", 0, 3)
	if err != nil || !g.TitlesOnly || len(g.Results) != 1 {
		t.Errorf("%+v %v", g, err)
	}
	if page := s.page(t, "/search?q=t"); !strings.Contains(page, "file cannot be opened: NHS Medicines") {
		t.Error("does not say what was left out")
	}
}

func TestHomeOrder(t *testing.T) {
	f, a, _ := newFake(t, version1())
	must(t, a.installNames(ctx, []string{"en"}, ""))
	must(t, a.changeLibrary(func(l *Library) { l.Pending = []string{"zimgit-water_en", "wikipedia_fr_all_mini"} }))
	f.items = []item{version2()}
	s := newWeb(a, 8090, 8091, true)
	if _, err := s.catalog(ctx, false); err != nil {
		t.Fatal(err)
	}
	home := s.page(t, "/")
	last := -1
	for _, part := range []string{`role="search"`, "1 update available, 2 unfinished downloads", `class="open"`, `id="updates"`, "has a newer version", "did not finish"} {
		at := strings.Index(home, part)
		if at <= last {
			t.Errorf("%q is missing or out of order", part)
		}
		last = at
	}
	if strings.Contains(home, "<strong>zimgit") || strings.Contains(home, "<strong>wikipedia_") {
		t.Error("shows a file name instead of a title")
	}
	other := send(s.handler(), "GET", phone, lanHost, "/", "", nil).Body.String()
	if strings.Contains(other, "2 unfinished") || !strings.Contains(other, `role="search"`) {
		t.Error("wrong home page for a device that can only read")
	}
}
