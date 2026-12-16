package web

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/guangyou0716/kenduri/internal/seed"
	"github.com/guangyou0716/kenduri/internal/store"
)

// clockServer returns a seeded server whose clock the test can move.
func clockServer(t *testing.T, cfg Config) (http.Handler, *time.Time) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := seed.Load(context.Background(), st, seedTime); err != nil {
		t.Fatal(err)
	}
	now := seedTime
	h, err := New(st, func() time.Time { return now }, slog.New(slog.NewTextHandler(io.Discard, nil)), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return h, &now
}

func do(t *testing.T, h http.Handler, req *http.Request) (*http.Response, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	res := rec.Result()
	body, _ := io.ReadAll(res.Body)
	return res, string(body)
}

func formReq(path string, form url.Values, c *http.Cookie) *http.Request {
	req := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if c != nil {
		req.AddCookie(c)
	}
	return req
}

func getReq(path string, c *http.Cookie) *http.Request {
	req := httptest.NewRequest("GET", path, nil)
	if c != nil {
		req.AddCookie(c)
	}
	return req
}

func hostCookieOf(res *http.Response) *http.Cookie {
	for _, c := range res.Cookies() {
		if c.Name == hostCookie {
			return c
		}
	}
	return nil
}

// signIn signs in with the test password and returns the session cookie.
func signIn(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	res, body := do(t, h, formReq("/login", url.Values{"password": {testPassword}}, nil))
	c := hostCookieOf(res)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/" || c == nil {
		t.Fatalf("sign in: status %d location %q body %q", res.StatusCode, res.Header.Get("Location"), body)
	}
	return c
}

var csrfRe = regexp.MustCompile("name=\"csrf\" value=\"([^\"]+)\"")

func csrfOf(t *testing.T, body string) string {
	t.Helper()
	m := csrfRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatal("no CSRF token on the page")
	}
	return m[1]
}

func TestHostPagesNeedSignIn(t *testing.T) {
	h, _ := clockServer(t, Config{HostPassword: testPassword})
	res, body := do(t, h, getReq("/", nil))
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" {
		t.Fatalf("status %d location %q", res.StatusCode, res.Header.Get("Location"))
	}
	if strings.Contains(body, "Majlis") {
		t.Error("signed-out response leaks the event")
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", res.Header.Get("Cache-Control"))
	}
	res, body = do(t, h, getReq("/login", nil))
	if res.StatusCode != 200 || !strings.Contains(body, "type=\"password\"") || !strings.Contains(body, "autocomplete=\"current-password\"") {
		t.Fatalf("login page %d", res.StatusCode)
	}
	// Guest pages stay public.
	if res, _ := do(t, h, getReq("/i/NOPE2345", nil)); res.StatusCode != http.StatusNotFound {
		t.Errorf("guest route status %d", res.StatusCode)
	}
}

func TestSignInSignOut(t *testing.T) {
	h, _ := clockServer(t, Config{HostPassword: testPassword})
	c := signIn(t, h)
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Secure {
		t.Errorf("cookie flags: %+v", c)
	}
	if strings.Contains(c.Value, testPassword) {
		t.Error("cookie contains the password")
	}
	res, body := do(t, h, getReq("/", c))
	if res.StatusCode != 200 || !strings.Contains(body, "Majlis Perkahwinan") {
		t.Fatalf("dashboard %d", res.StatusCode)
	}
	// Signed in: the login page sends the host on to the dashboard.
	if res, _ := do(t, h, getReq("/login", c)); res.StatusCode != http.StatusSeeOther {
		t.Errorf("login while signed in: %d", res.StatusCode)
	}
	token := csrfOf(t, body)

	// Sign-out needs the session's CSRF token.
	for name, form := range map[string]url.Values{"none": {}, "wrong": {"csrf": {"x" + token}}} {
		if res, _ := do(t, h, formReq("/logout", form, c)); res.StatusCode != http.StatusForbidden {
			t.Errorf("logout with %s token: %d", name, res.StatusCode)
		}
	}
	res, _ = do(t, h, formReq("/logout", url.Values{"csrf": {token}}, c))
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" {
		t.Fatalf("logout %d", res.StatusCode)
	}
	if gone := hostCookieOf(res); gone == nil || gone.MaxAge >= 0 {
		t.Errorf("logout should delete the cookie: %+v", gone)
	}
	// The old cookie no longer works, even if the browser kept it.
	if res, _ := do(t, h, getReq("/", c)); res.StatusCode != http.StatusSeeOther {
		t.Errorf("old session still valid after sign-out: %d", res.StatusCode)
	}
}

func TestWrongPasswordAndLockout(t *testing.T) {
	h, now := clockServer(t, Config{HostPassword: testPassword})
	for i := 0; i < maxFailures; i++ {
		res, body := do(t, h, formReq("/login", url.Values{"password": {"not-the-password"}}, nil))
		if res.StatusCode != http.StatusUnprocessableEntity || hostCookieOf(res) != nil || !strings.Contains(body, "not right") {
			t.Fatalf("wrong password %d: status %d", i, res.StatusCode)
		}
	}
	// Locked: even the right password waits.
	res, body := do(t, h, formReq("/login", url.Values{"password": {testPassword}}, nil))
	if res.StatusCode != http.StatusTooManyRequests || hostCookieOf(res) != nil || res.Header.Get("Retry-After") == "" || !strings.Contains(body, "Too many") {
		t.Fatalf("locked: status %d", res.StatusCode)
	}
	*now = now.Add(failureWindow + time.Second)
	signIn(t, h)
}

func TestSessionExpiresAndTamperedCookies(t *testing.T) {
	h, now := clockServer(t, Config{HostPassword: testPassword})
	c := signIn(t, h)
	exp, sig, _ := strings.Cut(c.Value, ".")
	for name, v := range map[string]string{
		"empty":        "",
		"no dot":       exp + sig,
		"bad mac":      exp + ".AAAA" + sig[4:],
		"later expiry": "9999999999." + sig,
		"not a number": "x." + sig,
	} {
		bad := &http.Cookie{Name: hostCookie, Value: v}
		if res, _ := do(t, h, getReq("/", bad)); res.StatusCode != http.StatusSeeOther {
			t.Errorf("%s cookie accepted: %d", name, res.StatusCode)
		}
	}
	*now = now.Add(sessionTTL - time.Second)
	if res, _ := do(t, h, getReq("/", c)); res.StatusCode != 200 {
		t.Errorf("session ended early: %d", res.StatusCode)
	}
	*now = now.Add(time.Second)
	if res, _ := do(t, h, getReq("/", c)); res.StatusCode != http.StatusSeeOther {
		t.Errorf("expired session accepted: %d", res.StatusCode)
	}
}

func TestCrossSiteFormsRefused(t *testing.T) {
	h, _ := clockServer(t, Config{HostPassword: testPassword})
	for name, set := range map[string]func(*http.Request){
		"other origin":     func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		"cross-site fetch": func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"same-site fetch":  func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") },
		"null origin, cross-site": func(r *http.Request) {
			r.Header.Set("Origin", "null")
			r.Header.Set("Sec-Fetch-Site", "cross-site")
		},
	} {
		req := formReq("/login", url.Values{"password": {testPassword}}, nil)
		set(req)
		if res, _ := do(t, h, req); res.StatusCode != http.StatusForbidden || hostCookieOf(res) != nil {
			t.Errorf("%s: status %d", name, res.StatusCode)
		}
	}
	req := formReq("/login", url.Values{"password": {testPassword}}, nil)
	req.Header.Set("Origin", "http://"+req.Host)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if res, _ := do(t, h, req); res.StatusCode != http.StatusSeeOther {
		t.Errorf("same-origin sign-in refused: %d", res.StatusCode)
	}
	// What Chromium sends for our own form under Referrer-Policy: no-referrer.
	req = formReq("/login", url.Values{"password": {testPassword}}, nil)
	req.Header.Set("Origin", "null")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if res, _ := do(t, h, req); res.StatusCode != http.StatusSeeOther {
		t.Errorf("own form with Origin: null refused: %d", res.StatusCode)
	}
}

func TestSecureCookieAndWeakPassword(t *testing.T) {
	h, _ := clockServer(t, Config{HostPassword: testPassword, SecureCookie: true})
	if c := signIn(t, h); !c.Secure {
		t.Error("cookie should be Secure")
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, p := range []string{"", "short", "elevenchars"} {
		if _, err := New(st, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)), Config{HostPassword: p}); !errors.Is(err, ErrWeakPassword) {
			t.Errorf("password %q: err %v", p, err)
		}
	}
}
