package rsvp

import (
	"errors"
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
