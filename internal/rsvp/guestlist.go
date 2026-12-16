package rsvp

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits for a household typed in by the host.
const (
	MaxHouseholdName   = 80
	MaxPaxPerHousehold = 30
)

// Errors from NewHousehold.
var (
	ErrHouseholdName = errors.New("rsvp: household name is empty, too long or has control characters")
	ErrSide          = errors.New("rsvp: unknown side")
	ErrMaxPax        = errors.New("rsvp: pax limit is out of range")
)

// NewHousehold checks what a host typed for a new invitation. Runs of
// spaces in the name are collapsed and the ends trimmed.
func NewHousehold(eventID int64, name string, side Side, maxPax int) (Household, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > MaxHouseholdName || strings.ContainsFunc(name, unicode.IsControl) {
		return Household{}, ErrHouseholdName
	}
	if !ValidSide(side) {
		return Household{}, ErrSide
	}
	if maxPax < 1 || maxPax > MaxPaxPerHousehold {
		return Household{}, ErrMaxPax
	}
	return Household{EventID: eventID, Name: name, Side: side, MaxPax: maxPax}, nil
}

// Status is where an invitation stands.
type Status string

// Invitation statuses.
const (
	StatusAttending Status = "attending"
	StatusDeclined  Status = "declined"
	StatusWaiting   Status = "not replied"
)

// GuestRow is one household with its reply, for the host's guest list.
type GuestRow struct {
	Household Household
	Status    Status
	Reply     Reply    // zero when not replied
	Session   *Session // the booked session; nil unless attending in a known session
}

// GuestList joins households with their replies, keeping the households'
// order. Replies for unknown households are ignored.
func GuestList(sessions []Session, households []Household, replies []Reply) []GuestRow {
	byHousehold := make(map[int64]Reply, len(replies))
	for _, r := range replies {
		byHousehold[r.HouseholdID] = r
	}
	byID := make(map[int64]*Session, len(sessions))
	for i := range sessions {
		byID[sessions[i].ID] = &sessions[i]
	}
	rows := make([]GuestRow, 0, len(households))
	for _, h := range households {
		row := GuestRow{Household: h, Status: StatusWaiting}
		if r, ok := byHousehold[h.ID]; ok {
			row.Reply = r
			row.Status = StatusDeclined
			if r.Attending {
				row.Status = StatusAttending
				row.Session = byID[r.SessionID]
			}
		}
		rows = append(rows, row)
	}
	return rows
}
