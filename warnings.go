package main

// Warnings shown before a download that is probably more than someone needs.

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// largeDownload is where a total is worth a second thought.
const largeDownload = 100e9

// tooMuch looks at what was chosen, together with what is already kept.
func (s *web) tooMuch(l *Library, books []Book, total int64, dest string) []string {
	var out []string

	editions := map[string]map[string]bool{} // Wikipedia language code to editions
	maps := map[string]bool{}
	keep := func(name, edition string) {
		if code := (Book{Name: name}).Code(); code != "" {
			if editions[code] == nil {
				editions[code] = map[string]bool{}
			}
			editions[code][edition] = true
		}
		if strings.HasPrefix(name, mapPrefix) {
			maps[name] = true
		}
	}
	for _, i := range l.Books {
		keep(i.Name, i.Edition)
	}
	for _, b := range books {
		keep(b.Name, b.Edition)
	}

	_, languages, _ := s.cached()
	var twice []string
	for _, b := range books {
		if code := b.Code(); code != "" && len(editions[code]) > 1 {
			name := languages[b.Language]
			if name == "" {
				name = code
			}
			if !slices.Contains(twice, name) {
				twice = append(twice, name)
			}
		}
	}
	if len(twice) > 0 {
		sort.Strings(twice)
		if n := len(twice); n > 5 {
			twice = append(twice[:5], fmt.Sprintf("%d more", n-5))
		}
		out = append(out, "You would have more than one edition of Wikipedia in the same language ("+
			strings.Join(twice, ", ")+"). One is enough.")
	}

	choseMap := slices.ContainsFunc(books, func(b Book) bool { return strings.HasPrefix(b.Name, mapPrefix) })
	if choseMap && maps[worldMap] && len(maps) > 1 {
		out = append(out, "The map of the whole world already includes every country and region. You do not need both.")
	}

	big := float64(total) > largeDownload
	half := false
	if !away(s.a, l, dest) {
		free, ok := s.a.freeSpace(existing(dest))
		half = ok && total > free/2 && total <= free // more than all of it is reported for each item
	}
	switch {
	case big && half:
		out = append(out, "This is a very large download, and would use more than half of the free space. It may take days.")
	case big:
		out = append(out, "This is a very large download. It may take days.")
	case half:
		out = append(out, "This would use more than half of the free space.")
	}
	return out
}
