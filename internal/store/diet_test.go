package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/guangyou0716/kenduri/internal/rsvp"
)

func TestDietRoundTrip(t *testing.T) {
	f := setup(t, ":memory:", 2, 10)
	a := f.families[0]
	r := attend(3, f.sesi1.ID)
	r.Diet = rsvp.Diet{Vegetarian: 1, NoBeef: 2, NoSeafood: 3, NutAllergy: 1, Other: "1 no chilli"}
	if _, err := f.s.SubmitReply(ctx, a.Code, r, now); err != nil {
		t.Fatal(err)
	}
	got, ok, err := f.s.Reply(ctx, a.ID)
	if err != nil || !ok || got.Diet != r.Diet {
		t.Fatalf("Reply: %+v %v %v", got.Diet, ok, err)
	}
	all, err := f.s.Replies(ctx, f.event.ID)
	if err != nil || len(all) != 1 || all[0].Diet != r.Diet || !all[0].UpdatedAt.Equal(now) {
		t.Fatalf("Replies: %+v %v", all, err)
	}
	// Rule errors are refused before writing.
	r.Diet.Vegetarian = 4
	if _, err := f.s.SubmitReply(ctx, a.Code, r, now); !errors.Is(err, rsvp.ErrDietPax) {
		t.Fatalf("want ErrDietPax, got %v", err)
	}
	// Declining replaces the dietary details with nothing.
	if _, err := f.s.SubmitReply(ctx, a.Code, rsvp.Reply{}, now); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := f.s.Reply(ctx, a.ID); !got.Diet.Empty() {
		t.Fatalf("diet kept after declining: %+v", got.Diet)
	}
	// No reply: ok false, zero reply.
	if got, ok, err := f.s.Reply(ctx, f.families[1].ID); ok || err != nil || got != (rsvp.Reply{}) {
		t.Fatalf("no reply: %+v %v %v", got, ok, err)
	}
}

// The database refuses dietary counts above the reply's pax even if a bug
// skipped rsvp.Check.
func TestDietColumnsAreChecked(t *testing.T) {
	f := setup(t, ":memory:", 1, 10)
	if _, err := f.s.SubmitReply(ctx, f.families[0].Code, attend(2, f.sesi1.ID), now); err != nil {
		t.Fatal(err)
	}
	for _, col := range []string{"diet_vegetarian", "diet_no_beef", "diet_no_seafood", "diet_nut_allergy"} {
		for _, v := range []int{3, -1} {
			if _, err := f.s.db.Exec(`UPDATE replies SET `+col+` = ?`, v); err == nil {
				t.Errorf("%s = %d accepted", col, v)
			}
		}
		if _, err := f.s.db.Exec(`UPDATE replies SET ` + col + ` = 2`); err != nil {
			t.Errorf("%s = pax refused: %v", col, err)
		}
	}
}

// testdata/schema2-seed.db was made by the build before dietary details
// (schema 2: main at 0903b61, `kenduri -seed`): 12 households, 9 replies.
func TestMigrateSchema2Database(t *testing.T) {
	old, err := os.ReadFile(filepath.Join("testdata", "schema2-seed.db"))
	must(t, err)
	path := filepath.Join(t.TempDir(), "copy.db")
	must(t, os.WriteFile(path, old, 0o600))

	s, err := Open(path)
	must(t, err)
	var v int
	must(t, s.db.QueryRow("PRAGMA user_version").Scan(&v))
	if v != 3 || len(migrations) != 3 {
		t.Fatalf("schema %d after upgrade (migrations %d)", v, len(migrations))
	}
	e, err := s.FirstEvent(ctx)
	must(t, err)
	rs, err := s.Replies(ctx, e.ID)
	must(t, err)
	pax, notes := 0, 0
	for _, r := range rs {
		pax += r.Pax
		if r.Note != "" {
			notes++
		}
		if !r.Diet.Empty() {
			t.Errorf("old reply %d got dietary details %+v", r.HouseholdID, r.Diet)
		}
	}
	if len(rs) != 9 || pax != 37 || notes != 3 {
		t.Fatalf("replies after upgrade: %d replies, %d pax, %d notes", len(rs), pax, notes)
	}
	// An old reply can now be updated with dietary details.
	hs, err := s.Households(ctx, e.ID)
	must(t, err)
	var r rsvp.Reply
	var code string
	for _, x := range rs {
		if x.Attending {
			r = x
			break
		}
	}
	for _, h := range hs {
		if h.ID == r.HouseholdID {
			code = h.Code
		}
	}
	r.Diet = rsvp.Diet{NutAllergy: 1, Other: "no chilli"}
	ev, err := s.Event(ctx, e.ID)
	must(t, err)
	if _, err := s.SubmitReply(ctx, code, r, ev.Deadline.Add(-1)); err != nil {
		t.Fatalf("update old reply: %v", err)
	}
	must(t, s.Close())

	// Opening again runs no migration and keeps the new details.
	s, err = Open(path)
	must(t, err)
	defer s.Close()
	got, ok, err := s.Reply(ctx, r.HouseholdID)
	if err != nil || !ok || got.Diet != r.Diet {
		t.Fatalf("after reopen: %+v %v %v", got.Diet, ok, err)
	}
}

func TestSetDiet(t *testing.T) {
	f := setup(t, ":memory:", 3, 10)
	a, b, c := f.families[0], f.families[1], f.families[2]
	r := attend(3, f.sesi1.ID)
	r.Note = "kept"
	r.Diet = rsvp.Diet{NoBeef: 1}
	if _, err := f.s.SubmitReply(ctx, a.Code, r, now); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SubmitReply(ctx, b.Code, rsvp.Reply{}, now); err != nil {
		t.Fatal(err)
	}
	want := rsvp.Diet{Vegetarian: 3, NutAllergy: 1, Other: "1 halal only"}
	if err := f.s.SetDiet(ctx, a.ID, rsvp.Diet{Vegetarian: 3, NutAllergy: 1, Other: " 1  halal\nonly "}); err != nil {
		t.Fatal(err)
	}
	got, _, _ := f.s.Reply(ctx, a.ID)
	if got.Diet != want || got.Pax != 3 || got.Note != "kept" || got.SessionID != f.sesi1.ID || !got.UpdatedAt.Equal(now) {
		t.Fatalf("after SetDiet: %+v", got)
	}
	for name, d := range map[string]rsvp.Diet{
		"above pax": {NoSeafood: 4},
		"below 0":   {NoBeef: -1},
		"long":      {Other: strings.Repeat("x", rsvp.MaxDietOther+1)},
	} {
		err := f.s.SetDiet(ctx, a.ID, d)
		if !errors.Is(err, rsvp.ErrDietPax) && !errors.Is(err, rsvp.ErrDietOther) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got, _, _ := f.s.Reply(ctx, a.ID); got.Diet != want {
		t.Errorf("refused SetDiet changed the reply: %+v", got.Diet)
	}
	// Declined or not replied: nothing to set, nothing created.
	for name, id := range map[string]int64{"declined": b.ID, "no reply": c.ID, "unknown": 99999} {
		if err := f.s.SetDiet(ctx, id, rsvp.Diet{Vegetarian: 1}); !errors.Is(err, ErrNotAttending) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got, _, _ := f.s.Reply(ctx, b.ID); !got.Diet.Empty() || got.Attending {
		t.Errorf("declined reply changed: %+v", got)
	}
	if _, ok, _ := f.s.Reply(ctx, c.ID); ok {
		t.Error("SetDiet created a reply")
	}
}
