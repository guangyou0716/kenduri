package rsvp

import (
	"errors"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// DietTag is one dietary need a caterer plans for. The food at a kenduri is
// assumed to be halal already, so halal is not a tag.
type DietTag string

// Dietary tags, in the order pages and the CSV show them.
const (
	DietVegetarian DietTag = "vegetarian"
	DietNoBeef     DietTag = "no_beef"
	DietNoSeafood  DietTag = "no_seafood" // seafood or shellfish allergy
	DietNutAllergy DietTag = "nut_allergy"
)

// DietTags lists every tag in display order.
var DietTags = []DietTag{DietVegetarian, DietNoBeef, DietNoSeafood, DietNutAllergy}

// MaxDietOther is the longest "other dietary needs" text, in characters.
const MaxDietOther = 100

// Errors for dietary details. Callers can match them with errors.Is.
var (
	ErrDietPax   = errors.New("rsvp: a dietary count is below 0 or above the number of people coming")
	ErrDietOther = errors.New("rsvp: other dietary needs is too long or has control characters")
)

// Diet is how many people of a coming household need each dietary tag, plus
// a short free text for anything else. One person can be counted under more
// than one tag (a vegetarian with a nut allergy).
type Diet struct {
	Vegetarian int
	NoBeef     int
	NoSeafood  int
	NutAllergy int
	Other      string
}

// Count returns the number of people for tag t (0 for an unknown tag).
func (d Diet) Count(t DietTag) int {
	switch t {
	case DietVegetarian:
		return d.Vegetarian
	case DietNoBeef:
		return d.NoBeef
	case DietNoSeafood:
		return d.NoSeafood
	case DietNutAllergy:
		return d.NutAllergy
	}
	return 0
}

// Set stores n people for tag t; an unknown tag is ignored.
func (d *Diet) Set(t DietTag, n int) {
	switch t {
	case DietVegetarian:
		d.Vegetarian = n
	case DietNoBeef:
		d.NoBeef = n
	case DietNoSeafood:
		d.NoSeafood = n
	case DietNutAllergy:
		d.NutAllergy = n
	}
}

// Empty reports whether no count and no other text is set.
func (d Diet) Empty() bool { return d == Diet{} }

// CleanDietOther collapses runs of white space (including line breaks) to one
// space and trims the ends, so the text stays one CSV-friendly line.
func CleanDietOther(s string) string { return strings.Join(strings.Fields(s), " ") }

// CheckDiet validates d for a reply. A household that is not coming has no
// dietary needs; a coming one can count at most pax people per tag.
func CheckDiet(d Diet, attending bool, pax int) error {
	if utf8.RuneCountInString(d.Other) > MaxDietOther || strings.ContainsFunc(d.Other, unicode.IsControl) {
		return ErrDietOther
	}
	if !attending {
		if !d.Empty() {
			return ErrDietPax
		}
		return nil
	}
	for _, t := range DietTags {
		if n := d.Count(t); n < 0 || n > pax {
			return ErrDietPax
		}
	}
	return nil
}

// DietTotals adds up dietary counts.
type DietTotals struct {
	Pax    int // people coming (the caterer's base number)
	Counts Diet
	Others int // households that wrote other dietary needs
}

// Add counts one coming household's reply.
func (t *DietTotals) Add(r Reply) {
	t.Pax += r.Pax
	for _, tag := range DietTags {
		t.Counts.Set(tag, t.Counts.Count(tag)+r.Diet.Count(tag))
	}
	if r.Diet.Other != "" {
		t.Others++
	}
}

// DietSession is the dietary totals of one session.
type DietSession struct {
	Session Session
	DietTotals
}

// DietRow is one coming household with dietary needs or a note.
type DietRow struct {
	Household Household
	Session   *Session // nil when the session is unknown
	Reply     Reply
}

// DietReport is what the caterer needs: totals per session and overall, and
// the households behind them.
type DietReport struct {
	Sessions []DietSession
	Total    DietTotals
	Rows     []DietRow // coming households with dietary needs or a note, by session then name
}

// Dietary builds the caterer's report from the guest list. Only coming
// households count. Households with only a note are listed too, because
// replies saved before dietary details existed kept them in the note.
func Dietary(sessions []Session, rows []GuestRow) DietReport {
	rep := DietReport{}
	index := make(map[int64]int, len(sessions))
	for i, se := range sessions {
		index[se.ID] = i
		rep.Sessions = append(rep.Sessions, DietSession{Session: se})
	}
	for _, row := range rows {
		if row.Status != StatusAttending {
			continue
		}
		rep.Total.Add(row.Reply)
		if i, ok := index[row.Reply.SessionID]; ok {
			rep.Sessions[i].Add(row.Reply)
		}
		if !row.Reply.Diet.Empty() || row.Reply.Note != "" {
			rep.Rows = append(rep.Rows, DietRow{Household: row.Household, Session: row.Session, Reply: row.Reply})
		}
	}
	// Stable keeps the guest list's name order inside a session.
	sort.SliceStable(rep.Rows, func(a, b int) bool {
		ia, oka := sessionOrder(index, rep.Rows[a].Session)
		ib, okb := sessionOrder(index, rep.Rows[b].Session)
		if oka != okb {
			return oka
		}
		return ia < ib
	})
	return rep
}

func sessionOrder(index map[int64]int, s *Session) (int, bool) {
	if s == nil {
		return 0, false
	}
	i, ok := index[s.ID]
	return i, ok
}
