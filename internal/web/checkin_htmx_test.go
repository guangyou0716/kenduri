package web

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// hx marks a request as sent by htmx.
func hx(req *http.Request) *http.Request {
	req.Header.Set("HX-Request", "true")
	return req
}

func varies(res *http.Response, header string) bool {
	for _, v := range res.Header.Values("Vary") {
		for _, f := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(f), header) {
				return true
			}
		}
	}
	return false
}

func TestDoorPageLoadsVendoredHTMX(t *testing.T) {
	h, st, c, _ := hostServer(t, Config{})
	res, body := do(t, h, getReq("/checkin", c))
	if res.StatusCode != 200 || !varies(res, "HX-Request") {
		t.Fatalf("status %d, Vary %q", res.StatusCode, res.Header.Values("Vary"))
	}
	if !strings.Contains(body, `<script src="/static/vendor/htmx-2.0.11.min.js" defer></script>`) {
		t.Error("htmx script tag missing")
	}
	// The strict CSP has no 'unsafe-inline' or 'unsafe-eval': no inline
	// script or style, and htmx is told not to add either.
	if regexp.MustCompile(`<script(\s[^>]*)?>[^<]`).MatchString(body) || strings.Contains(body, "<style") || strings.Contains(body, "style=") {
		t.Error("inline script or style would be blocked by the CSP")
	}
	m := regexp.MustCompile(`<meta name="htmx-config" content='([^']*)'>`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("htmx-config meta missing")
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(html.UnescapeString(m[1])), &cfg); err != nil {
		t.Fatalf("htmx-config is not JSON: %v", err)
	}
	for k, want := range map[string]any{
		"includeIndicatorStyles": false, "allowEval": false, "allowScriptTags": false,
		"selfRequestsOnly": true, "historyCacheSize": float64(0), "historyRestoreAsHxRequest": false,
	} {
		if cfg[k] != want {
			t.Errorf("htmx-config %s = %v, want %v", k, cfg[k], want)
		}
	}
	for _, want := range []string{`id="door-live" aria-live="polite"`, `id="door-matches" aria-live="polite"`, `hx-get="/checkin"`, `hx-post="/checkin/`, `id="ci-`} {
		if !strings.Contains(body, want) {
			t.Errorf("door page lacks %s", want)
		}
	}

	res, js := do(t, h, getReq("/static/vendor/htmx-2.0.11.min.js", nil))
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Type"), "javascript") || !strings.Contains(js, `version:"2.0.11"`) {
		t.Errorf("vendored htmx: %d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if res, _ := do(t, h, getReq("/static/vendor/htmx-LICENSE.txt", nil)); res.StatusCode != 200 {
		t.Errorf("htmx licence: %d", res.StatusCode)
	}
	// Only the door page needs it; the guest page stays script-free.
	if _, guest := do(t, h, getReq("/i/"+firstCode(t, st), nil)); strings.Contains(guest, "<script") || strings.Contains(guest, "htmx") {
		t.Error("guest page loads htmx")
	}
}

func TestDoorSearchFragment(t *testing.T) {
	h, _, c, _ := hostServer(t, Config{})
	res, body := do(t, h, hx(getReq("/checkin?q="+url.QueryEscape(" pak LONG "), c)))
	if res.StatusCode != 200 || !varies(res, "HX-Request") || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d, headers %v", res.StatusCode, res.Header)
	}
	if strings.Contains(body, "<!doctype") || strings.Contains(body, "<h1>") || strings.Contains(body, "door-total") {
		t.Error("htmx search should get only the list, not the page")
	}
	if !strings.HasPrefix(body, `<ul id="door-list"`) || strings.Count(body, `data-testid="door-row"`) != 1 || !strings.Contains(body, "Keluarga Pak Long Ismail") {
		t.Errorf("fragment list wrong:\n%s", body)
	}
	if !strings.Contains(body, `<div id="door-matches" hx-swap-oob="innerHTML"><p class="meta" data-testid="matches">Showing 1 of 12 households for “pak LONG”`) {
		t.Error("match count is not swapped out of band")
	}
	// The language links keep the search that is now on screen.
	if !strings.Contains(body, `<nav id="langs" class="langs" aria-label="Language" hx-swap-oob="true">`) || !strings.Contains(body, `href="/checkin?lang=ms&amp;q=&#43;pak&#43;LONG&#43;"`) {
		t.Error("language links not updated with the search")
	}
	// The forms in the fragment still carry the CSRF token and the query.
	if !strings.Contains(body, `name="csrf" value="`) || !strings.Contains(body, `name="q" value="pak LONG"`) {
		t.Error("fragment forms lack csrf or q")
	}

	_, none := do(t, h, hx(getReq("/checkin?q=zzzz", c)))
	if !strings.Contains(none, "No household matches “zzzz”") || !strings.Contains(none, "Showing 0 of 12 households") {
		t.Error("no-match fragment wrong")
	}
	_, all := do(t, h, hx(getReq("/checkin?q=", c)))
	if strings.Count(all, `data-testid="door-row"`) != 12 || strings.Contains(all, `data-testid="matches"`) {
		t.Error("empty search should list everyone without a match line")
	}

	// Without htmx, or when htmx restores history, it is the whole page.
	for name, req := range map[string]*http.Request{
		"plain":           getReq("/checkin?q=pak", c),
		"history restore": hx(getReq("/checkin?q=pak", c)),
	} {
		if name == "history restore" {
			req.Header.Set("HX-History-Restore-Request", "true")
		}
		res, body := do(t, h, req)
		if res.StatusCode != 200 || !strings.HasPrefix(body, "<!doctype html>") || !varies(res, "HX-Request") {
			t.Errorf("%s: want the full page, got %d", name, res.StatusCode)
		}
	}
}

func TestCheckInFragment(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	hh, reply := attendingHousehold(t, st)
	path := fmt.Sprintf("/checkin/%d", hh.ID)
	row := fmt.Sprintf(`<li id="c%d"`, hh.ID)

	res, body := do(t, h, hx(formReq(path, url.Values{"csrf": {token}, "arrived": {fmt.Sprint(reply.Pax)}, "q": {"  pak  "}}, c)))
	if res.StatusCode != 200 || res.Header.Get("Location") != "" || !varies(res, "HX-Request") {
		t.Fatalf("htmx check in: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	if got := arrivals(t, st)[hh.ID]; got != reply.Pax {
		t.Fatalf("stored %d, want %d", got, reply.Pax)
	}
	if !strings.HasPrefix(body, row) || strings.Count(body, `data-testid="door-row"`) != 1 || strings.Contains(body, "<!doctype") {
		t.Fatalf("want just the row first:\n%s", body)
	}
	notice := "Checked in " + html.EscapeString(hh.Name) + ": " + paxText(reply.Pax) + "."
	// Visible in the row (no role: inserted live regions are unreliable)...
	if !strings.Contains(body, `<p class="notice ok" data-testid="notice">`+notice+`</p>`) {
		t.Error("row notice missing")
	}
	// ...and announced by the existing polite region with the new totals.
	total := fmt.Sprintf("<strong>%d of %d expected people have arrived</strong> · 1 of 8 coming households", reply.Pax, attendingPax(t, st))
	live := `<div id="door-live" hx-swap-oob="innerHTML"><p class="door-total" data-testid="door-total">` + total + "</p>\n" + `<p class="visually-hidden">` + notice + `</p></div>`
	if !strings.Contains(body, live) {
		t.Errorf("totals not swapped out of band; want %s", live)
	}
	if !strings.Contains(body, `<section id="door-sessions" aria-labelledby="by-session" hx-swap-oob="true">`) {
		t.Error("per-session table not swapped out of band")
	}
	if !strings.Contains(body, `name="q" value="pak"`) || !strings.Contains(body, fmt.Sprintf(`id="undo-%d"`, hh.ID)) || strings.Contains(body, "autofocus") {
		t.Error("row lacks the kept query or the undo button, or moves focus")
	}

	// Undo removes the focused button, so focus goes to "check in".
	res, body = do(t, h, hx(formReq(path, url.Values{"csrf": {token}, "action": {"undo"}, "q": {"pak"}}, c)))
	if res.StatusCode != 200 || !strings.HasPrefix(body, row) {
		t.Fatalf("htmx undo: %d", res.StatusCode)
	}
	if _, ok := arrivals(t, st)[hh.ID]; ok {
		t.Fatal("undo left a check-in")
	}
	if !strings.Contains(body, fmt.Sprintf(`id="ci-%d" autofocus>Check in`, hh.ID)) || strings.Contains(body, `id="undo-`) {
		t.Error("after undo the check-in button should take focus")
	}
	if !strings.Contains(body, "Undid the check-in for "+html.EscapeString(hh.Name)+".") || !strings.Contains(body, "<strong>0 of ") {
		t.Error("undo notice or totals missing")
	}

	// A household the posted search no longer matches is still answered.
	res, body = do(t, h, hx(formReq(path, url.Values{"csrf": {token}, "arrived": {"1"}, "q": {"zzzz"}}, c)))
	if res.StatusCode != 200 || !strings.HasPrefix(body, row) || !strings.Contains(body, `name="q" value="zzzz"`) {
		t.Errorf("row outside the search: %d", res.StatusCode)
	}

	// The no-JS answer is unchanged: POST-redirect-GET.
	res, _ = do(t, h, formReq(path, url.Values{"csrf": {token}, "arrived": {"2"}}, c))
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != fmt.Sprintf("/checkin?done=%d#c%d", hh.ID, hh.ID) || !varies(res, "HX-Request") {
		t.Errorf("plain post: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
}

func TestCheckInFragmentRefusals(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	hh, _ := attendingHousehold(t, st)
	path := fmt.Sprintf("/checkin/%d", hh.ID)

	// Out of range: 422 with the row and its error (htmx is configured to
	// swap 422), totals untouched.
	res, body := do(t, h, hx(formReq(path, url.Values{"csrf": {token}, "arrived": {fmt.Sprint(hh.MaxPax + 1)}, "q": {"pak"}}, c)))
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.HasPrefix(body, fmt.Sprintf(`<li id="c%d"`, hh.ID)) {
		t.Fatalf("htmx out of range: %d\n%s", res.StatusCode, body)
	}
	msg := fmt.Sprintf("Type a number from 0 to %d for %s", hh.MaxPax, html.EscapeString(hh.Name))
	if !strings.Contains(body, msg) || !strings.Contains(body, `role="alert"`) || !strings.Contains(body, fmt.Sprintf(`aria-describedby="err-%d" aria-invalid="true"`, hh.ID)) {
		t.Error("row error, alert role or field link missing")
	}
	if strings.Contains(body, "door-live") || strings.Contains(body, "door-sessions") || strings.Contains(body, `data-testid="notice"`) {
		t.Error("a refused count should not resend totals or a notice")
	}

	// CSRF and sign-in are still enforced; htmx is told to reload or go to
	// the sign-in page instead of swapping an error into the list.
	good := func() url.Values { return url.Values{"csrf": {token}, "arrived": {"1"}} }
	noToken := good()
	noToken.Del("csrf")
	badToken := good()
	badToken.Set("csrf", token+"x")
	cross := hx(formReq(path, good(), c))
	cross.Header.Set("Sec-Fetch-Site", "cross-site")
	for name, req := range map[string]*http.Request{
		"no token":   hx(formReq(path, noToken, c)),
		"bad token":  hx(formReq(path, badToken, c)),
		"signed out": hx(formReq(path, good(), nil)),
		"cross-site": cross,
	} {
		res, _ := do(t, h, req)
		if res.StatusCode != http.StatusForbidden || res.Header.Get("HX-Refresh") != "true" || !varies(res, "HX-Request") {
			t.Errorf("%s: %d HX-Refresh=%q", name, res.StatusCode, res.Header.Get("HX-Refresh"))
		}
	}
	if res, _ := do(t, h, formReq(path, badToken, c)); res.StatusCode != http.StatusForbidden || res.Header.Get("HX-Refresh") != "" {
		t.Errorf("plain bad token: %d, HX-Refresh %q", res.StatusCode, res.Header.Get("HX-Refresh"))
	}
	if len(arrivals(t, st)) != 0 {
		t.Fatal("a refused post was stored")
	}

	// A household that is gone: 404 and a reload.
	for _, p := range []string{"/checkin/99999", "/checkin/abc"} {
		res, _ := do(t, h, hx(formReq(p, good(), c)))
		if res.StatusCode != http.StatusNotFound || res.Header.Get("HX-Refresh") != "true" {
			t.Errorf("%s: %d HX-Refresh=%q", p, res.StatusCode, res.Header.Get("HX-Refresh"))
		}
	}

	// Signed out search: no redirect for htmx to follow, a full-page move.
	res, body = do(t, h, hx(getReq("/checkin?q=pak", nil)))
	if res.StatusCode != http.StatusNoContent || res.Header.Get("HX-Redirect") != "/login" || body != "" || !varies(res, "HX-Request") {
		t.Errorf("signed-out htmx search: %d %q", res.StatusCode, res.Header.Get("HX-Redirect"))
	}
	if res, _ := do(t, h, getReq("/checkin?q=pak", nil)); res.StatusCode != http.StatusSeeOther || res.Header.Get("HX-Redirect") != "" {
		t.Errorf("signed-out plain search: %d", res.StatusCode)
	}
}

func TestDoorFragmentsInMalay(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	hh, _ := attendingHousehold(t, st)
	req := hx(formReq(fmt.Sprintf("/checkin/%d", hh.ID), url.Values{"csrf": {token}, "arrived": {"1"}}, c))
	req.AddCookie(&http.Cookie{Name: langCookie, Value: "ms"})
	res, body := do(t, h, req)
	if res.StatusCode != 200 || !strings.Contains(body, html.EscapeString(hh.Name)+" telah daftar masuk") || !strings.Contains(body, "Kemas kini") {
		t.Errorf("Malay fragment: %d\n%s", res.StatusCode, body)
	}
	req = hx(getReq("/checkin?q=pak", c))
	req.AddCookie(&http.Cookie{Name: langCookie, Value: "zh"})
	if _, body := do(t, h, req); !strings.Contains(body, "显示全部") {
		t.Error("Chinese search fragment")
	}
}
