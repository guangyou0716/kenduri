package i18n

import (
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

var placeholder = regexp.MustCompile(`\{[a-z]+\}`)

func placeholders(s string) string {
	p := placeholder.FindAllString(s, -1)
	sort.Strings(p)
	return strings.Join(p, " ")
}

// TestCatalogComplete fails when any language misses a key another language
// has, has an empty message, or uses different placeholders than English.
func TestCatalogComplete(t *testing.T) {
	if len(catalog) != len(All) {
		t.Fatalf("catalog has %d languages, All has %d", len(catalog), len(All))
	}
	union := map[string]bool{}
	for _, l := range All {
		if _, ok := catalog[l]; !ok {
			t.Fatalf("no catalog for %s", l)
		}
		for k := range catalog[l] {
			union[k] = true
		}
	}
	for k := range union {
		for _, l := range All {
			msg, ok := catalog[l][k]
			if !ok {
				t.Errorf("%s: missing key %q", l, k)
				continue
			}
			if strings.TrimSpace(msg) == "" && k != "list.sep" {
				t.Errorf("%s: empty message for %q", l, k)
			}
			if got, want := placeholders(msg), placeholders(catalog[EN][k]); got != want {
				t.Errorf("%s %q: placeholders %q, English has %q", l, k, got, want)
			}
		}
		// Every plural key has both forms.
		if base, ok := strings.CutSuffix(k, ".one"); ok && !union[base+".other"] {
			t.Errorf("%q has no .other form", k)
		}
		if base, ok := strings.CutSuffix(k, ".other"); ok && !union[base+".one"] {
			t.Errorf("%q has no .one form", k)
		}
	}
}

func TestParse(t *testing.T) {
	for in, want := range map[string]Lang{
		"en": EN, "EN": EN, "en-GB": EN, "ms": MS, "ms-MY": MS, "zsm": MS, " ms ": MS,
		"zh": ZH, "zh-CN": ZH, "zh-Hans-MY": ZH, "zh_TW": ZH, "zh-Hant": ZH,
	} {
		if got, ok := Parse(in); !ok || got != want {
			t.Errorf("Parse(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "id", "ta", "fr", "*", "-", "english", "<script>"} {
		if got, ok := Parse(in); ok {
			t.Errorf("Parse(%q) = %q, want no match", in, got)
		}
	}
}

func TestFromAcceptLanguage(t *testing.T) {
	cases := []struct {
		header string
		want   Lang
		ok     bool
	}{
		{"ms-MY,ms;q=0.9,en-US;q=0.8,en;q=0.7", MS, true},
		{"zh-CN,zh;q=0.9", ZH, true},
		{"en-US,en;q=0.9,zh-CN;q=0.8", EN, true},
		{"en;q=0.5, zh;q=0.8", ZH, true},        // q beats order
		{"fr-FR, ta;q=0.9, ms;q=0.3", MS, true}, // first supported one
		{"zh;q=0, en;q=0.1", EN, true},          // q=0 means "not this"
		{"ms;q=0.7, zh;q=0.7", MS, true},        // tie keeps header order
		{"zh;q=abc, ms;q=0.2", MS, true},        // bad q counts as 0
		{"zh;q=2, ms;q=0.2", MS, true},          // out-of-range q counts as 0
		{"fr, de", "", false},
		{"", "", false},
		{"*", "", false},
		{strings.Repeat("fr,", 40) + "zh", "", false}, // entries past the bound are ignored
	}
	for _, c := range cases {
		got, ok := FromAcceptLanguage(c.header)
		if got != c.want || ok != c.ok {
			t.Errorf("FromAcceptLanguage(%q) = %q, %v; want %q, %v", c.header, got, ok, c.want, c.ok)
		}
	}
}

func TestNegotiate(t *testing.T) {
	cases := []struct {
		explicit, cookie, accept string
		want                     Lang
	}{
		{"", "", "", EN},
		{"", "", "fr", EN},
		{"", "", "zh-CN,zh;q=0.9", ZH},
		{"", "ms", "zh-CN", MS}, // cookie beats the browser
		{"zh", "ms", "en", ZH},  // explicit beats the cookie
		{"xx", "ms", "zh", MS},  // a bad ?lang= is ignored
		{"", "xx", "ms-MY", MS}, // a bad cookie is ignored
		{"EN", "zh", "zh", EN},
	}
	for _, c := range cases {
		if got := Negotiate(c.explicit, c.cookie, c.accept); got != c.want {
			t.Errorf("Negotiate(%q, %q, %q) = %q, want %q", c.explicit, c.cookie, c.accept, got, c.want)
		}
	}
}

func TestTagsAndNames(t *testing.T) {
	want := map[Lang][2]string{EN: {"en", "English"}, MS: {"ms", "Bahasa Melayu"}, ZH: {"zh-Hans", "中文"}}
	for _, l := range All {
		if l.Tag() != want[l][0] || l.Name() != want[l][1] {
			t.Errorf("%s: tag %q name %q", l, l.Tag(), l.Name())
		}
	}
}

func TestPlurals(t *testing.T) {
	cases := []struct {
		lang Lang
		n    int
		pax  string
		left string
	}{
		{EN, 0, "0 people", "0 places left"},
		{EN, 1, "1 person", "1 place left"},
		{EN, 2, "2 people", "2 places left"},
		{MS, 1, "1 orang", "Tinggal 1 tempat"},
		{MS, 5, "5 orang", "Tinggal 5 tempat"},
		{ZH, 1, "1 人", "还剩 1 个名额"},
		{ZH, 21, "21 人", "还剩 21 个名额"},
	}
	for _, c := range cases {
		p := For(c.lang)
		if got := p.Pax(c.n); got != c.pax {
			t.Errorf("%s Pax(%d) = %q, want %q", c.lang, c.n, got, c.pax)
		}
		if got := p.N("left", c.n); got != c.left {
			t.Errorf("%s left(%d) = %q, want %q", c.lang, c.n, got, c.left)
		}
	}
}

// Only English has a separate "one" form; Malay and Chinese never inflect.
func TestPluralForm(t *testing.T) {
	for _, n := range []int{0, 1, 2, 11, 21} {
		want := "other"
		if n == 1 {
			want = "one"
		}
		if got := pluralForm(EN, n); got != want {
			t.Errorf("en %d: %q", n, got)
		}
		for _, l := range []Lang{MS, ZH} {
			if got := pluralForm(l, n); got != "other" {
				t.Errorf("%s %d: %q", l, n, got)
			}
		}
	}
}

func TestPrinterT(t *testing.T) {
	if got := For(MS).T("greet.upto", "pax", "4 orang"); got != "maksimum 4 orang" {
		t.Errorf("got %q", got)
	}
	if got := For(ZH).T("session.time", "name", "Sesi 1", "from", "11:00", "to", "13:00"); got != "Sesi 1（11:00–13:00）" {
		t.Errorf("got %q", got)
	}
	// Unknown language prints English; unknown key prints the key.
	if p := For("xx"); p.Lang() != EN || p.T("session.full") != "Full" {
		t.Errorf("unknown language: %q", p.T("session.full"))
	}
	if got := (Printer{}).T("no.such.key"); got != "no.such.key" {
		t.Errorf("got %q", got)
	}
	// A value that looks like a placeholder is not expanded again.
	if got := For(EN).T("greet.upto", "pax", "{deadline}"); got != "up to {deadline}" {
		t.Errorf("got %q", got)
	}
}

func TestDates(t *testing.T) {
	deadline := time.Date(2027, 3, 2, 16, 0, 0, 0, time.UTC) // 3 Mar 00:00 MYT
	cases := []struct {
		lang       Lang
		date, when string
	}{
		{EN, "Saturday, 13 March 2027", "3 Mar 2027, 00:00 MYT"},
		{MS, "Sabtu, 13 Mac 2027", "3 Mac 2027, 00:00 MYT"},
		{ZH, "2027年3月13日 星期六", "2027年3月3日 00:00（马来西亚时间）"},
	}
	for _, c := range cases {
		p := For(c.lang)
		if got := p.Date("2027-03-13"); got != c.date {
			t.Errorf("%s Date = %q, want %q", c.lang, got, c.date)
		}
		if got := p.DateTime(deadline); got != c.when {
			t.Errorf("%s DateTime = %q, want %q", c.lang, got, c.when)
		}
	}
	if got := For(MS).Date("13/03/2027"); got != "13/03/2027" {
		t.Errorf("unparsable date changed: %q", got)
	}
	// Every month name is used once a year.
	for m := 1; m <= 12; m++ {
		d := time.Date(2027, time.Month(m), 1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
		for _, l := range All {
			if got := For(l).Date(d); got == d || got == "" {
				t.Errorf("%s month %d: %q", l, m, got)
			}
		}
	}
}
