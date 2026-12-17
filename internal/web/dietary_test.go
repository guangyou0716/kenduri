package web

import (
	"context"
	"encoding/csv"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/guangyou0716/kenduri/internal/rsvp"
)

func TestDietaryNeedsSignIn(t *testing.T) {
	h := newServer(t, true, seedTime)
	for _, path := range []string{"/dietary", "/dietary.csv"} {
		res, body := do(t, h, getReq(path, nil))
		if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" {
			t.Errorf("%s signed out: %d %q", path, res.StatusCode, res.Header.Get("Location"))
		}
		if strings.Contains(body, "Keluarga") || strings.Contains(body, "household,") {
			t.Errorf("%s signed out leaks data", path)
		}
	}
}

func TestDietaryPage(t *testing.T) {
	h := newServer(t, true, seedTime)
	res, body := hostGet(t, h, "/dietary")
	if res.StatusCode != http.StatusOK || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d cache %q", res.StatusCode, res.Header.Get("Cache-Control"))
	}
	// Seed: Sesi 1 18 pax (2 no beef), Sesi 2 15 (1 vegetarian, 1 seafood),
	// Sesi 3 4 (1 nut allergy, 1 other).
	for _, want := range []string{
		"<h1>Dietary summary</h1>", `<a href="/dietary">Dietary</a>`,
		`<th scope="col">Sesi 1 <span class="muted">11:00–13:00</span></th>`,
		`<tr data-testid="diet-pax"><th scope="row">People coming</th><td>18</td><td>15</td><td>4</td><td><strong>37</strong></td></tr>`,
		`<tr data-testid="diet-vegetarian"><th scope="row">Vegetarian</th><td>0</td><td>1</td><td>0</td><td><strong>1</strong></td></tr>`,
		`<tr data-testid="diet-no_beef"><th scope="row">No beef</th><td>2</td><td>0</td><td>0</td><td><strong>2</strong></td></tr>`,
		`<tr data-testid="diet-no_seafood"><th scope="row">Seafood or shellfish allergy</th><td>0</td><td>1</td><td>0</td><td><strong>1</strong></td></tr>`,
		`<tr data-testid="diet-nut_allergy"><th scope="row">Nut allergy</th><td>0</td><td>0</td><td>1</td><td><strong>1</strong></td></tr>`,
		`<tr data-testid="diet-others"><th scope="row">Households with other needs</th><td>0</td><td>0</td><td>1</td><td><strong>1</strong></td></tr>`,
		"Households with dietary needs or notes (5)", "Other: 1 tidak makan pedas", "“2 kanak-kanak”",
		`href="/dietary.csv" download`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	// By session, then name; the declined note and plain households are left out.
	order := []string{"Keluarga Pak Long Ismail", "Mak Cik Rosnah &amp; family", "Rakan sekolah Hakim", "Tan family (office)", "Jiran Taman Sentosa"}
	last := -1
	for _, name := range order {
		i := strings.Index(body, "<strong>"+name+"</strong>")
		if i <= last {
			t.Errorf("%q missing or out of order", name)
		}
		last = i
	}
	for _, absent := range []string{"Outstation", "Keluarga Tok Wan", "Keluarga Cikgu Salmah"} {
		if strings.Contains(body, absent) {
			t.Errorf("should not list %q", absent)
		}
	}
	// No invite codes on the page.
	if strings.Contains(body, "/i/") {
		t.Error("dietary page shows guest links")
	}
}

func TestDietaryPageLanguagesAndEmpty(t *testing.T) {
	h := newServer(t, true, seedTime)
	c := signIn(t, h)
	for lang, wants := range map[string][]string{
		"ms": {"<h1>Ringkasan pemakanan</h1>", `<th scope="row">Tidak makan daging lembu</th>`, "Lain-lain: 1 tidak makan pedas", "Muat turun untuk katerer (CSV)", ">Pemakanan</a>"},
		"zh": {"<h1>饮食汇总</h1>", `<th scope="row">坚果过敏</th>`, "其他：1 tidak makan pedas", "有饮食需求或备注的家庭（5）", ">饮食</a>"},
	} {
		res, body := do(t, h, getReq("/dietary?lang="+lang, c))
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d", lang, res.StatusCode)
		}
		for _, w := range wants {
			if !strings.Contains(body, w) {
				t.Errorf("%s: missing %q", lang, w)
			}
		}
		for _, en := range []string{"Dietary", "Nut allergy", "People coming", "Other:"} {
			if strings.Contains(body, en) {
				t.Errorf("%s: English left: %q", lang, en)
			}
		}
	}
	// No event yet: the empty page, and the CSV is a 404.
	empty := newServer(t, false, seedTime)
	ec := signIn(t, empty)
	if res, body := do(t, empty, getReq("/dietary", ec)); res.StatusCode != http.StatusOK || !strings.Contains(body, "No event yet") {
		t.Errorf("empty page %d", res.StatusCode)
	}
	if res, _ := do(t, empty, getReq("/dietary.csv", ec)); res.StatusCode != http.StatusNotFound {
		t.Errorf("empty csv %d", res.StatusCode)
	}
}

func TestDietaryCSV(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	// A name, other text and note a spreadsheet would run as formulas.
	do(t, h, formReq("/households", url.Values{"csrf": {token}, "name": {"@SUM(A1)"}, "side": {"groom"}, "max_pax": {"3"}}, c))
	ctx := context.Background()
	e, _ := st.FirstEvent(ctx)
	ss, _ := st.Sessions(ctx, e.ID)
	hs, _ := st.Households(ctx, e.ID)
	var evil rsvp.Household
	for _, x := range hs {
		if strings.HasPrefix(x.Name, "@") {
			evil = x
		}
	}
	r := rsvp.Reply{Attending: true, Pax: 3, SessionID: ss[2].ID, Note: "-1+1",
		Diet: rsvp.Diet{Vegetarian: 3, NutAllergy: 2, Other: "=cmd|' /C calc'!A0"}}
	if _, err := st.SubmitReply(ctx, evil.Code, r, seedTime); err != nil {
		t.Fatal(err)
	}

	res, body := do(t, h, getReq("/dietary.csv", c))
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/csv; charset=utf-8" || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d type %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if cd := res.Header.Get("Content-Disposition"); cd != `attachment; filename="kenduri-dietary-2027-02-01.csv"` {
		t.Errorf("Content-Disposition %q", cd)
	}
	if !strings.HasPrefix(body, "\ufeff") {
		t.Error("missing UTF-8 BOM")
	}
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, "\ufeff"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(recs[0], ",") != "household,side,session,session_time,attending_pax,vegetarian,no_beef,no_seafood,nut_allergy,other_dietary,note" || len(recs) != 7 {
		t.Fatalf("header %v, %d records", recs[0], len(recs))
	}
	want := []string{"'@SUM(A1)", "groom", "Sesi 3", "15:00-17:00", "3", "3", "0", "0", "2", "'=cmd|' /C calc'!A0", "'-1+1"}
	sums := make([]int, 4)
	var found bool
	for _, rec := range recs[1:] {
		if strings.Contains(rec[0], "SUM") {
			found = true
			if strings.Join(rec, "|") != strings.Join(want, "|") {
				t.Errorf("row %q\nwant %q", rec, want)
			}
		}
		for i := range sums {
			n := 0
			for _, ch := range rec[5+i] {
				n = n*10 + int(ch-'0')
			}
			sums[i] += n
		}
	}
	// Columns add up to the page totals (seed + the row above).
	if !found || sums[0] != 1+3 || sums[1] != 2 || sums[2] != 1 || sums[3] != 1+2 {
		t.Errorf("found %v sums %v", found, sums)
	}
}

func TestGuestEntersDiet(t *testing.T) {
	h, st, hs, ss := guestFixture(t, seedTime)
	salmah := hs["Keluarga Cikgu Salmah"] // up to 4, not replied
	path := "/i/" + salmah.Code
	session := strconvFormat(ss[1].ID)
	form := func(kv ...string) url.Values {
		v := url.Values{"attending": {"yes"}, "pax": {"3"}, "session": {session}}
		for i := 0; i+1 < len(kv); i += 2 {
			v.Set(kv[i], kv[i+1])
		}
		return v
	}

	_, body := get(t, h, "GET", path)
	for _, want := range []string{"Dietary needs (optional)", `<label class="diet-row" for="diet-vegetarian"><span>Vegetarian</span>`,
		`id="diet-no_seafood" name="diet_no_seafood" type="number" inputmode="numeric" min="0" max="4" value=""`,
		`id="diet-other" name="diet_other" type="text" maxlength="100" value=""`} {
		if !strings.Contains(body, want) {
			t.Errorf("form missing %q", want)
		}
	}

	res, _ := post(t, h, path, form("diet_vegetarian", "2", "diet_nut_allergy", " 1 ", "diet_no_beef", "", "diet_other", "  1  no\r\nchilli "))
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("submit: %d", res.StatusCode)
	}
	r, ok, err := st.Reply(context.Background(), salmah.ID)
	if err != nil || !ok || r.Diet != (rsvp.Diet{Vegetarian: 2, NutAllergy: 1, Other: "1 no chilli"}) {
		t.Fatalf("stored %+v %v %v", r.Diet, ok, err)
	}
	_, body = get(t, h, "GET", path)
	for _, want := range []string{`name="diet_vegetarian" type="number" inputmode="numeric" min="0" max="4" value="2"`,
		`name="diet_no_beef" type="number" inputmode="numeric" min="0" max="4" value=""`,
		`name="diet_nut_allergy" type="number" inputmode="numeric" min="0" max="4" value="1"`, `value="1 no chilli"`} {
		if !strings.Contains(body, want) {
			t.Errorf("saved form missing %q", want)
		}
	}

	// Refusals keep what was typed and the stored reply.
	for _, tc := range []struct {
		name string
		form url.Values
		msg  string
	}{
		{"more than coming", form("diet_vegetarian", "4"), "Dietary numbers must be between 0 and the number of people coming."},
		{"negative", form("diet_no_beef", "-1"), "Dietary numbers must be between 0"},
		{"not a number", form("diet_no_seafood", "two"), "Dietary numbers must be between 0"},
		{"other too long", form("diet_other", strings.Repeat("x", rsvp.MaxDietOther+1)), "Other dietary needs is too long (100 characters at most)."},
	} {
		res, body := post(t, h, path, tc.form)
		if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, tc.msg) {
			t.Errorf("%s: %d, message missing", tc.name, res.StatusCode)
		}
		if got, _, _ := st.Reply(context.Background(), salmah.ID); got.Diet != r.Diet || got.Pax != 3 {
			t.Errorf("%s: stored reply changed to %+v", tc.name, got)
		}
	}
	res, body = post(t, h, path, form("diet_vegetarian", "9", "diet_other", "halal only"))
	if !strings.Contains(body, `value="9"`) || !strings.Contains(body, `value="halal only"`) {
		t.Errorf("typed values not kept after an error (%d)", res.StatusCode)
	}
	res, body = post(t, h, path, form("lang", "ms", "diet_vegetarian", "9"))
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "Bilangan keperluan pemakanan mesti antara 0") {
		t.Errorf("Malay error missing (%d)", res.StatusCode)
	}

	// Declining ignores (and clears) dietary details.
	res, _ = post(t, h, path, url.Values{"attending": {"no"}, "diet_vegetarian": {"9"}, "diet_other": {"x"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("decline: %d", res.StatusCode)
	}
	if got, _, _ := st.Reply(context.Background(), salmah.ID); got.Attending || !got.Diet.Empty() {
		t.Fatalf("after decline %+v", got)
	}
}
