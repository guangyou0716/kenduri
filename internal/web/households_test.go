package web

import (
	"context"
	"encoding/csv"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/seed"
	"github.com/guangyou0716/kenduri/internal/store"
)

func hostServer(t *testing.T, cfg Config) (http.Handler, *store.Store, *http.Cookie, string) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := seed.Load(context.Background(), st, seedTime); err != nil {
		t.Fatal(err)
	}
	cfg.HostPassword = testPassword
	h, err := New(st, func() time.Time { return seedTime }, slog.New(slog.NewTextHandler(io.Discard, nil)), cfg)
	if err != nil {
		t.Fatal(err)
	}
	c := signIn(t, h)
	_, body := do(t, h, getReq("/households", c))
	return h, st, c, csrfOf(t, body)
}

func householdCount(t *testing.T, st *store.Store) int {
	t.Helper()
	e, err := st.FirstEvent(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	hs, err := st.Households(context.Background(), e.ID)
	if err != nil {
		t.Fatal(err)
	}
	return len(hs)
}

func TestHouseholdsPage(t *testing.T) {
	h, st, c, _ := hostServer(t, Config{})
	if res, _ := do(t, h, getReq("/households", nil)); res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" {
		t.Fatalf("signed out: %d", res.StatusCode)
	}
	res, body := do(t, h, getReq("/households", c))
	if res.StatusCode != 200 || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d", res.StatusCode)
	}
	if n := strings.Count(body, `data-testid="guest"`); n != 12 {
		t.Errorf("%d guest rows, want 12", n)
	}
	if !strings.Contains(body, "8 coming · 1 not coming · 3 not replied") {
		t.Error("counts missing")
	}
	hs, _ := st.HouseholdByCode(context.Background(), firstCode(t, st))
	link := "http://example.com/i/" + hs.Code
	if !strings.Contains(body, `href="`+link+`"`) {
		t.Errorf("guest link %s missing", link)
	}
	wa := "https://wa.me/?text=Salam%20%26%20hi%20" + strings.ReplaceAll(url.QueryEscape(hs.Name), "+", "%20") + "%21%20You%20are%20invited%20to%20"
	if !strings.Contains(body, wa) || !strings.Contains(body, "%20MYT%3A%20"+url.QueryEscape(link)) {
		t.Errorf("WhatsApp link missing: %s", wa)
	}
	if !strings.Contains(body, "Aina&#39;s university friends") {
		t.Error("names should be escaped")
	}
	if strings.Contains(body, "style=") {
		t.Error("inline style would be blocked by the CSP")
	}
}

func firstCode(t *testing.T, st *store.Store) string {
	t.Helper()
	e, _ := st.FirstEvent(context.Background())
	hs, err := st.Households(context.Background(), e.ID)
	if err != nil || len(hs) == 0 {
		t.Fatal("no households")
	}
	return hs[0].Code
}

func TestHouseholdsBaseURL(t *testing.T) {
	h, st, c, _ := hostServer(t, Config{BaseURL: "https://kenduri.example.my/"})
	_, body := do(t, h, getReq("/households", c))
	if !strings.Contains(body, `href="https://kenduri.example.my/i/`+firstCode(t, st)+`"`) {
		t.Error("base URL not used")
	}
}

func TestAddHousehold(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	before := householdCount(t, st)
	res, _ := do(t, h, formReq("/households", url.Values{"csrf": {token}, "name": {"  Keluarga   Pak Abu "}, "side": {"groom"}, "max_pax": {"5"}}, c))
	loc := res.Header.Get("Location")
	if res.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, "/households?added=") {
		t.Fatalf("add: %d %q", res.StatusCode, loc)
	}
	if householdCount(t, st) != before+1 {
		t.Fatal("household not stored")
	}
	// Browsers do not send the #fragment.
	loc, _, _ = strings.Cut(loc, "#")
	_, body := do(t, h, getReq(loc, c))
	if !strings.Contains(body, "Added Keluarga Pak Abu. Send them") || !strings.Contains(body, "8 coming · 1 not coming · 4 not replied") {
		t.Errorf("added notice or counts missing")
	}

	for name, form := range map[string]url.Values{
		"empty name":   {"name": {"  "}, "side": {"bride"}, "max_pax": {"2"}},
		"bad side":     {"name": {"X"}, "side": {"cousins"}, "max_pax": {"2"}},
		"not a number": {"name": {"Keluarga <Ali>"}, "side": {"bride"}, "max_pax": {"abc"}},
		"too many":     {"name": {"X"}, "side": {"bride"}, "max_pax": {"31"}},
	} {
		form.Set("csrf", token)
		res, body := do(t, h, formReq("/households", form, c))
		if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, `role="alert"`) {
			t.Errorf("%s: status %d", name, res.StatusCode)
		}
		if name == "not a number" && (!strings.Contains(body, `value="Keluarga &lt;Ali&gt;"`) || !strings.Contains(body, `value="abc"`)) {
			t.Error("input not kept (escaped)")
		}
	}
	if householdCount(t, st) != before+1 {
		t.Error("an invalid form was stored")
	}
}

func TestAddHouseholdNeedsSessionAndToken(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	before := householdCount(t, st)
	good := func() url.Values {
		return url.Values{"csrf": {token}, "name": {"X"}, "side": {"bride"}, "max_pax": {"2"}}
	}
	noToken := good()
	noToken.Del("csrf")
	cross := formReq("/households", good(), c)
	cross.Header.Set("Sec-Fetch-Site", "cross-site")
	for name, req := range map[string]*http.Request{
		"signed out": formReq("/households", good(), nil),
		"no token":   formReq("/households", noToken, c),
		"cross-site": cross,
	} {
		if res, _ := do(t, h, req); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
	}
	if householdCount(t, st) != before {
		t.Error("a refused post was stored")
	}
}

func TestHouseholdsCSV(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	if res, _ := do(t, h, getReq("/households.csv", nil)); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("signed out: %d", res.StatusCode)
	}
	// A name and a note that a spreadsheet would run as formulas.
	do(t, h, formReq("/households", url.Values{"csrf": {token}, "name": {"=HYPERLINK(1)"}, "side": {"bride"}, "max_pax": {"2"}}, c))
	e, _ := st.FirstEvent(context.Background())
	ss, _ := st.Sessions(context.Background(), e.ID)
	hs, _ := st.Households(context.Background(), e.ID)
	var evil rsvp.Household
	for _, x := range hs {
		if strings.HasPrefix(x.Name, "=") {
			evil = x
		}
	}
	if _, err := st.SubmitReply(context.Background(), evil.Code, rsvp.Reply{Attending: true, Pax: 2, SessionID: ss[2].ID, Note: "+60 12-345 6789 call me"}, seedTime); err != nil {
		t.Fatal(err)
	}

	// A table label a spreadsheet would run as a formula too.
	if err := st.SetTable(context.Background(), evil.ID, "-T9"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetTable(context.Background(), householdNamed(t, st, "Keluarga Tok Wan").ID, "T5"); err != nil {
		t.Fatal(err)
	}

	res, body := do(t, h, getReq("/households.csv", c))
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/csv; charset=utf-8" {
		t.Fatalf("status %d type %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if cd := res.Header.Get("Content-Disposition"); cd != `attachment; filename="kenduri-guests-2027-02-01.csv"` {
		t.Errorf("Content-Disposition %q", cd)
	}
	if !strings.HasPrefix(body, "\ufeff") {
		t.Error("missing UTF-8 BOM")
	}
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, "\ufeff"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(recs[0], ",") != "household,side,invited_pax,status,attending_pax,session,session_time,table,note,replied_at_myt" || len(recs) != 14 {
		t.Fatalf("header %v, %d records", recs[0], len(recs))
	}
	var found bool
	statuses := map[string]int{}
	for _, r := range recs[1:] {
		statuses[r[3]]++
		if r[0] == "Keluarga Tok Wan" && r[7] != "T5" {
			t.Errorf("Tok Wan table column %q", r[7])
		}
		if strings.Contains(r[0], "HYPERLINK") {
			found = true
			want := []string{"'=HYPERLINK(1)", "bride", "2", "attending", "2", "Sesi 3", "15:00-17:00", "'-T9", "'+60 12-345 6789 call me", "2027-02-01 10:00"}
			if strings.Join(r, "|") != strings.Join(want, "|") {
				t.Errorf("row %q\nwant %q", r, want)
			}
		}
	}
	if !found || statuses["attending"] != 9 || statuses["declined"] != 1 || statuses["not replied"] != 3 {
		t.Errorf("found %v statuses %v", found, statuses)
	}
}

func TestCSVCell(t *testing.T) {
	for in, want := range map[string]string{"": "", "Ali": "Ali", "=1+1": "'=1+1", "+6012": "'+6012", "-2": "'-2", "@SUM": "'@SUM", "\tx": "'\tx", "a=b": "a=b"} {
		if got := csvCell(in); got != want {
			t.Errorf("csvCell(%q) = %q, want %q", in, got, want)
		}
	}
}
