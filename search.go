package main

// One search across the whole library. Kiwix's reader looks inside each
// download, using the index that most of them carry. ReadyShelf asks it about
// one download at a time, so that a slow or damaged one cannot hold up or hide
// the rest, and matches names itself.

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	searchPatience    = 8 * time.Second  // for all resources together
	searchPatienceOne = 30 * time.Second // when only one was asked for
	searchAtOnce      = 3                // questions to the reader, from everyone
	searchEach        = 3                // results shown from each resource
	searchPage        = 25               // results on a page about one resource
	searchGroups      = 8                // resources shown with results; the rest are linked
	searchNames       = 10
	fewResults        = 20  // in all; then a typing mistake is likely
	searchLongest     = 200 // characters asked for
	excerptLongest    = 260 // characters
)

// piece is part of an excerpt. Excerpts come from downloads, so their markup
// is never passed on: only the matching words are remembered, as Hit.
type piece struct {
	Text string
	Hit  bool
}

type searchResult struct {
	Title, Link string
	Excerpt     []piece
}

type searchGroup struct {
	Key, Label, More string
	Results          []searchResult
	Total            int  // 0 if not known
	TitlesOnly       bool // the text inside was not searched
	score            float64
}

// Manuals reports whether these are the owner's own.
func (g searchGroup) Manuals() bool { return g.Key == manualsGroup }

type option struct {
	Value, Label string
	Selected     bool
}

type filter struct {
	Name, Label string
	Options     []option
}

type nameHit struct{ Label, Link, Note string }

type searchData struct {
	Query    string
	Filters  []filter
	Filtered bool   // by topic, resource or language
	Clear    string // this search without filters

	Pages      []nameHit // ReadyShelf's own pages
	Names      []nameHit
	MoreNames  int
	Groups     []searchGroup // one group if a resource was chosen
	Others     []searchGroup // also had results
	One        bool
	From, To   int // which results of one resource
	Prev, Next string

	Full       int           // how many downloads were searched inside
	Manuals    int           // and manuals
	Own        bool          // some of it with ReadyShelf's own index
	Corrected  string        // what was searched for there instead
	TitlesOnly []string      // searched by page title
	NamesOnly  []string      // PDFs that were never read
	Preparing  []string      // not in the index yet, or not completely
	Partly     []string      // the same, but preparing was stopped
	Unreadable []string      // PDFs with no text, or not all of it
	Failed     []searchGroup // no answer in time
	Absent     []string      // not connected, missing or damaged
	NotReady   bool          // the reader is not answering at all
	ManyWords  bool
}

// Found reports whether there is anything to show.
func (d searchData) Found() bool { return len(d.Pages)+len(d.Names)+len(d.Groups) > 0 }

// readable is a download that the reader has open.
type readable struct {
	key, label, alias, stem string
	full                    bool // its text can be searched
}

var unaccent = strings.NewReplacer("à", "a", "â", "a", "ä", "a", "á", "a", "ç", "c", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"î", "i", "ï", "i", "í", "i", "ñ", "n", "ô", "o", "ö", "o", "ó", "o", "ù", "u", "û", "u", "ü", "u", "ú", "u", "œ", "oe", "æ", "ae")

// words are lower case, without accents or punctuation.
func words(s string) []string {
	return strings.FieldsFunc(unaccent.Replace(strings.ToLower(s)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r)
	})
}

// hasWords reports whether each wanted word begins a word of the text. In a
// name, it may also be in the middle of one.
func hasWords(text, want []string, anywhere bool) bool {
	for _, w := range want {
		if !slices.ContainsFunc(text, func(t string) bool {
			return strings.HasPrefix(t, w) || anywhere && strings.Contains(t, w)
		}) {
			return false
		}
	}
	return len(want) > 0
}

type ownPage struct {
	label, link string
	text        []string
}

// ownPages are built in, so their whole text can be searched here.
var ownPages = sync.OnceValue(func() []ownPage {
	tags := regexp.MustCompile(`(?s)<style.*?</style>|<[^>]*>`)
	text := func(page []byte) []string {
		return words(html.UnescapeString(tags.ReplaceAllString(string(page), " ")))
	}
	return []ownPage{
		{"What to do before, during and after a disruption", "/checklist", words("prepare checklist " + checklistSummary)},
		{"Household plan to print", "/plan", text(planForm)},
		{"Radio guide: listening, talking and building a receiver", "/radio", text(radioGuide)},
	}
})

// cleanQuery drops what the reader cannot handle: see plainSearch for the
// angle brackets. Control characters would make its answer unreadable.
func cleanQuery(q string) string {
	q = strings.Map(func(r rune) rune {
		if r == '<' || r == '>' || r == unicode.ReplacementChar || unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(q, " "))
	q = strings.Join(strings.Fields(q), " ")
	if r := []rune(q); len(r) > searchLongest {
		q = strings.TrimSpace(string(r[:searchLongest]))
	}
	return q
}

// excerpt turns the reader's snippet into plain text and matching words.
func excerpt(raw string) []piece {
	var out []piece
	hit, left := false, excerptLongest
	for raw != "" && left > 0 {
		text, rest, tagged := strings.Cut(raw, "<")
		if text = blanks.ReplaceAllString(html.UnescapeString(text), " "); len(out) == 0 {
			text = strings.TrimLeft(text, ". ")
		}
		if text != "" {
			if r := []rune(text); len(r) > left {
				text = string(r[:left])
				if i := strings.LastIndexByte(text, ' '); i > 0 {
					text = text[:i]
				}
				left = 0
			} else {
				left -= len(r)
			}
			out = append(out, piece{text, hit})
		}
		if !tagged {
			break
		}
		tag, after, closed := strings.Cut(rest, ">")
		if !closed {
			break
		}
		switch raw = after; tag {
		case "b":
			hit = true
		case "/b":
			hit = false
		}
	}
	if n := len(out); n > 0 {
		out[n-1].Text = strings.TrimRight(out[n-1].Text, ". ")
		out = append(out, piece{Text: "…"})
	}
	return out
}

var blanks = regexp.MustCompile(`\s+`)

type readerError int // the HTTP status

func (e readerError) Error() string { return fmt.Sprintf("the reader answered %d", int(e)) }

// askReader sends one question to the reader on this computer.
func (s *web) askReader(ctx context.Context, path string, q url.Values, use func(io.Reader) error) error {
	select {
	case s.asking <- struct{}{}:
		defer func() { <-s.asking }()
	case <-ctx.Done():
		return ctx.Err()
	}
	return s.askReaderNow(ctx, path, q, func(r io.Reader) error { return use(io.LimitReader(r, 8<<20)) })
}

// askReaderNow sends one question to the reader, without waiting for a turn.
func (s *web) askReaderNow(ctx context.Context, path string, q url.Values, use func(io.Reader) error) error {
	u := url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(s.readerPort)), Path: path, RawQuery: q.Encode()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	resp, err := s.readerClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return readerError(resp.StatusCode)
	}
	return use(resp.Body)
}

type readerBook struct {
	languages []string
	indexed   bool
}

// readerBooks lists what the reader has open, by file name without ".zim".
// It works offline.
func (s *web) readerBooks(ctx context.Context) (map[string]readerBook, error) {
	var feed struct {
		Entries []struct {
			Language string `xml:"language"`
			Tags     string `xml:"tags"`
			Links    []struct {
				Type string `xml:"type,attr"`
				Href string `xml:"href,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	err := s.askReader(ctx, "/catalog/v2/entries", url.Values{"count": {"-1"}}, func(r io.Reader) error {
		return xml.NewDecoder(r).Decode(&feed)
	})
	if err != nil {
		return nil, err
	}
	out := map[string]readerBook{}
	for _, e := range feed.Entries {
		for _, l := range e.Links {
			if u, err := url.Parse(l.Href); err == nil && l.Type == "text/html" {
				out[path.Base(u.Path)] = readerBook{
					languages: strings.FieldsFunc(e.Language, func(r rune) bool { return r == ',' }),
					indexed:   slices.Contains(strings.Split(e.Tags, ";"), "_ftindex:yes"),
				}
			}
		}
	}
	return out, nil
}

// viewerLink opens a page inside the reader's viewer, on the content port. The
// name without a date keeps bookmarks working after an update.
func viewerLink(content string, b readable, page string) string {
	return content + "/viewer#" + b.alias + "/" + page
}

// searchInside asks for the pages of one download that have every word.
func (s *web) searchInside(ctx context.Context, content string, b readable, query string, start, count int) ([]searchResult, int, error) {
	var out []searchResult
	total := 0
	q := url.Values{"books.name": {b.stem}, "pattern": {query}, "format": {"xml"},
		"start": {strconv.Itoa(start)}, "pageLength": {strconv.Itoa(count)}}
	err := s.askReader(ctx, "/search", q, func(r io.Reader) error {
		d := xml.NewDecoder(r)
		d.Strict = false // excerpts are put into the answer as they are
		for {
			t, err := d.Token()
			if errors.Is(err, io.EOF) || err != nil && len(out) > 0 {
				return nil // keep what could be read
			} else if err != nil {
				return err
			}
			e, ok := t.(xml.StartElement)
			switch {
			case ok && e.Name.Local == "totalResults":
				var n string
				d.DecodeElement(&n, &e)
				total, _ = strconv.Atoi(strings.ReplaceAll(strings.TrimSpace(n), ",", ""))
			case ok && e.Name.Local == "item":
				var item struct {
					Title       string `xml:"title"`
					Link        string `xml:"link"`
					Description struct {
						Raw string `xml:",innerxml"`
					} `xml:"description"`
				}
				if err := d.DecodeElement(&item, &e); err != nil {
					continue
				}
				// Only pages of the download that was asked about.
				page, ok := strings.CutPrefix(strings.TrimSpace(item.Link), "/content/"+b.stem+"/")
				if ok && len(out) < count {
					out = append(out, searchResult{pageTitle(item.Title), viewerLink(content, b, page), excerpt(item.Description.Raw)})
				}
			}
		}
	})
	return out, total, err
}

func pageTitle(s string) string {
	if s = strings.Join(strings.Fields(s), " "); s == "" {
		return "Page without a title"
	}
	return s
}

// searchTitles looks at page titles only, which works without an index.
func (s *web) searchTitles(ctx context.Context, content string, b readable, query string, count int) ([]searchResult, error) {
	var out []searchResult
	q := url.Values{"content": {b.stem}, "term": {query}, "count": {strconv.Itoa(count)}}
	err := s.askReader(ctx, "/suggest", q, func(r io.Reader) error {
		var found []struct{ Value, Kind, Path string }
		if err := json.NewDecoder(r).Decode(&found); err != nil {
			return err
		}
		for _, f := range found {
			if f.Kind != "path" {
				continue
			}
			out = append(out, searchResult{Title: pageTitle(html.UnescapeString(f.Value)), Link: viewerLink(content, b, escapePath(html.UnescapeString(f.Path)))})
		}
		return nil
	})
	return out, err
}

func (s *web) searchOne(ctx context.Context, content string, b readable, query string, start, count int) (searchGroup, error) {
	g := searchGroup{Key: b.key, Label: b.label}
	var err error
	if b.full {
		g.Results, g.Total, err = s.searchInside(ctx, content, b, query, start, count)
		var status readerError
		if !errors.As(err, &status) {
			return g, err
		} // refused: this reader cannot look inside it after all
	}
	g.TitlesOnly = true
	// One more than is shown tells whether there are more.
	g.Results, err = s.searchTitles(ctx, content, b, query, count+1)
	g.Total = len(g.Results)
	g.Results = g.Results[:min(len(g.Results), count)]
	return g, err
}

// topicOf is the heading on the Add page that a download is under.
func topicOf(name string) string {
	switch {
	case (Book{Name: name}).Code() != "":
		return "Wikipedia"
	case strings.HasPrefix(name, mapPrefix):
		return "Offline maps"
	}
	for _, t := range topics {
		if slices.ContainsFunc(t.Resources, func(r Resource) bool { return r.Name == name }) {
			return t.Title
		}
	}
	return "Other"
}

// commonLanguages are for when Kiwix's list has not been fetched.
var commonLanguages = map[string]string{"eng": "English", "fra": "French", "spa": "Spanish", "deu": "German", "ita": "Italian",
	"por": "Portuguese", "zho": "Chinese", "ara": "Arabic", "hin": "Hindi", "pan": "Punjabi", "tgl": "Tagalog", "ukr": "Ukrainian",
	"rus": "Russian", "pol": "Polish", "cre": "Cree", "iku": "Inuktitut"}

func (s *web) languageName(code string) string {
	_, names, _ := s.cached()
	for _, m := range []map[string]string{names, commonLanguages} {
		if m[code] != "" {
			return m[code]
		}
	}
	return code
}

func options(labels map[string]string, chosen string) []option {
	var out []option
	for v, l := range labels {
		out = append(out, option{v, l, v == chosen})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Label) < strings.ToLower(out[j].Label) })
	return out
}

func (s *web) search(w http.ResponseWriter, r *http.Request) {
	l, err := s.a.LoadLibrary()
	if err != nil {
		s.message(w, r, 500, "Problem", err.Error())
		return
	}
	query := cleanQuery(r.FormValue("q"))
	book, topic, language := r.FormValue("book"), r.FormValue("topic"), r.FormValue("language")
	start, _ := strconv.Atoi(r.FormValue("start"))
	start = min(max(start, 0), 100_000)
	link := func(change ...string) string { // this search, with some fields replaced
		q := url.Values{}
		for k, v := range map[string]string{"q": query, "book": book, "topic": topic, "language": language} {
			q.Set(k, v)
		}
		for i := 0; i < len(change); i += 2 {
			q.Set(change[i], change[i+1])
		}
		for k := range q {
			if q.Get(k) == "" {
				q.Del(k)
			}
		}
		return "/search?" + q.Encode()
	}
	want := words(query)
	d := searchData{Query: query, Filtered: book != "" || topic != "" || language != "", ManyWords: len(want) > 1,
		Clear: link("book", "", "topic", "", "language", "")}

	patience := s.patience
	if book != "" {
		patience = searchPatienceOne
	}
	ctx, cancel := context.WithTimeout(r.Context(), patience)
	defer cancel()
	content := s.address(r, s.contentPort)
	shelf := s.shelf(r, l, false)
	var open map[string]readerBook
	if slices.ContainsFunc(shelf, func(i shelfItem) bool { return i.Searchable }) {
		if open, err = s.readerBooks(ctx); err != nil {
			d.NotReady = true
		}
	}

	// Decide what to ask, and collect what the filters can offer.
	var ask []readable
	own := &ownIndex{}
	allTopics, allBooks, allLanguages := map[string]string{}, map[string]string{}, map[string]string{}
	catalogLanguage := map[string]string{}
	known, _, _ := s.cached()
	for _, b := range known {
		catalogLanguage[b.Key()] = b.Language
	}
	for i, item := range shelf {
		b := l.Books[i]
		stem := strings.TrimSuffix(filepath.Base(b.File), ".zim")
		entry, isOpen := open[stem]
		if !isOpen {
			entry.languages = strings.FieldsFunc(catalogLanguage[item.Key], func(r rune) bool { return r == ',' })
			if isPDF(b.File) && s.guideInEnglish(b) {
				entry.languages = []string{"eng"}
			}
		}
		allTopics[topicOf(b.Name)] = topicOf(b.Name)
		if item.Searchable || isPDF(b.File) {
			allBooks[item.Key] = item.Label
		}
		for _, code := range entry.languages {
			allLanguages[code] = s.languageName(code)
		}
		if book != "" && item.Key != book || topic != "" && topicOf(b.Name) != topic ||
			language != "" && !slices.Contains(entry.languages, language) {
			continue
		}
		if book == "" && hasWords(words(item.Label+" "+b.Title), want, true) {
			hit := nameHit{Label: item.Label, Link: item.Link}
			if item.Away || item.Missing {
				hit.Link, hit.Note = "", "Not available now"
			}
			d.Names = append(d.Names, hit)
		}
		switch {
		case item.Away || item.Missing || item.Searchable && !isOpen && !d.NotReady:
			d.Absent = append(d.Absent, item.Label)
		case isPDF(b.File):
			own.addGuide(s, b, item)
		case item.Searchable && isOpen:
			// The reader refuses to look inside anything with several languages.
			full := entry.indexed && len(entry.languages) < 2
			one := readable{item.Key, item.Label, strings.TrimSuffix(stem, "_"+b.Version), stem, full}
			if !entry.indexed && slices.Equal(entry.languages, []string{"eng"}) && own.addDownload(s, content, b, one) {
				continue
			}
			ask = append(ask, one)
		}
	}
	manuals, _ := s.a.manuals(content)
	if len(manuals) > 0 {
		allBooks[manualsGroup] = "My manuals"
	}
	if !d.Filtered || book == manualsGroup && topic == "" && language == "" {
		for _, m := range manuals {
			own.addManual(s, m)
		}
		for _, from := range own.shelf {
			if from.group == manualsGroup {
				d.Manuals++
			}
		}
	}
	d.Own, d.Unreadable = len(own.shelf) > 0, own.unreadable
	if s.a.loadSettings().NoIndex {
		d.NamesOnly, d.Partly = own.unread, own.partly
	} else {
		d.Preparing = slices.Concat(own.partly, own.unread)
	}
	d.Filters = []filter{{"topic", "Topic", options(allTopics, topic)}, {"book", "Download", options(allBooks, book)},
		{"language", "Language", options(allLanguages, language)}}

	if !d.Filtered {
		for _, p := range ownPages() {
			if hasWords(p.text, want, false) {
				d.Pages = append(d.Pages, nameHit{Label: p.label, Link: p.link})
			}
		}
		for _, m := range manuals {
			if hasWords(words(m.Name), want, true) {
				d.Names = append(d.Names, nameHit{m.Name, m.Link, "My manuals"})
			}
		}
	}
	if len(d.Names) > searchNames {
		d.Names, d.MoreNames = d.Names[:searchNames], len(d.Names)-searchNames
	}
	if query == "" {
		s.render(w, r, 200, "search", "Search", d)
		return
	}

	count := searchEach
	if d.One = book != ""; d.One {
		count = searchPage
	} else {
		start = 0
	}
	groups, failures := make([]searchGroup, len(ask)), make([]error, len(ask))
	var wg sync.WaitGroup
	for i, b := range ask {
		wg.Add(1)
		go func() {
			defer wg.Done()
			groups[i], failures[i] = s.searchOne(ctx, content, b, query, start, count)
		}()
	}
	var mine []searchGroup
	var mineFailed error
	wg.Add(1)
	go func() {
		defer wg.Done()
		mine, _, mineFailed = own.search(ctx, s, query, start, count, false)
	}()
	wg.Wait()
	// Only correct the spelling when hardly anything was found: a word that
	// ReadyShelf does not know may still be right.
	total := 0
	for _, g := range slices.Concat(groups, mine) {
		total += max(g.Total, len(g.Results))
	}
	if mineFailed == nil && total < fewResults {
		if again, words, err := own.search(ctx, s, query, start, count, true); err == nil && words != "" {
			for _, g := range again {
				if len(g.Results) > 0 {
					mine, d.Corrected = again, words
				}
			}
		}
	}
	if r.Context().Err() != nil {
		return // nobody is waiting any more
	}
	if mineFailed != nil {
		mine, d.Manuals = own.groups, 0
	}
	for _, g := range mine {
		groups, failures = append(groups, g), append(failures, mineFailed)
	}
	for i, g := range groups {
		g.More = link("book", g.Key)
		if failures[i] != nil {
			d.Failed = append(d.Failed, g)
			continue
		}
		if g.TitlesOnly {
			d.TitlesOnly = append(d.TitlesOnly, g.Label)
		} else if g.Key != manualsGroup {
			d.Full++
		}
		if len(g.Results) == 0 {
			continue
		}
		// Scores from different indexes cannot be compared, so put first the
		// resources with a page whose title is about these words.
		for _, res := range g.Results {
			title, n := words(res.Title), 0
			for _, w := range want {
				if hasWords(title, []string{w}, false) {
					n++
				}
			}
			g.score = max(g.score, float64(n)/float64(max(len(want), 1)))
		}
		d.Groups = append(d.Groups, g)
	}
	wikipedia := func(g searchGroup) bool { return strings.HasPrefix(g.Key, "wikipedia_") }
	sort.SliceStable(d.Groups, func(i, j int) bool {
		x, y := d.Groups[i], d.Groups[j]
		if x.score != y.score {
			return x.score > y.score
		}
		if x.Manuals() != y.Manuals() {
			return x.Manuals()
		}
		return wikipedia(x) && !wikipedia(y)
	})
	if len(d.Groups) > searchGroups {
		d.Groups, d.Others = d.Groups[:searchGroups], d.Groups[searchGroups:]
	}
	if d.One && len(d.Groups) == 1 {
		g := d.Groups[0]
		if g.TitlesOnly {
			start = 0
		}
		d.From, d.To = start+1, start+len(g.Results)
		if start > 0 {
			d.Prev = link("start", strconv.Itoa(max(start-searchPage, 0)))
		}
		if !g.TitlesOnly && d.To < g.Total && len(g.Results) == searchPage {
			d.Next = link("start", strconv.Itoa(start+searchPage))
		}
	}
	s.render(w, r, 200, "search", "Search", d)
}
