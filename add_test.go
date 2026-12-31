package main

import (
	"bytes"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestAddPageSections(t *testing.T) {
	book := func(name, version string) item {
		return item{name: name, version: version, data: []byte(name)}
	}
	_, a, _ := newFake(t, version1(), book("zimgit-water_en", "2026-08"), book("nhs.uk_en_medicines", "2026-09"), book("zimgit-medicine_en", "2026-09"))
	must(t, a.installNames(ctx, []string{"zimgit-medicine_en"}, ""))
	s := newWeb(a, 8090, 8091, false)
	page := s.page(t, "/add")

	for _, want := range []string{
		`Health and first aid <span class="small">2 downloads, 1 in your library</span>`,
		`Water, cooking and preserving food <span class="small">1 download</span>`,
		`data-all="#choices"`, `data-all="#emergency"`, // "Select all" stays
	} {
		if !strings.Contains(page, want) {
			t.Errorf("no %q", want)
		}
	}
	links := regexp.MustCompile(`<a href="#([a-z-]+)">`).FindAllStringSubmatch(page, -1)
	if len(links) != 4 {
		t.Errorf("%d links within the page", len(links))
	}
	for _, m := range links {
		if !strings.Contains(page, `id="`+m[1]+`"`) {
			t.Errorf("the link to %s leads nowhere", m[1])
		}
	}
	// Every filter has somewhere to say that it found nothing.
	for _, m := range regexp.MustCompile(`data-filter="(#[a-z]+)"`).FindAllStringSubmatch(page, -1) {
		if !strings.Contains(page, `data-nothing="`+m[1]+`"`) {
			t.Errorf("the filter for %s cannot say that nothing matches", m[1])
		}
	}
}

func TestAddPageWithoutAnyTopic(t *testing.T) {
	_, a, _ := newFake(t, version1())
	page := newWeb(a, 8090, 8091, false).page(t, "/add")
	if strings.Contains(page, "#emergency") {
		t.Error("links to a section with nothing in it")
	}
}

func TestNothingChosenLeadsBack(t *testing.T) {
	_, a, _ := newFake(t, version1())
	s := newWeb(a, 8090, 8091, false)
	if !strings.Contains(s.page(t, "/review"), `href="/add">Choose what to add</a>`) {
		t.Error("no way back to the choices")
	}
}

func TestPrintedPagesLeadBack(t *testing.T) {
	_, a, _ := newFake(t, version1())
	s := newWeb(a, 8090, 8091, false)
	for _, path := range []string{"/plan", "/radio"} {
		page := s.page(t, path)
		if strings.Count(page, `<p class="back"><a href="/">`) != 1 {
			t.Errorf("%s has no link back", path)
		}
		if !strings.Contains(page, "@media print { .back { display: none; } }") {
			t.Errorf("%s prints the link back", path)
		}
	}
	// In the library folder the link would lead nowhere.
	must(t, a.savePlan())
	must(t, a.saveRadioGuide())
	for _, name := range []string{planFile, radioFile} {
		data, err := os.ReadFile(a.path(name))
		must(t, err)
		if bytes.Contains(data, []byte(`class="back"`)) {
			t.Errorf("the saved %s has the link back", name)
		}
	}
}
