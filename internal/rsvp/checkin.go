package rsvp

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// ErrArrivedRange means the number of people checked in at the door is below
// zero or above the invitation's limit.
var ErrArrivedRange = errors.New("rsvp: arrived count is outside the allowed range")

// MaxDoorQuery is the longest search the door page accepts (in characters).
const MaxDoorQuery = 80

// CheckArrived checks how many people of household h the host marks as
// arrived. 0 means "not arrived" (undo). The hard limit is the invitation's
// MaxPax: a household that replied "coming, 3" may still turn up with one
// more, so the door page warns about that but does not refuse it.
func CheckArrived(h Household, arrived int) error {
	if arrived < 0 || arrived > h.MaxPax {
		return ErrArrivedRange
	}
	return nil
}

// DoorRow is one household on the door check-in list.
type DoorRow struct {
	GuestRow
	Expected int // people in a "coming" reply; 0 otherwise
	Arrived  int // people checked in so far
}

// OverReply is how many more people arrived than the household said were
// coming (0 when not more).
func (d DoorRow) OverReply() int {
	if d.Arrived > d.Expected {
		return d.Arrived - d.Expected
	}
	return 0
}

// Suggested is the number pre-filled in the check-in box: what is already
// checked in, else the reply, else 1.
func (d DoorRow) Suggested() int {
	switch {
	case d.Arrived > 0:
		return d.Arrived
	case d.Expected > 0:
		return d.Expected
	}
	return 1
}

// DoorCount is arrived vs expected for one session. Session is nil for the
// "no booking" line: households that had declined or not replied but came.
type DoorCount struct {
	Session  *Session
	Expected int
	Arrived  int
}

// Door is the running headcount at the door.
type Door struct {
	Rows             []DoorRow // households matching the search, in list order
	Counts           []DoorCount
	Expected         int
	Arrived          int
	HouseholdsIn     int // households with at least one person checked in
	HouseholdsWanted int // households with a "coming" reply
}

// DoorList builds the door view. Totals cover every household; only Rows
// are filtered by query (see MatchDoor). arrived maps household ID to people
// checked in; entries for unknown households are ignored.
func DoorList(sessions []Session, rows []GuestRow, arrived map[int64]int, query string) Door {
	var d Door
	idx := make(map[int64]int, len(sessions))
	for i := range sessions {
		idx[sessions[i].ID] = i
		d.Counts = append(d.Counts, DoorCount{Session: &sessions[i]})
	}
	var walkIns DoorCount
	for _, gr := range rows {
		r := DoorRow{GuestRow: gr, Arrived: arrived[gr.Household.ID]}
		bucket := &walkIns
		if gr.Status == StatusAttending {
			r.Expected = gr.Reply.Pax
			d.HouseholdsWanted++
			if i, ok := idx[gr.Reply.SessionID]; ok {
				bucket = &d.Counts[i]
			}
		}
		bucket.Expected += r.Expected
		bucket.Arrived += r.Arrived
		d.Expected += r.Expected
		d.Arrived += r.Arrived
		if r.Arrived > 0 {
			d.HouseholdsIn++
		}
		if MatchDoor(gr.Household, query) {
			d.Rows = append(d.Rows, r)
		}
	}
	if walkIns.Expected > 0 || walkIns.Arrived > 0 {
		d.Counts = append(d.Counts, walkIns)
	}
	return d
}

// NormalizeDoorQuery trims a typed search and cuts it to MaxDoorQuery
// characters.
func NormalizeDoorQuery(q string) string {
	q = strings.Join(strings.Fields(q), " ")
	if utf8.RuneCountInString(q) > MaxDoorQuery {
		q = string([]rune(q)[:MaxDoorQuery])
	}
	return q
}

// MatchDoor reports whether household h matches a door search: any part of
// the name (ignoring case and extra spaces), the whole table label (ignoring
// case, so "t5" finds table T5 but not T50), or the start of the invite code
// (typed with or without dashes, at least 4 characters). An empty query
// matches everyone.
func MatchDoor(h Household, query string) bool {
	q := NameKey(query)
	if q == "" {
		return true
	}
	if strings.Contains(NameKey(h.Name), q) {
		return true
	}
	if t := TableKey(h.Table); t != "" && t == q {
		return true
	}
	c := NormalizeCode(query)
	return len(c) >= 4 && strings.HasPrefix(h.Code, c)
}
