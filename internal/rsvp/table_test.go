package rsvp

import (
	"errors"
	"strings"
	"testing"
)

func TestCleanTable(t *testing.T) {
	for in, want := range map[string]string{
		"":                      "",
		"   ":                   "",
		" T5 ":                  "T5",
		"Meja\t \nPengantin":    "Meja Pengantin",
		strings.Repeat("桌", 20): strings.Repeat("桌", 20),
	} {
		got, err := CleanTable(in)
		if err != nil || got != want {
			t.Errorf("CleanTable(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{strings.Repeat("a", 21), strings.Repeat("桌", 21), "T\x005", "T\u200e\x1b5", "\xff"} {
		if _, err := CleanTable(in); !errors.Is(err, ErrTableLabel) {
			t.Errorf("CleanTable(%q) err = %v, want ErrTableLabel", in, err)
		}
	}
}
