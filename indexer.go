package main

// Keeping ReadyShelf's own index up to date in the background, one item at a
// time, slowly enough not to be noticed. Everything done is saved as it goes,
// so closing ReadyShelf loses very little.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	indexPoll    = 5 * time.Second  // between looks for changes
	indexRetry   = 15 * time.Second // after something could not be finished
	indexSettle  = 5 * time.Second  // a manual may still be being copied
	indexSpace   = 300 << 20        // left free on the drive
	indexPagesAt = 500              // pages of a site in one part
	indexMostWeb = 300_000          // a larger site is searched by title only
)

// indexer is the state of the background work.
type indexer struct {
	mu      sync.Mutex
	sources map[string]indexSource // what is on the drive
	labels  map[string]string      // names of the current sources, by id
	waiting []string               // ids still to do, the current one first
	stop    context.CancelFunc     // ends the work under way
	problem string                 // why nothing can be saved
	redo    map[string]bool        // ids to throw away and make again
	due     bool                   // it has been asked to look for something to do
	wake    chan struct{}
	files   sync.RWMutex // held for reading by searches, so parts are not deleted under them
	poll    time.Duration
}

func newIndexer() *indexer {
	return &indexer{sources: map[string]indexSource{}, labels: map[string]string{}, redo: map[string]bool{}, due: true, wake: make(chan struct{}, 1), poll: indexPoll}
}

func (x *indexer) source(id string) (indexSource, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	src, ok := x.sources[id]
	return src, ok
}

// wanted is something to index.
type wanted struct {
	id, label, stamp string
	file             string // a PDF, or a Kiwix download
	stem             string // of a Kiwix download, for asking the reader
}

const (
	manualSource = "manual/"
	guideSource  = "guide/"
	kiwixSource  = "kiwix/"
)

// lockIndex keeps two copies of ReadyShelf from working on the same files.
func (a *App) lockIndex() (*os.File, error) {
	if err := os.MkdirAll(a.path(indexDir), 0o755); err != nil {
		return nil, err
	}
	f, err := openPlain(filepath.Join(a.path(indexDir), ".lock"))
	if err != nil {
		return nil, err
	}
	if lockFile(f) != nil {
		f.Close()
		return nil, errors.New("another ReadyShelf is using this library")
	}
	return f, nil
}

// keepIndex works until ctx ends.
func (s *web) keepIndex(ctx context.Context) {
	x := s.index
	lock, err := s.a.lockIndex()
	for err != nil {
		x.report(err)
		if rest(ctx, indexRetry); ctx.Err() != nil {
			return
		}
		lock, err = s.a.lockIndex()
	}
	defer lock.Close()
	x.report(nil)
	sources := s.a.loadIndex()
	x.mu.Lock()
	x.sources = sources
	x.mu.Unlock()

	seen, finished := "?", false
	var tried time.Time
	for ctx.Err() == nil {
		now := s.indexSignature()
		if now != seen || !finished && time.Since(tried) > indexRetry {
			seen, tried = now, time.Now()
			finished = s.updateIndex(ctx)
		}
		select {
		case <-ctx.Done():
		case <-x.wake:
			seen = "?"
		case <-time.After(x.poll):
		}
	}
}

func (x *indexer) report(err error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.problem = ""; err != nil {
		x.problem = err.Error()
	}
}

// changeIndex has the background work start again from what is now wanted. It
// makes the sources in redo again. Only the background work deletes them, so
// that it cannot be saving one at the time.
func (s *web) changeIndex(redo ...string) {
	s.index.mu.Lock()
	for _, id := range redo {
		s.index.redo[id] = true
	}
	s.index.due = true
	if s.index.stop != nil {
		s.index.stop()
	}
	s.index.mu.Unlock()
	select {
	case s.index.wake <- struct{}{}:
	default: // it has been asked already
	}
}

// indexSignature changes when there may be something to do.
func (s *web) indexSignature() string {
	l, err := s.a.LoadLibrary()
	if err != nil {
		return ""
	}
	var files []string
	for _, b := range l.Books {
		if name, ok := s.a.locate(l, b); ok {
			files = append(files, name)
		}
	}
	entries, _ := os.ReadDir(s.a.path(manualsDir))
	for _, e := range entries {
		if isManual(e.Name()) {
			files = append(files, filepath.Join(s.a.path(manualsDir), e.Name()))
		}
	}
	return signature(files) + fmt.Sprint(s.a.loadSettings().NoIndex)
}

// toIndex lists what should be in the index and can be read now. known has the
// ids of everything that belongs in it, including what is on a drive that is
// not connected. sure is false if the list is not complete yet.
func (s *web) toIndex(ctx context.Context) (list []wanted, known map[string]bool, sure bool) {
	known, sure = map[string]bool{}, true
	entries, err := os.ReadDir(s.a.path(manualsDir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, false
	}
	for _, e := range entries {
		st, err := e.Info()
		if err != nil || !isManual(e.Name()) || !st.Mode().IsRegular() {
			continue
		}
		id := manualSource + e.Name()
		known[id] = true
		if age := time.Since(st.ModTime()); age >= 0 && age < indexSettle {
			sure = false
			continue
		}
		list = append(list, wanted{id: id, label: manualTitle(e.Name()), file: filepath.Join(s.a.path(manualsDir), e.Name()), stamp: manualStamp(st)})
	}
	l, err := s.a.LoadLibrary()
	if err != nil {
		return nil, nil, false
	}
	var open map[string]readerBook
	for _, b := range l.Books {
		name, _ := s.a.locate(l, b)
		w := wanted{id: bookSource(b), label: s.installedLabel(b), stamp: bookStamp(b), file: name}
		if isPDF(b.File) {
			known[w.id] = true
			if s.a.present(l, b) && s.guideInEnglish(b) {
				list = append(list, w)
			}
			continue
		}
		if strings.HasPrefix(b.Name, mapPrefix) {
			continue
		}
		known[w.id] = true
		if !s.a.present(l, b) {
			continue
		}
		if open == nil {
			if open, err = s.readerBooks(ctx); err != nil {
				open = map[string]readerBook{}
			}
		}
		w.stem = strings.TrimSuffix(filepath.Base(b.File), ".zim")
		book, isOpen := open[w.stem]
		if !isOpen {
			sure = false // the reader may still be starting
			continue
		}
		if !book.indexed && slices.Equal(book.languages, []string{"eng"}) {
			list = append(list, w)
		}
	}
	// The quick ones first.
	sort.SliceStable(list, func(i, j int) bool { return list[i].stem == "" && list[j].stem != "" })
	return list, known, sure
}

func manualStamp(st os.FileInfo) string {
	return fmt.Sprint(st.Size(), " ", st.ModTime().UnixNano())
}
func bookStamp(b Installed) string { return fmt.Sprint(b.File, " ", b.Size, " ", b.SHA256) }

func bookSource(b Installed) string {
	if isPDF(b.File) {
		return guideSource + b.Key()
	}
	return kiwixSource + b.Key()
}

func (s *web) guideInEnglish(b Installed) bool {
	return slices.ContainsFunc(s.a.guides, func(g Book) bool { return g.Name == b.Name && g.Language == "eng" })
}

// updateIndex does everything there is to do, and reports whether it is all
// done.
func (s *web) updateIndex(ctx context.Context) bool {
	x := s.index
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	x.mu.Lock()
	x.stop = stop
	redo := x.redo
	x.redo = map[string]bool{}
	x.mu.Unlock()
	for id := range redo {
		s.dropSource(id)
	}
	defer func() {
		x.mu.Lock()
		x.stop, x.waiting, x.due = nil, nil, false
		x.mu.Unlock()
	}()

	list, known, sure := s.toIndex(ctx)
	if known == nil {
		return false
	}
	labels, stamps := map[string]string{}, map[string]string{}
	for _, w := range list {
		labels[w.id], stamps[w.id] = w.label, w.stamp
	}
	x.mu.Lock()
	x.labels = labels
	var gone []string
	for id, src := range x.sources {
		if stamp, ok := stamps[id]; !known[id] || ok && stamp != src.Stamp {
			gone = append(gone, id)
		}
	}
	x.mu.Unlock()
	for _, id := range gone {
		s.dropSource(id)
	}
	if s.a.loadSettings().NoIndex {
		return true
	}

	var waiting []string
	for _, w := range list {
		if src, _ := x.source(w.id); !src.Done {
			waiting = append(waiting, w.id)
		}
	}
	for _, w := range list {
		if len(waiting) == 0 || waiting[0] != w.id {
			continue
		}
		x.mu.Lock()
		x.waiting = slices.Clone(waiting)
		x.mu.Unlock()
		err := s.indexOne(ctx, w)
		if ctx.Err() != nil {
			return false
		}
		if waiting = waiting[1:]; err != nil {
			sure = false
			var disk *indexSaveError
			if errors.As(err, &disk) {
				x.report(disk)
				return false
			}
			continue
		}
		x.report(nil)
	}
	return sure
}

// dropSource forgets a source and deletes its files.
func (s *web) dropSource(id string) {
	s.index.mu.Lock()
	delete(s.index.sources, id)
	s.index.mu.Unlock()
	s.index.files.Lock()
	defer s.index.files.Unlock()
	os.RemoveAll(s.a.indexPath(id))
}

// rebuildIndex has the whole index made again.
func (s *web) rebuildIndex() {
	s.index.mu.Lock()
	ids := slices.Collect(maps.Keys(s.index.sources))
	s.index.mu.Unlock()
	s.changeIndex(ids...)
}

func (s *web) chooseIndex(w http.ResponseWriter, r *http.Request, stopped bool) {
	prefs := s.a.loadSettings()
	prefs.NoIndex = stopped
	if err := s.a.saveSettings(prefs); err != nil {
		s.message(w, r, 500, "Problem", err.Error())
		return
	}
	s.changeIndex()
	http.Redirect(w, r, "/settings#search", http.StatusSeeOther)
}

type indexSaveError struct{ error }

// save writes the pages of some items, and then notes that they are done.
func (s *web) savePart(src *indexSource, pages []indexPage, items int) error {
	next := *src
	next.Problems = slices.Clone(src.Problems)
	for len(pages) > 0 {
		n, size := 0, 0
		for n < len(pages) && (n == 0 || size < indexPart) {
			size += len(pages[n].Text)
			n++
		}
		data := packPart(pages[:n])
		if free, ok := s.a.freeSpace(s.a.path(indexDir)); ok && free < indexSpace {
			return &indexSaveError{errors.New("there is too little space left on the drive")}
		}
		name := s.a.indexPath(src.ID, partName(next.Parts))
		err := os.MkdirAll(filepath.Dir(name), 0o755)
		if err == nil {
			err = writeSynced(name, data)
		}
		if err != nil {
			return &indexSaveError{err}
		}
		next.Parts++
		next.Bytes += int64(len(data))
		next.Pages += n
		pages = pages[n:]
	}
	next.Read += items
	next.Done = next.Read >= next.Items
	if err := s.a.saveSource(next); err != nil {
		return &indexSaveError{err}
	}
	*src = next
	s.index.mu.Lock()
	s.index.sources[src.ID] = next
	s.index.mu.Unlock()
	return nil
}

// indexOne reads one manual, guide or download, going on from where it was.
func (s *web) indexOne(ctx context.Context, w wanted) error {
	src, ok := s.index.source(w.id)
	if !ok {
		s.dropSource(w.id) // anything left from before
		src = indexSource{Format: indexFormat, ID: w.id, Stamp: w.stamp, Items: 1}
	}
	if w.stem == "" {
		pages, problem, err := s.pdfPages(ctx, w.file, "", "")
		if err != nil {
			return err
		}
		if problem != "" {
			src.Problems = []string{problem}
		}
		return s.savePart(&src, pages, 1)
	}
	items, err := zimItems(w.file)
	if err != nil {
		items = nil // nothing to be done about it; titles can still be searched
	}
	pdfs, sites := sortItems(items)
	src.Items = len(pdfs) + len(sites)
	if src.Items == 0 {
		return s.savePart(&src, nil, 0)
	}
	if len(pdfs) > 0 {
		titles := s.collectionTitles(ctx, w.stem)
		for src.Read < len(pdfs) {
			p := pdfs[src.Read]
			title := firstOf(titles[path.Base(p.Path)], p.Title, strings.TrimSuffix(path.Base(p.Path), ".pdf"))
			pages, problem, err := s.collectedPDF(ctx, w, p.Path, title)
			if err != nil {
				return err
			}
			if problem != "" {
				src.Problems = append(src.Problems, title+": "+problem)
			}
			if err := s.savePart(&src, pages, 1); err != nil {
				return err
			}
		}
	}
	return s.indexSite(ctx, w, &src, sites, len(pdfs))
}

func firstOf(list ...string) string {
	for _, s := range list {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func (s *web) pdfPages(ctx context.Context, file, path, title string) ([]indexPage, string, error) {
	text, problem, err := readPDF(ctx, file)
	var pages []indexPage
	for i, t := range text {
		if strings.TrimSpace(t) != "" {
			pages = append(pages, indexPage{Path: path, Title: title, Number: i + 1, Text: t})
		}
	}
	return pages, problem, err
}

// collectedPDF reads a PDF that is inside a Kiwix download.
func (s *web) collectedPDF(ctx context.Context, w wanted, name, title string) ([]indexPage, string, error) {
	s.waitForSearches(ctx)
	if err := os.MkdirAll(s.a.indexPath(w.id), 0o755); err != nil {
		return nil, "", &indexSaveError{err}
	}
	tmp := s.a.indexPath(w.id, "reading.pdf")
	defer os.Remove(tmp)
	os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, "", &indexSaveError{err}
	}
	room := int64(1 << 30)
	if free, ok := s.a.freeSpace(s.a.path(indexDir)); ok {
		room = min(room, free-indexSpace)
	}
	var saved error
	err = s.fetchPage(ctx, w.stem, name, func(r io.Reader) error {
		n, err := io.Copy(f, io.LimitReader(r, max(room, 0)+1))
		if n > room {
			saved = errors.New("there is too little space left on the drive")
		}
		return err
	})
	f.Close()
	var status readerError
	switch {
	case saved != nil:
		return nil, "", &indexSaveError{saved}
	case errors.As(err, &status) && status == http.StatusNotFound:
		return nil, pdfDamaged, nil
	case err != nil:
		return nil, "", err
	}
	return s.pdfPages(ctx, tmp, name, title)
}

// waitForSearches lets people's searches go first.
func (s *web) waitForSearches(ctx context.Context) {
	for len(s.asking) > 0 && ctx.Err() == nil {
		rest(ctx, 100*time.Millisecond)
	}
}

func rest(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// fetchPage gets one item of a download from the reader on this computer.
func (s *web) fetchPage(ctx context.Context, stem, name string, use func(io.Reader) error) error {
	return s.askReaderNow(ctx, "/content/"+stem+"/"+name, nil, use)
}

// sitePage is a page to index. LibreTexts keeps the text of a page in a data
// file, and the page itself only leads there.
type sitePage struct {
	item zimItem
	data string
}

// sortItems decides what in a download to index. Collections of videos have
// little text, so for them the titles have to do.
func sortItems(items []zimItem) (pdfs []zimItem, pages []sitePage) {
	data, videos := map[string]bool{}, 0
	for _, i := range items {
		switch {
		case strings.HasPrefix(i.Type, "video/"):
			videos++
		case i.Type == "application/json" && strings.HasPrefix(i.Path, "content/page_content_"):
			data[i.Path] = true
		}
	}
	for _, i := range items {
		switch i.Type {
		case "application/pdf":
			pdfs = append(pdfs, i)
		case "text/html":
			if len(data) == 0 {
				pages = append(pages, sitePage{item: i})
				continue
			}
			number, ok := strings.CutPrefix(i.Path, "index/page_")
			if file := "content/page_content_" + number + ".json"; ok && data[file] {
				pages = append(pages, sitePage{i, file})
			}
		}
	}
	if videos*4 > len(pages) || len(pages) > indexMostWeb {
		pages = nil
	}
	if len(pdfs) > 0 && len(pages) < 10 {
		pages = nil // only the menu of a collection
	}
	return pdfs, pages
}

func (s *web) indexSite(ctx context.Context, w wanted, src *indexSource, list []sitePage, before int) error {
	for src.Read-before < len(list) {
		some := list[src.Read-before:]
		some = some[:min(len(some), indexPagesAt)]
		var pages []indexPage
		missing := 0
		for _, p := range some {
			s.waitForSearches(ctx)
			began := time.Now()
			var text string
			patient, cancel := context.WithTimeout(ctx, 30*time.Second)
			err := s.fetchPage(patient, w.stem, firstOf(p.data, p.item.Path), func(r io.Reader) error {
				raw, err := io.ReadAll(io.LimitReader(r, 8<<20))
				if p.data != "" && err == nil {
					var page struct {
						HTML string `json:"htmlBody"`
					}
					if json.Unmarshal(raw, &page) != nil {
						return nil
					}
					raw = []byte(page.HTML)
				}
				text = htmlText(string(raw))
				return err
			})
			slow := patient.Err() != nil && ctx.Err() == nil
			cancel()
			var status readerError
			if errors.As(err, &status) || slow {
				missing++ // one page may be; the reader is changing if most are
			} else if err != nil {
				return err
			} else if text != "" || p.item.Title != "" {
				pages = append(pages, indexPage{Path: p.item.Path, Title: firstOf(p.item.Title, path.Base(p.item.Path)), Text: text})
			}
			// Leave the reader free half of the time.
			rest(ctx, min(time.Since(began), time.Second))
			if ctx.Err() != nil {
				return ctx.Err()
			}
		}
		if missing > len(some)/2 {
			return errors.New("the reader does not have these pages now")
		}
		if err := s.savePart(src, pages, len(some)); err != nil {
			return err
		}
	}
	return nil
}

var (
	collected  = regexp.MustCompile(`\{[^{}]*'ti': *'((?:[^'\\]|\\.)*)'[^{}]*'fp': *\[([^\]]*)\]`)
	quotedName = regexp.MustCompile(`'((?:[^'\\]|\\.)*)'`)
	escaped    = regexp.MustCompile(`\\(.)`)
)

// collectionTitles reads the names of the PDFs in a collection by file name.
// The collection keeps them in a script for its own menu.
func (s *web) collectionTitles(ctx context.Context, stem string) map[string]string {
	out := map[string]string{}
	s.fetchPage(ctx, stem, "database.js", func(r io.Reader) error {
		raw, err := io.ReadAll(r)
		for _, m := range collected.FindAllStringSubmatch(string(raw), -1) {
			for _, f := range quotedName.FindAllStringSubmatch(m[2], -1) {
				out[path.Base(escaped.ReplaceAllString(f[1], "$1"))] = plainText(escaped.ReplaceAllString(m[1], "$1"))
			}
		}
		return err
	})
	return out
}

var (
	unseen  = regexp.MustCompile(`(?is)<!--.*?-->|<(script|style|template|noscript|nav|svg|head)\b.*?</(script|style|template|noscript|nav|svg|head)\s*>`)
	inline  = regexp.MustCompile(`(?i)</?(a|b|i|em|strong|span|sub|sup|u|small|font|code|abbr|mark|wbr)(\s[^>]*)?>`)
	markups = regexp.MustCompile(`<[^>]*>`)
)

// htmlText is the text of a page, for searching. It is never shown as HTML.
func htmlText(s string) string {
	s = inline.ReplaceAllString(unseen.ReplaceAllString(s, " "), "")
	return plainText(html.UnescapeString(markups.ReplaceAllString(s, " ")))
}

// indexState is what people are told about the index.
type indexState struct {
	Stopped  bool
	Starting bool
	Ready    int    // items that can be searched
	Pages    int    // in them
	Size     string // of the index
	Now      string // the item being read
	Read, Of int    // in that item
	Waiting  int    // items after it
	Problem  string
	Problems []string
}

func (s *web) indexState() indexState {
	st := indexState{Stopped: s.a.loadSettings().NoIndex}
	x := s.index
	x.mu.Lock()
	defer x.mu.Unlock()
	st.Problem, st.Starting = x.problem, x.due
	size := int64(0)
	for _, id := range slices.Sorted(maps.Keys(x.sources)) {
		src := x.sources[id]
		size += src.Bytes
		st.Pages += src.Pages
		if src.Done && src.Pages > 0 {
			st.Ready++
		}
		for _, p := range src.Problems {
			st.Problems = append(st.Problems, problemText(id, firstOf(x.labels[id], strings.TrimSuffix(path.Base(id), ".pdf")), p))
		}
	}
	st.Size = humanSize(size)
	if len(x.waiting) > 0 && !st.Stopped {
		id := x.waiting[0]
		st.Now, st.Waiting = x.labels[id], len(x.waiting)-1
		if src, ok := x.sources[id]; ok && src.Items > 1 {
			st.Read, st.Of = src.Read, src.Items
		}
	}
	return st
}

// problemText names the PDF. In a collection, the problem already does.
func problemText(id, label, problem string) string {
	if strings.HasPrefix(id, kiwixSource) {
		return label + ", " + problem
	}
	return label + ": " + problem
}
