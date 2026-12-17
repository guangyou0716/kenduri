package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/guangyou0716/kenduri/internal/rsvp"
)

func TestSetSeats(t *testing.T) {
	f := setup(t, ":memory:", 3, 10)
	a, b := f.families[0], f.families[1]
	must(t, f.s.SetTable(ctx, a.ID, "T5"))
	must(t, f.s.SetTable(ctx, b.ID, "t5")) // same table

	got, err := f.s.TableSeats(ctx, f.event.ID)
	must(t, err)
	if len(got) != 0 {
		t.Fatalf("seats before any: %v", got)
	}
	// Any spelling of the label reaches the same table.
	must(t, f.s.SetSeats(ctx, f.event.ID, " t5 ", 10))
	must(t, f.s.SetSeats(ctx, f.event.ID, "T5", 8)) // update, not a second row
	got, _ = f.s.TableSeats(ctx, f.event.ID)
	if len(got) != 1 || got["t5"] != 8 {
		t.Fatalf("seats %v, want t5:8", got)
	}
	// Another event's tables are separate.
	if other, _ := f.s.TableSeats(ctx, f.other.EventID); len(other) != 0 {
		t.Errorf("other event sees seats %v", other)
	}
	if err := f.s.SetSeats(ctx, f.other.EventID, "T5", 4); !errors.Is(err, ErrNotFound) {
		t.Errorf("table of another event: %v", err)
	}

	for _, c := range []struct {
		label string
		seats int
		want  error
	}{
		{"T5", rsvp.MaxSeats + 1, rsvp.ErrSeats},
		{"T5", -1, rsvp.ErrSeats},
		{"", 5, rsvp.ErrTableLabel},
		{"   ", 5, rsvp.ErrTableLabel},
		{strings.Repeat("x", rsvp.MaxTableLen+1), 5, rsvp.ErrTableLabel},
		{"T6", 5, ErrNotFound}, // nobody sits at T6
	} {
		if err := f.s.SetSeats(ctx, f.event.ID, c.label, c.seats); !errors.Is(err, c.want) {
			t.Errorf("SetSeats(%q, %d) = %v, want %v", c.label, c.seats, err, c.want)
		}
	}
	if got, _ := f.s.TableSeats(ctx, f.event.ID); len(got) != 1 || got["t5"] != 8 {
		t.Errorf("a refused save changed seats: %v", got)
	}

	// 0 clears; clearing again is fine.
	must(t, f.s.SetSeats(ctx, f.event.ID, "T5", 0))
	must(t, f.s.SetSeats(ctx, f.event.ID, "T5", 0))
	if got, _ := f.s.TableSeats(ctx, f.event.ID); len(got) != 0 {
		t.Errorf("seats after clear: %v", got)
	}

	// A long non-ASCII label whose lower case is longer still fits.
	long := strings.Repeat("İ", rsvp.MaxTableLen)
	must(t, f.s.SetTable(ctx, a.ID, long))
	must(t, f.s.SetSeats(ctx, f.event.ID, long, rsvp.MaxSeats))
	if got, _ := f.s.TableSeats(ctx, f.event.ID); got[rsvp.TableKey(long)] != rsvp.MaxSeats {
		t.Errorf("long label seats: %v", got)
	}

	// The database refuses counts past the Go checks.
	for _, n := range []int{0, rsvp.MaxSeats + 1} {
		if _, err := f.s.db.Exec(`INSERT INTO table_seats (event_id, table_key, seats) VALUES (?, 'x', ?)`, f.event.ID, n); err == nil {
			t.Errorf("database accepted %d seats", n)
		}
	}
	if _, err := f.s.db.Exec(`INSERT INTO table_seats (event_id, table_key, seats) VALUES (?, '', 5)`, f.event.ID); err == nil {
		t.Error("database accepted an empty table key")
	}
}

// testdata/schema4-seed.db was made by the build before seat counts
// (schema 4: main at f48c230, seed.Load with made-up data, then tables
// T1, t1 and T2 on the first three households).
func TestMigrateSchema4Database(t *testing.T) {
	old, err := os.ReadFile(filepath.Join("testdata", "schema4-seed.db"))
	must(t, err)
	path := filepath.Join(t.TempDir(), "copy.db")
	must(t, os.WriteFile(path, old, 0o600))

	s, err := Open(path)
	must(t, err)
	var v int
	must(t, s.db.QueryRow("PRAGMA user_version").Scan(&v))
	if v != 5 || len(migrations) != 5 {
		t.Fatalf("schema %d after upgrade (migrations %d)", v, len(migrations))
	}
	e, err := s.FirstEvent(ctx)
	must(t, err)
	hs, err := s.Households(ctx, e.ID)
	must(t, err)
	tables := map[string]int{}
	for _, h := range hs {
		if h.Table != "" {
			tables[rsvp.TableKey(h.Table)]++
		}
	}
	if len(hs) != 12 || len(tables) != 2 || tables["t1"] != 2 || tables["t2"] != 1 {
		t.Fatalf("after upgrade: %d households, tables %v", len(hs), tables)
	}
	if seats, err := s.TableSeats(ctx, e.ID); err != nil || len(seats) != 0 {
		t.Fatalf("old tables got seats %v (%v)", seats, err)
	}
	must(t, s.SetSeats(ctx, e.ID, "T1", 10))
	must(t, s.Close())

	// Opening again runs no migration and keeps the seats.
	s, err = Open(path)
	must(t, err)
	defer s.Close()
	if seats, err := s.TableSeats(ctx, e.ID); err != nil || seats["t1"] != 10 {
		t.Fatalf("after reopen: %v %v", seats, err)
	}
}

// seatRows counts every row of table_seats, orphans included.
func seatRows(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	must(t, s.db.QueryRow("SELECT COUNT(*) FROM table_seats").Scan(&n))
	return n
}

func TestSeatsGoWhenTableLosesLastHousehold(t *testing.T) {
	f := setup(t, ":memory:", 3, 10)
	a, b, c := f.families[0], f.families[1], f.families[2]
	must(t, f.s.SetTable(ctx, a.ID, "T5"))
	must(t, f.s.SetTable(ctx, b.ID, "t5"))
	must(t, f.s.SetTable(ctx, c.ID, "T6"))
	must(t, f.s.SetSeats(ctx, f.event.ID, "T5", 10))
	must(t, f.s.SetSeats(ctx, f.event.ID, "T6", 8))

	// Same table in another spelling keeps the count.
	must(t, f.s.SetTable(ctx, a.ID, " T5 "))
	// One of two households leaves: the table stays, and so does its count.
	must(t, f.s.SetTable(ctx, a.ID, "T7"))
	if got, _ := f.s.TableSeats(ctx, f.event.ID); got["t5"] != 10 || len(got) != 2 {
		t.Fatalf("after one household moved: %v", got)
	}
	// The last one leaves: the count goes with the table.
	must(t, f.s.SetTable(ctx, b.ID, ""))
	if n := seatRows(t, f.s); n != 1 {
		t.Fatalf("seat rows after T5 emptied: %d, want 1 (T6)", n)
	}
	// T5 comes back with a household: no old count.
	must(t, f.s.SetTable(ctx, a.ID, "T5"))
	if got, _ := f.s.TableSeats(ctx, f.event.ID); got["t5"] != 0 {
		t.Errorf("new T5 got the old count back: %v", got)
	}

	// Removing the last household of a table removes its count too.
	must(t, f.s.RemoveHousehold(ctx, c.ID))
	if n := seatRows(t, f.s); n != 0 {
		t.Errorf("seat rows after T6's household was removed: %d, want 0", n)
	}
	// Removing a household that is not there changes nothing and is still ErrNotFound.
	if err := f.s.RemoveHousehold(ctx, c.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("remove again: %v", err)
	}
	if err := f.s.SetTable(ctx, 999999, "T1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("set table of missing household: %v", err)
	}
}

func TestOpenDropsLeftoverSeats(t *testing.T) {
	path := filepath.Join(t.TempDir(), "left.db")
	f := setup(t, path, 2, 10)
	a, b := f.families[0], f.families[1]
	must(t, f.s.SetTable(ctx, a.ID, "T1"))
	must(t, f.s.SetTable(ctx, b.ID, "T2"))
	must(t, f.s.SetSeats(ctx, f.event.ID, "T1", 10))
	must(t, f.s.SetSeats(ctx, f.event.ID, "T2", 6))
	// Leftovers as earlier builds wrote them: a count for a table nobody has,
	// and one for a table of another event.
	_, err := f.s.db.Exec("INSERT INTO table_seats (event_id, table_key, seats) VALUES (?, 't9', 4), (?, 't1', 3)", f.event.ID, f.other.EventID)
	must(t, err)
	must(t, f.s.Close())

	s, err := Open(path)
	must(t, err)
	defer s.Close()
	got, err := s.TableSeats(ctx, f.event.ID)
	must(t, err)
	if len(got) != 2 || got["t1"] != 10 || got["t2"] != 6 {
		t.Errorf("after open: %v, want t1:10 t2:6", got)
	}
	if n := seatRows(t, s); n != 2 {
		t.Errorf("seat rows after open: %d, want 2", n)
	}
}
