package main

// Downloaded content is served from its own port. Browsers treat that as a
// different website, so scripts inside a download cannot read or use the pages
// that change the library.

import (
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// contentPolicy keeps downloaded pages from loading or sending anything
// outside this server.
const contentPolicy = "default-src 'self' data: blob: 'unsafe-inline' 'unsafe-eval'; object-src 'none'; base-uri 'self'; form-action 'self'"

// searchPolicy also stops scripts on the reader's search results, which have
// none of their own.
const searchPolicy = "script-src 'none'"

// plainSearch removes angle brackets from the search words. The reader puts
// them into its results page as they are (GHSA-qfw4-qw26-g8qx), so a link could
// otherwise add its own markup to that page. A search ignores them anyway.
func plainSearch(u *url.URL) {
	q := u.Query()
	for i, words := range q["pattern"] {
		q["pattern"][i] = strings.NewReplacer("<", " ", ">", " ").Replace(words)
	}
	u.RawQuery = q.Encode()
}

func (s *web) contentHandler() http.Handler {
	target := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(s.readerPort))}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			plainSearch(r.Out.URL)
			r.Out.Header.Del("Cookie")
			r.Out.Header.Del("Authorization")
		},
		Transport: &http.Transport{}, // never through an internet proxy
		ModifyResponse: func(resp *http.Response) error {
			resp.Header.Del("Access-Control-Allow-Origin")
			resp.Header.Add("Content-Security-Policy", contentPolicy)
			// Both policies apply, so this only takes away.
			if path.Clean(resp.Request.URL.Path) == "/search" {
				resp.Header.Add("Content-Security-Policy", searchPolicy)
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(http.StatusServiceUnavailable)
			io.WriteString(w, `<!doctype html><html lang="en"><meta name="viewport" content="width=device-width"><title>Not ready</title><p>The library is not ready. It restarts for a few seconds after a change. Reload this page, or <a href="/">go back to ReadyShelf</a>.</p>`)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case !s.guard.allowedHost(r, s.contentPort):
			http.Error(w, "Open ReadyShelf using localhost or this computer's IP address.", http.StatusMisdirectedRequest)
		case r.Method != http.MethodGet && r.Method != http.MethodHead:
			http.Error(w, "Read only.", http.StatusMethodNotAllowed)
		case r.URL.Path == "/": // the reader's home button
			http.Redirect(w, r, s.address(r, s.port)+"/", http.StatusFound)
		case strings.HasPrefix(r.URL.Path, guidePath):
			s.serveGuide(w, r)
		case strings.HasPrefix(r.URL.Path, manualsPath):
			s.serveManual(w, r)
		default:
			proxy.ServeHTTP(w, r)
		}
	})
}

// address is the given port on whatever host name the visitor used.
func (s *web) address(r *http.Request, port int) string {
	host, _ := hostOnly(r.Host)
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port))
}
