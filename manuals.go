package main

// My manuals are PDFs the owner saved themselves, such as appliance and vehicle
// manuals. ReadyShelf lists and shows them. It deletes one only when
// asked to.

import (
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
)

const (
	manualsDir  = "manuals" // in the library folder
	manualsPath = "/manuals/"
)

type manual struct {
	Name, Size, Link, File string
	Problem                string // with its text, for searching
	stamp                  string
}

type manualsData struct {
	Items  []manual
	Folder string // for managers
}

// isManual leaves out hidden files, such as the ones a Mac adds to some drives.
func isManual(name string) bool {
	return !strings.HasPrefix(name, ".") && strings.HasSuffix(strings.ToLower(name), ".pdf")
}

// openManual opens one file in the manuals folder. A link or anything else that
// is not an ordinary file is refused, so nothing outside the folder is shown.
func (a *App) openManual(name string) (*os.File, fs.FileInfo, error) {
	root, err := os.OpenRoot(a.path(manualsDir))
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	st, err := root.Lstat(name)
	if err != nil || !isManual(name) || !st.Mode().IsRegular() {
		return nil, nil, fs.ErrNotExist
	}
	f, err := root.Open(name)
	return f, st, err
}

// manualTitle is the file name without its extension.
func manualTitle(file string) string { return file[:len(file)-len(".pdf")] }

// removeManual deletes one manual. Like openManual, it reaches nothing else.
func (a *App) removeManual(name string) error {
	f, _, err := a.openManual(name)
	if err != nil {
		return err
	}
	f.Close() // Windows cannot delete an open file
	root, err := os.OpenRoot(a.path(manualsDir))
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Remove(name)
}

// manuals lists the manuals by name, ignoring capitals.
func (a *App) manuals(content string) ([]manual, error) {
	entries, err := os.ReadDir(a.path(manualsDir))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var out []manual
	for _, e := range entries {
		st, err := e.Info()
		if err != nil || !isManual(e.Name()) || !st.Mode().IsRegular() {
			continue
		}
		out = append(out, manual{Name: manualTitle(e.Name()), Size: humanSize(st.Size()), Link: content + manualsPath + url.PathEscape(e.Name()),
			File: e.Name(), stamp: manualStamp(st)})
	}
	slices.SortFunc(out, func(x, y manual) int { return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)) })
	return out, nil
}

func (s *web) manualsPage(w http.ResponseWriter, r *http.Request) {
	var d manualsData
	if _, manages := s.guard.manager(r); manages {
		d.Folder = s.a.path(manualsDir)
		// Made now so that there is somewhere to put the first one.
		if err := os.MkdirAll(d.Folder, 0o755); err != nil {
			s.message(w, r, 500, "Problem", err.Error())
			return
		}
	}
	var err error
	if d.Items, err = s.a.manuals(s.address(r, s.contentPort)); err != nil {
		s.message(w, r, 500, "Problem", err.Error())
		return
	}
	for i, m := range d.Items {
		if src, ok := s.index.source(manualSource + m.File); ok && src.Stamp == m.stamp && len(src.Problems) > 0 {
			d.Items[i].Problem = src.Problems[0]
		}
	}
	s.render(w, r, 200, "manuals", "My manuals", d)
}

const noManual = "That manual is not there. It may already be deleted."

func (s *web) confirmRemoveManual(w http.ResponseWriter, r *http.Request) {
	name := r.FormValue("file")
	f, st, err := s.a.openManual(name)
	if err != nil {
		s.message(w, r, 404, "Not found", noManual)
		return
	}
	f.Close()
	s.render(w, r, 200, "manualremove", "Delete a manual", manual{Name: manualTitle(name), Size: humanSize(st.Size()), File: name})
}

func (s *web) removeManual(w http.ResponseWriter, r *http.Request) {
	err := s.a.removeManual(r.PostFormValue("file"))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		s.message(w, r, 404, "Not found", noManual)
	case err != nil:
		s.message(w, r, 500, "Could not delete it", "Close it if it is open, then try again. "+err.Error())
	default:
		http.Redirect(w, r, "/manuals", http.StatusSeeOther)
	}
}

// serveManual is on the content port, away from the pages that change the library.
func (s *web) serveManual(w http.ResponseWriter, r *http.Request) {
	f, st, err := s.a.openManual(strings.TrimPrefix(r.URL.Path, manualsPath))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	pdfHeaders(w)
	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
}
