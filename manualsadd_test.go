package main

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func savedManuals(t *testing.T, a *App) map[string]string {
	t.Helper()
	got := map[string]string{}
	entries, _ := os.ReadDir(a.path(manualsDir))
	for _, e := range entries { // hidden leftovers count too
		data, err := os.ReadFile(a.path("manuals/" + e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		got[e.Name()] = string(data)
	}
	return got
}

func TestManualName(t *testing.T) {
	for in, want := range map[string]string{
		"Furnace.PDF": "Furnace", "../../etc/passwd": "etc passwd", `a\b:c?.pdf`: "a b c",
		".hidden": "hidden", "": "Manual", "...": "Manual", "con.pdf": "Manual con",
		"COM9": "Manual COM9", "lpt4.txt.pdf": "Manual lpt4.txt", "LPT9": "Manual LPT9", "COM10": "COM10",
		"x\u202e\nfdp": "xfdp", strings.Repeat("é", 200): strings.Repeat("é", 75),
	} {
		if got := manualName(in); got != want {
			t.Errorf("manualName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUploadManuals(t *testing.T) {
	_, a, _ := newFake(t, version1())
	s := newWeb(a, 8090, 8091, false)
	upload := func(from, host, origin, token, name string, files ...[2]string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		m := multipart.NewWriter(&body)
		m.WriteField("token", token)
		m.WriteField("name", name)
		for _, f := range files {
			p, _ := m.CreateFormFile("file", f[0])
			p.Write([]byte(f[1]))
		}
		m.Close()
		r := httptest.NewRequest("POST", "http://"+host+uploadPath, &body)
		r.RemoteAddr = from
		r.Header.Set("Content-Type", m.FormDataContentType())
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		return w
	}
	const origin = "http://localhost:8090"
	tok := s.guard.localToken
	pdf := [2]string{"pump.pdf", "%PDF-one"}

	for _, w := range []*httptest.ResponseRecorder{
		upload(here, "localhost:8090", "http://evil.example", tok, "", pdf),
		upload(here, "localhost:8090", origin, "wrong", "", pdf),
		upload(phone, "192.168.1.5:8090", "http://192.168.1.5:8090", tok, "", pdf),
	} {
		if w.Code != http.StatusForbidden {
			t.Errorf("got %d", w.Code)
		}
	}
	if got := savedManuals(t, a); len(got) != 0 {
		t.Fatalf("saved without permission: %v", got)
	}

	// Larger than other forms may be.
	big := "%PDF-" + strings.Repeat("x", 3<<20)
	if w := upload(here, "localhost:8090", origin, tok, "", pdf, [2]string{"big.pdf", big}); w.Code != http.StatusSeeOther {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	// The same name again does not replace the first.
	upload(here, "localhost:8090", origin, tok, "pump", [2]string{"other.pdf", "%PDF-two"})
	w := upload(here, "localhost:8090", origin, tok, "", [2]string{"page.pdf", "<html>"})
	if w.Code != 400 || !strings.Contains(w.Body.String(), "not a PDF") {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	got := savedManuals(t, a)
	if len(got) != 3 || got["pump.pdf"] != "%PDF-one" || got["pump (2).pdf"] != "%PDF-two" || got["big.pdf"] != big {
		t.Errorf("saved %d files", len(got))
	}
}
