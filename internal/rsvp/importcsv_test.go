package rsvp

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestParseHouseholdsCSV(t *testing.T) {
	data := "\ufeffHousehold , Side,invited_pax,status\r\n" +
		"Keluarga  Encik Contoh,groom,4,ignored\r\n" +
		",,,\r\n" + // a row of empty cells is skipped
		"\"Rakan, sekerja\",Pihak Perempuan,2\r\n" +
		"'=Kak Long,family,3\r\n" + // the export's formula guard is undone, then refused
		"张家 · 陈家,keluarga,30\r\n" +
		"keluarga encik CONTOH,bride,2\r\n" +
		"Jiran Demo,bride,2\r\n" +
		"No side,,2\r\n" +
		"Bad side,ayah,2\r\n" +
		"Too many,bride,31\r\n" +
		"Not a number,bride,dua\r\n" +
		",bride,2\r\n" +
		"@SUM(A1),bride,2\r\n" +
		strings.Repeat("x", MaxHouseholdName+1) + ",bride,2\r\n"
	p, err := ParseHouseholdsCSV(7, []byte(data), map[string]bool{"jiran demo": true})
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		line    int
		name    string
		problem string
		code    string
	}{
		{2, "Keluarga Encik Contoh", "", ""},
		{4, "Rakan, sekerja", "", ""},
		{5, "=Kak Long", "formula", ProblemFormula},
		{6, "张家 · 陈家", "", ""},
		{7, "", "Same name as line 2.", ProblemDuplicate},
		{8, "", "Already on the guest list.", ProblemListed},
		{9, "", "Side must be", ProblemSide},
		{10, "", "Side must be", ProblemSide},
		{11, "", "from 1 to 30", ProblemPax},
		{12, "", "from 1 to 30", ProblemPax},
		{13, "", "Name is missing", ProblemName},
		{14, "", "formula", ProblemFormula},
		{15, "", "Name is missing or longer than 80", ProblemName},
	}
	if len(p.Rows) != len(want) {
		t.Fatalf("got %d rows, want %d: %+v", len(p.Rows), len(want), p.Rows)
	}
	for i, w := range want {
		r := p.Rows[i]
		if r.Line != w.line || (w.problem == "") != r.Ready() || !strings.Contains(r.Problem, w.problem) {
			t.Errorf("row %d: line %d problem %q, want line %d problem containing %q", i, r.Line, r.Problem, w.line, w.problem)
		}
		if r.ProblemCode != w.code {
			t.Errorf("row %d: problem code %q, want %q", i, r.ProblemCode, w.code)
		}
		if wantDup := map[bool]int{true: 2}[w.code == ProblemDuplicate]; r.DupLine != wantDup {
			t.Errorf("row %d: dup line %d, want %d", i, r.DupLine, wantDup)
		}
		if w.name != "" && r.Ready() && r.Household.Name != w.name {
			t.Errorf("row %d name %q, want %q", i, r.Household.Name, w.name)
		}
		if w.name != "" && !r.Ready() && r.Name != w.name {
			t.Errorf("row %d shown name %q, want %q", i, r.Name, w.name)
		}
	}
	if p.Ready != 3 {
		t.Errorf("ready %d, want 3", p.Ready)
	}
	hs := p.Households()
	if len(hs) != 3 || hs[0] != (Household{EventID: 7, Name: "Keluarga Encik Contoh", Side: SideGroom, MaxPax: 4}) ||
		hs[1].Side != SideBride || hs[2].Side != SideFamily || hs[2].MaxPax != 30 {
		t.Errorf("households %+v", hs)
	}
}

func TestParseHouseholdsCSVFileErrors(t *testing.T) {
	head := "household,side,invited_pax\n"
	cases := map[string]struct {
		data string
		want error
	}{
		"empty file":     {"", ErrImportEmpty},
		"header only":    {head, ErrImportEmpty},
		"only blanks":    {head + ",,\n,,\n", ErrImportEmpty},
		"missing column": {"household,side\nA,bride\n", ErrImportHeader},
		"unknown titles": {"a,b,c\nA,bride,2\n", ErrImportHeader},
		"not utf-8":      {head + "Caf\xe9,bride,2\n", ErrImportEncoding},
		"too big":        {head + strings.Repeat("x", MaxImportBytes), ErrImportTooBig},
		"too many rows":  {head + strings.Repeat("A,bride,2\n", MaxImportRows+1), ErrImportTooMany},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseHouseholdsCSV(1, []byte(c.data), nil); !errors.Is(err, c.want) {
				t.Errorf("err %v, want %v", err, c.want)
			}
		})
	}
	if _, err := ParseHouseholdsCSV(1, []byte(head+"\"A,bride,2\n"), nil); err == nil || !strings.Contains(err.Error(), "not valid CSV") {
		t.Errorf("stray quote: err %v", err)
	}
	// Exactly the row limit is fine (same names are reported, not fatal).
	var b strings.Builder
	b.WriteString(head)
	for i := 0; i < MaxImportRows; i++ {
		fmt.Fprintf(&b, "Keluarga %d,bride,2\n", i)
	}
	if p, err := ParseHouseholdsCSV(1, []byte(b.String()), nil); err != nil || p.Ready != MaxImportRows {
		t.Errorf("%d rows: ready %d err %v", MaxImportRows, p.Ready, err)
	}
}

func TestEncodeImportRoundTrip(t *testing.T) {
	hs := []Household{
		{EventID: 3, Name: "Keluarga \"Pak\" Abu, Kampung Baru", Side: SideGroom, MaxPax: 5},
		{EventID: 3, Name: "陈家", Side: SideFamily, MaxPax: 1},
	}
	p, err := ParseHouseholdsCSV(3, []byte(EncodeImport(hs)), nil)
	if err != nil || p.Ready != 2 {
		t.Fatalf("ready %d err %v", p.Ready, err)
	}
	for i, h := range p.Households() {
		if h != hs[i] {
			t.Errorf("row %d: %+v, want %+v", i, h, hs[i])
		}
	}
}
