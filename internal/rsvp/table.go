package rsvp

import (
	"errors"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxTableLen is the longest table label (in characters), e.g. "T5" or
// "Meja Pengantin".
const MaxTableLen = 20

// ErrTableLabel means a table label is too long or has characters that are
// not allowed (control characters or broken UTF-8).
var ErrTableLabel = errors.New("rsvp: table label is too long or has characters that are not allowed")

// CleanTable tidies a table label typed by the host: runs of white space
// become one space and the ends are trimmed. An empty result means "no
// table". The cleaned label is returned even with an error, so a form can
// show it again.
func CleanTable(s string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > MaxTableLen || strings.ContainsFunc(s, unicode.IsControl) {
		return s, ErrTableLabel
	}
	return s, nil
}

// MaxSeats is the most seats one table can have. Round banquet tables seat
// 8 to 12; long buffet rows a few dozen.
const MaxSeats = 50

// ErrSeats means a seat count is not a whole number from 1 to MaxSeats.
var ErrSeats = errors.New("rsvp: seats must be a whole number from 1 to 50")

// ParseSeats reads the seat count typed for a table. Empty (or only white
// space) means "no seat count" and gives 0.
func ParseSeats(s string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > MaxSeats {
		return 0, ErrSeats
	}
	return n, nil
}

// TableKey is how table labels are compared: case and runs of white space
// do not matter, so "t5" and "T5 " are the same table.
func TableKey(label string) string {
	return NameKey(label)
}

// TableGroup is one table on the seating list: the households given that
// label, the people expected there (pax of "coming" replies) and the people
// checked in at the door so far.
type TableGroup struct {
	Label      string // as first typed by the host; "" for the unassigned group
	Households []DoorRow
	Expected   int
	Arrived    int
	// Seats is the seat count the host gave the table; 0 when not set.
	Seats int
}

// Free is the seats left for people expected at the table (Seats minus
// Expected); negative when more people are expected than there are seats.
// Only meaningful when Seats > 0.
func (g TableGroup) Free() int { return g.Seats - g.Expected }

// Over is how many expected people have no seat: 0 when they all fit or
// the table has no seat count.
func (g TableGroup) Over() int {
	if g.Seats == 0 {
		return 0
	}
	return max(0, g.Expected-g.Seats)
}

// Fullness says how full a table with a seat count is: "free" (seats left),
// "full" (exactly full) or "over" (more people expected than seats). It is
// "" when the table has no seat count.
func (g TableGroup) Fullness() string {
	switch {
	case g.Seats == 0:
		return ""
	case g.Expected < g.Seats:
		return "free"
	case g.Expected == g.Seats:
		return "full"
	default:
		return "over"
	}
}

// Coming is how many households at the table said they are coming.
func (g TableGroup) Coming() int {
	n := 0
	for _, r := range g.Households {
		if r.Status == StatusAttending {
			n++
		}
	}
	return n
}

// TablePlan is the host's seating view.
type TablePlan struct {
	Tables []TableGroup // in natural label order (T2 before T10)
	// Unassigned holds the households coming without a table. Declined and
	// not-replied households without a table are left out: they need no seat.
	Unassigned TableGroup
	Expected   int // people expected at all tables (not counting Unassigned)
	Arrived    int // people checked in at all tables (not counting Unassigned)
	Seats      int // seats at the tables that have a seat count
	Over       int // tables with more people expected than seats
}

// TableList groups the guest list by table label. arrived maps household ID
// to people checked in; seats maps TableKey of a label to its seat count
// (a key with no household at that table is ignored). Households keep the
// guest list order inside a table.
func TableList(rows []GuestRow, arrived map[int64]int, seats map[string]int) TablePlan {
	var p TablePlan
	idx := map[string]int{}
	for _, gr := range rows {
		r := DoorRow{GuestRow: gr, Arrived: arrived[gr.Household.ID]}
		if gr.Status == StatusAttending {
			r.Expected = gr.Reply.Pax
		}
		key := TableKey(gr.Household.Table)
		var g *TableGroup
		switch i, ok := idx[key]; {
		case key == "" && gr.Status != StatusAttending:
			continue
		case key == "":
			g = &p.Unassigned
		case ok:
			g = &p.Tables[i]
		default:
			idx[key] = len(p.Tables)
			p.Tables = append(p.Tables, TableGroup{Label: gr.Household.Table, Seats: seats[key]})
			g = &p.Tables[len(p.Tables)-1]
		}
		g.Households = append(g.Households, r)
		g.Expected += r.Expected
		g.Arrived += r.Arrived
		if key != "" {
			p.Expected += r.Expected
			p.Arrived += r.Arrived
		}
	}
	for _, g := range p.Tables {
		p.Seats += g.Seats
		if g.Fullness() == "over" {
			p.Over++
		}
	}
	sort.SliceStable(p.Tables, func(i, j int) bool {
		return naturalLess(TableKey(p.Tables[i].Label), TableKey(p.Tables[j].Label))
	})
	return p
}

// naturalLess orders strings with runs of ASCII digits compared as numbers,
// so "t2" < "t10" and "meja 9" < "meja 12".
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := digitRun(a), digitRun(b)
		if da > 0 && db > 0 {
			na, nb := strings.TrimLeft(a[:da], "0"), strings.TrimLeft(b[:db], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[da:], b[db:]
			continue
		}
		ra, sa := utf8.DecodeRuneInString(a)
		rb, sb := utf8.DecodeRuneInString(b)
		if ra != rb {
			return ra < rb
		}
		a, b = a[sa:], b[sb:]
	}
	return len(a) < len(b)
}

func digitRun(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}
