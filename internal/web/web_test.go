package web

import (
	"context"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/guangyou0716/kenduri/internal/seed"
	"github.com/guangyou0716/kenduri/internal/store"
)

var seedTime = time.Date(2027, 2, 1, 10, 0, 0, 0, time.FixedZone("MYT", 8*3600))

// testPassword is made up for the tests.
const testPassword = "test-host-password-1"

func newServer(t *testing.T, seeded bool, now time.Time) http.Handler {
	t.Helper()
	h, _ := newServerWithStore(t, seeded, now)
	return h
}

func newServerWithStore(t *testing.T, seeded bool, now time.Time) (http.Handler, *store.Store) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if seeded {
		if _, err := seed.Load(context.Background(), st, seedTime); err != nil {
			t.Fatal(err)
		}
	}
	h, err := New(st, func() time.Time { return now }, slog.New(slog.NewTextHandler(io.Discard, nil)), Config{HostPassword: testPassword})
	if err != nil {
		t.Fatal(err)
	}
	return h, st
}

func get(t *testing.T, h http.Handler, method, path string) (*http.Response, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	res := rec.Result()
	body, _ := io.ReadAll(res.Body)
	return res, string(body)
}

// hostGet signs in and fetches a host page.
func hostGet(t *testing.T, h http.Handler, path string) (*http.Response, string) {
	t.Helper()
	return do(t, h, getReq(path, signIn(t, h)))
}

func TestDashboard(t *testing.T) {
	h := newServer(t, true, seedTime)
	res, body := hostGet(t, h, "/")
	if res.StatusCode != 200 {
		t.Fatalf("status %d", res.StatusCode)
	}
	for _, want := range []string{
		"Majlis Perkahwinan Aina &amp; Hakim",
		"2027-03-13",                          // seed date = seedTime + 40 days
		"Replies close 3 Mar 2027, 00:00 MYT", // 10 days before, midnight Malaysia time
		`data-testid="attending">37 pax`,
		`data-testid="replied">9 of 12 invitations`,
		`data-testid="declined">1`,
		"18 / 20", "15 / 30", "4 / 25",
		"Not replied yet (3)",
		"Keluarga Cikgu Salmah",
		"Aina&#39;s university friends", // names are escaped
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard missing %q", want)
		}
	}
	// Invite codes are secrets for the guest link; the dashboard must not print them.
	if strings.Contains(body, "/i/") {
		t.Error("dashboard should not contain invite links yet")
	}
	csp := res.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'self'") || strings.Contains(csp, "unsafe-inline") {
		t.Errorf("CSP = %q", csp)
	}
	if res.Header.Get("Referrer-Policy") != "no-referrer" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers: %v", res.Header)
	}
	if strings.Contains(body, "style=") {
		t.Error("inline style would be blocked by the CSP")
	}
}

func TestDashboardAfterDeadline(t *testing.T) {
	h := newServer(t, true, time.Date(2027, 3, 3, 0, 0, 0, 0, time.FixedZone("MYT", 8*3600)))
	_, body := hostGet(t, h, "/")
	if !strings.Contains(body, "RSVP closed") {
		t.Error("expected RSVP closed at the deadline")
	}
}

func TestEmptyDatabase(t *testing.T) {
	h := newServer(t, false, seedTime)
	res, body := hostGet(t, h, "/")
	if res.StatusCode != 200 || !strings.Contains(body, "No event yet") {
		t.Fatalf("status %d body %q", res.StatusCode, body)
	}
}

func TestRoutes(t *testing.T) {
	h := newServer(t, true, seedTime)
	if res, body := get(t, h, "GET", "/healthz"); res.StatusCode != 200 || body != "ok\n" {
		t.Errorf("healthz %d %q", res.StatusCode, body)
	}
	if res, _ := get(t, h, "GET", "/nope"); res.StatusCode != 404 {
		t.Errorf("unknown path %d", res.StatusCode)
	}
	if res, _ := get(t, h, "POST", "/"); res.StatusCode != 405 {
		t.Errorf("POST / %d", res.StatusCode)
	}
	res, body := get(t, h, "GET", "/static/app.css")
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Type"), "text/css") || !strings.Contains(body, ".w100{width:100%}") {
		t.Errorf("css %d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
}

func TestTemplateErrorIs500(t *testing.T) {
	tmpl, err := template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{tmpl: tmpl, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	rec := httptest.NewRecorder()
	// households.html needs householdsData; a string makes execution fail.
	s.render(rec, http.StatusOK, "households.html", "wrong data")
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "<h1>") {
		t.Errorf("status %d body %q", rec.Code, rec.Body.String())
	}
}
