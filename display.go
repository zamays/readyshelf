package main

// How the pages look on one device. The choices are kept in a cookie, so each
// phone or computer has its own, and a device that can only read may choose too.

import (
	"net/http"
	"net/url"
	"slices"
)

const (
	displayCookie = "readyshelf_display"
	displayLife   = 400 * 24 * 60 * 60 // seconds; browsers allow no longer
)

type displayOption struct{ Value, Label string }

// displayChoice is one list on the Settings page. The first option is the
// default. The values are also attributes that style.css looks for.
type displayChoice struct {
	Name, Label, Note string
	Options           []displayOption
}

var displayChoices = []displayChoice{
	{"colors", "Colors", "", []displayOption{
		{"device", "Match my device"},
		{"light", "Light"},
		{"dark", "Dark"},
		{"contrast-light", "High contrast, light"},
		{"contrast-dark", "High contrast, dark"},
	}},
	{"text", "Text size", "", []displayOption{
		{"normal", "Normal"}, {"large", "Large"}, {"larger", "Extra large"},
	}},
	{"spacing", "Text spacing", "", []displayOption{
		{"normal", "Normal"}, {"wider", "Wider"},
	}},
	{"font", "Font", "More readable uses Verdana or a similar font, if this device has one.", []displayOption{
		{"standard", "Standard"}, {"readable", "More readable"},
	}},
}

// display is what one device chose, by name. Defaults are left out.
type display map[string]string

// newDisplay keeps only known values that are not the default.
func newDisplay(get func(name string) string) display {
	d := display{}
	for _, c := range displayChoices {
		v := get(c.Name)
		if slices.ContainsFunc(c.Options[1:], func(o displayOption) bool { return o.Value == v }) {
			d[c.Name] = v
		}
	}
	return d
}

// readDisplay reports false if the device has saved nothing.
func readDisplay(r *http.Request) (display, bool) {
	c, err := r.Cookie(displayCookie)
	if err != nil {
		return display{}, false
	}
	q, _ := url.ParseQuery(c.Value)
	return newDisplay(q.Get), true
}

func (d display) save(w http.ResponseWriter) {
	q := url.Values{}
	for name, v := range d {
		q.Set(name, v)
	}
	// Not Secure on purpose: other devices open ReadyShelf over plain HTTP, and
	// browsers there would drop the cookie. It holds nothing private.
	http.SetCookie(w, &http.Cookie{Name: displayCookie, Value: q.Encode(), Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: displayLife})
}

// saveDisplay needs no password or token, because it changes nothing but the
// look of the pages on the device that asks. It must still be our own form.
func (s *web) saveDisplay(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		s.message(w, r, http.StatusForbidden, "Not allowed", "Nothing was changed. Open Settings and try again.")
		return
	}
	newDisplay(r.PostFormValue).save(w)
	http.Redirect(w, r, "/settings?display=1", http.StatusSeeOther)
}
