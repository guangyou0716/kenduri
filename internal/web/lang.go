package web

import (
	"net/http"
	"time"

	"github.com/guangyou0716/kenduri/internal/i18n"
)

// langCookie remembers the guest's language choice. It only holds "en",
// "ms" or "zh", so it needs no signing.
const langCookie = "kenduri_lang"

// pageHead is what the shared "doc" template needs: the page title, the
// html lang tag and, on translated pages, the language switcher.
type pageHead struct {
	Title   string
	Lang    string
	LangNav string
	Langs   []langLink
}

type langLink struct {
	Code    string // value for ?lang=
	Tag     string // BCP 47 tag of the link text
	Name    string // language's own name
	Current bool
}

// englishHead is the head of the host pages (English only for now).
func englishHead(title string) pageHead { return pageHead{Title: title, Lang: i18n.EN.Tag()} }

// guestHead builds a translated page head with the language switcher.
func guestHead(p i18n.Printer, title string) pageHead {
	h := pageHead{Title: title, Lang: p.Lang().Tag(), LangNav: p.T("lang.nav")}
	for _, l := range i18n.All {
		h.Langs = append(h.Langs, langLink{Code: string(l), Tag: l.Tag(), Name: l.Name(), Current: l == p.Lang()})
	}
	return h
}

// guestLang picks the guest page language: explicit (?lang= or the form's
// lang field), then the cookie, then Accept-Language, then English. A valid
// ?lang= on a GET is remembered in the cookie for a year.
func (s *Server) guestLang(w http.ResponseWriter, r *http.Request, explicit string) i18n.Printer {
	var remembered string
	if c, err := r.Cookie(langCookie); err == nil {
		remembered = c.Value
	}
	l := i18n.Negotiate(explicit, remembered, r.Header.Get("Accept-Language"))
	if _, ok := i18n.Parse(explicit); ok && r.Method == http.MethodGet && remembered != string(l) {
		http.SetCookie(w, &http.Cookie{
			Name: langCookie, Value: string(l), Path: "/",
			MaxAge: int((365 * 24 * time.Hour).Seconds()), HttpOnly: true,
			Secure: r.TLS != nil || s.cfg.SecureCookie, SameSite: http.SameSiteLaxMode,
		})
	}
	h := w.Header()
	h.Set("Content-Language", l.Tag())
	h.Add("Vary", "Accept-Language, Cookie")
	return i18n.For(l)
}
