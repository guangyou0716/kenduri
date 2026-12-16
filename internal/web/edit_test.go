package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

// attendingHousehold returns a seeded household with a "coming" reply.
func attendingHousehold(t *testing.T, st *store.Store) (rsvp.Household, rsvp.Reply) {
	t.Helper()
	ctx := context.Background()
	e, _ := st.FirstEvent(ctx)
	hs, _ := st.Households(ctx, e.ID)
	rs, _ := st.Replies(ctx, e.ID)
	for _, r := range rs {
		if !r.Attending || r.Pax < 2 {
			continue
		}
		for _, h := range hs {
			if h.ID == r.HouseholdID {
				return h, r
			}
		}
	}
	t.Fatal("seed has no household coming with 2+ people")
	return rsvp.Household{}, rsvp.Reply{}
}

func TestEditHousehold(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	hh, reply := attendingHousehold(t, st)
	path := fmt.Sprintf("/households/%d", hh.ID)

	res, body := do(t, h, getReq(path+"/edit", c))
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "coming, "+paxText(reply.Pax)) {
		t.Fatalf("edit page: %d", res.StatusCode)
	}

	res, _ = do(t, h, formReq(path, url.Values{"csrf": {token}, "name": {" Keluarga  Baru "}, "side": {"groom"}, "max_pax": {fmt.Sprint(reply.Pax)}}, c))
	loc := res.Header.Get("Location")
	if res.StatusCode != http.StatusSeeOther || loc != fmt.Sprintf("/households?updated=%d#h%d", hh.ID, hh.ID) {
		t.Fatalf("save: %d %q", res.StatusCode, loc)
	}
	got, err := st.HouseholdByCode(context.Background(), hh.Code)
	if err != nil || got.Name != "Keluarga Baru" || got.Side != rsvp.SideGroom || got.MaxPax != reply.Pax {
		t.Errorf("stored %+v err %v (same invite code must still find it)", got, err)
	}
	loc, _, _ = strings.Cut(loc, "#")
	if _, body := do(t, h, getReq(loc, c)); !strings.Contains(body, "Saved changes to Keluarga Baru.") {
		t.Error("saved notice missing")
	}

	res, body = do(t, h, formReq(path, url.Values{"csrf": {token}, "name": {"Keluarga <Baru>"}, "side": {"groom"}, "max_pax": {fmt.Sprint(reply.Pax - 1)}}, c))
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, fmt.Sprintf("Keep the limit at %d or more", reply.Pax)) ||
		!strings.Contains(body, "value=\"Keluarga &lt;Baru&gt;\"") {
		t.Errorf("limit below reply: %d", res.StatusCode)
	}
	if got, _ := st.HouseholdByCode(context.Background(), hh.Code); got.MaxPax != reply.Pax || got.Name != "Keluarga Baru" {
		t.Errorf("refused edit was stored: %+v", got)
	}

	res, body = do(t, h, formReq(path, url.Values{"csrf": {token}, "name": {""}, "side": {"bride"}, "max_pax": {"2"}}, c))
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "Please type a name") {
		t.Errorf("empty name: %d", res.StatusCode)
	}

	for _, p := range []string{"/households/99999/edit", "/households/abc/edit"} {
		if res, _ := do(t, h, getReq(p, c)); res.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s: %d", p, res.StatusCode)
		}
	}
	if res, _ := do(t, h, formReq("/households/99999", url.Values{"csrf": {token}, "name": {"X"}, "side": {"bride"}, "max_pax": {"2"}}, c)); res.StatusCode != http.StatusNotFound {
		t.Errorf("POST unknown: %d", res.StatusCode)
	}
}

func TestRemoveHousehold(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	hh, _ := attendingHousehold(t, st)
	before := householdCount(t, st)
	path := fmt.Sprintf("/households/%d/remove", hh.ID)

	res, body := do(t, h, formReq(path, url.Values{"csrf": {token}}, c))
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "Tick the box") || householdCount(t, st) != before {
		t.Fatalf("remove without confirm: %d", res.StatusCode)
	}

	res, _ = do(t, h, formReq(path, url.Values{"csrf": {token}, "confirm": {"yes"}}, c))
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/households?removed=1" {
		t.Fatalf("remove: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	if householdCount(t, st) != before-1 {
		t.Error("not removed")
	}
	if _, err := st.HouseholdByCode(context.Background(), hh.Code); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("still found: %v", err)
	}
	if res, _ := do(t, h, getReq("/i/"+hh.Code, nil)); res.StatusCode != http.StatusNotFound {
		t.Errorf("guest link after remove: %d", res.StatusCode)
	}
	if _, body := do(t, h, getReq("/households?removed=1", c)); !strings.Contains(body, "Invitation removed.") {
		t.Error("removed notice missing")
	}
	if res, _ := do(t, h, formReq(path, url.Values{"csrf": {token}, "confirm": {"yes"}}, c)); res.StatusCode != http.StatusNotFound {
		t.Errorf("second remove: %d", res.StatusCode)
	}
}

func TestEditAndRemoveNeedSessionAndToken(t *testing.T) {
	h, st, c, token := hostServer(t, Config{})
	hh, _ := attendingHousehold(t, st)
	before := householdCount(t, st)
	edit := fmt.Sprintf("/households/%d", hh.ID)
	if res, _ := do(t, h, getReq(edit+"/edit", nil)); res.StatusCode != http.StatusSeeOther {
		t.Errorf("edit page signed out: %d", res.StatusCode)
	}
	for _, p := range []string{edit, edit + "/remove"} {
		form := url.Values{"name": {"Hacked"}, "side": {"bride"}, "max_pax": {"9"}, "confirm": {"yes"}}
		cross := formReq(p, url.Values{"csrf": {token}, "name": {"Hacked"}, "side": {"bride"}, "max_pax": {"9"}, "confirm": {"yes"}}, c)
		cross.Header.Set("Sec-Fetch-Site", "cross-site")
		for name, req := range map[string]*http.Request{
			"signed out": formReq(p, url.Values{"csrf": {token}, "name": {"Hacked"}, "side": {"bride"}, "max_pax": {"9"}, "confirm": {"yes"}}, nil),
			"no token":   formReq(p, form, c),
			"cross-site": cross,
		} {
			if res, _ := do(t, h, req); res.StatusCode != http.StatusForbidden {
				t.Errorf("%s %s: %d", name, p, res.StatusCode)
			}
		}
	}
	got, _ := st.HouseholdByCode(context.Background(), hh.Code)
	if householdCount(t, st) != before || got.Name == "Hacked" {
		t.Error("a refused post changed data")
	}
}
