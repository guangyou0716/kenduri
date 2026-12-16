package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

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
}

var guestMessages = map[error]string{
	rsvp.ErrDeadlinePassed: "Sorry, replies for this event are closed.",
	rsvp.ErrPaxRange:       "Please choose how many people are coming (within your invitation's limit).",
	rsvp.ErrNoSession:      "Please choose a session.",
	rsvp.ErrWrongSession:   "That session is not part of this event. Please choose again.",
	rsvp.ErrSessionFull:    "Sorry, that session does not have enough places left. Please choose another session or fewer people.",
	rsvp.ErrNoteTooLong:    "Your note is too long (300 characters at most).",
}

// maxFormBytes bounds the RSVP form body.
const maxFormBytes = 8 << 10

func (s *Server) guestPage(w http.ResponseWriter, r *http.Request) {
	d, ok := s.loadGuest(w, r)
	if !ok {
		return
	}
	d.Saved = r.URL.Query().Get("saved") == "1" && d.Replied
	s.render(w, http.StatusOK, "guest.html", d)
}

func (s *Server) guestSubmit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "The form could not be read.", http.StatusBadRequest)
		return
	}
	reply, formErr := parseReply(r)
	code := r.PathValue("code")
	if formErr == nil {
		_, err := s.store.SubmitReply(r.Context(), code, reply, s.now())
		switch {
		case err == nil:
			// Post/redirect/get so a refresh does not resubmit.
			http.Redirect(w, r, "/i/"+rsvp.NormalizeCode(code)+"?saved=1", http.StatusSeeOther)
			return
		case errors.Is(err, store.ErrNotFound):
			s.notFound(w)
			return
		case guestMessage(err) == "":
			s.fail(w, err)
			return
		}
		formErr = err
	}
	d, ok := s.loadGuest(w, r)
	if !ok {
		return
	}
	// Show what the guest typed, not the stored answer.
	d.Reply = reply
	for i := range d.Sessions {
		d.Sessions[i].Chosen = d.Sessions[i].Session.ID == reply.SessionID
	}
	d.Error = guestMessage(formErr)
	s.render(w, http.StatusUnprocessableEntity, "guest.html", d)
}

// guestMessage returns the friendly text for a rule error, or "" for any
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
		return reply, nil // pax and session are ignored when declining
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
	return reply, nil
}

func (s *Server) loadGuest(w http.ResponseWriter, r *http.Request) (guestData, bool) {
	ctx := r.Context()
	h, err := s.store.HouseholdByCode(ctx, r.PathValue("code"))
	if errors.Is(err, store.ErrNotFound) {
		s.notFound(w)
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
	d := guestData{Event: e, Household: h, Reply: reply, Replied: replied, Closed: !s.now().Before(e.Deadline)}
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

func (s *Server) notFound(w http.ResponseWriter) {
	s.render(w, http.StatusNotFound, "notfound.html", nil)
}
