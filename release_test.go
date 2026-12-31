package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// fakeGitHub answers as the releases API does.
type fakeGitHub struct {
	mu       sync.Mutex
	releases []release
	status   int // answer everything with this, if set
	body     string
	asked    int
}

func newGitHub(t *testing.T, a *App, releases ...release) *fakeGitHub {
	f := &fakeGitHub{releases: releases}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asked++
		switch {
		case f.status != 0:
			w.WriteHeader(f.status)
		case f.body != "":
			io.WriteString(w, f.body)
		case r.URL.Path == "/releases":
			json.NewEncoder(w).Encode(f.releases)
		case r.URL.Path == "/releases/latest":
			for _, rel := range f.releases {
				if !rel.Draft && !rel.Prerelease {
					json.NewEncoder(w).Encode(rel)
					return
				}
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	a.releaseURL, a.version, a.client = server.URL, "0.4.0", http.DefaultClient
	return f
}

func full(tag string) release { return release{Tag: tag} }
func pre(tag string) release  { return release{Tag: tag, Prerelease: true} }

func TestCompareVersions(t *testing.T) {
	// Each is older than the next.
	order := []string{"v0.3.0", "0.4.0", "v0.4.1-beta1", "v0.4.1-rc2", "v0.4.1-rc10", "v0.4.1", "v0.10.0", "v1.0.0"}
	for i := 1; i < len(order); i++ {
		if compareVersions(order[i-1], order[i]) >= 0 || compareVersions(order[i], order[i-1]) <= 0 {
			t.Errorf("%s should be older than %s", order[i-1], order[i])
		}
	}
	if compareVersions("v0.4.0", "0.4.0") != 0 {
		t.Error("a leading v changed the order")
	}
}

func TestWhichReleaseIsOffered(t *testing.T) {
	for _, c := range []struct {
		name     string
		releases []release
		pre      bool
		want     string
	}{
		{"nothing published", nil, false, ""},
		{"full release", []release{full("v0.5.0")}, false, "v0.5.0"},
		{"newer pre-release is not mentioned", []release{pre("v0.6.0"), full("v0.5.0")}, false, "v0.5.0"},
		{"full release is current", []release{pre("v0.6.0"), full("v0.4.0")}, false, ""},
		{"opted in", []release{pre("v0.6.0"), full("v0.5.0")}, true, "v0.6.0"},
		{"opted in, full is newest", []release{pre("v0.5.0"), full("v0.6.0")}, true, "v0.6.0"},
		{"only pre-releases", []release{pre("v0.4.1"), pre("v0.5.0")}, false, "v0.5.0"},
		{"only pre-releases, opted in", []release{pre("v0.5.0")}, true, "v0.5.0"},
		{"never backwards", []release{full("v0.3.0"), pre("v0.2.0")}, true, ""},
		{"drafts and odd tags", []release{{Tag: "v9.0.0", Draft: true}, pre("v9/../x"), pre("nightly")}, true, ""},
	} {
		a := &App{}
		newGitHub(t, a, c.releases...)
		r, err := a.newerRelease(ctx, c.pre)
		got := ""
		if r != nil {
			got = r.Tag
		}
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

func TestReleaseCheckFailures(t *testing.T) {
	a := &App{}
	f := newGitHub(t, a, pre("v0.5.0"))
	// Only "not found" falls back to pre-releases.
	f.status = http.StatusForbidden
	if r, err := a.newerRelease(ctx, false); err == nil || r != nil || f.asked != 1 {
		t.Errorf("refused: %v, %v, %d requests", r, err, f.asked)
	}
	f.status, f.body = 0, "<html>sign in to this network</html>"
	if r, err := a.newerRelease(ctx, false); err == nil || r != nil {
		t.Errorf("nonsense: %v, %v", r, err)
	}
	f.asked, a.version = 0, "dev"
	if r, err := a.newerRelease(ctx, true); err != nil || r != nil || f.asked != 0 {
		t.Errorf("test build: %v, %v, %d requests", r, err, f.asked)
	}
}

func TestWebSaysWhenReadyShelfIsOld(t *testing.T) {
	_, a, _ := newFake(t, version1())
	catalogClient := a.client
	newGitHub(t, a, full("v0.5.0"), pre("v0.6.0"))
	a.client = catalogClient // trusts the fake catalog, and plain HTTP needs no trust
	s := newWeb(a, 8090, 8091, true)

	home := s.page(t, "/")
	for _, want := range []string{"ReadyShelf 0.5.0</strong> is available", releasePage + "v0.5.0", "v0.4.0</span>", `href="/settings"`} {
		if !strings.Contains(home, want) {
			t.Errorf("home lacks %q", want)
		}
	}
	other := send(s.handler(), "GET", phone, "192.168.1.5:8090", "/", "", nil).Body.String()
	if strings.Contains(other, "is available") || strings.Contains(other, `href="/settings"`) {
		t.Error("told someone who cannot manage the library")
	}
	if w := send(s.handler(), "GET", phone, "192.168.1.5:8090", "/settings", "", nil); w.Code != http.StatusForbidden {
		t.Errorf("settings open to another device: %d", w.Code)
	}

	s.submit(t, "/settings", url.Values{"auto": {"1"}, "prereleases": {"1"}})
	if got := a.loadSettings(); got != (settings{Prereleases: true}) {
		t.Fatalf("saved %+v", got)
	}
	if home := s.page(t, "/"); !strings.Contains(home, "ReadyShelf 0.6.0 (pre-release)") {
		t.Error("opted in but not told of the pre-release")
	}
	s.submit(t, "/settings", url.Values{"auto": {"1"}})
	if home := s.page(t, "/"); strings.Contains(home, "0.6.0") || !strings.Contains(home, "0.5.0") {
		t.Error("opting out kept the pre-release")
	}
}

func TestAutomaticChecksCanBeTurnedOff(t *testing.T) {
	f, a, _ := newFake(t, version1())
	must(t, a.installNames(ctx, []string{"en"}, ""))
	catalogClient := a.client
	gh := newGitHub(t, a, full("v0.5.0"))
	a.client = catalogClient
	must(t, a.saveSettings(settings{NoAutoCheck: true}))
	s := newWeb(a, 8090, 8091, false)
	if s.lookForRelease() != nil || strings.Contains(s.page(t, "/"), "is available") || gh.asked != 0 {
		t.Fatal("asked GitHub although turned off")
	}

	f.items = []item{version2()}
	w := send(s.handler(), "POST", here, "localhost:8090", "/check-now", "http://localhost:8090", url.Values{"token": {s.guard.localToken}})
	for _, want := range []string{"ReadyShelf 0.5.0</strong> is available", "See the newer versions of your downloads"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("check now lacks %q: %d %s", want, w.Code, w.Body)
		}
	}
}

func TestCheckNowKeepsTicksAndTurningChecksOffHidesTheNotice(t *testing.T) {
	_, a, _ := newFake(t, version1())
	catalogClient := a.client
	newGitHub(t, a, full("v0.5.0"))
	a.client = catalogClient
	s := newWeb(a, 8090, 8091, false)
	if !strings.Contains(s.page(t, "/"), "is available") {
		t.Fatal("no notice to begin with")
	}
	s.submit(t, "/settings", url.Values{}) // automatic checks unticked
	if strings.Contains(s.page(t, "/"), "is available") {
		t.Error("notice left after turning checks off")
	}
	send(s.handler(), "POST", here, "localhost:8090", "/check-now", "http://localhost:8090",
		url.Values{"token": {s.guard.localToken}, "auto": {"1"}, "prereleases": {"1"}})
	if got := a.loadSettings(); got != (settings{Prereleases: true}) {
		t.Errorf("check now lost the ticks: %+v", got)
	}
}

func TestSkippedUpdatesCanBeShownAgain(t *testing.T) {
	f, a, _ := newFake(t, version1())
	must(t, a.installNames(ctx, []string{"en"}, ""))
	f.items = []item{version2()}
	s := newWeb(a, 8090, 8091, false)
	if _, err := s.catalog(ctx, false); err != nil {
		t.Fatal(err)
	}
	s.submit(t, "/skip", url.Values{"item": {"wikipedia_en_all_nopic"}, "version": {"2026-12"}})
	if !strings.Contains(s.page(t, "/settings"), "Show skipped updates again") {
		t.Fatal("cannot undo a skip")
	}
	s.submit(t, "/unskip", url.Values{})
	if !strings.Contains(s.page(t, "/"), "has a newer version") {
		t.Error("still hidden")
	}
	if strings.Contains(s.page(t, "/settings"), "Show skipped updates again") {
		t.Error("button left behind")
	}
}
