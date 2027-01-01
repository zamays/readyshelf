package main

// Adding to My manuals: a PDF sent from a browser. ReadyShelf does not fetch
// manuals from websites.

import (
	"bytes"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	maxManual  = 512 << 20 // one manual
	maxUpload  = 1 << 30   // everything sent in one form
	uploadPath = "/manuals/upload"
)

var errNotPDF = errors.New("that is not a PDF file")

var manualNames sync.Mutex // choosing a free name and taking it is one step

// manualName turns what someone typed, or a file was called, into a file name
// that is safe on every system, without the extension.
func manualName(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		if strings.ContainsRune(`<>:"/\|?*`, r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if strings.HasSuffix(strings.ToLower(s), ".pdf") {
		s = s[:len(s)-len(".pdf")]
	}
	for len(s) > 150 {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	s = strings.Trim(s, " .")
	// Windows keeps these names for devices.
	stem, _, _ := strings.Cut(strings.ToUpper(s), ".")
	switch strings.TrimSpace(stem) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		s = "Manual " + s
	}
	if s == "" {
		return "Manual"
	}
	return s
}

// storeManual saves a PDF in the manuals folder and returns the name used. It
// never replaces a file that is there.
func (a *App) storeManual(name string, src io.Reader) (string, error) {
	start := make([]byte, 5)
	if _, err := io.ReadFull(src, start); err != nil || string(start) != "%PDF-" {
		return "", errNotPDF
	}
	dir := a.path(manualsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	// Hidden until it is complete.
	f, err := os.CreateTemp(dir, ".adding-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name()) // nothing is left there once it is renamed
	defer f.Close()
	n, err := io.Copy(f, io.LimitReader(io.MultiReader(bytes.NewReader(start), src), maxManual+1))
	if err != nil {
		return "", err
	}
	if n > maxManual {
		return "", fmt.Errorf("it is larger than %s", humanSize(maxManual))
	}
	if err := errors.Join(f.Chmod(0o644), f.Sync(), f.Close()); err != nil {
		return "", err
	}

	manualNames.Lock()
	defer manualNames.Unlock()
	// manualName leaves no separators. Cleaning from the root says so again in
	// a way code scanners can check.
	name = filepath.Clean("/" + manualName(name))[1:]
	final := name + ".pdf"
	for i := 2; ; i++ {
		_, err := os.Lstat(filepath.Join(dir, final))
		if errors.Is(err, os.ErrNotExist) {
			break
		}
		if err != nil {
			return "", err
		}
		final = fmt.Sprintf("%s (%d).pdf", name, i)
	}
	return final, os.Rename(f.Name(), filepath.Join(dir, final))
}

// uploadManuals reads the form as it arrives, so a large file is written once,
// to the library. The token comes first in the form and is checked before
// anything is saved.
func (s *web) uploadManuals(w http.ResponseWriter, r *http.Request) {
	token, ok := s.guard.manager(r)
	refuse := func() {
		s.message(w, r, http.StatusForbidden, "Not allowed", "Nothing was changed. Go back to My manuals, reload it and try again.")
	}
	if !ok || !sameOrigin(r) {
		refuse()
		return
	}
	form, err := r.MultipartReader()
	if err != nil {
		refuse()
		return
	}
	if !s.beginUpload() {
		s.message(w, r, http.StatusConflict, "Busy", s.busyReason("ReadyShelf is updating itself. Add your files when it has restarted."))
		return
	}
	defer s.endUpload()
	field := func(p io.Reader) string {
		b, _ := io.ReadAll(io.LimitReader(p, 1000))
		return string(b)
	}
	first, err := form.NextPart()
	if err != nil || first.FormName() != "token" || subtle.ConstantTimeCompare([]byte(field(first)), []byte(token)) != 1 {
		refuse()
		return
	}
	var name string
	var saved int
	var failed []string
	for {
		p, err := form.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			failed = append(failed, "the upload was cut off, or is too large")
			break
		}
		switch {
		case p.FormName() == "name":
			name = strings.TrimSpace(field(p))
		case p.FormName() == "file" && p.FileName() != "":
			use := p.FileName()
			if name != "" {
				use = name // a second file gets a number after it
			}
			if _, err := s.a.storeManual(use, p); err != nil {
				failed = append(failed, p.FileName()+": "+err.Error())
			} else {
				saved++
			}
		}
	}
	// A browser does not show the answer until it has sent everything.
	io.Copy(io.Discard, r.Body)
	switch {
	case len(failed) > 0:
		s.messageWith(w, r, 400, "Not everything was added", fmt.Sprintf("Added: %d. %s.", saved, strings.Join(failed, "; ")), "/manuals", "Back to My manuals")
	case saved == 0:
		s.messageWith(w, r, 200, "Nothing chosen", "Choose a PDF file, then press Add.", "/manuals", "Choose a file")
	default:
		http.Redirect(w, r, "/manuals", http.StatusSeeOther)
	}
}
