package main

// The pages for choosing and finding folders. Only the computer that runs
// ReadyShelf may name one: a folder is a place on its disks.

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
)

const localFolders = "Folders can only be chosen on the computer that runs ReadyShelf."

type folderOption struct {
	Path, Label, Free string
	Selected          bool
}

// away reports whether dir is a recorded folder that is not connected.
func away(a *App, l *Library, dir string) bool {
	for id, known := range l.Folders {
		if known == dir {
			_, ok := a.folder(l, id)
			return !ok
		}
	}
	return false
}

// destination is the ID of the folder the review page starts with, and whether
// any of the chosen books is new, so that there is a folder to choose.
func destination(l *Library, books []Book, here bool) (id string, fresh bool) {
	var added []string
	for _, b := range books {
		if l.Find(b.Key()) == nil {
			added = append(added, b.Key())
		}
	}
	if len(added) == 0 {
		if len(books) > 0 {
			return l.Find(books[0].Key()).Folder, false
		}
		return l.LastFolder, false
	}
	if here {
		for _, key := range added {
			if slices.Contains(l.Pending, key) {
				return l.PendingFolders[key], true
			}
		}
	}
	return l.LastFolder, true
}

// offer builds the review page. folder is the one picked on it, if any; here
// says that the person is at this computer, and so may pick another.
func (s *web) offer(l *Library, books []Book, folder string, here bool) reviewData {
	id, fresh := destination(l, books, here)
	note := ""
	if folder == "" {
		dir, connected := s.a.folder(l, id)
		folder = dir
		if fresh && here && !connected {
			note = fmt.Sprintf("%s is not connected. Connect that drive and reload this page, or save somewhere else.", dir)
			folder = s.a.dir
		}
	}
	d := s.plan(l, books, folder, !here)
	d.Note = note
	if fresh && here {
		d.Options = s.folderOptions(l, folder)
	}
	return d
}

// folderOptions lists the places new downloads could be saved.
func (s *web) folderOptions(l *Library, selected string) []folderOption {
	var out []folderOption
	add := func(path, label string) {
		if sameFolder(path, selected) {
			path = selected
		}
		if slices.ContainsFunc(out, func(o folderOption) bool { return sameFolder(o.Path, path) }) {
			return
		}
		o := folderOption{Path: path, Label: label, Selected: path == selected}
		if free, ok := s.a.freeSpace(existing(path)); ok {
			o.Free = humanSize(free)
		}
		out = append(out, o)
	}
	add(s.a.dir, "The usual ReadyShelf folder")
	var used []string
	for id := range l.Folders {
		if dir, ok := s.a.folder(l, id); ok {
			used = append(used, dir)
		}
	}
	sort.Strings(used)
	for _, dir := range used {
		add(dir, "Used before")
	}
	for _, root := range s.a.drives() {
		if dir := filepath.Join(root, "ReadyShelf"); writable(existing(dir)) {
			add(dir, "Drive "+driveName(root))
		}
	}
	if !slices.ContainsFunc(out, func(o folderOption) bool { return o.Selected }) {
		add(selected, "Typed folder")
	}
	return out
}

// reviewAgain shows the review page instead of downloading when the folder
// cannot be used, or its free space and warnings have not been seen yet.
func (s *web) reviewAgain(w http.ResponseWriter, r *http.Request, books []Book, folder string, checklist bool) bool {
	if !local(r) {
		s.message(w, r, http.StatusForbidden, "Not allowed", localFolders)
		return true
	}
	var problem error
	if !sameFolder(folder, s.a.dir) {
		problem = checkFolder(folder)
	}
	if problem == nil && r.PostFormValue("check") == "" && folder == r.PostFormValue("shown") {
		return false
	}
	l, err := s.a.LoadLibrary()
	if err != nil {
		s.message(w, r, 500, "Problem", err.Error())
		return true
	}
	var d reviewData
	if problem != nil {
		d = s.offer(l, books, "", true)
		d.Note = "That folder cannot be used: " + problem.Error()
	} else {
		d = s.offer(l, books, folder, true)
		d.Note = "Nothing has been downloaded yet. Check the folder below, then start the download."
	}
	d.Checklist = checklist
	s.render(w, r, 200, "review", "Check before downloading", d)
	return true
}

type folderData struct {
	ID, Where string // the folder being looked for; empty when adding one
	Titles    []string
	Found     []folderOption
	Error     string
}

// folderData describes the folder page: with an ID, where one has gone;
// without, a folder of downloads to add.
func (s *web) folderData(l *Library, id string) folderData {
	d := folderData{ID: id}
	if id != "" {
		d.Where = l.Folders[id]
		for _, b := range l.Books {
			if b.Folder == id {
				d.Titles = append(d.Titles, s.installedLabel(b))
			}
		}
		return d
	}
	for _, root := range s.a.drives() {
		for _, dir := range []string{root, filepath.Join(root, "ReadyShelf")} {
			info, err := readFolderInfo(dir)
			if err == nil && len(info.Books) > 0 && l.Folders[info.ID] == "" && !sameFolder(dir, s.a.dir) {
				d.Found = append(d.Found, folderOption{Path: dir, Selected: len(d.Found) == 0})
			}
		}
	}
	return d
}

func (s *web) folderTitle(id string) string {
	if id == "" {
		return "Add a folder of downloads"
	}
	return "Find a folder"
}

func (s *web) folderPage(w http.ResponseWriter, r *http.Request) {
	if !local(r) {
		s.message(w, r, http.StatusForbidden, "Not allowed", localFolders)
		return
	}
	l, err := s.a.LoadLibrary()
	if err != nil {
		s.message(w, r, 500, "Problem", err.Error())
		return
	}
	id := r.FormValue("id")
	if id != "" && l.Folders[id] == "" {
		s.message(w, r, 404, "Not found", "There is nothing to look for.")
		return
	}
	s.render(w, r, 200, "folder", s.folderTitle(id), s.folderData(l, id))
}

// useChosenFolder is the folder page's form.
func (s *web) useChosenFolder(w http.ResponseWriter, r *http.Request) {
	if !local(r) {
		s.message(w, r, http.StatusForbidden, "Not allowed", localFolders)
		return
	}
	if s.jobs.snapshot().Running {
		s.message(w, r, http.StatusConflict, "Busy", busyText)
		return
	}
	id := r.PostFormValue("id")
	dir := cleanPath(r.PostFormValue("other"))
	if dir == "" {
		dir = r.PostFormValue("folder")
	}
	var err error
	added := 0
	switch {
	case !filepath.IsAbs(dir):
		err = errors.New("type the whole path of the folder, starting with the drive")
	case id != "":
		err = s.a.moveFolder(id, dir)
	default:
		added, err = s.a.addFolder(dir)
	}
	switch {
	case err != nil:
		l, lerr := s.a.LoadLibrary()
		if lerr != nil {
			s.message(w, r, 500, "Problem", lerr.Error())
			return
		}
		d := s.folderData(l, id)
		d.Error = err.Error()
		s.render(w, r, 200, "folder", s.folderTitle(id), d)
	case id == "" && added == 0:
		s.message(w, r, 200, "Nothing new", "Everything in that folder is already in your library, or its files are incomplete.")
	default:
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}
