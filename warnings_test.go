package main

import (
	"strings"
	"testing"
)

func TestTooMuchWarnings(t *testing.T) {
	_, a, _ := newFake(t, version1())
	s := newWeb(a, 8090, 8091, false)
	book := func(name, edition string) Book { return Book{Name: name, Edition: edition, Language: "eng"} }
	nopic, mini := book("wikipedia_en_all", "nopic"), book("wikipedia_en_all", "mini")
	french := book("wikipedia_fr_all", "nopic")
	world, canada := book(worldMap, ""), book("maps_en_canada", "")
	have := func(b Book) *Library { return &Library{Books: []Installed{{Name: b.Name, Edition: b.Edition}}} }

	const free = 1 << 50
	for _, c := range []struct {
		name  string
		l     *Library
		books []Book
		total int64
		free  int64
		want  []string
	}{
		{"modest", &Library{}, []Book{nopic, french, canada}, 60e9, free, nil},
		{"two editions", &Library{}, []Book{nopic, mini}, 1e9, free, []string{"one edition"}},
		{"second edition later", have(nopic), []Book{mini}, 1e9, free, []string{"one edition"}},
		{"update of the one kept", have(nopic), []Book{nopic}, 1e9, free, nil},
		{"both maps", &Library{}, []Book{world, canada}, 1e9, free, []string{"whole world"}},
		{"country after world", have(world), []Book{canada}, 1e9, free, []string{"whole world"}},
		{"already both, adding neither", &Library{Books: []Installed{{Name: worldMap}, {Name: "maps_en_canada"}}}, []Book{french}, 1e9, free, nil},
		{"very large", &Library{}, []Book{world}, 150e9, free, []string{"very large"}},
		{"over half", &Library{}, []Book{french}, 6e9, 10e9, []string{"more than half"}},
		{"both", &Library{}, []Book{world}, 150e9, 200e9, []string{"very large download, and would use more than half"}},
	} {
		a.freeSpace = func(string) (int64, bool) { return c.free, true }
		got := s.tooMuch(c.l, c.books, c.total, a.dir)
		if len(got) != len(c.want) {
			t.Errorf("%s: %q", c.name, got)
			continue
		}
		for i := range got {
			if !strings.Contains(got[i], c.want[i]) {
				t.Errorf("%s: %q", c.name, got[i])
			}
		}
	}

	// They reach the page.
	a.freeSpace = func(string) (int64, bool) { return int64(len(version1().data)) + 1, true }
	if !strings.Contains(s.page(t, "/review?item=wikipedia_en_all_nopic"), "more than half of the free space") {
		t.Error("no warning on the review page")
	}
	if strings.Contains(s.page(t, "/add"), "Select all Wikipedia") {
		t.Error("the Wikipedia box is still there")
	}
}
