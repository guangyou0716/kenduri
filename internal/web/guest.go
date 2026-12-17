package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/guangyou0716/kenduri/internal/i18n"
	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

// guestSession is one session as a guest sees it: only places left, never
// who else is coming.
type guestSession struct {
	Session rsvp.Session
	// LeftForYou counts the household's own current booking in this session
	// as available, because changing the answer releases it.
	LeftForYou int
	Chosen     bool
}

type guestData struct {
	Event     rsvp.Event
	Household rsvp.Household
	Sessions  []guestSession
	Reply     rsvp.Reply
	Replied   bool
	Closed    bool
	Saved     bool
	Error     string
	PaxRange  []int
	DietTags  []rsvp.DietTag
	// Table is the host's table label, shown only while the stored reply
	// says the household is coming.
	Table string
	// P prints the page in the guest's language; Head carries the html lang
	// and the language switcher.
	P    i18n.Printer
	Head pageHead
}

// guestMessages maps rule errors to catalog keys.
var guestMessages = map[error]string{
	rsvp.ErrDeadlinePassed: "err.deadline",
	rsvp.ErrPaxRange:       "err.pax",
	rsvp.ErrNoSession:      "err.nosession",
	rsvp.ErrWrongSession:   "err.wrongsession",
	rsvp.ErrSessionFull:    "err.full",
	rsvp.ErrNoteTooLong:    "err.notelong",
	rsvp.ErrDietPax:        "err.dietpax",
	rsvp.ErrDietOther:      "err.dietother",
}

// maxFormBytes bounds the RSVP form body.
const maxFormBytes = 8 << 10

func (s *Server) guestPage(w http.ResponseWriter, r *http.Request) {
	p := s.pageLang(w, r, r.URL.Query().Get("lang"))
	d, ok := s.loadGuest(w, r, p)
	if !ok {
		return
	}
	d.Saved = r.URL.Query().Get("saved") == "1" && d.Replied
	s.render(w, http.StatusOK, "guest.html", d)
}

func (s *Server) guestSubmit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		p := s.pageLang(w, r, r.URL.Query().Get("lang"))
		http.Error(w, p.T("err.form"), http.StatusBadRequest)
		return
	}
	// The form carries the language it was shown in, so the answer page and
	// the redirect keep it even without the cookie.
	explicit := r.PostFormValue("lang")
	p := s.pageLang(w, r, explicit)
	reply, formErr := parseReply(r)
	code := r.PathValue("code")
	if formErr == nil {
		_, err := s.store.SubmitReply(r.Context(), code, reply, s.now())
		switch {
		case err == nil:
			// Post/redirect/get so a refresh does not resubmit.
			to := "/i/" + rsvp.NormalizeCode(code) + "?saved=1"
			if _, ok := i18n.Parse(explicit); ok {
				to += "&lang=" + string(p.Lang())
			}
			http.Redirect(w, r, to, http.StatusSeeOther)
			return
		case errors.Is(err, store.ErrNotFound):
			s.guestNotFound(w, p)
			return
		case guestMessage(err) == "":
			s.fail(w, err)
			return
		}
		formErr = err
	}
	d, ok := s.loadGuest(w, r, p)
	if !ok {
		return
	}
	// Show what the guest typed, not the stored answer.
	d.Reply = reply
	for i := range d.Sessions {
		d.Sessions[i].Chosen = d.Sessions[i].Session.ID == reply.SessionID
	}
	limit := rsvp.MaxNoteLen
	if errors.Is(formErr, rsvp.ErrDietOther) {
		limit = rsvp.MaxDietOther
	}
	d.Error = p.T(guestMessage(formErr), "max", strconv.Itoa(limit))
	s.render(w, http.StatusUnprocessableEntity, "guest.html", d)
}

// guestMessage returns the catalog key for a rule error, or "" for any
// other error. It never uses err as a map key (some error types are not
// comparable and would panic).
func guestMessage(err error) string {
	for known, msg := range guestMessages {
		if errors.Is(err, known) {
			return msg
		}
	}
	return ""
}

// parseReply reads the form. Malformed numbers become rule errors so the
// guest gets a normal message.
func parseReply(r *http.Request) (rsvp.Reply, error) {
	reply := rsvp.Reply{Note: strings.TrimSpace(r.PostFormValue("note"))}
	switch r.PostFormValue("attending") {
	case "yes":
		reply.Attending = true
	case "no":
		return reply, nil // pax, session and dietary details are ignored when declining
	default:
		return reply, rsvp.ErrPaxRange
	}
	pax, err := strconv.Atoi(r.PostFormValue("pax"))
	if err != nil {
		return reply, rsvp.ErrPaxRange
	}
	reply.Pax = pax
	if v := r.PostFormValue("session"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return reply, rsvp.ErrWrongSession
		}
		reply.SessionID = id
	}
	reply.Diet, err = parseDiet(r)
	return reply, err
}

// parseDiet reads the dietary fields shared by the guest form and the host's
// edit page. Counts are optional: an empty box means nobody. A malformed
// number becomes rsvp.ErrDietPax; the counts read so far are kept.
func parseDiet(r *http.Request) (rsvp.Diet, error) {
	var d rsvp.Diet
	d.Other = rsvp.CleanDietOther(r.PostFormValue("diet_other"))
	for _, tag := range rsvp.DietTags {
		v := strings.TrimSpace(r.PostFormValue("diet_" + string(tag)))
		if v == "" {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			return d, rsvp.ErrDietPax
		}
		d.Set(tag, n)
	}
	return d, nil
}

func (s *Server) loadGuest(w http.ResponseWriter, r *http.Request, p i18n.Printer) (guestData, bool) {
	ctx := r.Context()
	h, err := s.store.HouseholdByCode(ctx, r.PathValue("code"))
	if errors.Is(err, store.ErrNotFound) {
		s.guestNotFound(w, p)
		return guestData{}, false
	}
	if err != nil {
		s.fail(w, err)
		return guestData{}, false
	}
	e, err := s.store.Event(ctx, h.EventID)
	if err != nil {
		s.fail(w, err)
		return guestData{}, false
	}
	sum, err := s.store.Summary(ctx, e.ID)
	if err != nil {
		s.fail(w, err)
		return guestData{}, false
	}
	reply, replied, err := s.store.Reply(ctx, h.ID)
	if err != nil {
		s.fail(w, err)
		return guestData{}, false
	}
	d := guestData{Event: e, Household: h, Reply: reply, Replied: replied, Closed: !s.now().Before(e.Deadline),
		P: p, Head: guestHead(p, e.Name), DietTags: rsvp.DietTags}
	if replied && reply.Attending {
		d.Table = h.Table
	}
	for _, sc := range sum.Sessions {
		left := sc.Session.Capacity - sc.Taken
		chosen := replied && reply.Attending && reply.SessionID == sc.Session.ID
		if chosen {
			left += reply.Pax
		}
		if left < 0 {
			left = 0
		}
		d.Sessions = append(d.Sessions, guestSession{Session: sc.Session, LeftForYou: left, Chosen: chosen})
	}
	for i := 1; i <= h.MaxPax; i++ {
		d.PaxRange = append(d.PaxRange, i)
	}
	return d, true
}

// notFoundData feeds notfound.html, which is a guest page.
type notFoundData struct {
	P    i18n.Printer
	Head pageHead
}

func (s *Server) guestNotFound(w http.ResponseWriter, p i18n.Printer) {
	s.render(w, http.StatusNotFound, "notfound.html", notFoundData{P: p, Head: guestHead(p, p.T("notfound.title"))})
}
