package rsvp

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var myt = time.FixedZone("MYT", 8*3600)

func fixture() (Event, Household, Session) {
	e := Event{ID: 1, Name: "Majlis Aina & Hakim", Date: "2027-03-20",
		Deadline: time.Date(2027, 3, 10, 0, 0, 0, 0, myt)}
	h := Household{ID: 7, EventID: 1, Code: "ABCDEFGHJK", Name: "Keluarga Rahman", Side: SideGroom, MaxPax: 4}
	s := Session{ID: 3, EventID: 1, Name: "Sesi 1", Starts: "12:00", Ends: "14:00", Capacity: 10}
	return e, h, s
}

func TestCheck(t *testing.T) {
	e, h, s := fixture()
	before := e.Deadline.Add(-time.Second)
	other := s
	other.ID, other.EventID = 9, 2
	tests := []struct {
		name    string
		session *Session
		taken   int
		r       Reply
		now     time.Time
		want    error
	}{
		{"attending fits", &s, 6, Reply{HouseholdID: 7, Attending: true, Pax: 4, SessionID: 3}, before, nil},
		{"exactly full is allowed", &s, 9, Reply{HouseholdID: 7, Attending: true, Pax: 1, SessionID: 3}, before, nil},
		{"one over capacity", &s, 7, Reply{HouseholdID: 7, Attending: true, Pax: 4, SessionID: 3}, before, ErrSessionFull},
		{"declined needs no session", nil, 0, Reply{HouseholdID: 7}, before, nil},
		{"declined with pax", nil, 0, Reply{HouseholdID: 7, Pax: 2}, before, ErrPaxRange},
		{"declined with session", nil, 0, Reply{HouseholdID: 7, SessionID: 3}, before, ErrPaxRange},
		{"zero pax attending", &s, 0, Reply{HouseholdID: 7, Attending: true, Pax: 0, SessionID: 3}, before, ErrPaxRange},
		{"over household limit", &s, 0, Reply{HouseholdID: 7, Attending: true, Pax: 5, SessionID: 3}, before, ErrPaxRange},
		{"no session chosen", nil, 0, Reply{HouseholdID: 7, Attending: true, Pax: 2}, before, ErrNoSession},
		{"session of another event", &other, 0, Reply{HouseholdID: 7, Attending: true, Pax: 2, SessionID: 9}, before, ErrWrongSession},
		{"session id mismatch", &s, 0, Reply{HouseholdID: 7, Attending: true, Pax: 2, SessionID: 4}, before, ErrWrongSession},
		{"at deadline is refused", &s, 0, Reply{HouseholdID: 7, Attending: true, Pax: 1, SessionID: 3}, e.Deadline, ErrDeadlinePassed},
		{"after deadline declined too", nil, 0, Reply{HouseholdID: 7}, e.Deadline.Add(time.Hour), ErrDeadlinePassed},
		{"note too long", nil, 0, Reply{HouseholdID: 7, Note: strings.Repeat("é", MaxNoteLen+1)}, before, ErrNoteTooLong},
		{"note at limit (runes not bytes)", nil, 0, Reply{HouseholdID: 7, Note: strings.Repeat("好", MaxNoteLen)}, before, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Check(e, h, tc.session, tc.taken, tc.r, tc.now)
			if !errors.Is(got, tc.want) {
				t.Fatalf("Check() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSummarize(t *testing.T) {
	sessions := []Session{
		{ID: 1, EventID: 1, Name: "Sesi 1", Capacity: 10},
		{ID: 2, EventID: 1, Name: "Sesi 2", Capacity: 5},
	}
	hs := []Household{
		{ID: 1, Side: SideBride, MaxPax: 4},
		{ID: 2, Side: SideGroom, MaxPax: 4},
		{ID: 3, Side: SideGroom, MaxPax: 2},
		{ID: 4, Side: SideFamily, MaxPax: 6},
		{ID: 5, Side: SideBride, MaxPax: 2},
	}
	replies := []Reply{
		{HouseholdID: 1, Attending: true, Pax: 4, SessionID: 1},
		{HouseholdID: 2, Attending: true, Pax: 3, SessionID: 2},
		{HouseholdID: 3, Attending: false},
		{HouseholdID: 4, Attending: true, Pax: 6, SessionID: 2},  // overbooked by data: Left clamps at 0
		{HouseholdID: 99, Attending: true, Pax: 9, SessionID: 1}, // unknown household ignored
	}
	s := Summarize(sessions, hs, replies)
	if s.Households != 5 || s.Replied != 3+1 || s.Declined != 1 {
		t.Fatalf("counts: %+v", s)
	}
	if s.AttendingPax != 13 {
		t.Fatalf("AttendingPax = %d, want 13", s.AttendingPax)
	}
	if s.AttendingBySide[SideBride] != 4 || s.AttendingBySide[SideGroom] != 3 || s.AttendingBySide[SideFamily] != 6 {
		t.Fatalf("by side: %v", s.AttendingBySide)
	}
	if len(s.NotReplied) != 1 || s.NotReplied[0].ID != 5 {
		t.Fatalf("not replied: %+v", s.NotReplied)
	}
	if s.Sessions[0].Taken != 4 || s.Sessions[0].Left != 6 {
		t.Fatalf("session 1: %+v", s.Sessions[0])
	}
	if s.Sessions[1].Taken != 9 || s.Sessions[1].Left != 0 {
		t.Fatalf("session 2: %+v", s.Sessions[1])
	}
}

func TestNewCode(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 2000; i++ {
		c, err := NewCode()
		if err != nil {
			t.Fatal(err)
		}
		if len(c) != CodeLen {
			t.Fatalf("len(%q) = %d", c, len(c))
		}
		for _, r := range c {
			if !strings.ContainsRune(codeAlphabet, r) {
				t.Fatalf("code %q has %q outside the alphabet", c, r)
			}
		}
		if seen[c] {
			t.Fatalf("duplicate code %q", c)
		}
		seen[c] = true
	}
	for _, bad := range "01OIL" {
		if strings.ContainsRune(codeAlphabet, bad) {
			t.Fatalf("alphabet contains ambiguous %q", bad)
		}
	}
}

func TestNormalizeCode(t *testing.T) {
	if got := NormalizeCode(" abcd-efgh jk "); got != "ABCDEFGHJK" {
		t.Fatalf("NormalizeCode = %q", got)
	}
}

func TestValidSide(t *testing.T) {
	for _, s := range []Side{SideBride, SideGroom, SideFamily} {
		if !ValidSide(s) {
			t.Fatalf("%q should be valid", s)
		}
	}
	if ValidSide("friends") || ValidSide("") {
		t.Fatal("unknown side accepted")
	}
}
