package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

// guestFixture: a seeded store plus direct access to it.
func guestFixture(t *testing.T, now time.Time) (http.Handler, *store.Store, map[string]rsvp.Household, []rsvp.Session) {
	t.Helper()
	h, st := newServerWithStore(t, true, now)
	ctx := context.Background()
	e, err := st.FirstEvent(ctx)
	if err != nil {
		t.Fatal(err)
	}
	hs, err := st.Households(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]rsvp.Household{}
	for _, x := range hs {
		byName[x.Name] = x
	}
	ss, err := st.Sessions(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	return h, st, byName, ss
}

func post(t *testing.T, h http.Handler, path string, form url.Values) (*http.Response, string) {
	t.Helper()
	req := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	res := rec.Result()
	body, _ := io.ReadAll(res.Body)
	return res, string(body)
}

func strconvFormat(n int64) string { return strconv.FormatInt(n, 10) }

func TestGuestPageShowsOnlyOwnInvitation(t *testing.T) {
	h, _, hs, _ := guestFixture(t, seedTime)
	salmah := hs["Keluarga Cikgu Salmah"]
	res, body := get(t, h, "GET", "/i/"+strings.ToLower(salmah.Code))
	if res.StatusCode != 200 {
		t.Fatalf("status %d", res.StatusCode)
	}
	for _, want := range []string{"Keluarga Cikgu Salmah", "up to 4 people", "2 places left", "15 places left", "21 places left", "Send my reply"} {
		if !strings.Contains(body, want) {
			t.Errorf("guest page missing %q", want)
		}
	}
	// Privacy: no other household names on a guest page.
	for name := range hs {
		if name != salmah.Name && strings.Contains(body, strings.ReplaceAll(name, "'", "&#39;")) {
			t.Errorf("guest page leaks %q", name)
		}
	}
	if strings.Contains(body, `data-testid="current"`) {
		t.Error("no current reply expected before replying")
	}
}

func TestGuestRepliesAndChangesAnswer(t *testing.T) {
	h, st, hs, ss := guestFixture(t, seedTime)
	salmah := hs["Keluarga Cikgu Salmah"]
	path := "/i/" + salmah.Code

	res, _ := post(t, h, path, url.Values{"attending": {"yes"}, "pax": {"2"}, "session": {strconvFormat(ss[0].ID)}, "note": {"  1 vegetarian  "}})
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != path+"?saved=1" {
		t.Fatalf("submit: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	r, ok, err := st.Reply(context.Background(), salmah.ID)
	if err != nil || !ok || !r.Attending || r.Pax != 2 || r.SessionID != ss[0].ID || r.Note != "1 vegetarian" {
		t.Fatalf("stored %+v %v %v", r, ok, err)
	}
	_, body := get(t, h, "GET", path+"?saved=1")
	for _, want := range []string{`data-testid="saved"`, "<strong>coming</strong>, 2 people, Sesi 1 (11:00–13:00)", "Update my reply",
		// Sesi 1 now has 20/20 booked, but Salmah's own 2 count as available to her.
		`2 places left`} {
		if !strings.Contains(body, want) {
			t.Errorf("after save missing %q", want)
		}
	}
	// Session 1 is now full for everyone else.
	_, other := get(t, h, "GET", "/i/"+hs["Surau committee"].Code)
	if !strings.Contains(other, `data-testid="left">Full`) {
		t.Error("Sesi 1 should show Full to another household")
	}
	// Decline: pax/session in the form are ignored.
	res, _ = post(t, h, path, url.Values{"attending": {"no"}, "pax": {"3"}, "session": {strconvFormat(ss[0].ID)}})
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("decline: %d", res.StatusCode)
	}
	_, body = get(t, h, "GET", path)
	if !strings.Contains(body, "<strong>not coming</strong>") {
		t.Error("decline not shown")
	}
	// ?saved=1 without a stored reply shows no thank-you.
	_, fresh := get(t, h, "GET", "/i/"+hs["Surau committee"].Code+"?saved=1")
	if strings.Contains(fresh, `data-testid="saved"`) {
		t.Error("thank-you shown without a reply")
	}
}

func TestGuestErrorsKeepInputAndUse422(t *testing.T) {
	h, st, hs, ss := guestFixture(t, seedTime)
	surau := hs["Surau committee"]
	path := "/i/" + surau.Code
	cases := []struct {
		name string
		form url.Values
		want string
	}{
		{"session full", url.Values{"attending": {"yes"}, "pax": {"3"}, "session": {strconvFormat(ss[0].ID)}, "note": {"keep me"}}, "does not have enough places left"},
		{"no session", url.Values{"attending": {"yes"}, "pax": {"2"}}, "Please choose a session."},
		{"pax over limit", url.Values{"attending": {"yes"}, "pax": {"7"}, "session": {strconvFormat(ss[1].ID)}}, "within your invitation"},
		{"pax not a number", url.Values{"attending": {"yes"}, "pax": {"two"}, "session": {strconvFormat(ss[1].ID)}}, "within your invitation"},
		{"no choice", url.Values{"pax": {"2"}}, "within your invitation"},
		{"bad session id", url.Values{"attending": {"yes"}, "pax": {"2"}, "session": {"abc"}}, "not part of this event"},
		{"unknown session", url.Values{"attending": {"yes"}, "pax": {"2"}, "session": {"9999"}}, "not part of this event"},
		{"note too long", url.Values{"attending": {"no"}, "note": {strings.Repeat("a", 301)}}, "too long"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, body := post(t, h, path, tc.form)
			if res.StatusCode != http.StatusUnprocessableEntity {
				t.Fatalf("status %d", res.StatusCode)
			}
			if !strings.Contains(body, tc.want) || !strings.Contains(body, `role="alert"`) {
				t.Fatalf("body missing %q", tc.want)
			}
		})
	}
	// The typed note is shown again after an error.
	_, body := post(t, h, path, cases[0].form)
	if !strings.Contains(body, ">keep me</textarea>") {
		t.Error("typed note lost after error")
	}
	if _, ok, _ := st.Reply(context.Background(), surau.ID); ok {
		t.Error("failed submissions must not store a reply")
	}
}

func TestGuestClosedAndNotFound(t *testing.T) {
	closedAt := time.Date(2027, 3, 3, 0, 0, 0, 0, time.FixedZone("MYT", 8*3600))
	h, _, hs, ss := guestFixture(t, closedAt)
	code := hs["Surau committee"].Code
	_, body := get(t, h, "GET", "/i/"+code)
	if !strings.Contains(body, `data-testid="closed"`) || strings.Contains(body, "<form") {
		t.Error("closed event should hide the form")
	}
	res, body := post(t, h, "/i/"+code, url.Values{"attending": {"yes"}, "pax": {"1"}, "session": {strconvFormat(ss[1].ID)}})
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "replies for this event are closed") {
		t.Errorf("late submit: %d", res.StatusCode)
	}
	for _, method := range []string{"GET", "POST"} {
		var r *http.Response
		if method == "GET" {
			r, body = get(t, h, method, "/i/NOSUCHCODE")
		} else {
			r, body = post(t, h, "/i/NOSUCHCODE", url.Values{"attending": {"no"}})
		}
		if r.StatusCode != 404 || !strings.Contains(body, "Invitation not found") {
			t.Errorf("%s unknown code: %d", method, r.StatusCode)
		}
	}
}

func TestGuestFormBodyLimit(t *testing.T) {
	h, _, hs, _ := guestFixture(t, seedTime)
	res, _ := post(t, h, "/i/"+hs["Surau committee"].Code, url.Values{"note": {strings.Repeat("x", maxFormBytes+10)}})
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("oversized form: %d", res.StatusCode)
	}
}

type uncomparableErr struct{ parts []string }

func (e uncomparableErr) Error() string { return strings.Join(e.parts, " ") }

func TestGuestMessageUnknownErrorDoesNotPanic(t *testing.T) {
	if got := guestMessage(uncomparableErr{parts: []string{"disk", "full"}}); got != "" {
		t.Fatalf("got %q", got)
	}
	if got := guestMessage(fmt.Errorf("wrapped: %w", rsvp.ErrSessionFull)); got == "" {
		t.Fatal("wrapped rule error not recognised")
	}
}
