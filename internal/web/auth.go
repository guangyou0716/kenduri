package web

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	hostCookie     = "kenduri_host"
	sessionTTL     = 12 * time.Hour
	minPasswordLen = 12
	// At most maxFailures wrong passwords per failureWindow, for all clients
	// together: there is one host account, so a global limit is enough.
	maxFailures   = 5
	failureWindow = time.Minute
)

// Config is what the server needs besides the store and the clock.
type Config struct {
	// HostPassword guards the host pages. It must be at least 12 characters.
	HostPassword string
	// BaseURL is the public address used in guest links (e.g.
	// https://kenduri.example.my). Empty means the address the host is using.
	BaseURL string
	// SecureCookie marks the sign-in cookie Secure. Turn it on whenever the
	// site is reached over HTTPS, including behind a TLS-terminating proxy.
	SecureCookie bool
	// LiveEvery is how often the open dashboard asks for fresh totals
	// (htmx polling). Zero means DefaultLiveEvery.
	LiveEvery time.Duration
}

// DefaultLiveEvery is the dashboard's refresh interval when none is set.
const DefaultLiveEvery = 15 * time.Second

// ErrLiveEvery is returned by New when LiveEvery is outside 1s..1h.
var ErrLiveEvery = errors.New("dashboard refresh interval must be between 1s and 1h")

// ErrWeakPassword is returned by New when the host password is too short.
var ErrWeakPassword = errors.New("host password must be at least 12 characters")

// auth signs host sessions with an HMAC key that only lives in memory.
// A session cookie is "<unix expiry>.<mac>", so the server keeps no session
// table. Signing out replaces the key, which ends every host session at once
// (there is a single host account).
type auth struct {
	password [32]byte // SHA-256 of the host password, compared in constant time
	secure   bool
	now      func() time.Time

	mu       sync.Mutex
	key      []byte
	failures []time.Time
}

func newAuth(cfg Config, now func() time.Time) (*auth, error) {
	if utf8.RuneCountInString(cfg.HostPassword) < minPasswordLen {
		return nil, ErrWeakPassword
	}
	a := &auth{password: sha256.Sum256([]byte(cfg.HostPassword)), secure: cfg.SecureCookie, now: now}
	a.rotateKey()
	return a, nil
}

func (a *auth) rotateKey() {
	key := make([]byte, 32)
	_, _ = rand.Read(key) // crypto/rand.Read never returns an error (Go 1.24+)
	a.mu.Lock()
	a.key = key
	a.mu.Unlock()
}

func (a *auth) mac(parts ...string) string {
	a.mu.Lock()
	m := hmac.New(sha256.New, a.key)
	a.mu.Unlock()
	m.Write([]byte(strings.Join(parts, "|")))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (a *auth) passwordOK(p string) bool {
	sum := sha256.Sum256([]byte(p))
	return subtle.ConstantTimeCompare(sum[:], a.password[:]) == 1
}

// tooManyFailures reports whether sign-in is locked because of recent wrong
// passwords, and forgets failures older than the window.
func (a *auth) tooManyFailures() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	cutoff := a.now().Add(-failureWindow)
	kept := a.failures[:0]
	for _, f := range a.failures {
		if f.After(cutoff) {
			kept = append(kept, f)
		}
	}
	a.failures = kept
	return len(a.failures) >= maxFailures
}

func (a *auth) recordFailure() {
	a.mu.Lock()
	a.failures = append(a.failures, a.now())
	a.mu.Unlock()
}

func (a *auth) newSession() (string, time.Time) {
	exp := a.now().Add(sessionTTL).Truncate(time.Second)
	e := strconv.FormatInt(exp.Unix(), 10)
	return e + "." + a.mac("session", e), exp
}

// session returns the request's host session value if it is genuine and
// not expired.
func (a *auth) session(r *http.Request) (string, bool) {
	c, err := r.Cookie(hostCookie)
	if err != nil {
		return "", false
	}
	e, sig, ok := strings.Cut(c.Value, ".")
	if !ok {
		return "", false
	}
	exp, err := strconv.ParseInt(e, 10, 64)
	if err != nil || !a.now().Before(time.Unix(exp, 0)) {
		return "", false
	}
	if !hmac.Equal([]byte(sig), []byte(a.mac("session", e))) {
		return "", false
	}
	return c.Value, true
}

// csrfToken is tied to the session, so it changes with every sign-in.
func (a *auth) csrfToken(session string) string { return a.mac("csrf", session) }

func (a *auth) csrfOK(session, token string) bool {
	return token != "" && hmac.Equal([]byte(token), []byte(a.csrfToken(session)))
}

func (a *auth) setCookie(w http.ResponseWriter, value string, exp time.Time) {
	c := &http.Cookie{
		Name: hostCookie, Value: value, Path: "/", HttpOnly: true,
		Secure: a.secure, SameSite: http.SameSiteLaxMode,
	}
	if value == "" {
		c.MaxAge = -1
	} else {
		c.Expires = exp
	}
	http.SetCookie(w, c)
}

// sameOrigin refuses form posts that a browser marks as coming from another
// site. Requests without these headers (curl, old browsers) are allowed; the
// SameSite cookie and the CSRF token still protect them.
func sameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
	default:
		return false
	}
	// With Referrer-Policy: no-referrer, browsers send "Origin: null" on
	// form posts, so only a real origin can be compared with the host.
	o := r.Header.Get("Origin")
	if o == "" || o == "null" {
		return true
	}
	u, err := url.Parse(o)
	return err == nil && u.Host == r.Host
}

type loginData struct {
	hostCtx
	Error string
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.auth.session(r); ok {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.render(w, http.StatusOK, "login.html", loginData{hostCtx: s.hostContext(w, r, "")})
}

func (s *Server) loginSubmit(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	hc := s.hostContext(w, r, "")
	if s.auth.tooManyFailures() {
		w.Header().Set("Retry-After", strconv.Itoa(int(failureWindow.Seconds())))
		s.render(w, http.StatusTooManyRequests, "login.html", loginData{hostCtx: hc, Error: hc.P.T("login.err.locked")})
		return
	}
	if !s.auth.passwordOK(r.PostForm.Get("password")) {
		s.auth.recordFailure()
		s.log.Warn("host sign-in failed")
		s.render(w, http.StatusUnprocessableEntity, "login.html", loginData{hostCtx: hc, Error: hc.P.T("login.err.wrong")})
		return
	}
	v, exp := s.auth.newSession()
	s.auth.setCookie(w, v, exp)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.auth.session(r)
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if !ok || !sameOrigin(r) || r.ParseForm() != nil || !s.auth.csrfOK(sess, r.PostForm.Get("csrf")) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	s.auth.rotateKey()
	s.auth.setCookie(w, "", time.Time{})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// host wraps a host-only GET page: signed-out visitors go to the sign-in page.
func (s *Server) host(next func(http.ResponseWriter, *http.Request, hostCtx)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Add("Vary", "HX-Request")
		sess, ok := s.auth.session(r)
		if !ok {
			if isHTMX(r) {
				// A redirect would be followed inside the request and the
				// sign-in page swapped into the list; send the browser there.
				w.Header().Set("HX-Redirect", "/login")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next(w, r, s.hostContext(w, r, s.auth.csrfToken(sess)))
	}
}
