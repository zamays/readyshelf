package main

// Searching ReadyShelf's own index for the search page.

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

const manualsGroup = "my-manuals" // in place of the key of a download

// ownIndex is what one search can use of the index.
type ownIndex struct {
	shelf      []indexShelf
	groups     []searchGroup // without results yet, in the order found
	unreadable []string
	partly     []string // still being read
	unread     []string // PDFs not read yet
}

// add makes a source part of the search, and reports whether it has any text.
// stamp is that of the file as it is now: an index of an older one would lead
// to the wrong pages.
func (o *ownIndex) add(s *web, id, stamp string, g searchGroup, name string, link, title func(indexPage) string) bool {
	src, ok := s.index.source(id)
	if !ok || src.Stamp != stamp {
		if !strings.HasPrefix(id, kiwixSource) || !s.a.loadSettings().NoIndex {
			o.unread = append(o.unread, name) // for the others, the titles are searched
		}
		return false
	}
	if !src.Done {
		note := name
		if src.Items > 1 {
			note += fmt.Sprintf(" (%d of %d done)", src.Read, src.Items)
		}
		o.partly = append(o.partly, note)
	}
	for _, p := range src.Problems {
		if title, _, ok := strings.Cut(p, ": "); ok { // a PDF in a collection
			o.unreadable = append(o.unreadable, title)
		} else {
			o.unreadable = append(o.unreadable, name)
		}
	}
	if src.Pages == 0 {
		return false
	}
	o.shelf = append(o.shelf, indexShelf{src: src, group: g.Key, name: name, link: link, title: title})
	if !slices.ContainsFunc(o.groups, func(x searchGroup) bool { return x.Key == g.Key }) {
		o.groups = append(o.groups, g)
	}
	return true
}

func pdfLink(link string, p indexPage) string { return fmt.Sprint(link, "#page=", p.Number) }

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

func pdfPageTitle(name string) func(indexPage) string {
	return func(p indexPage) string { return fmt.Sprintf("%s, page %d", firstOf(p.Title, name), p.Number) }
}

// addManual and the two after it know how each kind is opened.
func (o *ownIndex) addManual(s *web, m manual) {
	o.add(s, manualSource+m.File, m.stamp, searchGroup{Key: manualsGroup, Label: "My manuals"}, m.Name,
		func(p indexPage) string { return pdfLink(m.Link, p) }, pdfPageTitle(m.Name))
}

func (o *ownIndex) addGuide(s *web, b Installed, item shelfItem) bool {
	return o.add(s, bookSource(b), bookStamp(b), searchGroup{Key: item.Key, Label: item.Label}, item.Label,
		func(p indexPage) string { return pdfLink(item.Link, p) }, pdfPageTitle(item.Label))
}

func (o *ownIndex) addDownload(s *web, content string, b Installed, r readable) bool {
	return o.add(s, bookSource(b), bookStamp(b), searchGroup{Key: r.key, Label: r.label}, r.label,
		func(p indexPage) string {
			if p.Number > 0 {
				return pdfLink(content+"/content/"+r.alias+"/"+escapePath(p.Path), p)
			}
			return viewerLink(content, r, escapePath(p.Path))
		},
		func(p indexPage) string {
			if p.Number > 0 {
				return pdfPageTitle(r.label)(p)
			}
			return pageTitle(p.Title)
		})
}

// search fills in the groups. If a word is nowhere in the index but looks like
// a typing mistake, correct tries again with the word that was probably meant.
func (o *ownIndex) search(ctx context.Context, s *web, query string, start, count int, correct bool) (groups []searchGroup, corrected string, err error) {
	if len(o.shelf) == 0 {
		return nil, "", nil
	}
	terms := queryTerms(query)
	if len(terms) == 0 {
		return o.groups, "", nil
	}
	select {
	case s.asking <- struct{}{}:
		defer func() { <-s.asking }()
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
	s.index.files.RLock()
	defer s.index.files.RUnlock()
	if correct {
		changed := false
		for i, t := range terms {
			if w := s.a.closest(ctx, o.shelf, t); w != "" {
				terms[i], changed = term{text: w, forms: endings(w)}, true
			}
		}
		if !changed {
			return o.groups, "", ctx.Err()
		}
		var words []string
		for _, t := range terms {
			if t.phrase {
				t.text = `"` + t.text + `"`
			}
			words = append(words, t.text)
		}
		corrected = strings.Join(words, " ")
	}
	found, damaged, err := s.a.searchIndex(ctx, o.shelf, terms, min(start+count, indexDepth))
	if len(damaged) > 0 {
		// Made again in the background; the rest was still searched.
		s.changeIndex(damaged...)
	}
	if err != nil {
		return nil, "", err
	}
	for _, g := range o.groups {
		if f := found[g.Key]; f != nil {
			if g.Total = f.total; start+count >= indexDepth {
				g.Total = min(g.Total, indexDepth) // the last page
			}
			for _, h := range f.hits[min(start, len(f.hits)):min(start+count, len(f.hits))] {
				g.Results = append(g.Results, searchResult{h.from.title(h.page), h.from.link(h.page), excerptOf(h.page.Text, terms)})
			}
		}
		groups = append(groups, g)
	}
	return groups, corrected, nil
}
