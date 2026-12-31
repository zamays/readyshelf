package main

// What each page shows, and what each form does.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

type shelfItem struct {
	Key, Label, Size, Version, Link string
	Missing, Searchable             bool
	Away                            bool   // its drive is not connected
	Folder                          string // for managers, when not the library folder
	Find                            string // folder ID to look for, when Away
}

type updateNotice struct{ Key, Label, Version, Size string }

type homeData struct {
	Items                []shelfItem
	Updates              []updateNotice
	Pending              []option // unfinished downloads
	CanSearch            bool
	Job                  jobStatus
	Offline, PDF         bool
	Warning, ReaderError string
	Addresses            []string
	Dir                  string
	Elsewhere            bool // some items are in other folders
	CanQuit, AddFolder   bool
	Release              *releaseLink  // a newer ReadyShelf
	News                 string        // says what waits further down the page
	Updated              *updateResult // how updating ReadyShelf went
}

func news(d homeData) string {
	var parts []string
	updates := len(d.Updates)
	if d.Release != nil {
		updates++
	}
	if updates == 1 {
		parts = append(parts, "1 update available")
	} else if updates > 1 {
		parts = append(parts, fmt.Sprintf("%d updates available", updates))
	}
	if n := len(d.Pending); n == 1 {
		parts = append(parts, "1 unfinished download")
	} else if n > 1 {
		parts = append(parts, fmt.Sprintf("%d unfinished downloads", n))
	}
	return strings.Join(parts, ", ")
}

// shelf describes each download, in the order of the library.
func (s *web) shelf(r *http.Request, l *Library, manages bool) []shelfItem {
	content := s.address(r, s.contentPort)
	var out []shelfItem
	for _, b := range l.Books {
		name, connected := s.a.locate(l, b)
		_, err := os.Stat(name)
		item := shelfItem{Key: b.Key(), Label: s.installedLabel(b), Size: humanSize(b.Size), Version: b.Version,
			Link: content + "/viewer#" + b.Key(), Missing: connected && err != nil, Away: !connected,
			Searchable: connected && err == nil && !strings.HasPrefix(b.Name, mapPrefix) && !isPDF(b.File)}
		if isPDF(b.File) {
			item.Link = content + guidePath + b.Key() + ".pdf"
		}
		if manages && b.Folder != "" {
			item.Folder = l.Folders[b.Folder]
			if item.Away && local(r) {
				item.Find = b.Folder
			}
		}
		out = append(out, item)
	}
	return out
}

func (s *web) home(w http.ResponseWriter, r *http.Request) {
	if look, saved := readDisplay(r); saved {
		look.save(w) // so it does not run out on a device still in use
	}
	l, err := s.a.LoadLibrary()
	if err != nil {
		s.message(w, r, 500, "Problem", err.Error())
		return
	}
	books, _, offline := s.cached()
	d := homeData{Job: s.jobs.snapshot(), Offline: offline, Warning: strings.TrimPrefix(s.warning, "Warning: ")}
	s.mu.Lock()
	d.ReaderError = s.readerError
	s.mu.Unlock()
	_, err = os.Stat(s.a.path(checklistFile))
	d.PDF = err == nil
	_, manages := s.guard.manager(r)
	d.Items = s.shelf(r, l, manages)
	d.Elsewhere = slices.ContainsFunc(d.Items, func(i shelfItem) bool { return i.Folder != "" })
	manuals, _ := s.a.manuals("")
	d.CanSearch = len(d.Items)+len(manuals) > 0
	if books != nil {
		for _, u := range s.visibleUpdates(l, books) {
			d.Updates = append(d.Updates, updateNotice{u.New.Key(), s.bookLabel(u.New), u.New.Version, humanSize(u.New.Size)})
		}
	}
	if manages {
		if !d.Job.Running {
			for _, key := range l.Pending {
				d.Pending = append(d.Pending, option{Value: key, Label: s.keyLabel(key)})
			}
		}
		if done := s.lookForRelease(); done != nil {
			select {
			case <-done:
			case <-time.After(releaseWait): // the next page will have it
			case <-r.Context().Done():
			}
		}
		d.Release = s.knownRelease()
		if local(r) {
			if d.Release != nil {
				d.Release.Button = s.offersButton(r)
			}
			d.Updated = s.a.lastUpdate()
		}
		d.Dir = s.a.dir
		d.CanQuit = s.quit != nil && local(r)
		d.AddFolder = local(r)
		if s.lan {
			d.Addresses = lanAddresses(s.port)
		}
	}
	d.News = news(d)
	s.render(w, r, 200, "home", "Your library", d)
}

// choice is one thing that can be ticked on the Add page.
type choice struct {
	Key, Label, Size string
	Bytes            int64 // for the total shown before ticking everything
	Installed        bool
	Chosen           bool // ticked before, when coming back from the review
	Version          string
}

type group struct {
	Title, Note string
	Choices     []choice
}

// Open shows what was ticked before; a part with nothing ticked starts closed.
func (g group) Open() bool { return anyChosen(g.Choices) }

func anyChosen(list []choice) bool {
	return slices.ContainsFunc(list, func(c choice) bool { return c.Chosen })
}

// Count says how much is in a part of the page that starts closed.
func (g group) Count() string {
	out := fmt.Sprintf("%d downloads", len(g.Choices))
	if len(g.Choices) == 1 {
		out = "1 download"
	}
	have := 0
	for _, c := range g.Choices {
		if c.Installed {
			have++
		}
	}
	if have > 0 {
		out += fmt.Sprintf(", %d in your library", have)
	}
	return out
}

type addData struct {
	Error     string
	Languages []group
	Topics    []group
	World     *choice
	Maps      []choice
	Checklist bool // ticked
}

func (d addData) MapsOpen() bool { return anyChosen(d.Maps) }

func (s *web) add(w http.ResponseWriter, r *http.Request) {
	books, err := s.catalog(r.Context(), true)
	if books == nil {
		s.render(w, r, 200, "add", "Add to your library", addData{Error: errorText(err)})
		return
	}
	l, err := s.a.LoadLibrary()
	if err != nil {
		s.message(w, r, 500, "Problem", err.Error())
		return
	}
	_, languages, _ := s.cached()
	// Coming back from the review brings the choices along.
	q := r.URL.Query()
	before := map[string]bool{}
	for _, key := range q["item"] {
		before[key] = true
	}
	d := addData{Checklist: q.Has("checklist")}
	if len(before) == 0 && !d.Checklist {
		d.Checklist = len(l.Books) == 0 // suggested to begin with
	}
	entry := func(b Book, label string) choice {
		old := l.Find(b.Key())
		have := old != nil && old.Version >= b.Version
		return choice{Key: b.Key(), Label: label, Size: humanSize(b.Size), Bytes: b.Size, Installed: have, Chosen: before[b.Key()] && !have}
	}
	byKey := map[string]Book{}
	byCode := map[string]*group{}
	var codes []string
	for _, b := range books {
		byKey[b.Key()] = b
		switch {
		case b.Code() != "":
			g := byCode[b.Code()]
			if g == nil {
				name := languages[b.Language]
				if name == "" {
					name = b.Code()
				}
				g = &group{Title: name + " (" + b.Code() + ")"}
				byCode[b.Code()] = g
				codes = append(codes, b.Code())
			}
			g.Choices = append(g.Choices, entry(b, editionName(b.Edition)))
		case b.Name == worldMap:
			c := entry(b, "Map of the whole world, with roads and landmarks")
			d.World = &c
		case strings.HasPrefix(b.Name, mapPrefix):
			d.Maps = append(d.Maps, entry(b, b.Title))
		}
	}
	// English and French first, then by name.
	first := func(code string) int {
		if i := slices.Index([]string{"en", "fr"}, code); i >= 0 {
			return i
		}
		return 2
	}
	sort.Slice(codes, func(i, j int) bool {
		a, b := codes[i], codes[j]
		if first(a) != first(b) {
			return first(a) < first(b)
		}
		return strings.ToLower(byCode[a].Title) < strings.ToLower(byCode[b].Title)
	})
	for _, c := range codes {
		d.Languages = append(d.Languages, *byCode[c])
	}
	sort.Slice(d.Maps, func(i, j int) bool { return d.Maps[i].Label < d.Maps[j].Label })
	for _, t := range topics {
		g := group{Title: t.Title, Note: t.Note}
		for _, res := range t.Resources {
			if b, ok := byKey[bookKey(res.Name, res.Edition)]; ok {
				c := entry(b, res.About)
				c.Version = b.Version
				g.Choices = append(g.Choices, c)
			}
		}
		if len(g.Choices) > 0 {
			d.Topics = append(d.Topics, g)
		}
	}
	s.render(w, r, 200, "add", "Add to your library", d)
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// chosen looks up the ticked keys in the catalog.
func chosen(books []Book, keys []string) []Book {
	var out []Book
	for _, b := range books {
		if slices.Contains(keys, b.Key()) {
			out = append(out, b)
		}
	}
	return out
}

type reviewItem struct {
	Key, Label, Size, Problem string
	Folder                    string // when it goes somewhere other than Dir
	DeleteFirst               bool   // only possible after deleting the old copy
}

type reviewData struct {
	Items            []reviewItem
	Total, Free, Dir string
	Options          []folderOption // other places new downloads could go
	Note             string
	Checklist, Ready bool
	Missing          int      // chosen things Kiwix no longer offers
	Warnings         []string // reasons to choose less; none of them stops a download
}

// Change leads back to the Add page with the same things ticked.
func (d reviewData) Change() string {
	q := url.Values{}
	for _, item := range d.Items {
		q.Add("item", item.Key)
	}
	if d.Checklist {
		q.Set("checklist", "1")
	}
	return "/add?" + q.Encode()
}

// plan works out whether the chosen downloads fit, one after another. New ones
// go to dest, except that with resume set, unfinished ones stay where they are.
func (s *web) plan(l *Library, books []Book, dest string, resume bool) reviewData {
	d := reviewData{Dir: dest, Ready: true}
	type space struct {
		free  int64
		known bool
	}
	spaces := map[string]*space{}
	in := func(dir string) *space {
		if spaces[dir] == nil {
			free, known := s.a.freeSpace(existing(dir))
			spaces[dir] = &space{free, known}
		}
		return spaces[dir]
	}
	var total int64
	for _, b := range books {
		total += b.Size
		item := reviewItem{Key: b.Key(), Label: s.bookLabel(b), Size: humanSize(b.Size)}
		dir, connected := dest, true
		prev := l.Find(b.Key())
		switch {
		case prev != nil:
			dir, connected = s.a.folder(l, prev.Folder)
		case resume && slices.Contains(l.Pending, b.Key()):
			dir, connected = s.a.folder(l, l.PendingFolders[b.Key()])
		default:
			connected = !away(s.a, l, dest)
		}
		if !sameFolder(dir, dest) {
			item.Folder = dir
		}
		if !connected {
			item.Problem, d.Ready = "The drive this goes to is not connected. Connect it, then try again.", false
			d.Items = append(d.Items, item)
			continue
		}
		var have, old int64
		if st, err := os.Stat(filepath.Join(dir, b.File+".part")); err == nil {
			have = st.Size()
		}
		if prev != nil {
			if st, err := os.Stat(filepath.Join(dir, filepath.Base(prev.File))); err == nil {
				old = st.Size()
			}
		}
		need, sp := b.Size-have, in(dir)
		if err := s.a.checkFileSize(dir, b.Key(), b.Size); err != nil {
			item.Problem, d.Ready = err.Error(), false
		} else if !sp.known || sp.free >= need {
			sp.free -= b.Size - have - old
		} else if old > 0 && sp.free+old >= need {
			item.DeleteFirst = true
			sp.free += old - need
		} else {
			item.Problem, d.Ready = "Not enough free space. Choose less, or use a bigger drive.", false
		}
		d.Items = append(d.Items, item)
	}
	if !away(s.a, l, dest) {
		if free, ok := s.a.freeSpace(existing(dest)); ok {
			d.Free = humanSize(free)
		}
	}
	d.Total = humanSize(total)
	d.Warnings = s.tooMuch(l, books, total, dest)
	return d
}

func (s *web) review(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	keys, checklist := r.Form["item"], r.Form.Get("checklist") != ""
	if len(keys) == 0 && !checklist {
		s.messageWith(w, r, 200, "Nothing chosen", "Tick what you would like to add, then press Review.", "/add", "Choose what to add")
		return
	}
	books, err := s.catalog(r.Context(), true)
	if len(keys) > 0 && books == nil {
		s.message(w, r, 200, "Needs the internet", "Downloading needs the internet. "+errorText(err))
		return
	}
	l, err := s.a.LoadLibrary()
	if err != nil {
		s.message(w, r, 500, "Problem", err.Error())
		return
	}
	found := chosen(books, keys)
	d := s.offer(l, found, "", local(r))
	asked := map[string]bool{} // an item can be sent more than once
	for _, k := range keys {
		asked[k] = true
	}
	d.Checklist, d.Missing = checklist, len(asked)-len(found)
	s.render(w, r, 200, "review", "Check before downloading", d)
}

type removeData struct {
	Key, Label, Size string
	Away             bool
}

func (s *web) confirmRemove(w http.ResponseWriter, r *http.Request) {
	l, err := s.a.LoadLibrary()
	if err != nil {
		s.message(w, r, 500, "Problem", err.Error())
		return
	}
	b := l.Find(r.FormValue("item"))
	if b == nil {
		s.message(w, r, 404, "Not found", "That is not in your library.")
		return
	}
	_, connected := s.a.folder(l, b.Folder)
	s.render(w, r, 200, "remove", "Remove", removeData{b.Key(), s.installedLabel(*b), humanSize(b.Size), !connected})
}

const busyText = "A download or check is still running. Wait for it to finish, or stop it on the progress page."

// start runs a job and shows its progress, unless another is running.
func (s *web) start(w http.ResponseWriter, r *http.Request, title string, work func(context.Context, *App) error) {
	if !s.jobs.start(s.ctx, s.a, title, work) {
		s.message(w, r, http.StatusConflict, "Busy", busyText)
		return
	}
	http.Redirect(w, r, "/status", http.StatusSeeOther)
}

// edit applies a quick change and returns to the home page.
func (s *web) edit(w http.ResponseWriter, r *http.Request, change func() error) {
	if s.jobs.snapshot().Running {
		s.message(w, r, http.StatusConflict, "Busy", busyText)
		return
	}
	if err := change(); err != nil {
		s.message(w, r, 500, "Problem", err.Error())
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *web) changes(mux *http.ServeMux) {
	s.change(mux, "/download", func(w http.ResponseWriter, r *http.Request) {
		keys, checklist := r.PostForm["item"], r.PostFormValue("checklist") != ""
		var books []Book
		if len(keys) > 0 {
			all, err := s.catalog(r.Context(), true)
			if books = chosen(all, keys); len(books) == 0 {
				s.message(w, r, 200, "Nothing to download", "Kiwix does not offer those now, or there is no internet. "+errorText(err))
				return
			}
		}
		agreed := map[string]bool{}
		for _, k := range r.PostForm["deletefirst"] {
			agreed[k] = true
		}
		folder := cleanPath(r.PostFormValue("other"))
		if folder == "" {
			folder = r.PostFormValue("folder")
		}
		if folder != "" && s.reviewAgain(w, r, books, folder, checklist) {
			return
		}
		s.start(w, r, "Downloading", func(ctx context.Context, a *App) error {
			a.deleteFirst, a.saveTo = agreed, folder
			var errs []error
			if checklist {
				errs = append(errs, a.savePlan(), a.saveChecklist(ctx))
			}
			errs = append(errs, a.installAll(ctx, books))
			return errors.Join(errs...)
		})
	})
	s.change(mux, "/checklist", func(w http.ResponseWriter, r *http.Request) {
		s.start(w, r, "Saving the official checklist", func(ctx context.Context, a *App) error {
			return a.saveChecklist(ctx)
		})
	})
	s.change(mux, "/verify", func(w http.ResponseWriter, r *http.Request) {
		s.start(w, r, "Checking your files", func(ctx context.Context, a *App) error {
			damaged, unchecked, err := a.findDamaged(ctx, nil)
			if err != nil {
				return err
			}
			var keys []string
			for _, b := range damaged {
				keys = append(keys, b.Key())
			}
			s.jobs.damaged(keys)
			if len(damaged) == 0 && unchecked == 0 {
				fmt.Fprintln(a.out, "All files are intact.")
			}
			return nil
		})
	})
	s.change(mux, "/repair", func(w http.ResponseWriter, r *http.Request) {
		keys := r.PostForm["item"]
		all, err := s.catalog(r.Context(), true)
		books := chosen(all, keys)
		if len(books) == 0 {
			s.message(w, r, 200, "Cannot repair now", "Repairing needs the internet, and Kiwix must still offer the item. "+errorText(err))
			return
		}
		s.start(w, r, "Repairing", func(ctx context.Context, a *App) error {
			var errs []error
			for _, b := range books {
				errs = append(errs, a.installBook(ctx, b, true))
			}
			return errors.Join(errs...)
		})
	})
	s.change(mux, "/quit", func(w http.ResponseWriter, r *http.Request) {
		if s.quit == nil || !local(r) {
			s.message(w, r, http.StatusForbidden, "Not allowed", "Close ReadyShelf on the computer that runs it.")
			return
		}
		s.message(w, r, 200, "ReadyShelf is closed", "You can close this page. To read your library again, open ReadyShelf.")
		s.quit()
	})
	s.change(mux, "/stop", func(w http.ResponseWriter, r *http.Request) {
		s.jobs.stop()
		http.Redirect(w, r, "/status", http.StatusSeeOther)
	})
	s.change(mux, "/remove", func(w http.ResponseWriter, r *http.Request) {
		key := r.PostFormValue("item")
		s.edit(w, r, func() error {
			l, err := s.a.LoadLibrary()
			if err != nil {
				return err
			}
			if l.Find(key) == nil { // an exact key, never a looser match
				return errors.New("that is not in your library")
			}
			return s.a.remove([]string{key})
		})
	})
	s.change(mux, "/skip", func(w http.ResponseWriter, r *http.Request) {
		key, ver := r.PostFormValue("item"), r.PostFormValue("version")
		s.edit(w, r, func() error {
			return s.a.changeLibrary(func(l *Library) {
				if b := l.Find(key); b != nil {
					b.Skipped = ver
				}
			})
		})
	})
	s.change(mux, "/later", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.dismissed[r.PostFormValue("item")+" "+r.PostFormValue("version")] = true
		s.mu.Unlock()
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
	s.change(mux, "/forget", func(w http.ResponseWriter, r *http.Request) {
		key := r.PostFormValue("item")
		s.edit(w, r, func() error {
			return s.a.changeLibrary(func(l *Library) {
				if slices.Contains(l.Pending, key) {
					s.a.discard(l, key)
				}
			})
		})
	})
	mux.HandleFunc("POST /signout", func(w http.ResponseWriter, r *http.Request) {
		if sameOrigin(r) {
			s.guard.signOut(r)
		}
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
}

// block is a piece of the checklist summary, laid out for small screens.
type block struct {
	Heading, Text, Link string
	Items               []string
}

// summaryBlocks turns the plain-text summary used in the terminal into
// headings, paragraphs, links and lists, so there is one copy of the text.
func summaryBlocks(text string) []block {
	var out []block
	add := func(b block) { out = append(out, b) }
	var last *string // the line that indented lines continue
	for i, line := range strings.Split(strings.TrimSpace(text), "\n") {
		t := strings.TrimSpace(line)
		switch {
		case i == 0 || t == "":
			last = nil
		case strings.HasPrefix(t, "[ ] "):
			if len(out) == 0 || out[len(out)-1].Items == nil {
				add(block{Items: []string{}})
			}
			b := &out[len(out)-1]
			b.Items = append(b.Items, strings.ReplaceAll(t[4:], `run "readyshelf plan"`, "see below"))
			last = &b.Items[len(b.Items)-1]
		case strings.Contains(t, "https://"):
			name, link, _ := strings.Cut(t, "https://")
			add(block{Text: strings.TrimSpace(strings.TrimSuffix(name, ": ")), Link: "https://" + link})
			last = nil
		case last != nil && strings.HasPrefix(line, "      "):
			*last += " " + t
		case strings.HasPrefix(line, "  ") || !strings.HasPrefix(line, " ") && strings.ToUpper(t[:5]) == t[:5]:
			add(block{Heading: t})
			last = nil
		case last != nil:
			*last += " " + t
		default:
			add(block{Text: t})
			last = &out[len(out)-1].Text
		}
	}
	return out
}
