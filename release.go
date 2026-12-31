package main

// Whether GitHub has a newer ReadyShelf. People are told where to get it;
// selfupdate.go fetches it for those who turned on "Update now".

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	defaultReleaseURL = "https://api.github.com/repos/zamays/readyshelf"
	releasePage       = "https://github.com/zamays/readyshelf/releases/tag/"
	releaseTimeout    = 10 * time.Second
)

type release struct {
	Tag        string         `json:"tag_name"`
	Draft      bool           `json:"draft"`
	Prerelease bool           `json:"prerelease"`
	Assets     []releaseAsset `json:"assets"`
}

type releaseAsset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

// Only tags of this shape are ever shown or put in a link.
var releaseTag = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(-[0-9A-Za-z.]+)?$`)

var digits = regexp.MustCompile(`\d+`)

// compareVersions orders two tags. 1.2.0-rc1 comes before 1.2.0, and rc2
// before rc10.
func compareVersions(x, y string) int {
	a, b := releaseTag.FindStringSubmatch(x), releaseTag.FindStringSubmatch(y)
	if a == nil || b == nil {
		return 0
	}
	for i := 1; i <= 3; i++ {
		n, _ := strconv.Atoi(a[i])
		m, _ := strconv.Atoi(b[i])
		if c := cmp.Compare(n, m); c != 0 {
			return c
		}
	}
	switch {
	case a[4] == b[4]:
		return 0
	case a[4] == "":
		return 1
	case b[4] == "":
		return -1
	}
	pad := func(s string) string {
		return digits.ReplaceAllStringFunc(s, func(d string) string { return fmt.Sprintf("%010s", d) })
	}
	return strings.Compare(pad(a[4]), pad(b[4]))
}

// checksReleases is false for test builds, which have no version to compare.
func (a *App) checksReleases() bool { return a.releaseURL != "" && releaseTag.MatchString(a.version) }

// newerRelease returns the release to offer, or nil if this one is current.
//
// Without prereleases that is GitHub's latest full release. Until there is one,
// it is the newest pre-release, so that early users still hear of fixes.
func (a *App) newerRelease(ctx context.Context, prereleases bool) (*release, error) {
	if !a.checksReleases() {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, releaseTimeout)
	defer cancel()
	var found []release
	status := 0
	if !prereleases {
		var latest release
		var err error
		if status, err = a.github(ctx, "/releases/latest", &latest); err == nil {
			found = []release{latest}
		} else if status != http.StatusNotFound {
			return nil, err
		}
	}
	if found == nil { // asked for pre-releases, or there is no full release
		if _, err := a.github(ctx, "/releases?per_page=100", &found); err != nil {
			return nil, err
		}
	}
	found = slices.DeleteFunc(found, func(r release) bool { return r.Draft || !releaseTag.MatchString(r.Tag) })
	if len(found) == 0 {
		return nil, nil
	}
	newest := slices.MaxFunc(found, func(x, y release) int { return compareVersions(x.Tag, y.Tag) })
	if compareVersions(newest.Tag, a.version) <= 0 {
		return nil, nil
	}
	return &newest, nil
}

// github reads one answer from the releases API into v.
func (a *App) github(ctx context.Context, path string, v any) (status int, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.releaseURL+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "readyshelf/"+a.version)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := a.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	return resp.StatusCode, json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(v)
}

// releaseNotice is what the terminal and the pages say about a release.
func releaseNotice(r *release) (name, link string) {
	name = strings.TrimPrefix(r.Tag, "v")
	if r.Prerelease {
		name += " (pre-release)"
	}
	return name, releasePage + r.Tag
}

// reportRelease says in the terminal whether there is a newer ReadyShelf.
func (a *App) reportRelease(ctx context.Context) {
	if !a.checksReleases() {
		return
	}
	switch r, err := a.newerRelease(ctx, a.loadSettings().Prereleases); {
	case err != nil:
		fmt.Fprintln(a.out, "Could not check for a newer ReadyShelf.")
	case r != nil:
		name, link := releaseNotice(r)
		fmt.Fprintf(a.out, "ReadyShelf %s is available: %s\n", name, link)
	default:
		fmt.Fprintln(a.out, "ReadyShelf is up to date.")
	}
}
