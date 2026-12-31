package main

import (
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestManuals(t *testing.T) {
	_, a, _ := newFake(t, version1())
	s := newWeb(a, 8090, 8091, false)
	if !strings.Contains(s.page(t, "/manuals"), "no manuals yet") {
		t.Error("no empty message")
	}
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(a.path(name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The page made the folder.
	write("manuals/Well pump #2 100%.PDF", "%PDF-pump")
	write("manuals/furnace.pdf", "%PDF-furnace")
	write("manuals/notes.txt", "not a manual")
	write("manuals/._furnace.pdf", "Mac metadata")
	write("secret.pdf", "outside the folder")
	linked := os.Symlink(a.path("secret.pdf"), a.path("manuals/link.pdf")) == nil // Windows may refuse

	page := s.page(t, "/manuals")
	pump := "/manuals/Well%20pump%20%232%20100%25.PDF"
	if i, j := strings.Index(page, ">furnace<"), strings.Index(page, ">Well pump #2 100%<"); i < 0 || j < i {
		t.Errorf("manuals missing or out of order:\n%s", page)
	}
	if !strings.Contains(page, "http://localhost:8091"+pump) {
		t.Errorf("no link to the pump manual:\n%s", page)
	}
	for _, unwanted := range []string{"notes", "._furnace", ">link<", "secret"} {
		if strings.Contains(page, unwanted) {
			t.Errorf("page shows %q", unwanted)
		}
	}

	h := s.contentHandler()
	w := send(h, "GET", here, "localhost:8091", pump, "", nil)
	if w.Code != 200 || w.Body.String() != "%PDF-pump" || w.Header().Get("Content-Type") != "application/pdf" {
		t.Errorf("got %d %q %v", w.Code, w.Body, w.Header())
	}
	refused := []string{"notes.txt", "._furnace.pdf", "missing.pdf", "%2e%2e%2fsecret.pdf", "..%5csecret.pdf", ""}
	if linked {
		refused = append(refused, "link.pdf")
	}
	for _, name := range refused {
		if w := send(h, "GET", here, "localhost:8091", "/manuals/"+name, "", nil); w.Code != 404 {
			t.Errorf("%q: got %d %q", name, w.Code, w.Body)
		}
	}
	// The library's own pages do not serve the files.
	if w := send(s.handler(), "GET", here, "localhost:8090", pump, "", nil); w.Code != 404 {
		t.Errorf("library port: %d", w.Code)
	}
	// Other devices can read, but are not told where the folder is.
	w = send(s.handler(), "GET", phone, "192.168.1.5:8090", "/manuals", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), ">furnace<") || strings.Contains(w.Body.String(), a.dir) {
		t.Errorf("phone: %d %s", w.Code, w.Body)
	}
}

func TestRemoveManual(t *testing.T) {
	_, a, _ := newFake(t, version1())
	s := newWeb(a, 8090, 8091, false)
	s.page(t, "/manuals")              // makes the folder
	const file = "Pump 'A' & B #2.pdf" // characters that need escaping
	for _, name := range []string{"manuals/" + file, "manuals/keep.pdf", "manuals/notes.txt", "secret.pdf"} {
		if err := os.WriteFile(a.path(name), []byte("%PDF-x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	exists := func(name string) bool {
		_, err := os.Stat(a.path(name))
		return err == nil
	}
	query := "/manuals/remove?file=" + url.QueryEscape(file)
	if !strings.Contains(s.page(t, "/manuals"), "/manuals/remove?file=") {
		t.Error("no delete link")
	}
	if !strings.Contains(s.page(t, query), "Delete it") || !exists("manuals/"+file) {
		t.Fatal("asking must not delete")
	}
	// Only managers, only with the token.
	if w := send(s.handler(), "GET", phone, "192.168.1.5:8090", query, "", nil); w.Code != http.StatusForbidden {
		t.Errorf("phone asked: %d", w.Code)
	}
	w := send(s.handler(), "POST", here, "localhost:8090", "/manuals/remove", "http://localhost:8090", url.Values{"file": {file}})
	if w.Code != http.StatusForbidden || !exists("manuals/"+file) {
		t.Errorf("no token: %d", w.Code)
	}
	for _, bad := range []string{"", "notes.txt", "../secret.pdf", "missing.pdf"} {
		w := send(s.handler(), "POST", here, "localhost:8090", "/manuals/remove", "http://localhost:8090",
			url.Values{"file": {bad}, "token": {s.guard.localToken}})
		if w.Code != http.StatusNotFound {
			t.Errorf("%q: got %d", bad, w.Code)
		}
	}
	s.submit(t, "/manuals/remove", url.Values{"file": {file}})
	if exists("manuals/"+file) || !exists("manuals/keep.pdf") || !exists("manuals/notes.txt") || !exists("secret.pdf") {
		t.Error("deleted the wrong files")
	}
}
