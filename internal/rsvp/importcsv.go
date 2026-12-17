package rsvp

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Import limits keep one upload small enough to check and show on a phone.
const (
	MaxImportBytes = 64 << 10 // largest CSV file accepted
	MaxImportRows  = 500      // most households in one file
)

// Whole-file errors from ParseHouseholdsCSV.
var (
	ErrImportEmpty    = errors.New("rsvp: the file has no rows")
	ErrImportTooBig   = fmt.Errorf("rsvp: the file is larger than %d KB", MaxImportBytes>>10)
	ErrImportTooMany  = fmt.Errorf("rsvp: the file has more than %d households", MaxImportRows)
	ErrImportEncoding = errors.New("rsvp: the file is not UTF-8 text")
	ErrImportHeader   = errors.New("rsvp: the first row must name the columns household, side and invited_pax")
)

// ImportRow is one data row of an import file, checked.
type ImportRow struct {
	Line      int       // line number in the file (the header is line 1)
	Name      string    // as typed (trimmed), shown in the preview
	Side      string    // as typed (trimmed)
	MaxPax    string    // as typed (trimmed)
	Household Household // filled when Problem is empty
	Problem   string    // why this row will be skipped (English); empty when ready
	// ProblemCode names the problem for translation (one of the Problem*
	// constants); DupLine is the earlier line for ProblemDuplicate.
	ProblemCode string
	DupLine     int
}

// Row problem codes, so the web layer can word them in the host's language.
const (
	ProblemFormula   = "formula"
	ProblemSide      = "side"
	ProblemName      = "name"
	ProblemPax       = "pax"
	ProblemListed    = "listed"
	ProblemDuplicate = "dup"
	ProblemOther     = "other"
)

// Ready reports whether the row will be imported.
func (r ImportRow) Ready() bool { return r.Problem == "" }

// ImportPreview is the result of checking a whole file.
type ImportPreview struct {
	Rows  []ImportRow
	Ready int // rows that will be imported
}

// Households returns the rows that will be imported, in file order.
func (p ImportPreview) Households() []Household {
	var out []Household
	for _, r := range p.Rows {
		if r.Ready() {
			out = append(out, r.Household)
		}
	}
	return out
}

// headerAliases maps accepted column titles to the three columns we read.
// The guest list export (household, side, invited_pax, ...) is accepted as is.
var headerAliases = map[string]string{
	"household": "name", "name": "name", "household_name": "name", "nama": "name",
	"side": "side", "pihak": "side",
	"invited_pax": "pax", "max_pax": "pax", "pax": "pax", "people": "pax",
}

// sideAliases are the words a host may type for a side, lower case.
var sideAliases = map[string]Side{
	"bride": SideBride, "perempuan": SideBride, "pihak perempuan": SideBride,
	"groom": SideGroom, "lelaki": SideGroom, "pihak lelaki": SideGroom,
	"family": SideFamily, "both": SideFamily, "keluarga": SideFamily,
}

// NameKey is how household names are compared for duplicates: spaces
// collapsed and case folded.
func NameKey(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}

// ParseHouseholdsCSV checks a host's CSV file of households for eventID.
// existing holds NameKey of every household already invited; such rows and
// repeated names inside the file are reported, not imported. Rows with a
// problem are kept in the preview so the host sees what will be skipped.
func ParseHouseholdsCSV(eventID int64, data []byte, existing map[string]bool) (ImportPreview, error) {
	var p ImportPreview
	if len(data) > MaxImportBytes {
		return p, ErrImportTooBig
	}
	data = bytes.TrimPrefix(data, []byte("\ufeff")) // Excel's "CSV UTF-8" adds a BOM
	if !utf8.Valid(data) {
		return p, ErrImportEncoding
	}
	cr := csv.NewReader(bytes.NewReader(data))
	cr.FieldsPerRecord = -1
	header, err := cr.Read()
	if errors.Is(err, io.EOF) {
		return p, ErrImportEmpty
	}
	if err != nil {
		return p, fmt.Errorf("rsvp: the file is not valid CSV (%w)", err)
	}
	col := map[string]int{}
	for i, h := range header {
		if key, ok := headerAliases[strings.ToLower(strings.TrimSpace(h))]; ok {
			if _, dup := col[key]; !dup {
				col[key] = i
			}
		}
	}
	if len(col) != 3 {
		return p, ErrImportHeader
	}
	cell := func(rec []string, key string) string {
		if i := col[key]; i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}
	seen := map[string]int{}
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return ImportPreview{}, fmt.Errorf("rsvp: the file is not valid CSV (%w)", err)
		}
		line, _ := cr.FieldPos(0)
		if strings.TrimSpace(strings.Join(rec, "")) == "" {
			continue // a row of empty cells
		}
		if len(p.Rows) == MaxImportRows {
			return ImportPreview{}, ErrImportTooMany
		}
		row := ImportRow{Line: line, Name: unguard(cell(rec, "name")), Side: cell(rec, "side"), MaxPax: cell(rec, "pax")}
		row.Household, row.ProblemCode, row.Problem = checkImportRow(eventID, row, existing, seen)
		if row.ProblemCode == ProblemDuplicate {
			row.DupLine = seen[NameKey(row.Name)]
		}
		if row.Ready() {
			seen[NameKey(row.Household.Name)] = line
			p.Ready++
		}
		p.Rows = append(p.Rows, row)
	}
	if len(p.Rows) == 0 {
		return p, ErrImportEmpty
	}
	return p, nil
}

// unguard undoes the export's spreadsheet guard: a leading apostrophe before
// a formula character.
func unguard(v string) string {
	if len(v) > 1 && v[0] == '\'' && strings.ContainsRune("=+-@", rune(v[1])) {
		return v[1:]
	}
	return v
}

func checkImportRow(eventID int64, row ImportRow, existing map[string]bool, seen map[string]int) (Household, string, string) {
	if row.Name != "" && strings.ContainsRune("=+-@", rune(row.Name[0])) {
		return Household{}, ProblemFormula, "Name starts with = + - or @ (a spreadsheet formula). Remove that character."
	}
	side, ok := sideAliases[strings.ToLower(strings.Join(strings.Fields(row.Side), " "))]
	if !ok && row.Side != "" {
		return Household{}, ProblemSide, "Side must be bride, groom or family."
	}
	pax, err := strconv.Atoi(row.MaxPax)
	if err != nil {
		pax = 0
	}
	h, err := NewHousehold(eventID, row.Name, side, pax)
	switch {
	case errors.Is(err, ErrHouseholdName):
		return Household{}, ProblemName, fmt.Sprintf("Name is missing or longer than %d characters.", MaxHouseholdName)
	case errors.Is(err, ErrSide):
		return Household{}, ProblemSide, "Side must be bride, groom or family."
	case errors.Is(err, ErrMaxPax):
		return Household{}, ProblemPax, fmt.Sprintf("Number of people must be a whole number from 1 to %d.", MaxPaxPerHousehold)
	case err != nil:
		return Household{}, ProblemOther, err.Error()
	}
	key := NameKey(h.Name)
	if existing[key] {
		return Household{}, ProblemListed, "Already on the guest list."
	}
	if first, dup := seen[key]; dup {
		return Household{}, ProblemDuplicate, fmt.Sprintf("Same name as line %d.", first)
	}
	return h, "", ""
}

// EncodeImport writes ready households as a small CSV (household, side,
// invited_pax) so the confirm step can send them back to be checked again.
func EncodeImport(hs []Household) string {
	var b strings.Builder
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"household", "side", "invited_pax"})
	for _, h := range hs {
		_ = w.Write([]string{h.Name, string(h.Side), strconv.Itoa(h.MaxPax)})
	}
	w.Flush()
	return b.String()
}
