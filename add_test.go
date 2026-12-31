package main

import (
	"bytes"
	"html"
	"net/url"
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

func TestRepeatedChoiceIsNotMissing(t *testing.T) {
	_, a, _ := newFake(t, version1())
	s := newWeb(a, 8090, 8091, false)
	const warning, item = "Kiwix no longer offers", "item=wikipedia_en_all_nopic"
	page := s.page(t, "/review?"+item+"&"+item)
	if strings.Contains(page, warning) {
		t.Error("an item chosen twice is reported as no longer offered")
	}
	if n := strings.Count(page, `name="item" value="wikipedia_en_all_nopic"`); n != 1 {
		t.Errorf("the item is listed %d times", n)
	}
	if !strings.Contains(s.page(t, "/review?"+item+"&"+item+"&item=gone"), warning) {
		t.Error("no warning about an item that is really gone")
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

func TestChangeTheChoicesKeepsThem(t *testing.T) {
	water := item{name: "zimgit-water_en", version: "2026-08", data: []byte("water")}
	canada := item{name: "maps_en_canada", version: "2026-08", data: []byte("canada")}
	medicine := item{name: "zimgit-medicine_en", version: "2026-08", data: []byte("medicine")}
	_, a, _ := newFake(t, version1(), water, canada, medicine)
	s := newWeb(a, 8090, 8091, false)
	box := func(page, value string) string {
		return regexp.MustCompile(`<input type="checkbox" [^>]*value="` + value + `"[^>]*>`).FindString(page)
	}
	back := func(review string) string {
		t.Helper()
		m := regexp.MustCompile(`href="([^"]*)">Change the choices`).FindStringSubmatch(review)
		if m == nil {
			t.Fatal("no way to change the choices")
		}
		return s.page(t, html.UnescapeString(m[1]))
	}

	page := back(s.page(t, "/review?item=zimgit-water_en&item=maps_en_canada&item=wikipedia_en_all_nopic"))
	for _, key := range []string{"zimgit-water_en", "maps_en_canada", "wikipedia_en_all_nopic"} {
		if !strings.Contains(box(page, key), " checked") {
			t.Errorf("%s is no longer ticked", key)
		}
	}
	if strings.Contains(box(page, "zimgit-medicine_en"), " checked") {
		t.Error("ticked something that was not chosen")
	}
	if strings.Contains(box(page, "1"), " checked") {
		t.Error("the checklist was unticked, and is ticked again")
	}
	if n := strings.Count(page, " open>"); n != 3 { // a language, a topic and the maps
		t.Errorf("%d parts are open", n)
	}

	// After "Check this folder" too, and with only the checklist.
	form := url.Values{"item": {"zimgit-water_en"}, "checklist": {"1"}, "folder": {a.dir}, "check": {"1"}, "token": {s.guard.localToken}}
	w := send(s.handler(), "POST", here, "localhost:8090", "/download", "http://localhost:8090", form)
	page = back(w.Body.String())
	if !strings.Contains(box(page, "zimgit-water_en"), " checked") || !strings.Contains(box(page, "1"), " checked") {
		t.Error("choices lost after checking a folder")
	}
	page = back(s.page(t, "/review?checklist=1"))
	if !strings.Contains(box(page, "1"), " checked") || strings.Contains(page, " open>") {
		t.Error("the checklist alone does not come back as it was")
	}
}
