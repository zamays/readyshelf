package main

// ReadyShelf's own index, for what Kiwix's reader cannot look inside: manuals,
// PDFs and a few sites. It is only a copy of their text in plain files, so it
// can be deleted at any time and is then made again. Nothing in it is trusted:
// a damaged part is thrown away. Only English is supported.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	indexDir    = "search-index"
	indexFormat = 1 // change it when the files change, and they are made again
	indexAbout  = "about.json"
	indexPart   = 2 << 20 // characters in one file, roughly
	indexDepth  = 1000    // results that can be paged through
)

// indexPage is a page of a PDF or of a site.
type indexPage struct {
	Path, Title string // Path is empty for a PDF that is a download by itself
	Number      int    // in a PDF, from 1
	Text        string
}

// indexSource is what is known about one manual, guide or Kiwix download. It is
// kept in a folder of its own, beside its numbered parts.
type indexSource struct {
	Format   int      `json:"format"`
	ID       string   `json:"id"`
	Stamp    string   `json:"stamp"` // changes when the file does
	Items    int      `json:"items"` // PDFs or pages to read
	Read     int      `json:"read"`  // how many have been, so it can go on after a restart
	Parts    int      `json:"parts"`
	Pages    int      `json:"pages"` // with text, in all parts
	Bytes    int64    `json:"bytes"`
	Done     bool     `json:"done"`
	Problems []string `json:"problems,omitempty"`
}

func indexFolder(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:8])
}

func (a *App) indexPath(id string, name ...string) string {
	return filepath.Join(append([]string{a.path(indexDir), indexFolder(id)}, name...)...)
}

func partName(n int) string { return fmt.Sprintf("%06d.txt", n) }

// loadIndex reads what is there. Anything else in the folder is left alone,
// except folders named as ReadyShelf names them, which are of no use.
func (a *App) loadIndex() map[string]indexSource {
	out := map[string]indexSource{}
	entries, _ := os.ReadDir(a.path(indexDir))
	for _, e := range entries {
		if raw, err := hex.DecodeString(e.Name()); err != nil || len(raw) != 8 || !e.IsDir() {
			continue
		}
		dir := filepath.Join(a.path(indexDir), e.Name())
		data, err := os.ReadFile(filepath.Join(dir, indexAbout))
		var src indexSource
		if err == nil {
			err = json.Unmarshal(data, &src)
		}
		if err != nil || src.Format != indexFormat || indexFolder(src.ID) != e.Name() || src.Parts < 0 || src.Read < 0 {
			os.RemoveAll(dir)
			continue
		}
		out[src.ID] = src
	}
	return out
}

func (a *App) saveSource(src indexSource) error {
	data, err := json.Marshal(src)
	if err != nil {
		return err
	}
	name := a.indexPath(src.ID, indexAbout)
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	if err := writeSynced(name+".tmp", data); err != nil {
		return err
	}
	return os.Rename(name+".tmp", name)
}

// lower changes only A to Z, so that places in the text stay the same.
func lower(b []byte) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return out
}

// plainText puts text on one line, without the control characters that mark
// where a page starts in a part.
func plainText(s string) string {
	s = strings.ReplaceAll(s, "’", "'")
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
}

func inWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) }

func eachWord(b []byte, use func(word []byte)) {
	for _, w := range bytes.FieldsFunc(b, func(r rune) bool { return !inWord(r) }) {
		use(w)
	}
}

const partHeader = "ReadyShelf search text %d %d %08x %d %08x\n"

// A part is a line saying what follows, then the different words in it, each
// with the number of pages that have it, and then the pages. The words tell
// quickly whether a part is worth reading, and help with typing mistakes.
func packPart(pages []indexPage) []byte {
	count := map[string]int{}
	var text bytes.Buffer
	for _, p := range pages {
		if strings.ContainsFunc(p.Path, unicode.IsControl) {
			continue // no real page has such an address
		}
		title, body := plainText(p.Title), plainText(p.Text)
		fmt.Fprintf(&text, "\x01%s\x02%s\x02%d\x02%s", p.Path, title, p.Number, body)
		seen := map[string]bool{}
		eachWord(lower([]byte(title+" "+body)), func(w []byte) {
			if len(w) <= 40 && !seen[string(w)] {
				seen[string(w)] = true
				count[string(w)]++
			}
		})
	}
	list := make([]string, 0, len(count))
	for w := range count {
		list = append(list, w)
	}
	slices.Sort(list)
	var words bytes.Buffer
	words.WriteByte('\n')
	for _, w := range list {
		fmt.Fprintf(&words, "%s %d\n", w, count[w])
	}
	head := fmt.Sprintf(partHeader, indexFormat, words.Len(), crc32.ChecksumIEEE(words.Bytes()), text.Len(), crc32.ChecksumIEEE(text.Bytes()))
	return slices.Concat([]byte(head), words.Bytes(), text.Bytes())
}

var errIndexDamaged = errors.New("part of the search index is damaged")

// openPart gives the words of a part, and a way to read its pages.
func openPart(name string) (words []byte, pages func() ([]byte, error), err error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, nil, errIndexDamaged
	}
	defer f.Close()
	head := make([]byte, 100)
	n, _ := f.ReadAt(head, 0)
	head, _, _ = bytes.Cut(head[:n], []byte("\n"))
	var format, wordsLen, textLen int
	var wordsSum, textSum uint32
	st, err := f.Stat()
	if _, bad := fmt.Sscanf(string(head)+"\n", partHeader, &format, &wordsLen, &wordsSum, &textLen, &textSum); bad != nil || err != nil ||
		format != indexFormat || wordsLen < 1 || textLen < 0 || int64(len(head)+1+wordsLen+textLen) != st.Size() {
		return nil, nil, errIndexDamaged
	}
	read := func(f *os.File, at, n int, sum uint32) ([]byte, error) {
		b := make([]byte, n)
		if _, err := f.ReadAt(b, int64(at)); err != nil || crc32.ChecksumIEEE(b) != sum {
			return nil, errIndexDamaged
		}
		return b, nil
	}
	words, err = read(f, len(head)+1, wordsLen, wordsSum)
	return words, func() ([]byte, error) {
		f, err := os.Open(name)
		if err != nil {
			return nil, errIndexDamaged
		}
		defer f.Close()
		return read(f, len(head)+1+wordsLen, textLen, textSum)
	}, err
}

// term is a word, with its other endings, or an exact phrase.
type term struct {
	text   string
	phrase bool
	forms  []string
}

// smallWords are on nearly every page, so they say nothing about it.
var smallWords = strings.Fields("a an and are as at be by can do does for from how i in is it my of on or that the this to was what when where which with you your")

// queryTerms reads a search. Words "in quotation marks" are an exact phrase.
func queryTerms(query string) []term {
	query = string(lower([]byte(plainText(strings.NewReplacer("“", `"`, "”", `"`).Replace(query)))))
	var out, small []term
	add := func(t term) {
		if !slices.ContainsFunc(out, func(o term) bool { return o.text == t.text }) && len(out) < 12 {
			out = append(out, t)
		}
	}
	parts := strings.Split(query, `"`)
	for i, part := range parts {
		var list []string
		eachWord([]byte(part), func(w []byte) { list = append(list, string(w)) })
		if i%2 == 1 && i < len(parts)-1 {
			if t := strings.TrimFunc(part, func(r rune) bool { return !inWord(r) }); t != "" {
				add(term{text: t, phrase: true, forms: []string{t}})
			}
			continue
		}
		for _, w := range list {
			if t := (term{text: w, forms: endings(w)}); slices.Contains(smallWords, w) {
				small = append(small, t)
			} else {
				add(t)
			}
		}
	}
	if len(out) == 0 {
		out = small[:min(len(small), 12)]
	}
	return out
}

// endings gives the forms an English word can take. Forms that are not words
// do no harm, as they are not found.
func endings(w string) []string {
	out := []string{w}
	if len(w) < 3 || strings.ContainsFunc(w, func(r rune) bool { return r < 'a' || r > 'z' }) {
		return out
	}
	bases := []string{w}
	strip := func(end, instead string) {
		if b, ok := strings.CutSuffix(w, end); ok && len(b) >= 3 {
			bases = append(bases, b+instead)
			if n := len(b); instead == "" && end != "s" && b[n-1] == b[n-2] {
				bases = append(bases, b[:n-1]) // stopping, stop
			}
		}
	}
	if !strings.HasSuffix(w, "ss") {
		strip("s", "")
	}
	strip("es", "")
	strip("ies", "y")
	strip("ied", "y")
	strip("ed", "")
	strip("ed", "e")
	strip("ing", "")
	strip("ing", "e")
	for _, b := range bases {
		out = append(out, b, b+"s", b+"es", b+"ed", b+"ing")
		last := b[len(b)-1]
		if stem := b[:len(b)-1]; last == 'e' {
			out = append(out, b+"d", stem+"ing")
		} else if last == 'y' {
			out = append(out, stem+"ies", stem+"ied")
		} else if !strings.ContainsRune("aeiouwx", rune(last)) {
			out = append(out, b+string(last)+"ing", b+string(last)+"ed")
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// pagesWith is how many pages of a part have the word.
func pagesWith(words []byte, w string) int {
	i := bytes.Index(words, []byte("\n"+w+" "))
	if i < 0 {
		return 0
	}
	n, _, _ := bytes.Cut(words[i+len(w)+2:], []byte("\n"))
	count, _ := strconv.Atoi(string(n))
	return count
}

// nextWord finds w as a whole word in b, from a place on.
func nextWord(b []byte, w string, from int) int {
	for from < len(b) {
		i := bytes.Index(b[from:], []byte(w))
		if i < 0 {
			return -1
		}
		i += from
		before, _ := utf8.DecodeLastRune(b[:i])
		after, _ := utf8.DecodeRune(b[i+len(w):])
		if (i == 0 || !inWord(before)) && (i+len(w) == len(b) || !inWord(after)) {
			return i
		}
		from = i + len(w)
	}
	return -1
}

// indexShelf is a source as the search page sees it.
type indexShelf struct {
	src   indexSource
	group string // results with the same group are shown together
	name  string // words in it count as being on each page
	link  func(p indexPage) string
	title func(p indexPage) string
}

type indexHit struct {
	page  indexPage
	from  *indexShelf
	score float64
}

type indexFound struct {
	hits  []indexHit // the best ones, best first
	total int
}

// searchIndex finds the pages that have every term. It gives the ids of
// sources that turn out to be damaged; the others are still searched.
func (a *App) searchIndex(ctx context.Context, shelf []indexShelf, terms []term, depth int) (map[string]*indexFound, []string, error) {
	type part struct {
		from  *indexShelf
		pages func() ([]byte, error)
		found [][]string // the forms of each term that it has
		named []bool     // terms in the name of the source
	}
	var parts []part
	var damaged []string
	having := make([]int, len(terms)) // pages with each term
	all := 0
	for i := range shelf {
		from := &shelf[i]
		name := lower([]byte(plainText(from.name)))
		inName := make([]bool, len(terms))
		for t, term := range terms {
			inName[t] = !term.phrase && slices.ContainsFunc(term.forms, func(f string) bool { return nextWord(name, f, 0) >= 0 })
		}
		all += from.src.Pages
		for n := range from.src.Parts {
			if err := ctx.Err(); err != nil {
				return nil, damaged, err
			}
			words, pages, err := openPart(a.indexPath(from.src.ID, partName(n)))
			if err != nil {
				damaged = append(damaged, from.src.ID)
				break
			}
			p, useful, inPages := part{from: from, pages: pages, named: inName}, true, false
			for t, term := range terms {
				var found []string
				if term.phrase {
					ok := true
					eachWord([]byte(term.text), func(w []byte) { ok = ok && (len(w) > 40 || pagesWith(words, string(w)) > 0) })
					if ok {
						found = term.forms
					}
				} else {
					most := 0
					for _, f := range term.forms {
						if n := pagesWith(words, f); n > 0 {
							found = append(found, f)
							most = max(most, n)
						}
					}
					having[t] += most
				}
				useful = useful && (len(found) > 0 || inName[t])
				inPages = inPages || len(found) > 0
				p.found = append(p.found, found)
			}
			if useful && inPages {
				parts = append(parts, p)
			}
		}
	}

	out := map[string]*indexFound{}
	for _, p := range parts {
		if err := ctx.Err(); err != nil {
			return nil, damaged, err
		}
		text, err := p.pages()
		if err != nil {
			damaged = append(damaged, p.from.src.ID)
			continue
		}
		low := lower(text)
		for at := 0; at < len(text); {
			end := len(text)
			if i := bytes.IndexByte(text[at+1:], 1); i >= 0 {
				end = at + 1 + i
			}
			page, score := matchPage(text[at:end], low[at:end], terms, p.found, p.named, having, all)
			at = end
			if score <= 0 {
				continue
			}
			g := out[p.from.group]
			if g == nil {
				g = &indexFound{}
				out[p.from.group] = g
			}
			g.total++
			page.Text = strings.Clone(page.Text)
			g.hits = append(g.hits, indexHit{page, p.from, score})
			if len(g.hits) >= 2*depth+50 {
				g.best(depth)
			}
		}
	}
	for _, g := range out {
		g.best(depth)
	}
	return out, damaged, nil
}

func (g *indexFound) best(depth int) {
	slices.SortStableFunc(g.hits, func(x, y indexHit) int { return cmp.Compare(y.score, x.score) })
	clear(g.hits[min(depth, len(g.hits)):])
	g.hits = g.hits[:min(depth, len(g.hits))]
}

// matchPage scores one page: 0 if it lacks a term. Rare words count for more,
// and so do pages that repeat a word, or have it in the title.
func matchPage(raw, low []byte, terms []term, found [][]string, named []bool, having []int, all int) (indexPage, float64) {
	split := func(b []byte) [][]byte {
		f := bytes.SplitN(b[1:], []byte{2}, 4)
		for len(f) < 4 {
			f = append(f, nil)
		}
		return f
	}
	l := split(low)
	title, text := l[1], l[3]
	number, _ := strconv.Atoi(string(l[2]))
	score, inText, inTitle := 0.0, false, false
	for t := range terms {
		times, titled := 0, false
		for _, f := range found[t] {
			titled = titled || nextWord(title, f, 0) >= 0
			for i := nextWord(text, f, 0); i >= 0 && times < 20; i = nextWord(text, f, i+len(f)) {
				times++
			}
		}
		if times == 0 && !titled && !named[t] {
			return indexPage{}, 0
		}
		inText, inTitle = inText || times > 0, inTitle || titled
		rare := math.Log(1 + float64(max(all-having[t], 0)+1)/float64(having[t]+1))
		n := float64(times)
		score += rare * n / (n + .4 + .8*float64(len(text))/2000)
		if titled {
			score += rare
		}
	}
	// The title of a PDF is on each of its pages, so it is not enough there.
	if !inText && (!inTitle || number > 1) {
		return indexPage{}, 0
	}
	r := split(raw)
	return indexPage{Path: string(r[0]), Title: string(r[1]), Number: number, Text: string(r[3])}, max(score, 1e-9)
}

// excerptOf shows the part of a page with the terms, the matches marked.
func excerptOf(text string, terms []term) []piece {
	low := lower([]byte(text))
	type span struct{ from, to int }
	var hits []span
	for _, t := range terms {
		for _, f := range t.forms {
			for i, n := nextWord(low, f, 0), 0; i >= 0 && n < 50; i, n = nextWord(low, f, i+len(f)), n+1 {
				hits = append(hits, span{i, i + len(f)})
			}
		}
	}
	slices.SortFunc(hits, func(x, y span) int { return cmp.Or(x.from-y.from, y.to-x.to) })
	// Start where the most matches are close together.
	start, best := 0, 0
	for i := range hits {
		n := i
		for n < len(hits) && hits[n].to < hits[i].from+excerptLongest-60 {
			n++
		}
		if n-i > best {
			start, best = hits[i].from, n-i
		}
	}
	from := max(0, start-60)
	if i := strings.IndexByte(text[from:start], ' '); from > 0 && i >= 0 {
		from += i + 1
	}
	to := min(len(text), from+excerptLongest)
	if i := strings.LastIndexByte(text[from:to], ' '); to < len(text) && i > 0 {
		to = from + i
	}
	var out []piece
	add := func(a, b int, hit bool) {
		if a < b {
			out = append(out, piece{strings.ToValidUTF8(text[a:b], ""), hit})
		}
	}
	if from > 0 {
		out = append(out, piece{Text: "… "})
	}
	for _, h := range hits {
		if h.from >= from && h.to <= to {
			add(from, h.from, false)
			add(h.from, h.to, true)
			from = h.to
		}
	}
	add(from, to, false)
	if to < len(text) {
		out = append(out, piece{Text: " …"})
	}
	return out
}

// closest looks for typing mistakes: a word that is in the index and differs
// by a letter or two. It is empty if the word is there in any form, or nothing is
// close enough.
func (a *App) closest(ctx context.Context, shelf []indexShelf, t term) string {
	size := utf8.RuneCountInString(t.text)
	if t.phrase || size < 4 || strings.ContainsFunc(t.text, unicode.IsDigit) {
		return ""
	}
	allowed := 1
	if size >= 8 {
		allowed = 2
	}
	want := []rune(t.text)
	type guess struct{ far, pages int }
	found := map[string]guess{}
	for _, from := range shelf {
		for n := range from.src.Parts {
			if ctx.Err() != nil {
				return ""
			}
			words, _, err := openPart(a.indexPath(from.src.ID, partName(n)))
			if err != nil {
				break
			}
			for line := range bytes.SplitSeq(words, []byte("\n")) {
				w, count, _ := bytes.Cut(line, []byte(" "))
				if len(w) < size-allowed || len(w) > len(t.text)+allowed {
					continue
				}
				g, known := found[string(w)]
				if !known {
					if g.far = editDistance(want, []rune(string(w)), allowed); g.far > allowed {
						continue
					}
				}
				if g.far == 0 || slices.Contains(t.forms, string(w)) {
					return ""
				}
				n, _ := strconv.Atoi(string(count))
				g.pages += n
				found[string(w)] = g
			}
		}
	}
	best, is := "", guess{far: allowed + 1}
	for w, g := range found {
		if g.far < is.far || g.far == is.far && (g.pages > is.pages || g.pages == is.pages && w < best) {
			best, is = w, g
		}
	}
	return best
}

// editDistance counts letters added, left out, changed or swapped with the
// next, up to a little more than limit.
func editDistance(a, b []rune, limit int) int {
	if d := len(a) - len(b); d > limit || -d > limit {
		return limit + 1
	}
	before, last, now := make([]int, len(b)+1), make([]int, len(b)+1), make([]int, len(b)+1)
	for j := range last {
		last[j] = j
	}
	for i := 1; i <= len(a); i++ {
		now[0] = i
		least := i
		for j := 1; j <= len(b); j++ {
			same := 1
			if a[i-1] == b[j-1] {
				same = 0
			}
			now[j] = min(last[j]+1, now[j-1]+1, last[j-1]+same)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				now[j] = min(now[j], before[j-2]+1)
			}
			least = min(least, now[j])
		}
		if least > limit {
			return limit + 1
		}
		before, last, now = last, now, before
	}
	return last[len(b)]
}
