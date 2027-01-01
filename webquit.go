package main

// Closing ReadyShelf from its pages.

import (
	"encoding/base64"
	"fmt"
	"html/template"
	"net/http"
)

// closedPage is the last thing shown. Nothing answers once it has been sent,
// so it holds its own style and icon, and links nowhere.
var (
	closedPage  = template.Must(template.New("closed.html").ParseFS(webFiles, "web/layout.html", "web/closed.html"))
	closedStyle = template.CSS(mustRead("web/style.css"))
	closedIcon  = template.URL("data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(mustRead("web/icon.svg")))
)

const closedPolicy = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; frame-ancestors 'none'"

func mustRead(name string) []byte {
	data, err := webFiles.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return data
}

// mayQuit is only so on the computer that runs ReadyShelf, and not for a
// service, which has no Close button.
func (s *web) mayQuit(r *http.Request) bool { return s.quit != nil && local(r) }

// close ends ReadyShelf. It asks first if that would interrupt something.
func (s *web) close(w http.ResponseWriter, r *http.Request) {
	if !s.mayQuit(r) {
		s.message(w, r, http.StatusForbidden, "Not allowed", "Close ReadyShelf on the computer that runs it.")
		return
	}
	s.mu.Lock()
	uploads := s.uploads > 0
	s.mu.Unlock()
	job := s.jobs.snapshot()
	if (job.Running || uploads) && r.PostFormValue("sure") == "" {
		title := ""
		if job.Running {
			title = job.Title
		}
		s.render(w, r, 200, "quit", "Close ReadyShelf?", struct {
			Job     string
			Uploads bool
		}{title, uploads})
		return
	}
	look, _ := readDisplay(r)
	h := w.Header()
	h.Set("Content-Security-Policy", closedPolicy)
	h.Set("Content-Type", "text/html; charset=utf-8")
	err := closedPage.Execute(w, struct {
		Display display
		Style   template.CSS
		Icon    template.URL
		Shared  bool
	}{look, closedStyle, closedIcon, s.lan})
	if err != nil {
		fmt.Fprintln(s.a.out, err)
	}
	s.quit()
}
