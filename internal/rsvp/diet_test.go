package rsvp

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCheckDietInReply(t *testing.T) {
	e, h, s := fixture()
	before := e.Deadline.Add(-time.Second)
	coming := func(pax int, d Diet) Reply {
		return Reply{HouseholdID: 7, Attending: true, Pax: pax, SessionID: 3, Diet: d}
	}
	tests := []struct {
		name string
		r    Reply
		want error
	}{
		{"no dietary needs", coming(3, Diet{}), nil},
		{"every tag up to pax", coming(3, Diet{Vegetarian: 3, NoBeef: 3, NoSeafood: 3, NutAllergy: 3}), nil},
		{"one person in two tags", coming(1, Diet{Vegetarian: 1, NutAllergy: 1}), nil},
		{"vegetarian above pax", coming(2, Diet{Vegetarian: 3}), ErrDietPax},
		{"no beef above pax", coming(2, Diet{NoBeef: 3}), ErrDietPax},
		{"seafood above pax", coming(2, Diet{NoSeafood: 3}), ErrDietPax},
		{"nut allergy above pax", coming(2, Diet{NutAllergy: 3}), ErrDietPax},
		{"negative count", coming(2, Diet{NoBeef: -1}), ErrDietPax},
		{"other at limit (runes)", coming(2, Diet{Other: strings.Repeat("辣", MaxDietOther)}), nil},
		{"other too long", coming(2, Diet{Other: strings.Repeat("a", MaxDietOther+1)}), ErrDietOther},
		{"other with a line break", coming(2, Diet{Other: "no\nchilli"}), ErrDietOther},
		{"declined with counts", Reply{HouseholdID: 7, Diet: Diet{Vegetarian: 1}}, ErrDietPax},
		{"declined with other text", Reply{HouseholdID: 7, Diet: Diet{Other: "x"}}, ErrDietPax},
		// The household limit is checked before dietary counts.
		{"pax over limit wins", coming(5, Diet{Vegetarian: 5}), ErrPaxRange},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Check(e, h, &s, 0, tc.r, before); !errors.Is(got, tc.want) {
				t.Fatalf("Check() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDietCountSetEmpty(t *testing.T) {
	var d Diet
	if !d.Empty() {
		t.Fatal("zero Diet should be empty")
	}
	for i, tag := range DietTags {
		d.Set(tag, i+1)
	}
	d.Set("halal", 9) // unknown tags are ignored
	want := Diet{Vegetarian: 1, NoBeef: 2, NoSeafood: 3, NutAllergy: 4}
	if d != want {
		t.Fatalf("after Set: %+v", d)
	}
	for i, tag := range DietTags {
		if d.Count(tag) != i+1 {
			t.Errorf("Count(%s) = %d", tag, d.Count(tag))
		}
	}
	if d.Count("halal") != 0 || d.Empty() || (Diet{Other: "x"}).Empty() {
		t.Error("Count of an unknown tag or Empty is wrong")
	}
	if got := CleanDietOther("  1  no\r\nchilli\t "); got != "1 no chilli" {
		t.Errorf("CleanDietOther = %q", got)
	}
}

func TestDietary(t *testing.T) {
	s1 := Session{ID: 1, EventID: 1, Name: "Sesi 1"}
	s2 := Session{ID: 2, EventID: 1, Name: "Sesi 2"}
	hs := []Household{
		{ID: 1, Name: "A late", MaxPax: 4}, // sesi 2, vegetarian
		{ID: 2, Name: "B note only", MaxPax: 4},
		{ID: 3, Name: "C declined", MaxPax: 4},
		{ID: 4, Name: "D plain", MaxPax: 4},
		{ID: 5, Name: "E other", MaxPax: 4},
		{ID: 6, Name: "F waiting", MaxPax: 4},
	}
	rs := []Reply{
		{HouseholdID: 1, Attending: true, Pax: 3, SessionID: 2, Diet: Diet{Vegetarian: 2, NutAllergy: 1}},
		{HouseholdID: 2, Attending: true, Pax: 2, SessionID: 1, Note: "1 vegetarian"},
		{HouseholdID: 3, Note: "sorry"},
		{HouseholdID: 4, Attending: true, Pax: 4, SessionID: 1},
		{HouseholdID: 5, Attending: true, Pax: 1, SessionID: 1, Diet: Diet{NoBeef: 1, Other: "no chilli"}},
	}
	rep := Dietary([]Session{s1, s2}, GuestList([]Session{s1, s2}, hs, rs))
	if rep.Total.Pax != 10 || rep.Total.Counts != (Diet{Vegetarian: 2, NoBeef: 1, NutAllergy: 1}) || rep.Total.Others != 1 {
		t.Fatalf("total %+v", rep.Total)
	}
	if len(rep.Sessions) != 2 {
		t.Fatalf("sessions %+v", rep.Sessions)
	}
	if got := rep.Sessions[0]; got.Session.ID != 1 || got.Pax != 7 || got.Counts != (Diet{NoBeef: 1}) || got.Others != 1 {
		t.Errorf("sesi 1 %+v", got)
	}
	if got := rep.Sessions[1]; got.Session.ID != 2 || got.Pax != 3 || got.Counts != (Diet{Vegetarian: 2, NutAllergy: 1}) || got.Others != 0 {
		t.Errorf("sesi 2 %+v", got)
	}
	// Coming households with needs or a note, by session then name. The plain
	// one, the declined one and the waiting one are not listed.
	var names []string
	for _, row := range rep.Rows {
		names = append(names, row.Household.Name)
	}
	if strings.Join(names, "|") != "B note only|E other|A late" {
		t.Errorf("rows %q", names)
	}
	if rep.Rows[2].Session == nil || rep.Rows[2].Session.ID != 2 {
		t.Errorf("row session %+v", rep.Rows[2].Session)
	}
}

func TestDietaryEmpty(t *testing.T) {
	rep := Dietary(nil, nil)
	if len(rep.Sessions) != 0 || len(rep.Rows) != 0 || rep.Total != (DietTotals{}) {
		t.Fatalf("%+v", rep)
	}
}
