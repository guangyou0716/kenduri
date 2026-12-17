package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

// householdNamed returns a seeded household by name.
func householdNamed(t *testing.T, st *store.Store, name string) rsvp.Household {
	t.Helper()
	ctx := context.Background()
	e, _ := st.FirstEvent(ctx)
	hs, _ := st.Households(ctx, e.ID)
	for _, h := range hs {
		if h.Name == name {
			return h
		}
	}
	t.Fatalf("seed has no household %q", name)
	return rsvp.Household{}
}

func storedReply(t *testing.T, st *store.Store, id int64) rsvp.Reply {
	t.Helper()
	r, _, err := st.Reply(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestHostEditsDiet(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	hh, before := attendingHousehold(t, st)
	edit := fmt.Sprintf("/households/%d/edit", hh.ID)
	post := fmt.Sprintf("/households/%d/diet", hh.ID)

	res, body := do(t, h, getReq(edit, c))
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `action="`+post+`"`) ||
		!strings.Contains(body, fmt.Sprintf(`max="%d"`, before.Pax)) || !strings.Contains(body, "How many of the "+paxText(before.Pax)+" coming need each?") {
		t.Fatalf("edit page diet form: %d", res.StatusCode)
	}

	form := url.Values{"csrf": {token}, "diet_vegetarian": {fmt.Sprint(before.Pax)}, "diet_no_beef": {""},
		"diet_no_seafood": {" 1 "}, "diet_nut_allergy": {"0"}, "diet_other": {"  1  gluten\r\nfree "}}
	res, _ = do(t, h, formReq(post, form, c))
	loc := res.Header.Get("Location")
	if res.StatusCode != http.StatusSeeOther || loc != edit+"?diet=saved#diet" {
		t.Fatalf("save: %d %q", res.StatusCode, loc)
	}
	got := storedReply(t, st, hh.ID)
	want := rsvp.Diet{Vegetarian: before.Pax, NoSeafood: 1, Other: "1 gluten free"}
	if got.Diet != want || got.Pax != before.Pax || !got.Attending || got.SessionID != before.SessionID ||
		got.Note != before.Note || !got.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("stored %+v, want diet %+v and the rest of the reply unchanged (%+v)", got, want, before)
	}
	loc, _, _ = strings.Cut(loc, "#")
	_, body = do(t, h, getReq(loc, c))
	if !strings.Contains(body, "Dietary needs saved.") || !strings.Contains(body, `value="1 gluten free"`) ||
		!strings.Contains(body, fmt.Sprintf(`id="diet-vegetarian" name="diet_vegetarian" type="number" inputmode="numeric" min="0" max="%d" value="%d"`, before.Pax, before.Pax)) {
		t.Error("saved notice or stored values missing on the edit page")
	}
	// The caterer's page counts it and links back here.
	_, body = do(t, h, getReq("/dietary", c))
	if !strings.Contains(body, `href="`+edit+`#diet"`) {
		t.Error("dietary page has no edit link for the household")
	}

	// Out of bounds, malformed or too long: 422, typed values kept, nothing stored.
	long := strings.Repeat("é", rsvp.MaxDietOther+1)
	for name, f := range map[string]url.Values{
		"above pax":  {"csrf": {token}, "diet_no_beef": {fmt.Sprint(before.Pax + 1)}},
		"below 0":    {"csrf": {token}, "diet_nut_allergy": {"-1"}},
		"not number": {"csrf": {token}, "diet_vegetarian": {"two"}},
		"other long": {"csrf": {token}, "diet_other": {long}},
		"control":    {"csrf": {token}, "diet_other": {"a\x00b"}},
	} {
		res, body := do(t, h, formReq(post, f, c))
		msg := "Dietary numbers must be between 0 and the number of people coming."
		if strings.HasPrefix(name, "other") || name == "control" {
			msg = "Other dietary needs is too long (100 characters at most)."
		}
		if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, msg) || !strings.Contains(body, `aria-describedby="diet-hint diet-error"`) {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
		for k, v := range f {
			if k != "csrf" && k != "diet_other" && !strings.Contains(body, `value="`+v[0]+`"`) {
				t.Errorf("%s: typed %s=%q not kept", name, k, v[0])
			}
		}
		if got := storedReply(t, st, hh.ID); got.Diet != want {
			t.Errorf("%s: refused edit was stored: %+v", name, got.Diet)
		}
	}
	// Exactly 100 characters is fine; empty boxes clear the counts.
	ok100 := strings.Repeat("é", rsvp.MaxDietOther)
	if res, _ := do(t, h, formReq(post, url.Values{"csrf": {token}, "diet_other": {ok100}}, c)); res.StatusCode != http.StatusSeeOther {
		t.Errorf("100 characters: %d", res.StatusCode)
	}
	if got := storedReply(t, st, hh.ID); got.Diet != (rsvp.Diet{Other: ok100}) {
		t.Errorf("after clearing counts: %+v", got.Diet)
	}
}

func TestHostDietNeedsComingReply(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	for _, name := range []string{"Puan Devi & Mr Kumar", "Keluarga Cikgu Salmah"} { // declined, not replied
		hh := householdNamed(t, st, name)
		res, body := do(t, h, getReq(fmt.Sprintf("/households/%d/edit?diet=saved", hh.ID), c))
		if res.StatusCode != http.StatusOK || strings.Contains(body, "/diet\"") || !strings.Contains(body, "Dietary needs can only be set for a household that is coming.") {
			t.Errorf("%s: edit page %d offers the diet form", name, res.StatusCode)
		}
		if strings.Contains(body, "Dietary needs saved.") {
			t.Errorf("%s: stale saved notice shown", name)
		}
		res, body = do(t, h, formReq(fmt.Sprintf("/households/%d/diet", hh.ID), url.Values{"csrf": {token}, "diet_vegetarian": {"1"}}, c))
		if res.StatusCode != http.StatusConflict || !strings.Contains(body, "Not saved: this household is not coming any more.") {
			t.Errorf("%s: post %d", name, res.StatusCode)
		}
		if got := storedReply(t, st, hh.ID); !got.Diet.Empty() {
			t.Errorf("%s: diet stored %+v", name, got.Diet)
		}
	}
	// A guest who declines after the host opened the page: the save is refused.
	hh, _ := attendingHousehold(t, st)
	if _, err := st.SubmitReply(context.Background(), hh.Code, rsvp.Reply{}, seedTime); err != nil {
		t.Fatal(err)
	}
	if res, _ := do(t, h, formReq(fmt.Sprintf("/households/%d/diet", hh.ID), url.Values{"csrf": {token}, "diet_vegetarian": {"1"}}, c)); res.StatusCode != http.StatusConflict {
		t.Errorf("after declining: %d", res.StatusCode)
	}
	for _, p := range []string{"/households/99999/diet", "/households/abc/diet"} {
		if res, _ := do(t, h, formReq(p, url.Values{"csrf": {token}, "diet_vegetarian": {"1"}}, c)); res.StatusCode != http.StatusNotFound {
			t.Errorf("POST %s: %d", p, res.StatusCode)
		}
	}
}

func TestHostDietEditIsProtected(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	hh, before := attendingHousehold(t, st)
	p := fmt.Sprintf("/households/%d/diet", hh.ID)
	form := url.Values{"diet_vegetarian": {"1"}, "diet_other": {"hacked"}}
	withToken := url.Values{"csrf": {token}, "diet_vegetarian": {"1"}, "diet_other": {"hacked"}}
	cross := formReq(p, withToken, c)
	cross.Header.Set("Sec-Fetch-Site", "cross-site")
	bad := url.Values{"csrf": {token + "x"}, "diet_vegetarian": {"1"}}
	for name, req := range map[string]*http.Request{
		"signed out": formReq(p, withToken, nil),
		"no token":   formReq(p, form, c),
		"bad token":  formReq(p, bad, c),
		"cross-site": cross,
	} {
		if res, _ := do(t, h, req); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %d", name, res.StatusCode)
		}
	}
	if got := storedReply(t, st, hh.ID); got.Diet != before.Diet {
		t.Errorf("a refused post changed the diet: %+v", got.Diet)
	}
}

func TestHostDietEditLanguages(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	hh, before := attendingHousehold(t, st)
	_, body := do(t, h, getReq(fmt.Sprintf("/households/%d/edit?lang=ms", hh.ID), c))
	for _, s := range []string{"Keperluan pemakanan", "Simpan keperluan pemakanan", "Berapa orang daripada " + fmt.Sprint(before.Pax) + " orang yang hadir"} {
		if !strings.Contains(body, s) {
			t.Errorf("BM edit page lacks %q", s)
		}
	}
	req := formReq(fmt.Sprintf("/households/%d/diet", hh.ID), url.Values{"csrf": {token}, "diet_no_beef": {"99"}}, c)
	req.Header.Set("Accept-Language", "zh-CN")
	res, body := do(t, h, req)
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "饮食需求人数须在 0 到出席人数之间。") || !strings.Contains(body, "保存饮食需求") {
		t.Errorf("ZH error: %d", res.StatusCode)
	}
	_, body = do(t, h, getReq(fmt.Sprintf("/households/%d/edit?diet=saved&lang=zh", hh.ID), c))
	if !strings.Contains(body, "饮食需求已保存。") {
		t.Error("ZH saved notice missing")
	}
}
