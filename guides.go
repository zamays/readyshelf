package main

// Guides are PDFs that come straight from their publishers, not from Kiwix.
// They are otherwise ordinary downloads: resumed, verified, updated and
// removed like the rest.

import (
	"net/http"
	"slices"
	"strings"
)

// builtinGuides pins each PDF to the exact copy that was reviewed, because the
// publishers give no checksum of their own. If a publisher changes a file, the
// download is refused until the entry here is checked and brought up to date.
// To add a guide, check that its terms allow it, add it here and in
// resources.go, and run scripts/check-resources.sh.
var builtinGuides = []Book{
	// Public download; FEMA asks that it is not altered or shown as an
	// endorsement. https://www.ready.gov/publications
	{
		Name:     "guide-are-you-ready",
		Title:    "Are You Ready? (FEMA)",
		Version:  "2020-09",
		Language: "eng",
		File:     "guide-are-you-ready_2020-09.pdf",
		URL:      "https://www.ready.gov/sites/default/files/2021-11/are-you-ready-guide.pdf",
		Size:     4233522,
		SHA256:   "3873f8ae7528389adacab72259c37b9ae3c507bd3ae23783122e06586560040c",
	},
	// The book may be reproduced in full with its copyright notice, which is on
	// the third page of the file. https://www.oism.org/nwss/
	{
		Name:     "guide-nuclear-war-survival-skills",
		Title:    "Nuclear War Survival Skills",
		Version:  "1987-05",
		Language: "eng",
		File:     "guide-nuclear-war-survival-skills_1987-05.pdf",
		URL:      "https://www.oism.org/nwss/nwss.pdf",
		Size:     73531186,
		SHA256:   "bc5fc754411dba9531c040d7177cf33706533d2771dfb82d1b92c9a8e99e9f7d",
	},
}

const guidePath = "/guides/"

func isPDF(file string) bool { return strings.HasSuffix(file, ".pdf") }

// knownGuide reports whether a listed PDF is exactly one of ours. A list on
// someone else's drive cannot pass off another file as a guide.
func (a *App) knownGuide(i Installed) bool {
	return slices.ContainsFunc(a.guides, func(g Book) bool {
		return g.Name == i.Name && i.Edition == "" && g.Version == i.Version &&
			g.File == i.File && g.SHA256 == i.SHA256
	})
}

func pdfHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "application/pdf")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "frame-ancestors 'none'")
}

// serveGuide shows a downloaded PDF. It is on the content port, away from the
// pages that change the library.
func (s *web) serveGuide(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, guidePath), ".pdf")
	l, err := s.a.LoadLibrary()
	if err != nil {
		http.Error(w, "The library cannot be read.", http.StatusInternalServerError)
		return
	}
	b := l.Find(key)
	if b == nil || !isPDF(b.File) || !s.a.present(l, *b) {
		http.NotFound(w, r)
		return
	}
	name, _ := s.a.locate(l, *b)
	pdfHeaders(w)
	http.ServeFile(w, r, name)
}
