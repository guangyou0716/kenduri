package web

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

func arrivals(t *testing.T, st *store.Store) map[int64]int {
	t.Helper()
	e, err := st.FirstEvent(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m, err := st.Arrivals(context.Background(), e.ID)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func attendingPax(t *testing.T, st *store.Store) int {
	t.Helper()
	e, _ := st.FirstEvent(context.Background())
	sum, err := st.Summary(context.Background(), e.ID)
	if err != nil {
		t.Fatal(err)
	}
	return sum.AttendingPax
}

func TestDoorPage(t *testing.T) {
	h, st, c, _ := hostServer(t, Config{})
	if res, _ := do(t, h, getReq("/checkin", nil)); res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" {
		t.Fatalf("signed out: %d", res.StatusCode)
	}
	res, body := do(t, h, getReq("/checkin", c))
	if res.StatusCode != 200 || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d", res.StatusCode)
	}
	if n := strings.Count(body, `data-testid="door-row"`); n != 12 {
		t.Errorf("%d rows, want all 12", n)
	}
	want := fmt.Sprintf("<strong>0 of %d expected people have arrived</strong> · 0 of 8 coming households", attendingPax(t, st))
	if !strings.Contains(body, want) {
		t.Errorf("total missing: %s", want)
	}
	if n := strings.Count(body, `data-testid="door-session"`); n != 3 {
		t.Errorf("%d session lines, want 3 (no walk-in line yet)", n)
	}
	if !strings.Contains(body, `<a href="/checkin">Door</a>`) || !strings.Contains(body, "Aina&#39;s university friends") {
		t.Error("nav link or escaped name missing")
	}
	if strings.Contains(body, "style=") {
		t.Error("inline style would be blocked by the CSP")
	}
	// Invite codes are secrets; the door page does not print them.
	if code := firstCode(t, st); strings.Contains(body, code) {
		t.Error("door page shows an invite code")
	}
}

func TestDoorSearch(t *testing.T) {
	h, st, c, _ := hostServer(t, Config{})
	_, body := do(t, h, getReq("/checkin?q="+url.QueryEscape("  pak LONG "), c))
	if n := strings.Count(body, `data-testid="door-row"`); n != 1 || !strings.Contains(body, "Keluarga Pak Long Ismail") {
		t.Errorf("name search: %d rows", n)
	}
	if !strings.Contains(body, "Showing 1 of 12 households for “pak LONG”") || !strings.Contains(body, `value="pak LONG"`) {
		t.Error("search summary or kept query missing")
	}
	code := firstCode(t, st)
	hh, _ := st.HouseholdByCode(context.Background(), code)
	_, body = do(t, h, getReq("/checkin?q="+url.QueryEscape(strings.ToLower(code[:3]+"-"+code[3:6])), c))
	if !strings.Contains(body, `id="c`+fmt.Sprint(hh.ID)+`"`) {
		t.Errorf("code search did not find %s", hh.Name)
	}
	_, body = do(t, h, getReq("/checkin?q=%3Cscript%3E", c))
	if strings.Count(body, `data-testid="door-row"`) != 0 || !strings.Contains(body, "No household matches “&lt;script&gt;”") {
		t.Error("no-match message missing or query not escaped")
	}
	if res, _ := do(t, h, getReq("/checkin?q="+strings.Repeat("a", 5000), c)); res.StatusCode != 200 {
		t.Errorf("long query: %d", res.StatusCode)
	}
}

func TestCheckInAndUndo(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	hh, reply := attendingHousehold(t, st)
	path := fmt.Sprintf("/checkin/%d", hh.ID)

	res, _ := do(t, h, formReq(path, url.Values{"csrf": {token}, "arrived": {fmt.Sprint(reply.Pax)}, "q": {"  pak  "}}, c))
	wantLoc := fmt.Sprintf("/checkin?done=%d&q=pak#c%d", hh.ID, hh.ID)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != wantLoc {
		t.Fatalf("check in: %d %q, want %q", res.StatusCode, res.Header.Get("Location"), wantLoc)
	}
	if got := arrivals(t, st)[hh.ID]; got != reply.Pax {
		t.Fatalf("stored %d, want %d", got, reply.Pax)
	}
	_, body := do(t, h, getReq(fmt.Sprintf("/checkin?done=%d", hh.ID), c))
	if !strings.Contains(body, "Checked in "+html.EscapeString(hh.Name)+": "+paxText(reply.Pax)+".") {
		t.Error("notice missing")
	}
	// The redirect scrolls to the row, so the notice sits in that row...
	if i, j := strings.Index(body, fmt.Sprintf(`id="c%d"`, hh.ID)), strings.Index(body, `data-testid="notice"`); i < 0 || j < i {
		t.Error("notice should be inside the saved household's row")
	}
	// ...or at the top when the search hides that row.
	_, hidden := do(t, h, getReq(fmt.Sprintf("/checkin?done=%d&q=zzzz", hh.ID), c))
	if i := strings.Index(hidden, `data-testid="notice"`); i < 0 || i > strings.Index(hidden, `id="by-session"`) {
		t.Error("notice for a hidden row should be at the top")
	}
	want := fmt.Sprintf("<strong>%d of %d expected people have arrived</strong> · 1 of 8 coming households", reply.Pax, attendingPax(t, st))
	if !strings.Contains(body, want) || !strings.Contains(body, "Undo check-in") || !strings.Contains(body, ">Update<") {
		t.Errorf("after check-in page wrong; want %s", want)
	}

	// One more than replied (within the invitation limit) is allowed and flagged.
	hh.MaxPax = reply.Pax + 1
	if err := st.UpdateHousehold(context.Background(), hh); err != nil {
		t.Fatal(err)
	}
	if res, _ := do(t, h, formReq(path, url.Values{"csrf": {token}, "arrived": {fmt.Sprint(reply.Pax + 1)}}, c)); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("one extra: %d", res.StatusCode)
	}
	_, body = do(t, h, getReq("/checkin", c))
	if !strings.Contains(body, "(1 more than replied)") {
		t.Error("over-reply warning missing")
	}

	// Undo ignores any typed number.
	res, _ = do(t, h, formReq(path, url.Values{"csrf": {token}, "action": {"undo"}, "arrived": {"3"}}, c))
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("undo: %d", res.StatusCode)
	}
	if _, ok := arrivals(t, st)[hh.ID]; ok {
		t.Fatal("undo left a check-in")
	}
	_, body = do(t, h, getReq(fmt.Sprintf("/checkin?done=%d", hh.ID), c))
	if !strings.Contains(body, "Undid the check-in for "+html.EscapeString(hh.Name)+".") {
		t.Error("undo notice missing")
	}
}

// notRepliedHousehold returns a seeded household with no reply and room for 2+.
func notRepliedHousehold(t *testing.T, st *store.Store) rsvp.Household {
	t.Helper()
	e, _ := st.FirstEvent(context.Background())
	hs, _ := st.Households(context.Background(), e.ID)
	rs, _ := st.Replies(context.Background(), e.ID)
	replied := map[int64]bool{}
	for _, r := range rs {
		replied[r.HouseholdID] = true
	}
	for _, x := range hs {
		if !replied[x.ID] && x.MaxPax >= 2 {
			return x
		}
	}
	t.Fatal("seed has no unreplied household")
	return rsvp.Household{}
}

func TestWalkInWithoutBooking(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	walkIn := notRepliedHousehold(t, st)
	res, _ := do(t, h, formReq(fmt.Sprintf("/checkin/%d", walkIn.ID), url.Values{"csrf": {token}, "arrived": {"2"}}, c))
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("walk-in: %d", res.StatusCode)
	}
	_, body := do(t, h, getReq("/checkin", c))
	if n := strings.Count(body, `data-testid="door-session"`); n != 4 || !strings.Contains(body, "No booking") {
		t.Errorf("walk-in line missing (%d lines)", n)
	}
}

func TestCheckInRefusals(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	hh, _ := attendingHousehold(t, st)
	path := fmt.Sprintf("/checkin/%d", hh.ID)
	for _, n := range []string{"", "abc", "-1", fmt.Sprint(hh.MaxPax + 1), "1.5", "99999999999999999999"} {
		res, body := do(t, h, formReq(path, url.Values{"csrf": {token}, "arrived": {n}, "q": {"pak"}}, c))
		if res.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%q: %d", n, res.StatusCode)
			continue
		}
		msg := fmt.Sprintf("Type a number from 0 to %d for %s", hh.MaxPax, html.EscapeString(hh.Name))
		if !strings.Contains(body, msg) || !strings.Contains(body, fmt.Sprintf(`aria-describedby="err-%d"`, hh.ID)) || !strings.Contains(body, `value="pak"`) {
			t.Errorf("%q: error message, link to field or kept query missing", n)
		}
	}
	if len(arrivals(t, st)) != 0 {
		t.Fatal("a refused count was stored")
	}
	for _, p := range []string{"/checkin/99999", "/checkin/abc"} {
		if res, _ := do(t, h, formReq(p, url.Values{"csrf": {token}, "arrived": {"1"}}, c)); res.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", p, res.StatusCode)
		}
	}

	good := func() url.Values { return url.Values{"csrf": {token}, "arrived": {"1"}} }
	noToken := good()
	noToken.Del("csrf")
	badToken := good()
	badToken.Set("csrf", token+"x")
	cross := formReq(path, good(), c)
	cross.Header.Set("Sec-Fetch-Site", "cross-site")
	for name, req := range map[string]*http.Request{
		"signed out": formReq(path, good(), nil),
		"no token":   formReq(path, noToken, c),
		"bad token":  formReq(path, badToken, c),
		"cross-site": cross,
	} {
		if res, _ := do(t, h, req); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
	}
	if res, _ := do(t, h, getReq(path, c)); res.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET on the post route: %d", res.StatusCode)
	}
	if len(arrivals(t, st)) != 0 {
		t.Fatal("a refused post was stored")
	}
}

func TestEditRefusesLimitBelowArrived(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	hh := notRepliedHousehold(t, st)
	if _, err := st.SetArrived(context.Background(), hh.EventID, hh.ID, hh.MaxPax, seedTime); err != nil {
		t.Fatal(err)
	}
	res, body := do(t, h, formReq(fmt.Sprintf("/households/%d", hh.ID), url.Values{
		"csrf": {token}, "name": {hh.Name}, "side": {string(hh.Side)}, "max_pax": {fmt.Sprint(hh.MaxPax - 1)},
	}, c))
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, paxText(hh.MaxPax)+" already checked in at the door") {
		t.Errorf("edit below arrived: %d", res.StatusCode)
	}
}
