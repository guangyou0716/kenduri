package web

import "github.com/guangyou0716/kenduri/internal/i18n"

// paxText is "1 person" / "3 people", as the English host pages print it.
func paxText(n int) string { return i18n.For(i18n.EN).Pax(n) }
