package main

// ReadyShelf's own pages. Reading them is open to anyone who can connect;
// anything that changes the library goes through guard.

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webFiles embed.FS

var pages = func() map[string]*template.Template {
	funcs := template.FuncMap{"size": humanSize, "join": func(s []string) string { return strings.Join(s, "; ") }}
	m := map[string]*template.Template{}
	for _, name := range []string{"home", "add", "review", "remove", "folder", "status", "signin", "checklist", "manuals", "manualremove", "message", "settings", "search", "update", "quit"} {
		m[name] = template.Must(template.New("layout.html").Funcs(funcs).ParseFS(webFiles, "web/layout.html", "web/searchbox.html", "web/"+name+".html"))
	}
	return m
}()

const catalogLife = time.Hour

type web struct {
	a                             *App
	ctx                           context.Context // ends when ReadyShelf closes
	port, contentPort, readerPort int
	lan                           bool
	guard                         *guard
	jobs                          jobs
	warning                       string // about the reader program
	quit                          func() // closes ReadyShelf; nil for a service

	mu          sync.Mutex
	books       []Book
	languages   map[string]string
	fetched     time.Time
	offline     bool
	dismissed   map[string]bool // updates answered "not now"
	readerError string
	release     releaseState
	kiwix       kiwixSchedule
	updating    bool           // ReadyShelf itself
	uploads     int            // manuals being added
	closing     bool           // nothing more may be added
	hasIcon     bool           // in the menu bar or beside the clock
	pending     *pendingUpdate // what to do after closing

	fetch sync.Mutex // one catalog download at a time

	readerClient *http.Client  // never through an internet proxy
	asking       chan struct{} // limits searches under way, from everyone
	patience     time.Duration // with a search of everything
	index        *indexer
}

func newWeb(a *App, port, contentPort int, lan bool) *web {
	return &web{a: a, ctx: context.Background(), port: port, contentPort: contentPort, lan: lan,
		guard: newGuard(a, port), dismissed: map[string]bool{},
		readerClient: &http.Client{Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		asking:       make(chan struct{}, searchAtOnce), patience: searchPatience, index: newIndexer()}
}

// run serves until ctx ends. ready is called once both ports are open.
func (s *web) run(ctx context.Context, reader string, ready func(url string)) error {
	ui, err := listen(s.port, s.lan)
	if err != nil {
		return err
	}
	defer ui.Close()
	content, err := listen(s.contentPort, s.lan)
	if err != nil {
		return err
	}
	defer content.Close()
	if s.readerPort, err = freePort(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.ctx = ctx

	var wg sync.WaitGroup
	servers := []*http.Server{
		{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second},
		{Handler: s.contentHandler(), ReadHeaderTimeout: 10 * time.Second},
	}
	failed := make(chan error, len(servers))
	for i, l := range []net.Listener{ui, content} {
		go func() { failed <- servers[i].Serve(l) }()
	}
	wg.Add(1)
	go func() { defer wg.Done(); s.a.serve(ctx, reader, s.readerPort, s.reportReader) }()

	// Ask about ReadyShelf before the browser opens, so the first page can say.
	newer := s.lookForRelease()
	wg.Add(1)
	go func() {
		defer wg.Done()
		if newer != nil {
			<-newer
			if r := s.knownRelease(); r != nil {
				fmt.Fprintf(s.a.out, "ReadyShelf %s is available: %s\n", r.Name, r.Link)
			}
		}
	}()
	ready(fmt.Sprintf("http://localhost:%d/", s.port))
	wg.Add(1)
	go func() { defer wg.Done(); s.watchKiwix(ctx) }()
	wg.Add(1)
	go func() { defer wg.Done(); s.keepIndex(ctx) }()

	select {
	case <-ctx.Done():
		err = nil
	case err = <-failed:
	}
	cancel()
	shutdown, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	for _, server := range servers {
		if server.Shutdown(shutdown) != nil {
			server.Close()
		}
	}
	s.jobs.wg.Wait()
	wg.Wait()
	return err
}

func (s *web) reportReader(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	if msg != "" && msg != s.readerError {
		fmt.Fprintln(s.a.out, msg)
	}
	s.readerError = msg
}

// catalog returns the list of downloads, fetching it when it is old. Offline,
// the last list is returned with the error.
func (s *web) catalog(ctx context.Context, needed bool) ([]Book, error) {
	s.fetch.Lock()
	defer s.fetch.Unlock()
	s.mu.Lock()
	books, age, offline := s.books, time.Since(s.fetched), s.offline
	s.mu.Unlock()
	if books != nil && age < catalogLife {
		return books, nil
	}
	// Pages that only show notices do not wait for the internet again.
	if !needed && offline {
		return books, errors.New(offlineNote)
	}
	fresh, err := s.a.FetchCatalog(ctx)
	var names map[string]string
	if err == nil {
		names, _ = s.a.FetchLanguageNames(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		// A caller who leaves says nothing about the internet connection.
		if ctx.Err() == nil {
			s.offline, s.kiwix.failed = true, time.Now()
		}
		return books, err
	}
	s.books, s.languages, s.fetched, s.offline = fresh, names, time.Now(), false
	return fresh, nil
}

// cached is the list already fetched, without waiting for the internet.
func (s *web) cached() (books []Book, languages map[string]string, offline bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.books, s.languages, s.offline
}

// label names a download for people who do not know Kiwix's file names.
func label(name, edition, title string, languages map[string]string, language string) string {
	b := Book{Name: name}
	s := title
	switch {
	case b.Code() != "":
		if l := languages[language]; l != "" {
			s = "Wikipedia: " + l
		} else {
			s = "Wikipedia (" + b.Code() + ")"
		}
	case name == worldMap:
		s = "Map of the whole world"
	case len(name) > len(mapPrefix) && name[:len(mapPrefix)] == mapPrefix:
		if s == "" {
			s = name[len(mapPrefix):]
		}
		s = "Map: " + s
	default:
		for _, t := range topics {
			for _, r := range t.Resources {
				if r.Name == name {
					return r.About
				}
			}
		}
		if s == "" {
			s = name
		}
	}
	if edition != "" {
		s += ", " + editionName(edition)
	}
	return s
}

// keyLabel is for when only the key is known, such as an unfinished download.
func (s *web) keyLabel(key string) string {
	books, languages, _ := s.cached()
	for _, b := range books {
		if b.Key() == key {
			return label(b.Name, b.Edition, b.Title, languages, b.Language)
		}
	}
	for _, t := range topics {
		for _, r := range t.Resources {
			if bookKey(r.Name, r.Edition) == key {
				return r.About
			}
		}
	}
	name, edition := key, ""
	if i := strings.LastIndexByte(key, '_'); i > 0 && slices.Contains([]string{"maxi", "nopic", "mini"}, key[i+1:]) {
		name, edition = key[:i], key[i+1:]
	}
	return label(name, edition, "", languages, "")
}

func (s *web) bookLabel(b Book) string {
	_, languages, _ := s.cached()
	return label(b.Name, b.Edition, b.Title, languages, b.Language)
}

func (s *web) installedLabel(i Installed) string {
	books, languages, _ := s.cached()
	for _, b := range books {
		if b.Key() == i.Key() {
			return label(b.Name, b.Edition, b.Title, languages, b.Language)
		}
	}
	return label(i.Name, i.Edition, i.Title, nil, "")
}

// view is what every page is given.
type view struct {
	Title     string
	Page      string // which page this is, for the menu
	Display   display
	Version   string // of ReadyShelf
	Manager   bool
	Local     bool
	SignedIn  bool
	CanSignIn bool
	CanQuit   bool   // from this page
	IconPlace string // where the icon that can also quit is, if there is one
	Token     string
	Refresh   bool // reload by itself when scripts are off
	Data      any
}

const pagePolicy = "default-src 'none'; style-src 'self'; script-src 'self'; connect-src 'self'; img-src 'self'; " +
	"form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

func (s *web) render(w http.ResponseWriter, r *http.Request, status int, page, title string, data any) {
	v := view{Title: title, Page: page, Version: s.a.version, Local: local(r), Data: data}
	v.Display, _ = readDisplay(r)
	v.Token, v.Manager = s.guard.manager(r)
	v.SignedIn = v.Manager && !v.Local
	_, v.CanSignIn = s.a.loadPassword()
	v.CanSignIn = v.CanSignIn && !v.Manager
	v.CanQuit = v.Manager && s.mayQuit(r) && page != "signin"
	v.IconPlace = s.iconPlace()
	if page == "signin" {
		v.Token = s.guard.loginToken
	}
	if j, ok := data.(jobStatus); ok {
		v.Refresh = j.Running && !j.Restarting
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := pages[page].Execute(w, v); err != nil {
		fmt.Fprintln(s.a.out, err)
	}
}

func (s *web) message(w http.ResponseWriter, r *http.Request, status int, title, text string) {
	s.messageWith(w, r, status, title, text, "", "")
}

// messageWith also links to where the visitor can put it right.
func (s *web) messageWith(w http.ResponseWriter, r *http.Request, status int, title, text, link, label string) {
	s.render(w, r, status, "message", title, struct{ Text, Link, Label string }{text, link, label})
}

// printable adds a way back to a page made for printing. The copies saved in
// the library folder do not get it: there it would lead nowhere.
func printable(page []byte) []byte {
	page = bytes.Replace(page, []byte("</style>"), []byte("  .back a { display: inline-block; padding: 3mm 0; color: #0b5c8a; }\n  @media print { .back { display: none; } }\n</style>"), 1)
	return bytes.Replace(page, []byte("<body>"), []byte("<body>\n<p class=\"back\"><a href=\"/\">Back to your library</a></p>"), 1)
}

func (s *web) handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(webFiles, "web")
	for _, name := range []string{"style.css", "app.js", "icon.svg", "apple-touch-icon.png"} {
		mux.HandleFunc("GET /"+name, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFileFS(w, r, static, name)
		})
	}
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(versionHeader, s.a.version)
		io.WriteString(w, pingReply)
	})
	mux.HandleFunc("GET /search", s.search)
	mux.HandleFunc("GET /checklist", func(w http.ResponseWriter, r *http.Request) {
		_, err := os.Stat(s.a.path(checklistFile))
		s.render(w, r, 200, "checklist", "Prepare", map[string]any{"Blocks": summaryBlocks(checklistSummary), "PDF": err == nil})
	})
	mux.HandleFunc("GET /checklist.pdf", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		http.ServeFile(w, r, s.a.path(checklistFile))
	})
	mux.HandleFunc("GET /plan", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(printable(planForm))
	})
	mux.HandleFunc("GET /radio", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(printable(radioGuide))
	})
	// Bookmarks from earlier versions, when content was on this port.
	for _, path := range []string{"GET /viewer", "GET /content/"} {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, s.address(r, s.contentPort)+r.URL.RequestURI(), http.StatusFound)
		})
	}
	mux.HandleFunc("GET /manuals", s.manualsPage)
	mux.HandleFunc("POST "+uploadPath, s.uploadManuals)
	mux.HandleFunc("GET /manuals/remove", s.managed(s.confirmRemoveManual))
	s.change(mux, "/manuals/remove", s.removeManual)
	mux.HandleFunc("GET /signin", func(w http.ResponseWriter, r *http.Request) {
		s.render(w, r, 200, "signin", "Sign in", "")
	})
	mux.HandleFunc("POST /signin", s.signIn)
	mux.HandleFunc("GET /add", s.managed(s.add))
	mux.HandleFunc("GET /review", s.managed(s.review))
	mux.HandleFunc("GET /remove", s.managed(s.confirmRemove))
	mux.HandleFunc("GET /folder", s.managed(s.folderPage))
	s.change(mux, "/folder", s.useChosenFolder)
	mux.HandleFunc("GET /status", s.managed(func(w http.ResponseWriter, r *http.Request) {
		s.render(w, r, 200, "status", "Progress", s.jobs.snapshot())
	}))
	mux.HandleFunc("GET /status.json", s.managed(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(s.jobs.snapshot())
	}))
	s.changes(mux)
	s.settingsRoutes(mux)
	s.updateRoutes(mux)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.guard.allowedHost(r, s.port) {
			http.Error(w, "Open ReadyShelf using localhost or this computer's IP address.", http.StatusMisdirectedRequest)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", pagePolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		limit := int64(1 << 20)
		if r.URL.Path == uploadPath {
			limit = maxUpload
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		mux.ServeHTTP(w, r)
	})
}

// managed limits a page to people who may change the library.
func (s *web) managed(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.guard.manager(r); !ok {
			s.render(w, r, http.StatusForbidden, "signin", "Sign in", "")
			return
		}
		h(w, r)
	}
}

// change registers a form. It must come from our own page, from someone who
// may change the library, and carry that person's token.
func (s *web) change(mux *http.ServeMux, path string, h http.HandlerFunc) {
	mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		token, ok := s.guard.manager(r)
		if !ok || !sameOrigin(r) || !tokenMatches(r, token) {
			s.message(w, r, http.StatusForbidden, "Not allowed", "Nothing was changed. Go back to the home page, reload it and try again.")
			return
		}
		h(w, r)
	})
}

func (s *web) signIn(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) || !tokenMatches(r, s.guard.loginToken) {
		s.message(w, r, http.StatusForbidden, "Not allowed", "Reload the sign-in page and try again.")
		return
	}
	cookie, ok := s.guard.signInWith(r.PostFormValue("password"))
	if !ok {
		s.render(w, r, http.StatusForbidden, "signin", "Sign in", "That password is not right.")
		return
	}
	http.SetCookie(w, cookie)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
