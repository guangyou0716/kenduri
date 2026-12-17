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
	p := TableList(rows, map[int64]int{2: 3, 4: 1, 5: 2, 99: 7})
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
	if e := TableList(nil, nil); len(e.Tables) != 0 || len(e.Unassigned.Households) != 0 {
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
