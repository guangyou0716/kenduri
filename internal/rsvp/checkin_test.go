package rsvp

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckArrived(t *testing.T) {
	h := Household{MaxPax: 4}
	for _, n := range []int{0, 1, 4} {
		if err := CheckArrived(h, n); err != nil {
			t.Errorf("%d arrived of 4: %v", n, err)
		}
	}
	for _, n := range []int{-1, 5, 1 << 30} {
		if err := CheckArrived(h, n); !errors.Is(err, ErrArrivedRange) {
			t.Errorf("%d arrived of 4: err %v, want ErrArrivedRange", n, err)
		}
	}
}

func doorFixture() ([]Session, []GuestRow) {
	sessions := []Session{{ID: 1, Name: "Sesi 1", Capacity: 20}, {ID: 2, Name: "Sesi 2", Capacity: 20}}
	row := func(id int64, name, code string, max int, r *Reply) GuestRow {
		g := GuestRow{Household: Household{ID: id, Name: name, Code: code, MaxPax: max}, Status: StatusWaiting}
		if r != nil {
			g.Reply = *r
			g.Status = StatusDeclined
			if r.Attending {
				g.Status = StatusAttending
				for i := range sessions {
					if sessions[i].ID == r.SessionID {
						g.Session = &sessions[i]
					}
				}
			}
		}
		return g
	}
	return sessions, []GuestRow{
		row(10, "Keluarga Pak Long Ismail", "ABCD234567", 6, &Reply{Attending: true, Pax: 5, SessionID: 1}),
		row(11, "Tan family (office)", "WXYZ234567", 3, &Reply{Attending: true, Pax: 3, SessionID: 2}),
		row(12, "Puan Devi & Mr Kumar", "PQRS234567", 2, &Reply{}),
		row(13, "Surau committee", "MNPQ234567", 6, nil),
		row(14, "Lim & Wong", "HJKM234567", 2, &Reply{Attending: true, Pax: 2, SessionID: 2}),
	}
}

func TestDoorList(t *testing.T) {
	sessions, rows := doorFixture()
	// 10: 6 of 5 (one extra); 11: 2 of 3; 12 declined but 1 came; 99 unknown.
	arrived := map[int64]int{10: 6, 11: 2, 12: 1, 99: 7}
	d := DoorList(sessions, rows, arrived, "")
	if d.Expected != 10 || d.Arrived != 9 || d.HouseholdsIn != 3 || d.HouseholdsWanted != 3 {
		t.Fatalf("totals: %+v", d)
	}
	if len(d.Counts) != 3 {
		t.Fatalf("want 2 sessions + no-booking line, got %+v", d.Counts)
	}
	want := []struct{ exp, arr int }{{5, 6}, {5, 2}, {0, 1}}
	for i, w := range want {
		if c := d.Counts[i]; c.Expected != w.exp || c.Arrived != w.arr {
			t.Errorf("count %d: %+v, want %+v", i, c, w)
		}
	}
	if d.Counts[2].Session != nil || d.Counts[0].Session.ID != 1 {
		t.Error("session order or no-booking line wrong")
	}
	if len(d.Rows) != len(rows) {
		t.Fatalf("empty query should list everyone, got %d", len(d.Rows))
	}
	r := d.Rows[0]
	if r.Expected != 5 || r.Arrived != 6 || r.OverReply() != 1 || r.Suggested() != 6 {
		t.Errorf("row 10: %+v over %d suggested %d", r, r.OverReply(), r.Suggested())
	}
	if r := d.Rows[3]; r.Expected != 0 || r.Arrived != 0 || r.Suggested() != 1 || r.OverReply() != 0 {
		t.Errorf("not replied row: %+v", r)
	}
	if r := d.Rows[4]; r.Suggested() != 2 || r.OverReply() != 0 {
		t.Errorf("coming, not arrived row suggested %d", r.Suggested())
	}

	// Nobody in yet: no no-booking line, zero totals.
	d = DoorList(sessions, rows, nil, "")
	if len(d.Counts) != 2 || d.Arrived != 0 || d.Expected != 10 || d.HouseholdsIn != 0 {
		t.Errorf("before doors open: %+v", d)
	}
}

func TestDoorListSearchKeepsTotals(t *testing.T) {
	sessions, rows := doorFixture()
	d := DoorList(sessions, rows, map[int64]int{10: 2, 11: 3}, "  TAN   family ")
	if len(d.Rows) != 1 || d.Rows[0].Household.ID != 11 {
		t.Fatalf("rows %+v", d.Rows)
	}
	if d.Expected != 10 || d.Arrived != 5 || d.HouseholdsIn != 2 || d.Counts[0].Arrived != 2 {
		t.Errorf("totals must cover everyone: %+v", d)
	}
	if d := DoorList(sessions, rows, nil, "nobody here"); len(d.Rows) != 0 || d.Expected != 10 {
		t.Errorf("no match: %+v", d)
	}
}

func TestMatchDoor(t *testing.T) {
	h := Household{Name: "Keluarga  Pak Long Ismail", Code: "ABCD234567"}
	for _, q := range []string{"", "  ", "ismail", "PAK LONG", "keluarga pak", "abcd", "ab-cd 23", "ABCD234567"} {
		if !MatchDoor(h, q) {
			t.Errorf("%q should match", q)
		}
	}
	for _, q := range []string{"abc", "bcd2", "Rosnah", "ABCD234568", "ismail x"} {
		if MatchDoor(h, q) {
			t.Errorf("%q should not match", q)
		}
	}
	tb := Household{Name: "Keluarga Rosnah", Code: "WXYZ234567", Table: "T5"}
	for _, q := range []string{"T5", "t5", " t5 "} {
		if !MatchDoor(tb, q) {
			t.Errorf("table search %q should match", q)
		}
	}
	for _, q := range []string{"T", "T50", "5"} {
		if MatchDoor(tb, q) || MatchDoor(Household{Name: "X", Table: "T50"}, "T5") {
			t.Errorf("table search %q should not match", q)
		}
	}
	if !MatchDoor(Household{Name: "X", Table: "Meja  Pengantin"}, "meja pengantin") {
		t.Error("table with spaces should match")
	}
	if !MatchDoor(Household{Name: "张家 · 陈家"}, "陈家") {
		t.Error("non-Latin part of name should match")
	}
}

func TestNormalizeDoorQuery(t *testing.T) {
	if got := NormalizeDoorQuery("  pak \t long "); got != "pak long" {
		t.Errorf("got %q", got)
	}
	long := strings.Repeat("é", MaxDoorQuery+5)
	if got := NormalizeDoorQuery(long); got != strings.Repeat("é", MaxDoorQuery) {
		t.Errorf("not cut to %d runes: %d", MaxDoorQuery, len([]rune(got)))
	}
}
