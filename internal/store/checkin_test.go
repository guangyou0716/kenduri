package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/guangyou0716/kenduri/internal/rsvp"
)

func TestSetArrivedAndUndo(t *testing.T) {
	f := setup(t, ":memory:", 3, 25)
	a, b := f.families[0], f.families[1] // MaxPax 4 each

	got, err := f.s.SetArrived(ctx, f.event.ID, a.ID, 3, now)
	must(t, err)
	if got != a {
		t.Errorf("returned %+v, want %+v", got, a)
	}
	wantArrivals := func(want map[int64]int) {
		t.Helper()
		m, err := f.s.Arrivals(ctx, f.event.ID)
		must(t, err)
		if len(m) != len(want) {
			t.Fatalf("arrivals %v, want %v", m, want)
		}
		for id, n := range want {
			if m[id] != n {
				t.Fatalf("arrivals %v, want %v", m, want)
			}
		}
	}
	wantArrivals(map[int64]int{a.ID: 3})

	// Setting (not adding) makes a double submit harmless; update goes up to the limit.
	_, err = f.s.SetArrived(ctx, f.event.ID, a.ID, 3, now)
	must(t, err)
	_, err = f.s.SetArrived(ctx, f.event.ID, a.ID, 4, now.Add(time.Minute))
	must(t, err)
	_, err = f.s.SetArrived(ctx, f.event.ID, b.ID, 1, now)
	must(t, err)
	wantArrivals(map[int64]int{a.ID: 4, b.ID: 1})

	// Refused counts change nothing.
	for _, n := range []int{-1, 5} {
		if _, err := f.s.SetArrived(ctx, f.event.ID, a.ID, n, now); !errors.Is(err, rsvp.ErrArrivedRange) {
			t.Errorf("%d: err %v", n, err)
		}
	}
	wantArrivals(map[int64]int{a.ID: 4, b.ID: 1})

	// Unknown household, or a household of another event: not found.
	if _, err := f.s.SetArrived(ctx, f.event.ID, 9999, 1, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: %v", err)
	}
	if _, err := f.s.SetArrived(ctx, f.other.EventID, a.ID, 1, now); !errors.Is(err, ErrNotFound) {
		t.Errorf("other event: %v", err)
	}

	// Undo (0) removes the row; undoing twice is fine.
	_, err = f.s.SetArrived(ctx, f.event.ID, a.ID, 0, now)
	must(t, err)
	_, err = f.s.SetArrived(ctx, f.event.ID, a.ID, 0, now)
	must(t, err)
	wantArrivals(map[int64]int{b.ID: 1})
	if m, err := f.s.Arrivals(ctx, f.other.EventID); err != nil || len(m) != 0 {
		t.Errorf("other event sees %v, %v", m, err)
	}
}

func TestCheckInLimitsEditAndRemove(t *testing.T) {
	f := setup(t, ":memory:", 2, 25)
	h := f.families[0]
	_, err := f.s.SetArrived(ctx, f.event.ID, h.ID, 3, now)
	must(t, err)

	h.MaxPax = 2
	var below *PaxBelowArrivedError
	if err := f.s.UpdateHousehold(ctx, h); !errors.As(err, &below) || below.Arrived != 3 {
		t.Fatalf("limit below 3 checked in: err %v", err)
	}
	h.MaxPax = 3
	must(t, f.s.UpdateHousehold(ctx, h))

	// Removing a checked-in household also removes its check-in (the foreign
	// key would refuse otherwise).
	must(t, f.s.RemoveHousehold(ctx, h.ID))
	if m, _ := f.s.Arrivals(ctx, f.event.ID); len(m) != 0 {
		t.Errorf("check-in left behind: %v", m)
	}
	var n int
	must(t, f.s.db.QueryRow(`SELECT COUNT(*) FROM checkins`).Scan(&n))
	if n != 0 {
		t.Errorf("%d check-in rows left", n)
	}
}

func TestCheckinsTableRefusesZero(t *testing.T) {
	f := setup(t, ":memory:", 1, 25)
	if _, err := f.s.db.Exec(`INSERT INTO checkins (household_id, arrived, updated_at) VALUES (?, 0, 'x')`, f.families[0].ID); err == nil {
		t.Error("arrived 0 should be refused by the CHECK constraint")
	}
}

// A database created by the previous build (schema 1) gains the checkins
// table and keeps its data.
func TestUpgradeFromSchema1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	must(t, err)
	_, err = db.Exec(migrations[0] + `; INSERT INTO events (name, date, deadline) VALUES ('Old', '2027-01-01', '2027-01-01T00:00:00Z');
		INSERT INTO households (event_id, code, name, side, max_pax) VALUES (1, 'ABCDE23456', 'Keluarga Lama', 'bride', 2);
		PRAGMA user_version = 1;`)
	must(t, err)
	must(t, db.Close())

	s, err := Open(path)
	must(t, err)
	defer s.Close()
	h, err := s.HouseholdByCode(ctx, "ABCDE23456")
	must(t, err)
	if _, err := s.SetArrived(ctx, h.EventID, h.ID, 2, now); err != nil {
		t.Fatalf("check-in after upgrade: %v", err)
	}
	var v int
	must(t, s.db.QueryRow("PRAGMA user_version").Scan(&v))
	if v != len(migrations) {
		t.Errorf("schema %d, want %d", v, len(migrations))
	}
}
