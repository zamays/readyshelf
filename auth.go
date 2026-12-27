package main

// Who may change the library, and how web requests are checked.

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	passwordFile       = "admin.json"
	passwordIterations = 600_000
	minPassword        = 8
	sessionLife        = 24 * time.Hour
)

// password is what is saved: a salted hash, never the password itself.
type password struct {
	Salt       []byte `json:"salt"`
	Hash       []byte `json:"hash"`
	Iterations int    `json:"iterations"`
}

func hashPassword(plain string, salt []byte, iterations int) []byte {
	h, err := pbkdf2.Key(sha256.New, plain, salt, iterations, sha256.Size)
	if err != nil {
		return nil
	}
	return h
}

func (a *App) setPassword(plain string) error {
	if len(plain) < minPassword {
		return errors.New("use at least 8 characters")
	}
	p := password{Salt: []byte(rand.Text()), Iterations: passwordIterations}
	p.Hash = hashPassword(plain, p.Salt, p.Iterations)
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(a.dir, 0o755); err != nil {
		return err
	}
	os.Remove(a.path(passwordFile)) // so the new file gets the private mode
	return os.WriteFile(a.path(passwordFile), data, 0o600)
}

func (a *App) removePassword() error {
	err := os.Remove(a.path(passwordFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (a *App) loadPassword() (password, bool) {
	var p password
	data, err := os.ReadFile(a.path(passwordFile))
	if err != nil || json.Unmarshal(data, &p) != nil || len(p.Hash) == 0 || p.Iterations <= 0 {
		return p, false
	}
	return p, true
}

type session struct {
	token   string
	hash    string // of the password used, so changing it ends the session
	expires time.Time
}

// guard decides what each request may do.
type guard struct {
	a          *App
	port       int
	localToken string // for forms used on this computer
	loginToken string // for the sign-in form
	hostname   string

	mu       sync.Mutex
	sessions map[string]session
	signIn   sync.Mutex // one password attempt at a time
	penalty  time.Duration
}

func newGuard(a *App, port int) *guard {
	hostname, _ := os.Hostname()
	return &guard{a: a, port: port, hostname: hostname, localToken: rand.Text(), loginToken: rand.Text(),
		sessions: map[string]session{}, penalty: time.Second}
}

func hostOnly(hostport string) (host, port string) {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		return strings.Trim(hostport, "[]"), "80"
	}
	return host, port
}

// allowedHost rejects names that are not this computer's. A website can point
// its own domain name at this computer to reach us through a visitor's
// browser (DNS rebinding), but it cannot do that with a bare IP address.
func (g *guard) allowedHost(r *http.Request, port int) bool {
	host, p := hostOnly(r.Host)
	if p != strconv.Itoa(port) {
		return false
	}
	return strings.EqualFold(host, "localhost") || net.ParseIP(host) != nil ||
		g.hostname != "" && (strings.EqualFold(host, g.hostname) || strings.EqualFold(host, g.hostname+".local"))
}

// local reports whether the request comes from this computer.
func local(r *http.Request) bool {
	from, _ := hostOnly(r.RemoteAddr)
	ip := net.ParseIP(from)
	host, _ := hostOnly(r.Host)
	to := net.ParseIP(host)
	return ip != nil && ip.IsLoopback() && (strings.EqualFold(host, "localhost") || to != nil && to.IsLoopback())
}

func (g *guard) cookieName() string { return "readyshelf_" + strconv.Itoa(g.port) }

// manager returns the form token for someone who may change the library.
func (g *guard) manager(r *http.Request) (string, bool) {
	if local(r) {
		return g.localToken, true
	}
	c, err := r.Cookie(g.cookieName())
	if err != nil {
		return "", false
	}
	p, ok := g.a.loadPassword()
	g.mu.Lock()
	defer g.mu.Unlock()
	s, found := g.sessions[c.Value]
	if !ok || !found || s.hash != string(p.Hash) || time.Now().After(s.expires) {
		return "", false
	}
	return s.token, true
}

// sameOrigin reports whether a form was sent by one of our own pages.
func sameOrigin(r *http.Request) bool { return r.Header.Get("Origin") == "http://"+r.Host }

func tokenMatches(r *http.Request, want string) bool {
	return want != "" && subtle.ConstantTimeCompare([]byte(r.PostFormValue("token")), []byte(want)) == 1
}

// signInWith checks a password and, if right, returns a session cookie.
func (g *guard) signInWith(plain string) (*http.Cookie, bool) {
	g.signIn.Lock()
	defer g.signIn.Unlock()
	p, ok := g.a.loadPassword()
	if !ok || subtle.ConstantTimeCompare(hashPassword(plain, p.Salt, p.Iterations), p.Hash) != 1 {
		time.Sleep(g.penalty) // slows down guessing
		return nil, false
	}
	id := rand.Text()
	g.mu.Lock()
	defer g.mu.Unlock()
	for k, s := range g.sessions {
		if time.Now().After(s.expires) {
			delete(g.sessions, k)
		}
	}
	g.sessions[id] = session{token: rand.Text(), hash: string(p.Hash), expires: time.Now().Add(sessionLife)}
	return &http.Cookie{Name: g.cookieName(), Value: id, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: int(sessionLife.Seconds())}, true
}

func (g *guard) signOut(r *http.Request) {
	if c, err := r.Cookie(g.cookieName()); err == nil {
		g.mu.Lock()
		delete(g.sessions, c.Value)
		g.mu.Unlock()
	}
}
