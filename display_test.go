package main

import (
	"fmt"
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const (
	lanHost   = "192.168.1.5:8090"
	lanOrigin = "http://" + lanHost
)

func styleSheet(t *testing.T) string {
	t.Helper()
	data, err := fs.ReadFile(webFiles, "web/style.css")
	must(t, err)
	return string(data)
}

// luminance and contrast follow WCAG 2.2.
func luminance(t *testing.T, hex string) float64 {
	t.Helper()
	h := strings.TrimPrefix(hex, "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	n, err := strconv.ParseUint(h, 16, 32)
	if err != nil || len(h) != 6 {
		t.Fatalf("color %q", hex)
	}
	part := func(v uint64) float64 {
		c := float64(v&255) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*part(n>>16) + 0.7152*part(n>>8) + 0.0722*part(n)
}

func contrast(t *testing.T, a, b string) float64 {
	x, y := luminance(t, a), luminance(t, b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func TestColorsHaveEnoughContrast(t *testing.T) {
	css := styleSheet(t)
	set := regexp.MustCompile(`(:root[^{}]*)\{ (color-scheme: [^}]*)\}`)
	variable := regexp.MustCompile(`--(\w+): (#\w+);`)
	sets := map[string]string{} // by selector, with the media query if any
	for _, line := range strings.Split(css, "\n") {
		if m := set.FindStringSubmatch(line); m != nil {
			media, _, found := strings.Cut(line, ":root")
			if !found {
				media = ""
			}
			sets[strings.TrimSpace(strings.TrimSpace(media)+" "+strings.TrimSpace(m[1]))] = m[2]
		}
	}
	const auto = ":root:not([data-colors])"
	pairs := map[string]string{ // each copy for "match my device" and its named twin
		"@media (prefers-color-scheme: dark) { " + auto:                              ":root[data-colors=dark]",
		"@media (prefers-contrast: more) { " + auto:                                  ":root[data-colors=contrast-light]",
		"@media (prefers-contrast: more) and (prefers-color-scheme: dark) { " + auto: ":root[data-colors=contrast-dark]",
	}
	if len(sets) != 7 {
		t.Fatalf("found %d sets of colors: %v", len(sets), sets)
	}
	for a, b := range pairs {
		if sets[a] == "" || sets[a] != sets[b] {
			t.Errorf("%q and %q differ", a, b)
		}
	}

	for name, body := range sets {
		c := map[string]string{}
		for _, m := range variable.FindAllStringSubmatch(body, -1) {
			c[m[1]] = m[2]
		}
		check := func(front, back string, want float64) {
			if got := contrast(t, c[front], c[back]); got < want {
				t.Errorf("%s: %s on %s is %.2f, want %.1f", name, front, back, got, want)
			}
		}
		text := 4.5
		if strings.Contains(name, "contrast") {
			text = 7
		}
		for _, back := range []string{"bg", "panel"} {
			for _, front := range []string{"fg", "soft", "accent", "bad"} {
				check(front, back, text)
			}
			check("edge", back, 3)
		}
		check("on", "accent", text)
		check("bg", "bad", text) // the Delete button
	}

	// The checks above only mean something if nothing else sets a color, and
	// if boxes use the outline color.
	for _, line := range strings.Split(css, "\n") {
		if set.MatchString(line) {
			continue
		}
		if regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`).MatchString(line) {
			t.Errorf("a color outside the sets: %s", line)
		}
		if regexp.MustCompile(`[ {;]border: [^;]*--line`).MatchString(line) {
			t.Errorf("a box with a faint outline: %s", line)
		}
	}
}

func TestEveryDisplayChoiceHasAStyle(t *testing.T) {
	css := styleSheet(t)
	for _, c := range displayChoices {
		for _, o := range c.Options[1:] {
			want := fmt.Sprintf("[data-%s=%s]", c.Name, o.Value)
			if o.Value != "light" && !strings.Contains(css, want) { // light is the base
				t.Errorf("style.css lacks %s", want)
			}
			w := send((newWeb(&App{dir: t.TempDir()}, 8090, 8091, false)).handler(), "GET", here, "localhost:8090", "/checklist", "", nil,
				&http.Cookie{Name: displayCookie, Value: c.Name + "=" + o.Value})
			if attr := fmt.Sprintf(` data-%s="%s"`, c.Name, o.Value); !strings.Contains(w.Body.String(), attr) {
				t.Errorf("page lacks %s", attr)
			}
		}
	}
}

func TestDisplayIsSavedOnEachDevice(t *testing.T) {
	_, a, _ := newFake(t, version1())
	s := newWeb(a, 8090, 8091, true)
	h := s.handler()
	save := func(form url.Values) *http.Cookie {
		t.Helper()
		w := send(h, "POST", phone, lanHost, "/display", lanOrigin, form) // no password, no token
		if w.Code != http.StatusSeeOther || len(w.Result().Cookies()) != 1 {
			t.Fatalf("save: %d %s", w.Code, w.Body)
		}
		return w.Result().Cookies()[0]
	}
	root := func(c *http.Cookie) string {
		t.Helper()
		body := send(h, "GET", phone, lanHost, "/settings", "", nil, c).Body.String()
		_, tag, _ := strings.Cut(body, "<html ")
		tag, _, _ = strings.Cut(tag, ">")
		return tag
	}

	c := save(url.Values{"colors": {"contrast-dark"}, "text": {"larger"}, "spacing": {"wider"}, "font": {"readable"}})
	if c.Secure {
		t.Error("browsers on other devices drop a Secure cookie, as ReadyShelf has no HTTPS")
	}
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.MaxAge <= 0 || c.Path != "/" {
		t.Errorf("cookie %+v", c)
	}
	if got := root(c); got != `lang="en" data-colors="contrast-dark" data-text="larger" data-spacing="wider" data-font="readable"` {
		t.Errorf("page has %s", got)
	}
	page := send(h, "GET", phone, lanHost, "/settings?display=1", "", nil, c).Body.String()
	for _, want := range []string{"Saved.", `value="contrast-dark" selected`, `value="larger" selected`} {
		if !strings.Contains(page, want) {
			t.Errorf("settings lack %q", want)
		}
	}
	if page := send(h, "GET", phone, lanHost, "/settings?display=1", "", nil).Body.String(); strings.Contains(page, "Saved.") || !strings.Contains(page, "Allow cookies") {
		t.Error("said it was saved although the browser kept nothing")
	}
	if got := send(h, "GET", phone, lanHost, "/", "", nil, c).Result().Cookies(); len(got) != 1 || got[0].Value != c.Value {
		t.Errorf("not renewed: %v", got)
	}

	if c := save(url.Values{"colors": {"device"}, "text": {"huge"}, "font": {`"><script>`}, "other": {"x"}}); c.Value != "" || root(c) != `lang="en"` {
		t.Errorf("kept unknown values: %q, %s", c.Value, root(c))
	}
	for _, bad := range []string{"colors=pink&text=large", "text=large&colors=%22onload", "text=large&x=y&%zz"} {
		if got := root(&http.Cookie{Name: displayCookie, Value: bad}); got != `lang="en" data-text="large"` {
			t.Errorf("%q gave %s", bad, got)
		}
	}
	for _, origin := range []string{"", "null", "http://192.168.1.5:8091", "http://evil.example"} {
		w := send(h, "POST", phone, lanHost, "/display", origin, url.Values{"colors": {"dark"}})
		if w.Code != http.StatusForbidden || len(w.Result().Cookies()) != 0 {
			t.Errorf("origin %q: %d", origin, w.Code)
		}
	}
}

func TestOtherDevicesSeeOnlyDisplaySettings(t *testing.T) {
	_, a, _ := newFake(t, version1())
	must(t, a.installNames(ctx, []string{"en"}, ""))
	must(t, a.changeLibrary(func(l *Library) { l.Books[0].Skipped = "2099-01" }))
	s := newWeb(a, 8090, 8091, true)
	h := s.handler()
	const managers = "Check for updates automatically"
	secrets := []string{managers, "pre-release", "Check now", "Skipped updates", s.guard.localToken}

	w := send(h, "GET", phone, lanHost, "/settings?saved=1", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `action="/display"`) {
		t.Errorf("no display settings: %d", w.Code)
	}
	for _, secret := range secrets {
		if strings.Contains(w.Body.String(), secret) {
			t.Errorf("another device is shown %q", secret)
		}
		if !strings.Contains(s.page(t, "/settings"), secret) {
			t.Errorf("this computer is not shown %q", secret)
		}
	}
	for _, path := range []string{"/settings", "/check-now", "/unskip"} {
		form := url.Values{"token": {s.guard.localToken}, "prereleases": {"1"}}
		if w := send(h, "POST", phone, lanHost, path, lanOrigin, form); w.Code != http.StatusForbidden {
			t.Errorf("POST %s: %d", path, w.Code)
		}
	}
	if a.loadSettings() != (settings{}) {
		t.Error("another device changed the update settings")
	}

	must(t, a.setPassword("correct horse"))
	cookie, _ := s.guard.signInWith("correct horse")
	if w := send(h, "GET", phone, lanHost, "/settings", "", nil, cookie); !strings.Contains(w.Body.String(), managers) {
		t.Error("signed in, but no update settings")
	}
}

func TestMenuMarksThisPage(t *testing.T) {
	_, a, _ := newFake(t, version1())
	s := newWeb(a, 8090, 8091, false)
	for _, path := range []string{"/", "/add", "/status", "/checklist", "/settings"} {
		page := s.page(t, path)
		if strings.Count(page, "aria-current") != 1 || !strings.Contains(page, `href="`+path+`" aria-current="page"`) {
			t.Errorf("%s is not marked", path)
		}
	}
}

func TestButtonsNameTheirItem(t *testing.T) {
	f, a, _ := newFake(t, version1())
	must(t, a.installNames(ctx, []string{"en"}, ""))
	must(t, a.changeLibrary(func(l *Library) { l.Pending = []string{"maps_en_canada"} }))
	f.items = []item{version2()}
	s := newWeb(a, 8090, 8091, false)
	if _, err := s.catalog(ctx, false); err != nil {
		t.Fatal(err)
	}
	home := s.page(t, "/")
	for _, action := range []string{"Update", "Not now", "Skip this version"} {
		if !regexp.MustCompile(`>` + action + `<span class="hidden">[^<]*Wikipedia`).MatchString(home) {
			t.Errorf("%q does not say which item", action)
		}
	}
	for _, action := range []string{"Continue", "Forget it"} {
		if !regexp.MustCompile(`>` + action + `<span class="hidden">[^<]*maps_en_canada`).MatchString(home) {
			t.Errorf("%q does not say which download", action)
		}
	}
}

// Red must not be the only sign of a warning. Short states such as "Not
// connected" say enough by themselves.
func TestWarningsSaySo(t *testing.T) {
	warn := regexp.MustCompile(`<(\w+) class="[^"]*\bwarn\b[^"]*"[^>]*>(.{0,25})`)
	files, err := fs.Glob(webFiles, "web/*.html")
	must(t, err)
	found := 0
	for _, name := range files {
		data, err := fs.ReadFile(webFiles, name)
		must(t, err)
		for _, m := range warn.FindAllStringSubmatch(string(data), -1) {
			if m[1] == "span" {
				continue
			}
			found++
			if !strings.HasPrefix(m[2], "<strong>Warning:</strong>") {
				t.Errorf("%s: %s", name, m[0])
			}
		}
	}
	_, a, _ := newFake(t)
	w := newWeb(a, 8090, 8091, false)
	w.warning = "Warning: your Kiwix reader is old." // as it is said in the terminal
	if home := w.page(t, "/"); !strings.Contains(home, "</strong> your Kiwix reader") {
		t.Error("the warning about an old reader says Warning twice")
	}
	if found < 10 {
		t.Errorf("only %d warnings found", found)
	}
}
