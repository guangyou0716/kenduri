package web

import (
	"net/http"
	"net/url"
	"time"

	"github.com/guangyou0716/kenduri/internal/i18n"
)

// langCookie remembers the visitor's language choice (guest or host). It
// only holds "en", "ms" or "zh", so it needs no signing.
const langCookie = "kenduri_lang"

// pageHead is what the shared "doc" template needs: the page title, the
// html lang tag and the language switcher.
type pageHead struct {
	Title   string
	Lang    string
	LangNav string
	Langs   []langLink
	HTMX    bool // load the vendored htmx (progressive enhancement)
	OOB     bool // render the switcher as an htmx out-of-band swap
}

// WithTitle returns the head with the page title set (templates use it).
func (h pageHead) WithTitle(title string) pageHead {
	h.Title = title
	return h
}

// WithHTMX returns the head with the htmx script and its config added.
func (h pageHead) WithHTMX() pageHead {
	h.HTMX = true
	return h
}

// AsOOB returns the head for an htmx fragment that also replaces the
// language switcher, so its links keep the search that is on screen.
func (h pageHead) AsOOB() pageHead {
	h.OOB = true
	return h
}

type langLink struct {
	Href    string // where the link goes (same page, other language)
	Tag     string // BCP 47 tag of the link text
	Name    string // language's own name
	Current bool
}

// langHead builds a translated page head; href gives each language's link.
func langHead(p i18n.Printer, title string, href func(i18n.Lang) string) pageHead {
	h := pageHead{Title: title, Lang: p.Lang().Tag(), LangNav: p.T("lang.nav")}
	for _, l := range i18n.All {
		h.Langs = append(h.Langs, langLink{Href: href(l), Tag: l.Tag(), Name: l.Name(), Current: l == p.Lang()})
	}
	return h
}

// guestHead is the guest page head: the switcher links are "?lang=xx".
func guestHead(p i18n.Printer, title string) pageHead {
	return langHead(p, title, func(l i18n.Lang) string { return "?lang=" + string(l) })
}

// hostHead is a host page head. The switcher links go to path with the
// current query kept (a door search stays on screen) and lang replaced.
func hostHead(p i18n.Printer, path string, q url.Values) pageHead {
	return langHead(p, "", func(l i18n.Lang) string {
		v := url.Values{}
		for k, vs := range q {
			v[k] = vs
		}
		v.Set("lang", string(l))
		return path + "?" + v.Encode()
	})
}

// pageLang picks the page language: explicit (?lang= or the guest form's
// lang field), then the cookie, then Accept-Language, then English. A valid
// ?lang= on a GET is remembered in the cookie for a year.
func (s *Server) pageLang(w http.ResponseWriter, r *http.Request, explicit string) i18n.Printer {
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
