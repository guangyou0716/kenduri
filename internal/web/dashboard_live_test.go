package web

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/seed"
	"github.com/guangyou0716/kenduri/internal/store"
)

// liveServer is a seeded, signed-in server whose clock the test can move.
func liveServer(t *testing.T, cfg Config) (http.Handler, *store.Store, *time.Time, *http.Cookie) {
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
	cfg.HostPassword = testPassword
	h, err := New(st, func() time.Time { return now }, slog.New(slog.NewTextHandler(io.Discard, nil)), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return h, st, &now, signIn(t, h)
}

var liveHeadersRe = regexp.MustCompile(`id="dash-live" hx-get="/" hx-trigger="([^"]*)" hx-swap="outerHTML" hx-headers="([^"]*)"`)

// liveTag returns the hx-trigger and the ETag that the page's next poll sends.
func liveTag(t *testing.T, body string) (trigger, etag string) {
	t.Helper()
	m := liveHeadersRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no polling dash-live element in:\n%s", body)
	}
	var hdr map[string]string
	if err := json.Unmarshal([]byte(html.UnescapeString(m[2])), &hdr); err != nil {
		t.Fatalf("hx-headers is not JSON: %v (%s)", err, m[2])
	}
	return m[1], hdr["If-None-Match"]
}

// poll sends what htmx sends for the dashboard poll.
func poll(t *testing.T, h http.Handler, c *http.Cookie, etag string, extra ...*http.Cookie) (*http.Response, string) {
	t.Helper()
	req := hx(getReq("/", c))
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	for _, x := range extra {
		req.AddCookie(x)
	}
	return do(t, h, req)
}

var announceRe = regexp.MustCompile(`<p id="dash-announce"[^>]*>([^<]*)</p>`)

func TestDashboardLiveMarkup(t *testing.T) {
	h, _, _, c := liveServer(t, Config{})
	res, body := do(t, h, getReq("/", c))
	if res.StatusCode != 200 || !varies(res, "HX-Request") || res.Header.Get("ETag") != "" {
		t.Fatalf("status %d, Vary %q, ETag %q", res.StatusCode, res.Header.Values("Vary"), res.Header.Get("ETag"))
	}
	trigger, etag := liveTag(t, body)
	if trigger != "every 15000ms, visibilitychange from:document" {
		t.Errorf("hx-trigger = %q", trigger)
	}
	if !regexp.MustCompile(`^"[A-Za-z0-9_-]{16}"$`).MatchString(etag) {
		t.Errorf("ETag %q is not a quoted 16-char tag", etag)
	}
	for _, want := range []string{
		`<script src="/static/vendor/htmx-2.0.11.min.js" defer></script>`,
		`{"code":"304","swap":false}`,
		`data-testid="arrived">0 pax`,
		`data-testid="attending">37 pax`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("dashboard lacks %s", want)
		}
	}
	// One persistent, empty polite region outside the swapped part.
	m := announceRe.FindStringSubmatch(body)
	if m == nil || m[1] != "" || !strings.Contains(m[0], `role="status" aria-live="polite"`) || strings.Count(body, `id="dash-announce"`) != 1 {
		t.Errorf("announcement region wrong: %q", m)
	}
	if strings.Index(body, `id="dash-announce"`) < strings.Index(body, `id="waiting"`) {
		t.Error("announcement region should follow the polled part, not sit inside it")
	}
	if regexp.MustCompile(`<script(\s[^>]*)?>[^<]`).MatchString(body) || strings.Contains(body, "<style") || strings.Contains(body, "style=") {
		t.Error("inline script or style would be blocked by the CSP")
	}
	if strings.Contains(body, "</html>\n\n") || !strings.HasSuffix(strings.TrimSpace(body), "</html>") {
		t.Error("text after </html> (parts must live in dashboard_parts.html)")
	}

	h2, _, _, c2 := liveServer(t, Config{LiveEvery: 1500 * time.Millisecond})
	if _, body := do(t, h2, getReq("/", c2)); !strings.Contains(body, `hx-trigger="every 1500ms, `) {
		t.Error("LiveEvery not used")
	}
	st, _ := store.Open(":memory:")
	defer st.Close()
	for _, d := range []time.Duration{-time.Second, 999 * time.Millisecond, time.Hour + time.Second} {
		_, err := New(st, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)), Config{HostPassword: testPassword, LiveEvery: d})
		if !errors.Is(err, ErrLiveEvery) {
			t.Errorf("LiveEvery %v: err %v", d, err)
		}
	}
}

func TestDashboardLiveFragment(t *testing.T) {
	h, _, _, c := liveServer(t, Config{})
	_, page := do(t, h, getReq("/", c))
	_, etag := liveTag(t, page)

	// A poll without a known version gets the part, not the page.
	res, body := poll(t, h, c, "")
	if res.StatusCode != 200 || !varies(res, "HX-Request") || res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("ETag") != etag {
		t.Fatalf("status %d, headers %v (page ETag %s)", res.StatusCode, res.Header, etag)
	}
	if !strings.HasPrefix(body, `<div id="dash-live"`) || strings.Contains(body, "<!doctype") || strings.Contains(body, "<h1>") || strings.Contains(body, "hostbar") || strings.Contains(body, `name="csrf"`) {
		t.Errorf("poll should get only the totals part:\n%s", body)
	}
	for _, want := range []string{`data-testid="attending">37 pax`, "18 / 20", "Not replied yet (3)", "Keluarga Cikgu Salmah", `data-testid="arrived">0 pax`} {
		if !strings.Contains(body, want) {
			t.Errorf("fragment lacks %q", want)
		}
	}
	if _, got := liveTag(t, body); got != etag {
		t.Errorf("fragment's next-poll ETag %s, want %s", got, etag)
	}
	m := announceRe.FindStringSubmatch(body)
	if m == nil || !strings.Contains(m[0], `hx-swap-oob="innerHTML"`) || m[1] != "Headcount updated. Attending: 37 pax. Arrived: 0 pax. Not replied yet: 3." {
		t.Errorf("announcement: %q", m)
	}

	// Without HX-Request, or for an htmx history restore, the same URL is the page.
	for name, req := range map[string]*http.Request{"plain": getReq("/", c), "restore": hx(getReq("/", c))} {
		if name == "restore" {
			req.Header.Set("HX-History-Restore-Request", "true")
		}
		req.Header.Set("If-None-Match", etag)
		res, body := do(t, h, req)
		if res.StatusCode != 200 || !strings.Contains(body, "<!doctype html>") || !strings.Contains(body, "<h1>") {
			t.Errorf("%s: %d, want the whole page", name, res.StatusCode)
		}
	}
}

func TestDashboardLiveUnchangedIsQuiet(t *testing.T) {
	h, st, _, c := liveServer(t, Config{})
	ctx := context.Background()
	_, page := do(t, h, getReq("/", c))
	_, etag := liveTag(t, page)

	// Same numbers: 304, no body, nothing to swap or announce. Every time.
	for i := 0; i < 3; i++ {
		res, body := poll(t, h, c, etag)
		if res.StatusCode != http.StatusNotModified || body != "" || res.Header.Get("ETag") != etag || !varies(res, "HX-Request") {
			t.Fatalf("unchanged poll %d: %d %q %v", i, res.StatusCode, body, res.Header)
		}
	}

	// A guest replies elsewhere: the next poll carries the change once.
	hh := notRepliedHousehold(t, st)
	e, _ := st.FirstEvent(ctx)
	ss, _ := st.Sessions(ctx, e.ID)
	if _, err := st.SubmitReply(ctx, hh.Code, rsvp.Reply{Attending: true, Pax: 2, SessionID: ss[2].ID}, seedTime); err != nil {
		t.Fatal(err)
	}
	res, body := poll(t, h, c, etag)
	_, etag2 := liveTag(t, body)
	if res.StatusCode != 200 || etag2 == etag || res.Header.Get("ETag") != etag2 {
		t.Fatalf("after a reply: %d, ETag %s -> %s", res.StatusCode, etag, etag2)
	}
	if !strings.Contains(body, `data-testid="attending">39 pax`) || !strings.Contains(body, "6 / 25") || !strings.Contains(body, "Not replied yet (2)") || strings.Contains(body, html.EscapeString(hh.Name)) {
		t.Errorf("fragment does not show the reply:\n%s", body)
	}
	if m := announceRe.FindStringSubmatch(body); m == nil || m[1] != "Headcount updated. Attending: 39 pax. Arrived: 0 pax. Not replied yet: 2." {
		t.Errorf("announcement after reply: %q", m)
	}
	if res, _ := poll(t, h, c, etag2); res.StatusCode != http.StatusNotModified {
		t.Errorf("poll with the new ETag: %d", res.StatusCode)
	}

	// A check-in at the door changes only the arrived count, and that is enough.
	if _, err := st.SetArrived(ctx, e.ID, hh.ID, 2, seedTime); err != nil {
		t.Fatal(err)
	}
	res, body = poll(t, h, c, etag2)
	_, etag3 := liveTag(t, body)
	if res.StatusCode != 200 || etag3 == etag2 || !strings.Contains(body, `data-testid="arrived">2 pax`) {
		t.Errorf("after a check-in: %d %s", res.StatusCode, body)
	}

	// The ETag covers the language too: a host who switched to BM in another
	// tab does not get a 304 for English numbers.
	res, body = poll(t, h, c, etag3, &http.Cookie{Name: langCookie, Value: "ms"})
	if res.StatusCode != 200 || !strings.Contains(body, "Jumlah kehadiran dikemas kini. Hadir: 39 orang. Sudah tiba: 2 orang. Belum menjawab: 2.") || !strings.Contains(body, "Sudah tiba di pintu") {
		t.Errorf("Malay poll: %d\n%s", res.StatusCode, body)
	}
	if !varies(res, "Accept-Language") {
		t.Error("poll should vary on language too")
	}
	req := hx(getReq("/", c))
	req.AddCookie(&http.Cookie{Name: langCookie, Value: "zh"})
	if _, body := do(t, h, req); !strings.Contains(body, "人数统计已更新。出席：39 人。已到场：2 人。未回复：2。") {
		t.Errorf("Chinese poll:\n%s", body)
	}
}

func TestDashboardPollAfterSignInEnds(t *testing.T) {
	h, _, now, c := liveServer(t, Config{})
	_, page := do(t, h, getReq("/", c))
	_, etag := liveTag(t, page)
	*now = now.Add(sessionTTL)
	for name, cookie := range map[string]*http.Cookie{"expired": c, "none": nil, "tampered": {Name: hostCookie, Value: "9999999999.AAAA"}} {
		res, body := poll(t, h, cookie, etag)
		// htmx follows a 303 inside the XHR and would swap the sign-in page
		// into the totals; HX-Redirect sends the whole tab there instead.
		if res.StatusCode != http.StatusNoContent || res.Header.Get("HX-Redirect") != "/login" || body != "" || !varies(res, "HX-Request") {
			t.Errorf("%s: %d HX-Redirect=%q body=%q", name, res.StatusCode, res.Header.Get("HX-Redirect"), body)
		}
		if res.Header.Get("ETag") != "" {
			t.Errorf("%s: signed-out answer leaks the totals' ETag", name)
		}
		if res, _ := do(t, h, getReq("/", cookie)); res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" {
			t.Errorf("%s plain: %d", name, res.StatusCode)
		}
	}
}

func TestDashboardPollWithNoEventRefreshes(t *testing.T) {
	h, _ := newServerWithStore(t, false, seedTime)
	res, body := poll(t, h, signIn(t, h), `"stale"`)
	if res.StatusCode != http.StatusNoContent || res.Header.Get("HX-Refresh") != "true" || body != "" {
		t.Errorf("no event: %d %v %q", res.StatusCode, res.Header, body)
	}
}
