package rsvp

import (
	"errors"
	"strings"
	"testing"
)

func TestNewHousehold(t *testing.T) {
	h, err := NewHousehold(7, "  Keluarga   Pak Abu \t", SideGroom, 5)
	if err != nil || h.Name != "Keluarga Pak Abu" || h.EventID != 7 || h.Side != SideGroom || h.MaxPax != 5 || h.Code != "" {
		t.Fatalf("got %+v, %v", h, err)
	}
	if _, err := NewHousehold(1, "张家 · 陈家", SideFamily, MaxPaxPerHousehold); err != nil {
		t.Errorf("non-Latin name refused: %v", err)
	}
	for _, c := range []struct {
		name string
		side Side
		max  int
		want error
	}{
		{"", SideBride, 2, ErrHouseholdName},
		{"   ", SideBride, 2, ErrHouseholdName},
		{strings.Repeat("a", MaxHouseholdName+1), SideBride, 2, ErrHouseholdName},
		{"Bad\x00name", SideBride, 2, ErrHouseholdName},
		{"Ok", Side("cousins"), 2, ErrSide},
		{"Ok", SideBride, 0, ErrMaxPax},
		{"Ok", SideBride, MaxPaxPerHousehold + 1, ErrMaxPax},
	} {
		if _, err := NewHousehold(1, c.name, c.side, c.max); !errors.Is(err, c.want) {
			t.Errorf("%q/%s/%d: err %v, want %v", c.name, c.side, c.max, err, c.want)
		}
	}
	if _, err := NewHousehold(1, strings.Repeat("é", MaxHouseholdName), SideBride, 1); err != nil {
		t.Errorf("80 runes should fit: %v", err)
	}
}

func TestGuestList(t *testing.T) {
	sessions := []Session{{ID: 1, Name: "Sesi 1"}, {ID: 2, Name: "Sesi 2"}}
	hs := []Household{{ID: 10, Name: "A"}, {ID: 11, Name: "B"}, {ID: 12, Name: "C"}, {ID: 13, Name: "D"}}
	replies := []Reply{
		{HouseholdID: 10, Attending: true, Pax: 3, SessionID: 2},
		{HouseholdID: 11, Attending: false},
		{HouseholdID: 13, Attending: true, Pax: 1, SessionID: 99}, // session since removed
		{HouseholdID: 99, Attending: true, Pax: 4, SessionID: 1},  // unknown household
	}
	rows := GuestList(sessions, hs, replies)
	if len(rows) != 4 {
		t.Fatalf("%d rows", len(rows))
	}
	want := []Status{StatusAttending, StatusDeclined, StatusWaiting, StatusAttending}
	for i, r := range rows {
		if r.Household.ID != hs[i].ID || r.Status != want[i] {
			t.Errorf("row %d: %+v", i, r)
		}
	}
	if rows[0].Session == nil || rows[0].Session.Name != "Sesi 2" || rows[0].Reply.Pax != 3 {
		t.Errorf("attending row: %+v", rows[0])
	}
	if rows[1].Session != nil || rows[2].Session != nil || rows[3].Session != nil {
		t.Error("only a known booked session should be set")
	}
}
