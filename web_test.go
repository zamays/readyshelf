package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	here  = "127.0.0.1:50000"
	phone = "192.168.1.20:50000"
)

// send makes one request as a browser would.
func send(h http.Handler, method, from, host, path, origin string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(form.Encode()))
	r.RemoteAddr = from
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func (s *web) page(t *testing.T, path string) string {
	t.Helper()
	w := send(s.handler(), "GET", here, "localhost:8090", path, "", nil)
	if w.Code != 200 {
		t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
	}
	return w.Body.String()
}

// submit sends a form from this computer and waits for any download.
func (s *web) submit(t *testing.T, path string, form url.Values) {
	t.Helper()
	form.Set("token", s.guard.localToken)
	w := send(s.handler(), "POST", here, "localhost:8090", path, "http://localhost:8090", form)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("POST %s: %d %s", path, w.Code, w.Body)
	}
	s.jobs.wg.Wait()
}

func TestWebAddUpdateRemove(t *testing.T) {
	f, a, _ := newFake(t, version1())
	s := newWeb(a, 8090, 8091, false)
	if !strings.Contains(s.page(t, "/"), "Your library is empty") {
		t.Error("no empty library message")
	}
	if !strings.Contains(s.page(t, "/add"), `value="wikipedia_en_all_nopic"`) {
		t.Fatal("Wikipedia is not offered")
	}
	if !strings.Contains(s.page(t, "/review?item=wikipedia_en_all_nopic"), "Start downloading") {
		t.Fatal("cannot start")
	}
	wantFiles(t, a, nil) // looking downloads nothing
	s.submit(t, "/download", url.Values{"item": {"wikipedia_en_all_nopic"}})
	wantFiles(t, a, map[string][]byte{version1().file(): version1().data})
	if st := s.jobs.snapshot(); st.Running || st.Error != "" || st.Total != 0 && st.Done != st.Total {
		t.Errorf("status %+v", st)
	}
	home := s.page(t, "/")
	for _, want := range []string{"http://localhost:8091/viewer#wikipedia_en_all_nopic", "Wikipedia (en), Full articles without images"} {
		if !strings.Contains(home, want) {
			t.Errorf("home lacks %q", want)
		}
	}

	f.items = []item{version2()}
	s.fetched = s.fetched.Add(-2 * catalogLife)
	s.page(t, "/add") // fetches the newer list
	if !strings.Contains(s.page(t, "/"), "has a newer version") {
		t.Fatal("no update notice")
	}
	wantFiles(t, a, map[string][]byte{version1().file(): version1().data})
	s.submit(t, "/later", url.Values{"item": {"wikipedia_en_all_nopic"}, "version": {"2026-12"}})
	if strings.Contains(s.page(t, "/"), "has a newer version") {
		t.Error("asked again after not now")
	}
	s.dismissed = map[string]bool{} // the next launch
	s.submit(t, "/skip", url.Values{"item": {"wikipedia_en_all_nopic"}, "version": {"2026-12"}})
	s.dismissed = map[string]bool{}
	if strings.Contains(s.page(t, "/"), "has a newer version") {
		t.Error("offered a skipped version")
	}
	s.submit(t, "/download", url.Values{"item": {"wikipedia_en_all_nopic"}})
	wantFiles(t, a, map[string][]byte{version2().file(): version2().data})

	s.submit(t, "/verify", url.Values{})
	if st := s.jobs.snapshot(); len(st.Damaged) != 0 || st.Error != "" {
		t.Errorf("status %+v", st)
	}
	s.page(t, "/remove?item=wikipedia_en_all_nopic")
	wantFiles(t, a, map[string][]byte{version2().file(): version2().data}) // asking only
	s.submit(t, "/remove", url.Values{"item": {"wikipedia_en_all_nopic"}})
	wantFiles(t, a, nil)
}

func TestWebOffline(t *testing.T) {
	f, a, _ := newFake(t, version1())
	must(t, a.installNames(ctx, []string{"en"}, ""))
	f.Close()
	s := newWeb(a, 8090, 8091, false)
	if _, err := s.catalog(ctx, false); err == nil {
		t.Fatal("expected to be offline")
	}
	if !strings.Contains(s.page(t, "/"), "Everything here still works") {
		t.Error("no offline note")
	}
	if !strings.Contains(s.page(t, "/add"), "Adding needs the internet") {
		t.Error("no offline message when adding")
	}
}

func TestOtherDevicesCannotChangeWithoutPassword(t *testing.T) {
	_, a, _ := newFake(t, version1())
	must(t, a.installNames(ctx, []string{"en"}, ""))
	s := newWeb(a, 8090, 8091, true)
	h := s.handler()
	const lan, origin = "192.168.1.5:8090", "http://192.168.1.5:8090"

	home := send(h, "GET", phone, lan, "/", "", nil)
	if home.Code != 200 || !strings.Contains(home.Body.String(), "viewer#wikipedia_en_all_nopic") {
		t.Fatal("cannot read from another device")
	}
	for _, secret := range []string{s.guard.localToken, "/remove", a.dir} {
		if strings.Contains(home.Body.String(), secret) {
			t.Errorf("read-only page shows %q", secret)
		}
	}
	for _, path := range []string{"/add", "/review?item=x", "/remove?item=x", "/folder", "/status", "/status.json"} {
		if w := send(h, "GET", phone, lan, path, "", nil); w.Code != http.StatusForbidden {
			t.Errorf("GET %s: %d", path, w.Code)
		}
	}
	remove := url.Values{"item": {"wikipedia_en_all_nopic"}, "token": {s.guard.localToken}} // even a stolen token
	for _, path := range []string{"/download", "/remove", "/verify", "/repair", "/stop", "/skip", "/later", "/forget", "/checklist", "/folder"} {
		if w := send(h, "POST", phone, lan, path, origin, remove); w.Code != http.StatusForbidden {
			t.Errorf("POST %s: %d", path, w.Code)
		}
	}
	// Claiming to be localhost does not help from elsewhere.
	if w := send(h, "POST", phone, "localhost:8090", "/remove", "http://localhost:8090", remove); w.Code != http.StatusForbidden {
		t.Errorf("forged host: %d", w.Code)
	}
	wantFiles(t, a, map[string][]byte{version1().file(): version1().data})

	// With a password set, signing in allows changes until it changes.
	s.guard.penalty = 0
	must(t, a.setPassword("correct horse"))
	signIn := func(password, token string) *httptest.ResponseRecorder {
		return send(h, "POST", phone, lan, "/signin", origin, url.Values{"password": {password}, "token": {token}})
	}
	if w := signIn("wrong password", s.guard.loginToken); w.Code != http.StatusForbidden || len(w.Result().Cookies()) != 0 {
		t.Errorf("wrong password: %d", w.Code)
	}
	if w := signIn("correct horse", "guess"); w.Code != http.StatusForbidden {
		t.Errorf("no token: %d", w.Code)
	}
	w := signIn("correct horse", s.guard.loginToken)
	if w.Code != http.StatusSeeOther || len(w.Result().Cookies()) != 1 {
		t.Fatalf("sign in: %d %s", w.Code, w.Body)
	}
	cookie := w.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie %+v", cookie)
	}
	if w := send(h, "POST", phone, lan, "/remove", origin, remove, cookie); w.Code != http.StatusForbidden {
		t.Errorf("this computer's token worked from a phone: %d", w.Code)
	}
	remove.Set("token", s.guard.sessions[cookie.Value].token)
	must(t, a.setPassword("another password"))
	if w := send(h, "POST", phone, lan, "/remove", origin, remove, cookie); w.Code != http.StatusForbidden {
		t.Errorf("old session still works: %d", w.Code)
	}
	cookie = send(h, "POST", phone, lan, "/signin", origin, url.Values{"password": {"another password"}, "token": {s.guard.loginToken}}).Result().Cookies()[0]
	remove.Set("token", s.guard.sessions[cookie.Value].token)
	if w := send(h, "POST", phone, lan, "/remove", origin, remove, cookie); w.Code != http.StatusSeeOther {
		t.Errorf("signed in: %d %s", w.Code, w.Body)
	}
	wantFiles(t, a, nil)
}

func TestHostOriginAndTokenAreChecked(t *testing.T) {
	_, a, _ := newFake(t, version1())
	must(t, a.installNames(ctx, []string{"en"}, ""))
	s := newWeb(a, 8090, 8091, false)
	for _, host := range []string{"evil.example:8090", "localhost:9999", "localhost.evil.example:8090"} {
		for port, h := range map[int]http.Handler{8090: s.handler(), 8091: s.contentHandler()} {
			h2 := strings.Replace(host, ":8090", ":"+strconv.Itoa(port), 1)
			if w := send(h, "GET", here, h2, "/", "", nil); w.Code != http.StatusMisdirectedRequest {
				t.Errorf("host %s: %d", h2, w.Code)
			}
		}
	}
	good := s.guard.localToken
	for name, tc := range map[string]struct{ origin, token string }{
		"no origin":      {"", good},
		"null origin":    {"null", good},
		"content origin": {"http://localhost:8091", good},
		"other site":     {"http://evil.example", good},
		"no token":       {"http://localhost:8090", ""},
		"wrong token":    {"http://localhost:8090", "x"},
	} {
		form := url.Values{"item": {"wikipedia_en_all_nopic"}, "token": {tc.token}}
		if w := send(s.handler(), "POST", here, "localhost:8090", "/remove", tc.origin, form); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	// A link or an image can only send GET, which changes nothing.
	send(s.handler(), "GET", here, "localhost:8090", "/remove?item=wikipedia_en_all_nopic&token="+good, "", nil)
	wantFiles(t, a, map[string][]byte{version1().file(): version1().data})

	h := send(s.handler(), "GET", here, "localhost:8090", "/", "", nil).Header()
	if h.Get("X-Frame-Options") != "DENY" || !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") ||
		h.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("headers %v", h)
	}
}

func TestContentIsReadOnlyAndSeparate(t *testing.T) {
	reader := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" {
			t.Error("the reader was sent cookies")
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Write([]byte("article"))
	}))
	defer reader.Close()
	_, a, _ := newFake(t)
	s := newWeb(a, 8090, 8091, false)
	_, port := hostOnly(strings.TrimPrefix(reader.URL, "http://"))
	s.readerPort, _ = strconv.Atoi(port)
	h := s.contentHandler()
	w := send(h, "GET", here, "localhost:8091", "/content/x", "", nil, &http.Cookie{Name: "readyshelf_8090", Value: "secret"})
	if w.Body.String() != "article" || w.Header().Get("Access-Control-Allow-Origin") != "" ||
		!strings.Contains(w.Header().Get("Content-Security-Policy"), "form-action 'self'") {
		t.Errorf("%d %v %q", w.Code, w.Header(), w.Body)
	}
	if w := send(h, "POST", here, "localhost:8091", "/content/x", "", url.Values{}); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", w.Code)
	}
	if w := send(h, "GET", here, "localhost:8091", "/", "", nil); w.Header().Get("Location") != "http://localhost:8090/" {
		t.Errorf("home button goes to %q", w.Header().Get("Location"))
	}
}

func TestSearchCannotAddMarkup(t *testing.T) {
	var asked url.Values
	reader := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Query()
	}))
	defer reader.Close()
	_, a, _ := newFake(t)
	s := newWeb(a, 8090, 8091, false)
	_, port := hostOnly(strings.TrimPrefix(reader.URL, "http://"))
	s.readerPort, _ = strconv.Atoi(port)
	h := s.contentHandler()

	w := send(h, "GET", here, "localhost:8091",
		"/search?books.name=en&pattern=%3Cimg+src%3Dx%3E&pattern=%3Cb%3E", "", nil)
	if got := strings.Join(asked["pattern"], "|"); got != " img src=x | b " || asked.Get("books.name") != "en" {
		t.Errorf("the reader was asked %q", asked)
	}
	if got := w.Header().Values("Content-Security-Policy"); !slices.Contains(got, searchPolicy) {
		t.Errorf("search policy: %q", got)
	}
	w = send(h, "GET", here, "localhost:8091", "/content/x", "", nil)
	if got := w.Header().Values("Content-Security-Policy"); slices.Contains(got, searchPolicy) {
		t.Errorf("downloaded pages lost their scripts: %q", got)
	}
}

func TestCloseButton(t *testing.T) {
	_, a, _ := newFake(t)
	s := newWeb(a, 8090, 8091, true)
	if strings.Contains(s.page(t, "/"), "Close ReadyShelf") {
		t.Error("a service shows a Close button")
	}
	closed := 0
	s.quit = func() { closed++ }
	if !strings.Contains(s.page(t, "/"), "Close ReadyShelf") {
		t.Fatal("no Close button")
	}
	must(t, a.setPassword("correct horse"))
	s.guard.penalty = 0
	cookie, ok := s.guard.signInWith("correct horse")
	if !ok {
		t.Fatal("sign in")
	}
	form := url.Values{"token": {s.guard.sessions[cookie.Value].token}}
	if w := send(s.handler(), "POST", phone, "192.168.1.5:8090", "/quit", "http://192.168.1.5:8090", form, cookie); w.Code != http.StatusForbidden || closed != 0 {
		t.Errorf("closed from another device: %d", w.Code)
	}
	form.Set("token", s.guard.localToken)
	for _, path := range []string{"/settings", "/manuals", "/status"} {
		wantOn(t, s.page(t, path), `action="/quit"`)
	}
	wantNone(t, send(s.handler(), "GET", phone, "192.168.1.5:8090", "/", "", nil, cookie).Body.String(), `action="/quit"`)

	w := send(s.handler(), "POST", here, "localhost:8090", "/quit", "http://localhost:8090", form)
	if closed != 1 {
		t.Error("not closed")
	}
	// Nothing answers any more, so the page must not ask for anything.
	page := w.Body.String()
	wantOn(t, page, "ReadyShelf is closed", "<style>", "data:image/svg")
	wantNone(t, page, `="/`, "<script", "url(", "<a ", "ZgotmplZ")
	if got := w.Header().Get("Content-Security-Policy"); got != closedPolicy {
		t.Errorf("policy: %q", got)
	}
}

func TestCloseAsksWhileBusy(t *testing.T) {
	_, a, _ := newFake(t)
	s := newWeb(a, 8090, 8091, false)
	closed := 0
	s.quit = func() { closed++ }
	quit := func(form url.Values) string {
		form.Set("token", s.guard.localToken)
		return send(s.handler(), "POST", here, "localhost:8090", "/quit", "http://localhost:8090", form).Body.String()
	}
	finish := make(chan struct{})
	s.jobs.start(ctx, a, "Downloading", func(context.Context, *App) error { <-finish; return nil })
	wantOn(t, quit(url.Values{}), "Downloading", "Close anyway", `href="/status"`)
	close(finish)
	s.jobs.wg.Wait()
	s.uploads = 1
	wantOn(t, quit(url.Values{}), "Manuals are still being added", `href="/manuals"`)
	if closed != 0 {
		t.Fatal("closed without asking")
	}
	quit(url.Values{"sure": {"1"}})
	if closed != 1 {
		t.Errorf("closed %d times", closed)
	}
}

// What starts while ReadyShelf closes would be cut off without a word.
func TestNothingStartsWhileClosing(t *testing.T) {
	_, a, _ := newFake(t)
	s := newWeb(a, 8090, 8091, false)
	work := func(context.Context, *App) error { return nil }
	s.jobs.start(ctx, a, "Checking", work)
	s.jobs.wg.Wait()
	started, uploading := true, true
	s.quit = func() {
		started, uploading = s.jobs.start(ctx, a, "Downloading", work), s.beginUpload()
	}
	// The finished check is no reason to ask.
	form := url.Values{"token": {s.guard.localToken}}
	wantOn(t, send(s.handler(), "POST", here, "localhost:8090", "/quit", "http://localhost:8090", form).Body.String(), "ReadyShelf is closed")
	if started || uploading {
		t.Errorf("started while closing: job %v, upload %v", started, uploading)
	}
}

func TestCloseHintMatchesTheButton(t *testing.T) {
	t.Setenv("READYSHELF_KIWIX_SERVE", "no-reader-needed")
	was := startedByUpdate
	startedByUpdate = true // so that no browser opens
	defer func() { startedByUpdate = was }()
	for _, browser := range []bool{true, false} {
		_, a, out := newFake(t)
		port, err := freePort()
		must(t, err)
		stopped, stop := context.WithCancel(ctx)
		stop()
		must(t, a.open(stopped, port, false, browser))
		wantOn(t, out.String(), "To close ReadyShelf, press Ctrl+C")
		if got := strings.Contains(out.String(), "use the button"); got != browser {
			t.Errorf("browser %v: %s", browser, out)
		}
	}
}

func TestSecondStartIsDetected(t *testing.T) {
	_, a, _ := newFake(t)
	server := httptest.NewServer(nil)
	defer server.Close()
	port := func() int {
		_, p := hostOnly(strings.TrimPrefix(server.URL, "http://"))
		n, _ := strconv.Atoi(p)
		return n
	}
	if running, _ := a.alreadyRunning(ctx, port()); running {
		t.Error("another program taken for ReadyShelf")
	}
	s := newWeb(a, port(), port()+1, false)
	server.Config.Handler = s.handler()
	a.version = "0.4.0"
	if running, theirs := a.alreadyRunning(ctx, port()); !running || theirs != "0.4.0" {
		t.Error("ReadyShelf not detected:", running, theirs)
	}
}

// A newer ReadyShelf must not pass off an older one, still running, as itself.
func TestOlderCopyStillRunningIsReported(t *testing.T) {
	_, a, _ := newFake(t)
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, pingReply) // no version header, like 0.3.0
	}))
	defer old.Close()
	_, p := hostOnly(strings.TrimPrefix(old.URL, "http://"))
	port, _ := strconv.Atoi(p)
	t.Setenv("READYSHELF_KIWIX_SERVE", "no-reader-needed")
	a.version = "0.4.0"
	err := a.open(ctx, port, false, false)
	if err == nil || !strings.Contains(err.Error(), "older copy") {
		t.Error("not reported:", err)
	}
}

func TestLibraryPathIsFull(t *testing.T) {
	for _, dir := range []string{"library", "/library"} {
		if got := fullPath(dir); !filepath.IsAbs(got) {
			t.Errorf("%q became %q", dir, got)
		}
	}
}

func TestSummaryKeepsEveryLine(t *testing.T) {
	var items, headings int
	for _, b := range summaryBlocks(checklistSummary) {
		items += len(b.Items)
		if b.Heading != "" {
			headings++
		}
	}
	if items != strings.Count(checklistSummary, "[ ] ") || headings != 11 {
		t.Errorf("%d items, %d headings", items, headings)
	}
}
