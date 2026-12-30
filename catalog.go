package main

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
)

const defaultCatalogURL = "https://opds.library.kiwix.org/catalog/v2"

// Book is one downloadable ZIM file, as published by Kiwix.
type Book struct {
	Name     string // e.g. wikipedia_en_all
	Title    string // e.g. Wikipedia
	Edition  string // maxi, nopic, mini, or empty
	Version  string // e.g. 2026-12, taken from the file name
	Language string // e.g. eng
	File     string // e.g. wikipedia_en_all_nopic_2026-12.zim
	URL      string
	Size     int64
	SHA256   string // set only for guides; Kiwix publishes it separately
}

// Key identifies a book across versions.
func (b Book) Key() string { return bookKey(b.Name, b.Edition) }

func bookKey(name, edition string) string {
	if edition == "" {
		return name
	}
	return name + "_" + edition
}

var wholeWikipedia = regexp.MustCompile(`^wikipedia_([^_]+)_all$`)

// Code is the language code of a complete Wikipedia (wikipedia_en_all -> en),
// or empty for topic collections and everything else.
func (b Book) Code() string {
	if m := wholeWikipedia.FindStringSubmatch(b.Name); m != nil {
		return m[1]
	}
	return ""
}

// File names come from the network and become local paths, so accept only this
// plain shape.
var fileNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*_(\d{4}-\d{2}[a-z]?)\.(?:zim|pdf)$`)

type opdsFeed struct {
	Entries []struct {
		Title    string `xml:"title"`
		Name     string `xml:"name"`
		Flavour  string `xml:"flavour"`
		Language string `xml:"language"`
		Links    []struct {
			Rel    string `xml:"rel,attr"`
			Type   string `xml:"type,attr"`
			Href   string `xml:"href,attr"`
			Length int64  `xml:"length,attr"`
		} `xml:"link"`
	} `xml:"entry"`
}

func parseCatalog(r io.Reader) ([]Book, error) {
	var feed opdsFeed
	if err := xml.NewDecoder(r).Decode(&feed); err != nil {
		return nil, fmt.Errorf("could not read the Kiwix catalog: %w", err)
	}
	latest := map[string]Book{}
	for _, e := range feed.Entries {
		for _, l := range e.Links {
			if l.Type != "application/x-zim" {
				continue
			}
			u, err := url.Parse(strings.TrimSuffix(l.Href, ".meta4"))
			if err != nil || u.Scheme != "https" {
				continue
			}
			file := path.Base(u.Path)
			m := fileNamePattern.FindStringSubmatch(file)
			if m == nil || isPDF(file) || e.Name == "" || l.Length <= 0 {
				continue
			}
			b := Book{Name: e.Name, Title: strings.TrimSpace(e.Title), Edition: e.Flavour, Version: m[1], Language: e.Language,
				File: file, URL: u.String(), Size: l.Length}
			if old, ok := latest[b.Key()]; !ok || b.Version > old.Version {
				latest[b.Key()] = b
			}
		}
	}
	books := make([]Book, 0, len(latest))
	for _, b := range latest {
		books = append(books, b)
	}
	sort.Slice(books, func(i, j int) bool { return books[i].Key() < books[j].Key() })
	if len(books) == 0 {
		return nil, fmt.Errorf("the Kiwix catalog was empty")
	}
	return books, nil
}

func (a *App) get(ctx context.Context, u string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "readyshelf/"+version)
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s answered %s", req.URL.Host, resp.Status)
	}
	return resp, nil
}

// FetchCatalog returns the newest version of every file Kiwix offers.
func (a *App) FetchCatalog(ctx context.Context) ([]Book, error) {
	ctx, cancel := context.WithTimeout(ctx, catalogTimeout)
	defer cancel()
	resp, err := a.get(ctx, a.catalogURL+"/entries?count=-1")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	books, err := parseCatalog(resp.Body)
	if err != nil {
		return nil, err
	}
	return append(books, a.guides...), nil
}

// FetchLanguageNames maps language codes such as "eng" to names. It is only
// used for display, so callers can ignore the error.
func (a *App) FetchLanguageNames(ctx context.Context) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, catalogTimeout)
	defer cancel()
	resp, err := a.get(ctx, a.catalogURL+"/languages")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var feed opdsFeed
	if err := xml.NewDecoder(resp.Body).Decode(&feed); err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, e := range feed.Entries {
		names[e.Language] = e.Title
	}
	return names, nil
}

// findBook resolves what a user typed: a language code ("en"), a book name
// ("maps_en_canada") or a name with its edition ("wikipedia_en_top_nopic").
// An empty edition means the user did not choose one.
func findBook(books []Book, query, edition string) (Book, error) {
	query = strings.ToLower(strings.TrimSpace(query))
	var found []Book
	for _, b := range books {
		if name := strings.ToLower(b.Name); name == query || (query != "" && strings.ToLower(b.Code()) == query) {
			found = append(found, b)
		} else if strings.ToLower(b.Key()) == query {
			return b, nil
		}
	}
	if len(found) == 0 {
		return Book{}, fmt.Errorf("nothing called %q in the catalog; try \"readyshelf search\"", query)
	}
	if edition == "" {
		if len(found) == 1 {
			return found[0], nil
		}
		edition = defaultEdition
	}
	var choices []string
	for _, b := range found {
		if b.Edition == edition {
			return b, nil
		}
		choices = append(choices, fmt.Sprintf("%q", b.Edition))
	}
	return Book{}, fmt.Errorf("%s has no %q edition; choose one with --edition: %s", query, edition, strings.Join(choices, ", "))
}
