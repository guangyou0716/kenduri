// Package rsvp holds the kenduri domain rules: sessions with a capacity,
// households with a pax limit, and the checks a reply must pass.
// It has no I/O so every rule can be unit tested directly.
package rsvp

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Side is which family a household belongs to (pihak).
type Side string

// Sides a household can belong to.
const (
	SideBride  Side = "bride"  // pihak perempuan
	SideGroom  Side = "groom"  // pihak lelaki
	SideFamily Side = "family" // both families / open house host's own guests
)

// ValidSide reports whether s is a known side.
func ValidSide(s Side) bool {
	switch s {
	case SideBride, SideGroom, SideFamily:
		return true
	}
	return false
}

// Event is one kenduri or open house.
type Event struct {
	ID       int64
	Name     string
	Venue    string
	Date     string    // YYYY-MM-DD in Malaysia time
	Deadline time.Time // replies are refused at or after this instant
}

// Session is a time window guests can choose, with a pax capacity.
type Session struct {
	ID       int64
	EventID  int64
	Name     string // e.g. "Sesi 1"
	Starts   string // HH:MM
	Ends     string // HH:MM
	Capacity int    // maximum attending pax in this session
}

// Household is one invitation: a family or group sharing one link.
type Household struct {
	ID      int64
	EventID int64
	Code    string // secret invite code used in the guest link
	Name    string
	Side    Side
	MaxPax  int // most people this invitation covers
	// Table is the host's seating label (say "T5"); empty when none is set.
	Table string
}

// Reply is a household's current answer. There is at most one per household;
// a new answer replaces the old one.
type Reply struct {
	HouseholdID int64
	Attending   bool
	Pax         int   // 0 when not attending
	SessionID   int64 // 0 when not attending
	Note        string
	Diet        Diet // zero when not attending
	UpdatedAt   time.Time
}

// Errors returned by Check. Callers can match them with errors.Is.
var (
	ErrDeadlinePassed = errors.New("rsvp: the reply deadline has passed")
	ErrPaxRange       = errors.New("rsvp: number of guests is outside the allowed range")
	ErrNoSession      = errors.New("rsvp: choose a session")
	ErrWrongSession   = errors.New("rsvp: session does not belong to this event")
	ErrSessionFull    = errors.New("rsvp: not enough places left in this session")
	ErrNoteTooLong    = errors.New("rsvp: note is too long")
)

// MaxNoteLen is the longest note (in characters) a household can leave.
const MaxNoteLen = 300

// Check validates reply r from household h for event e at time now.
// session is the chosen session (nil when not attending) and takenByOthers
// is the attending pax already booked in that session by OTHER households,
// so a household changing its own answer is not counted twice.
// The store must call Check inside the same transaction that reads
// takenByOthers and writes the reply, otherwise two replies could overbook.
func Check(e Event, h Household, session *Session, takenByOthers int, r Reply, now time.Time) error {
	if !now.Before(e.Deadline) {
		return ErrDeadlinePassed
	}
	if len([]rune(r.Note)) > MaxNoteLen {
		return ErrNoteTooLong
	}
	if !r.Attending {
		if r.Pax != 0 || r.SessionID != 0 {
			return ErrPaxRange
		}
		return CheckDiet(r.Diet, false, 0)
	}
	if r.Pax < 1 || r.Pax > h.MaxPax {
		return ErrPaxRange
	}
	if err := CheckDiet(r.Diet, true, r.Pax); err != nil {
		return err
	}
	if r.SessionID == 0 || session == nil {
		return ErrNoSession
	}
	if session.ID != r.SessionID || session.EventID != e.ID || h.EventID != e.ID {
		return ErrWrongSession
	}
	if takenByOthers+r.Pax > session.Capacity {
		return ErrSessionFull
	}
	return nil
}

// SessionCount is the headcount for one session.
type SessionCount struct {
	Session Session
	Taken   int
	Left    int
}

// Summary is what the host dashboard shows.
type Summary struct {
	Sessions        []SessionCount
	AttendingBySide map[Side]int
	AttendingPax    int
	Households      int
	Replied         int
	Declined        int
	NotReplied      []Household
}

// Summarize builds the headcount from sessions, households and replies.
// Replies for unknown households are ignored.
func Summarize(sessions []Session, households []Household, replies []Reply) Summary {
	byHousehold := make(map[int64]Reply, len(replies))
	for _, r := range replies {
		byHousehold[r.HouseholdID] = r
	}
	taken := map[int64]int{}
	s := Summary{AttendingBySide: map[Side]int{}, Households: len(households)}
	for _, h := range households {
		r, ok := byHousehold[h.ID]
		if !ok {
			s.NotReplied = append(s.NotReplied, h)
			continue
		}
		s.Replied++
		if !r.Attending {
			s.Declined++
			continue
		}
		taken[r.SessionID] += r.Pax
		s.AttendingPax += r.Pax
		s.AttendingBySide[h.Side] += r.Pax
	}
	for _, se := range sessions {
		t := taken[se.ID]
		left := se.Capacity - t
		if left < 0 {
			left = 0
		}
		s.Sessions = append(s.Sessions, SessionCount{Session: se, Taken: t, Left: left})
	}
	return s
}

// codeAlphabet leaves out 0/O, 1/I/L so codes read clearly over the phone.
const codeAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

// CodeLen is the length of an invite code (31^10, about 8e14 codes).
const CodeLen = 10

// NewCode returns a random invite code from crypto/rand.
func NewCode() (string, error) {
	b := make([]byte, CodeLen)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("rsvp: invite code: %w", err)
	}
	var sb strings.Builder
	for _, c := range b {
		// 248 = 8*31: rejecting bytes >= 248 would be unbiased; the tiny bias
		// of a plain modulo is avoided by redrawing those bytes.
		for c >= 248 {
			var one [1]byte
			if _, err := rand.Read(one[:]); err != nil {
				return "", fmt.Errorf("rsvp: invite code: %w", err)
			}
			c = one[0]
		}
		sb.WriteByte(codeAlphabet[int(c)%len(codeAlphabet)])
	}
	return sb.String(), nil
}

// NormalizeCode upper-cases a typed code and drops spaces and dashes.
func NormalizeCode(s string) string {
	s = strings.ToUpper(s)
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return r
	}, s)
}
