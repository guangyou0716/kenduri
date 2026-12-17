package rsvp

import (
	"errors"
	"sort"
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
}

// TableList groups the guest list by table label. arrived maps household ID
// to people checked in; households keep the guest list order inside a table.
func TableList(rows []GuestRow, arrived map[int64]int) TablePlan {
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
			p.Tables = append(p.Tables, TableGroup{Label: gr.Household.Table})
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
