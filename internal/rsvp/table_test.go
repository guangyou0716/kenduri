package rsvp

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestCleanTable(t *testing.T) {
	for in, want := range map[string]string{
		"":                      "",
		"   ":                   "",
		" T5 ":                  "T5",
		"Meja\t \nPengantin":    "Meja Pengantin",
		strings.Repeat("桌", 20): strings.Repeat("桌", 20),
	} {
		got, err := CleanTable(in)
		if err != nil || got != want {
			t.Errorf("CleanTable(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{strings.Repeat("a", 21), strings.Repeat("桌", 21), "T\x005", "T\u200e\x1b5", "\xff"} {
		if _, err := CleanTable(in); !errors.Is(err, ErrTableLabel) {
			t.Errorf("CleanTable(%q) err = %v, want ErrTableLabel", in, err)
		}
	}
}

func TestTableList(t *testing.T) {
	s1 := &Session{ID: 1, Name: "Sesi 1"}
	row := func(id int64, table string, st Status, pax int) GuestRow {
		gr := GuestRow{Household: Household{ID: id, Name: "H", Table: table}, Status: st}
		if st == StatusAttending {
			gr.Reply, gr.Session = Reply{HouseholdID: id, Attending: true, Pax: pax, SessionID: 1}, s1
		} else if st == StatusDeclined {
			gr.Reply = Reply{HouseholdID: id}
		}
		return gr
	}
	rows := []GuestRow{
		row(1, "T10", StatusAttending, 4),
		row(2, "T2", StatusAttending, 3),
		row(3, "t2 ", StatusAttending, 2), // same table, typed differently
		row(4, "T2", StatusDeclined, 0),   // still listed, expects nobody
		row(5, "", StatusAttending, 5),    // unassigned coming
		row(6, "", StatusDeclined, 0),     // needs no seat: left out
		row(7, "", StatusWaiting, 0),      // left out
		row(8, "Meja Pengantin", StatusWaiting, 0),
		row(9, "T2", StatusAttending, 1),
	}
	p := TableList(rows, map[int64]int{2: 3, 4: 1, 5: 2, 99: 7}, nil)
	var labels []string
	for _, g := range p.Tables {
		labels = append(labels, g.Label)
	}
	if strings.Join(labels, "|") != "Meja Pengantin|T2|T10" {
		t.Fatalf("tables %q", labels)
	}
	t2 := p.Tables[1]
	var ids []int64
	for _, r := range t2.Households {
		ids = append(ids, r.Household.ID)
	}
	if fmt.Sprint(ids) != "[2 3 4 9]" || t2.Expected != 6 || t2.Arrived != 4 || t2.Coming() != 3 {
		t.Errorf("T2: ids %v expected %d arrived %d coming %d", ids, t2.Expected, t2.Arrived, t2.Coming())
	}
	if g := p.Tables[0]; len(g.Households) != 1 || g.Expected != 0 || g.Coming() != 0 {
		t.Errorf("Meja Pengantin: %+v", g)
	}
	if g := p.Tables[2]; g.Expected != 4 || g.Arrived != 0 {
		t.Errorf("T10: %+v", g)
	}
	u := p.Unassigned
	if len(u.Households) != 1 || u.Households[0].Household.ID != 5 || u.Expected != 5 || u.Arrived != 2 || u.Label != "" {
		t.Errorf("unassigned: %+v", u)
	}
	if p.Expected != 10 || p.Arrived != 4 {
		t.Errorf("plan totals expected %d arrived %d", p.Expected, p.Arrived)
	}
	if e := TableList(nil, nil, nil); len(e.Tables) != 0 || len(e.Unassigned.Households) != 0 {
		t.Errorf("empty: %+v", e)
	}
}

func TestNaturalLess(t *testing.T) {
	for _, c := range [][2]string{{"t2", "t10"}, {"t9", "t09x"}, {"meja 9", "meja 12"}, {"a", "b"}, {"t", "t1"}, {"1", "a"}, {"t007", "t8"}, {"桌1", "桌2"}} {
		if !naturalLess(c[0], c[1]) || naturalLess(c[1], c[0]) {
			t.Errorf("want %q < %q", c[0], c[1])
		}
	}
	if naturalLess("t5", "t5") {
		t.Error("equal labels must not be less")
	}
}

func TestParseSeats(t *testing.T) {
	for in, want := range map[string]int{"": 0, "   ": 0, "1": 1, " 10 ": 10, "50": 50, "007": 7} {
		if got, err := ParseSeats(in); err != nil || got != want {
			t.Errorf("ParseSeats(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"0", "-1", "51", "1.5", "ten", "1e1", "+", "99999999999999999999"} {
		if got, err := ParseSeats(in); !errors.Is(err, ErrSeats) || got != 0 {
			t.Errorf("ParseSeats(%q) = %d, %v; want ErrSeats", in, got, err)
		}
	}
}

func TestTableListSeats(t *testing.T) {
	s1 := &Session{ID: 1, Name: "Sesi 1"}
	coming := func(id int64, table string, pax int) GuestRow {
		return GuestRow{Household: Household{ID: id, Table: table}, Status: StatusAttending, Session: s1,
			Reply: Reply{HouseholdID: id, Attending: true, Pax: pax, SessionID: 1}}
	}
	rows := []GuestRow{
		coming(1, "T1", 6),  // 10 seats: 4 free
		coming(2, "T2", 5),  // 8 seats with id 3
		coming(3, "t2", 3),  // T2 full
		coming(4, "T3", 12), // 10 seats: over by 2
		coming(5, "T4", 2),  // no seat count
		coming(6, "", 4),    // unassigned: seats never apply
	}
	seats := map[string]int{"t1": 10, "t2": 8, "t3": 10, "gone": 30, "": 9}
	p := TableList(rows, nil, seats)
	type want struct {
		seats, free, over int
		fullness          string
	}
	for i, w := range []want{{10, 4, 0, "free"}, {8, 0, 0, "full"}, {10, -2, 2, "over"}, {0, -2, 0, ""}} {
		g := p.Tables[i]
		if g.Seats != w.seats || g.Free() != w.free || g.Over() != w.over || g.Fullness() != w.fullness {
			t.Errorf("%s: seats %d free %d over %d fullness %q, want %+v", g.Label, g.Seats, g.Free(), g.Over(), g.Fullness(), w)
		}
	}
	if p.Unassigned.Seats != 0 {
		t.Errorf("unassigned got seats %d", p.Unassigned.Seats)
	}
	// Seats of a table nobody sits at ("gone") are not counted.
	if p.Seats != 28 || p.Over != 1 {
		t.Errorf("plan seats %d over %d, want 28 and 1", p.Seats, p.Over)
	}
}
