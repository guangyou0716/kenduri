// Package i18n holds the guest-page languages (English, Bahasa Melayu,
// Simplified Chinese), the message catalog and the language negotiation.
// It uses only the standard library.
package i18n

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// Lang is a supported language.
type Lang string

// Supported languages. EN is the fallback.
const (
	EN Lang = "en"
	MS Lang = "ms"
	ZH Lang = "zh"
)

// All lists the supported languages in switcher order.
var All = []Lang{EN, MS, ZH}

// Tag is the BCP 47 tag for the html lang attribute and Content-Language.
func (l Lang) Tag() string {
	switch l {
	case MS:
		return "ms"
	case ZH:
		return "zh-Hans"
	}
	return "en"
}

// Name is the language's own name, for the switcher.
func (l Lang) Name() string {
	switch l {
	case MS:
		return "Bahasa Melayu"
	case ZH:
		return "中文"
	}
	return "English"
}

// Parse maps a language tag (as in ?lang=, the cookie or one
// Accept-Language entry) to a supported language. Only the primary subtag
// counts: "ms-MY" is Malay, and every Chinese tag (also zh-TW / zh-Hant) gets
// Simplified Chinese because it is the only Chinese text we have.
func Parse(tag string) (Lang, bool) {
	tag = strings.TrimSpace(tag)
	if i := strings.IndexAny(tag, "-_"); i >= 0 {
		tag = tag[:i]
	}
	switch strings.ToLower(tag) {
	case "en":
		return EN, true
	case "ms", "zsm":
		return MS, true
	case "zh":
		return ZH, true
	}
	return "", false
}

// maxAcceptEntries bounds the work done on a hostile Accept-Language header.
const maxAcceptEntries = 32

// FromAcceptLanguage picks the supported language with the highest q value
// in an Accept-Language header. Ties keep header order; q=0 entries and
// unknown languages are skipped. ok is false when nothing matches.
func FromAcceptLanguage(header string) (Lang, bool) {
	type cand struct {
		lang Lang
		q    float64
		pos  int
	}
	var cands []cand
	for i, part := range strings.Split(header, ",") {
		if i >= maxAcceptEntries {
			break
		}
		fields := strings.Split(part, ";")
		lang, ok := Parse(fields[0])
		if !ok {
			continue
		}
		q := 1.0
		for _, p := range fields[1:] {
			p = strings.TrimSpace(p)
			if v, found := strings.CutPrefix(p, "q="); found {
				f, err := strconv.ParseFloat(v, 64)
				if err != nil || f < 0 || f > 1 {
					f = 0
				}
				q = f
			}
		}
		if q > 0 {
			cands = append(cands, cand{lang, q, i})
		}
	}
	if len(cands) == 0 {
		return "", false
	}
	sort.SliceStable(cands, func(a, b int) bool { return cands[a].q > cands[b].q })
	return cands[0].lang, true
}

// Negotiate picks the page language: an explicit choice (?lang= or the
// form), then the remembered cookie, then Accept-Language, then English.
func Negotiate(explicit, cookie, acceptLanguage string) Lang {
	if l, ok := Parse(explicit); ok {
		return l
	}
	if l, ok := Parse(cookie); ok {
		return l
	}
	if l, ok := FromAcceptLanguage(acceptLanguage); ok {
		return l
	}
	return EN
}

// Printer formats messages in one language. The zero value prints English.
type Printer struct{ lang Lang }

// For returns a Printer for l (English for an unknown l).
func For(l Lang) Printer {
	if _, ok := catalog[l]; !ok {
		l = EN
	}
	return Printer{lang: l}
}

// Lang is the printer's language.
func (p Printer) Lang() Lang {
	if p.lang == "" {
		return EN
	}
	return p.lang
}

// T returns the message for key with {name} placeholders replaced by the
// name/value pairs in kv. A key missing in the language falls back to
// English, then to the key itself (the completeness test keeps that from
// happening).
func (p Printer) T(key string, kv ...string) string {
	msg, ok := catalog[p.Lang()][key]
	if !ok {
		if msg, ok = catalog[EN][key]; !ok {
			return key
		}
	}
	if len(kv) == 0 {
		return msg
	}
	pairs := make([]string, 0, len(kv))
	for i := 0; i+1 < len(kv); i += 2 {
		pairs = append(pairs, "{"+kv[i]+"}", kv[i+1])
	}
	return strings.NewReplacer(pairs...).Replace(msg)
}

// N returns the plural form of key for count n, with {n} replaced. Keys
// have ".one" and ".other" forms in every language; Malay and Chinese do not
// inflect for number, so they always use ".other".
func (p Printer) N(key string, n int, kv ...string) string {
	return p.T(key+"."+pluralForm(p.Lang(), n), append([]string{"n", strconv.Itoa(n)}, kv...)...)
}

func pluralForm(l Lang, n int) string {
	if l == EN && n == 1 {
		return "one"
	}
	return "other"
}

// Pax is "1 person" / "3 people" in the printer's language.
func (p Printer) Pax(n int) string { return p.N("pax", n) }

var (
	enMonths      = [12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
	msMonths      = [12]string{"Januari", "Februari", "Mac", "April", "Mei", "Jun", "Julai", "Ogos", "September", "Oktober", "November", "Disember"}
	msMonthsShort = [12]string{"Jan", "Feb", "Mac", "Apr", "Mei", "Jun", "Jul", "Ogo", "Sep", "Okt", "Nov", "Dis"}
	enWeekdays    = [7]string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
	msWeekdays    = [7]string{"Ahad", "Isnin", "Selasa", "Rabu", "Khamis", "Jumaat", "Sabtu"}
	zhWeekdays    = [7]string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}
)

// Date formats an event date stored as YYYY-MM-DD, with the weekday.
// Anything that does not parse is returned unchanged.
func (p Printer) Date(ymd string) string {
	d, err := time.Parse(time.DateOnly, ymd)
	if err != nil {
		return ymd
	}
	day, mon, year, wd := d.Day(), d.Month()-1, d.Year(), d.Weekday()
	switch p.Lang() {
	case MS:
		return msWeekdays[wd] + ", " + strconv.Itoa(day) + " " + msMonths[mon] + " " + strconv.Itoa(year)
	case ZH:
		return strconv.Itoa(year) + "年" + strconv.Itoa(int(mon)+1) + "月" + strconv.Itoa(day) + "日 " + zhWeekdays[wd]
	}
	return enWeekdays[wd] + ", " + strconv.Itoa(day) + " " + enMonths[mon] + " " + strconv.Itoa(year)
}

// myt is Malaysia time. Malaysia has no daylight saving, so a fixed zone
// avoids depending on the host's tzdata.
var myt = time.FixedZone("MYT", 8*3600)

// DateTime formats an instant in Malaysia time, labelled as such.
func (p Printer) DateTime(t time.Time) string {
	t = t.In(myt)
	hm := t.Format("15:04")
	day, mon, year := t.Day(), t.Month()-1, t.Year()
	switch p.Lang() {
	case MS:
		return strconv.Itoa(day) + " " + msMonthsShort[mon] + " " + strconv.Itoa(year) + ", " + hm + " MYT"
	case ZH:
		return strconv.Itoa(year) + "年" + strconv.Itoa(int(mon)+1) + "月" + strconv.Itoa(day) + "日 " + hm + "（马来西亚时间）"
	}
	return t.Format("2 Jan 2006, 15:04") + " MYT"
}
