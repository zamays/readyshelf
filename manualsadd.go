package main

// Adding to My manuals: a PDF sent from a browser, or fetched from a direct
// link the owner pastes. ReadyShelf does not search for manuals or follow the
// links on a page.

import (
	"bytes"
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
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

// manualName turns what someone typed, or a publisher sent, into a file name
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
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "LPT1", "LPT2", "LPT3":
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

// checkManualLink refuses links ReadyShelf should not fetch.
func checkManualLink(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" {
		return errors.New("paste the whole link, starting with https://")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "manualslib.com" || strings.HasSuffix(host, ".manualslib.com") {
		return errors.New("ManualsLib does not allow programs to fetch its manuals; download it in your web browser, then add the file here")
	}
	return nil
}

var sharedAddresses = netip.MustParsePrefix("100.64.0.0/10")

// publicOnly stops a pasted link, or wherever it redirects, from reaching
// this computer or other devices on the home network.
func publicOnly(network, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	ip := ap.Addr().Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || sharedAddresses.Contains(ip) {
		return errors.New("that link points to a device on your own network, not to a website")
	}
	return nil
}

func newLinkClient() *http.Client {
	// No proxy: the address check must see where the connection really goes.
	return &http.Client{
		Transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 30 * time.Second, Control: publicOnly}).DialContext,
			TLSHandshakeTimeout:   30 * time.Second,
			ResponseHeaderTimeout: stallTimeout,
		},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("the link redirects too many times")
			}
			return checkManualLink(r.URL)
		},
	}
}

// saveManualLink fetches one PDF into the manuals folder.
func (a *App) saveManualLink(ctx context.Context, client *http.Client, u *url.URL, name string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stall := time.AfterFunc(stallTimeout, cancel)
	defer stall.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "readyshelf/"+version)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("could not get it: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s; download it in your web browser, then add the file", resp.Request.URL.Host, resp.Status)
	}
	if resp.ContentLength > maxManual {
		return fmt.Errorf("it is larger than %s", humanSize(maxManual))
	}
	if name == "" {
		if _, p, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil {
			name = p["filename"]
		}
	}
	if name == "" {
		name = path.Base(resp.Request.URL.Path)
	}
	body := &linkReader{r: ctxReader{ctx, resp.Body}, stall: stall,
		p: &progress{out: a.out, report: a.onProgress, total: resp.ContentLength, started: time.Now()}}
	saved, err := a.storeManual(name, body)
	body.p.end()
	if errors.Is(err, errNotPDF) {
		return errors.New("that link is not a PDF file (it may be a web page about the manual); download the PDF in your web browser, then add the file")
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "Saved to My manuals: %s\n", saved)
	return nil
}

// linkReader reports progress and gives up on a download that stops arriving.
type linkReader struct {
	r     io.Reader
	stall *time.Timer
	p     *progress
	done  int64
}

func (l *linkReader) Read(b []byte) (int, error) {
	n, err := l.r.Read(b)
	if n > 0 {
		l.stall.Reset(stallTimeout)
		l.done += int64(n)
		if l.p.total > 0 {
			l.p.show(l.done)
		}
	}
	return n, err
}

func (s *web) saveLink(w http.ResponseWriter, r *http.Request) {
	u, err := url.Parse(strings.TrimSpace(r.PostFormValue("url")))
	if err == nil {
		err = checkManualLink(u)
	}
	if err != nil {
		s.message(w, r, 400, "That link cannot be used", err.Error())
		return
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	s.start(w, r, "Saving a manual", func(ctx context.Context, a *App) error {
		return a.saveManualLink(ctx, s.links, u, name)
	})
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
		s.message(w, r, 400, "Not everything was added", fmt.Sprintf("Added: %d. %s.", saved, strings.Join(failed, "; ")))
	case saved == 0:
		s.message(w, r, 200, "Nothing chosen", "Go back and choose a PDF file.")
	default:
		http.Redirect(w, r, "/manuals", http.StatusSeeOther)
	}
}
