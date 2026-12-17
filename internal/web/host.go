package web

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/guangyou0716/kenduri/internal/i18n"
	"github.com/guangyou0716/kenduri/internal/rsvp"
)

// hostCtx is what every host page gets: the CSRF token for its forms (empty
// on the sign-in page), the printer for the host's language and the page
// head with the language switcher. Page data types embed it.
type hostCtx struct {
	CSRF string
	P    i18n.Printer
	Head pageHead
}

// Side is the side's label in the host's language.
func (h hostCtx) Side(s rsvp.Side) string { return h.P.T("side." + string(s)) }

// importProblems maps row problem codes to catalog keys.
var importProblems = map[string]string{
	rsvp.ProblemFormula:   "import.p.formula",
	rsvp.ProblemSide:      "import.p.side",
	rsvp.ProblemName:      "import.p.name",
	rsvp.ProblemPax:       "err.maxpax",
	rsvp.ProblemListed:    "import.p.listed",
	rsvp.ProblemDuplicate: "import.p.dup",
}

// Problem says why an import row will be skipped, in the host's language.
// An unknown code falls back to the English text from rsvp.
func (h hostCtx) Problem(r rsvp.ImportRow) string {
	key, ok := importProblems[r.ProblemCode]
	if !ok {
		return r.Problem
	}
	return h.P.T(key,
		"max", strconv.Itoa(maxFor(r.ProblemCode)),
		"line", strconv.Itoa(r.DupLine))
}

func maxFor(code string) int {
	if code == rsvp.ProblemName {
		return rsvp.MaxHouseholdName
	}
	return rsvp.MaxPaxPerHousehold
}

// hostContext negotiates the host's language (same rules and cookie as the
// guest page) and builds the page head. Call it after the form is parsed.
func (s *Server) hostContext(w http.ResponseWriter, r *http.Request, csrf string) hostCtx {
	p := s.pageLang(w, r, r.URL.Query().Get("lang"))
	path, q := switcherTarget(r)
	return hostCtx{CSRF: csrf, P: p, Head: hostHead(p, path, q)}
}

// switcherTarget is the page the language links lead to. A GET page links to
// itself; a page shown after a form post links to the GET page it came from,
// because the post URL itself cannot be fetched.
func switcherTarget(r *http.Request) (string, url.Values) {
	if r.Method == http.MethodGet {
		q := r.URL.Query()
		q.Del("lang")
		return r.URL.Path, q
	}
	switch r.Pattern {
	case "POST /households/{id}", "POST /households/{id}/remove":
		return "/households/" + r.PathValue("id") + "/edit", nil
	case "POST /households/import", "POST /households/import/confirm":
		return "/households/import", nil
	case "POST /checkin/{id}":
		q := url.Values{}
		if v := rsvp.NormalizeDoorQuery(r.PostForm.Get("q")); v != "" {
			q.Set("q", v)
		}
		return "/checkin", q
	}
	return r.URL.Path, nil
}

type hostNotFoundData struct{ hostCtx }

// hostNotFound is the host's 404 page (an invitation that is gone).
func (s *Server) hostNotFound(w http.ResponseWriter, hc hostCtx) {
	s.render(w, http.StatusNotFound, "hostnotfound.html", hostNotFoundData{hc})
}
