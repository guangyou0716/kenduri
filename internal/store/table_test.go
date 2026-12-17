package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/guangyou0716/kenduri/internal/rsvp"
)

func TestSetTable(t *testing.T) {
	f := setup(t, ":memory:", 3, 10)
	a, b := f.families[0], f.families[1]

	must(t, f.s.SetTable(ctx, a.ID, "  T5 \t "))
	got, err := f.s.HouseholdByCode(ctx, a.Code)
	must(t, err)
	if got.Table != "T5" {
		t.Fatalf("table %q, want T5", got.Table)
	}
	hs, err := f.s.Households(ctx, f.event.ID)
	must(t, err)
	for _, h := range hs {
		want := ""
		if h.ID == a.ID {
			want = "T5"
		}
		if h.Table != want {
			t.Errorf("%s: table %q, want %q", h.Name, h.Table, want)
		}
	}
	// The door check-in returns the household with its table.
	h, err := f.s.SetArrived(ctx, f.event.ID, a.ID, 1, now)
	must(t, err)
	if h.Table != "T5" {
		t.Errorf("SetArrived household table %q", h.Table)
	}

	// Exactly 20 characters (not bytes) is fine; white space inside collapses.
	long := strings.Repeat("桌", rsvp.MaxTableLen)
	must(t, f.s.SetTable(ctx, b.ID, long))
	must(t, f.s.SetTable(ctx, a.ID, "Meja \n  Pengantin"))
	if got, _ := f.s.HouseholdByCode(ctx, a.Code); got.Table != "Meja Pengantin" {
		t.Errorf("collapsed table %q", got.Table)
	}

	for _, bad := range []string{strings.Repeat("x", rsvp.MaxTableLen+1), "T\x005", "T\x7f5", "T\xff5"} {
		if err := f.s.SetTable(ctx, a.ID, bad); !errors.Is(err, rsvp.ErrTableLabel) {
			t.Errorf("SetTable(%q) = %v, want ErrTableLabel", bad, err)
		}
	}
	if got, _ := f.s.HouseholdByCode(ctx, a.Code); got.Table != "Meja Pengantin" {
		t.Errorf("a refused label changed the table to %q", got.Table)
	}

	// Empty clears.
	must(t, f.s.SetTable(ctx, b.ID, "   "))
	if got, _ := f.s.HouseholdByCode(ctx, b.Code); got.Table != "" {
		t.Errorf("cleared table %q", got.Table)
	}
	if err := f.s.SetTable(ctx, 9999, "T1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown household: %v", err)
	}
	// The database refuses a long label even past the Go check.
	if _, err := f.s.db.Exec(`UPDATE households SET table_label = ? WHERE id = ?`, strings.Repeat("x", 21), a.ID); err == nil {
		t.Error("21-character label accepted by the database")
	}
}

// testdata/schema3-seed.db was made by the build before table labels
// (schema 3: main at 22bc067, `kenduri -seed`, made-up data): 12
// households, 9 replies (37 people, 2 notes, 5 dietary counts, 1 other).
func TestMigrateSchema3Database(t *testing.T) {
	old, err := os.ReadFile(filepath.Join("testdata", "schema3-seed.db"))
	must(t, err)
	path := filepath.Join(t.TempDir(), "copy.db")
	must(t, os.WriteFile(path, old, 0o600))

	s, err := Open(path)
	must(t, err)
	var v int
	must(t, s.db.QueryRow("PRAGMA user_version").Scan(&v))
	if v != 4 || len(migrations) != 4 {
		t.Fatalf("schema %d after upgrade (migrations %d)", v, len(migrations))
	}
	e, err := s.FirstEvent(ctx)
	must(t, err)
	hs, err := s.Households(ctx, e.ID)
	must(t, err)
	if len(hs) != 12 {
		t.Fatalf("%d households after upgrade", len(hs))
	}
	for _, h := range hs {
		if h.Table != "" {
			t.Errorf("old household %s got table %q", h.Name, h.Table)
		}
	}
	rs, err := s.Replies(ctx, e.ID)
	must(t, err)
	pax, notes, diet, others := 0, 0, 0, 0
	for _, r := range rs {
		pax += r.Pax
		if r.Note != "" {
			notes++
		}
		for _, tag := range rsvp.DietTags {
			diet += r.Diet.Count(tag)
		}
		if r.Diet.Other != "" {
			others++
		}
	}
	if len(rs) != 9 || pax != 37 || notes != 2 || diet != 5 || others != 1 {
		t.Fatalf("replies after upgrade: %d replies, %d pax, %d notes, %d diet, %d other", len(rs), pax, notes, diet, others)
	}
	// An old household can now get a table.
	must(t, s.SetTable(ctx, hs[0].ID, "T5"))
	must(t, s.Close())

	// Opening again runs no migration and keeps the table.
	s, err = Open(path)
	must(t, err)
	defer s.Close()
	got, err := s.HouseholdByCode(ctx, hs[0].Code)
	if err != nil || got.Table != "T5" {
		t.Fatalf("after reopen: %q %v", got.Table, err)
	}
}
