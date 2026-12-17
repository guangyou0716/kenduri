package web

import (
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/guangyou0716/kenduri/internal/i18n"
	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

// hostPost wraps a host-only form post: it needs a session, a same-origin
// request and the session's CSRF token. The form is parsed for next.
func (s *Server) hostPost(next func(http.ResponseWriter, *http.Request, hostCtx)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Add("Vary", "HX-Request")
		sess, ok := s.auth.session(r)
		r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
		if !ok || !sameOrigin(r) || r.ParseForm() != nil || !s.auth.csrfOK(sess, r.PostForm.Get("csrf")) {
			if isHTMX(r) {
				// htmx does not swap a 403. Reloading shows the sign-in page
				// (signed out) or a page with a fresh CSRF token.
				w.Header().Set("HX-Refresh", "true")
			}
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next(w, r, s.hostContext(w, r, s.auth.csrfToken(sess)))
	}
}

// baseURL is where guest links point: -base-url when set, otherwise the
// address the host is using right now.
func (s *Server) baseURL(r *http.Request) string {
	if s.cfg.BaseURL != "" {
		return strings.TrimRight(s.cfg.BaseURL, "/")
	}
	scheme := "http"
	if r.TLS != nil || s.cfg.SecureCookie {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

type guestRow struct {
	rsvp.GuestRow
	Link     string
	WhatsApp string
}

type statusCounts struct{ Attending, Declined, Waiting int }

type householdForm struct {
	Name   string
	Side   string
	MaxPax string
}

type householdsData struct {
	Event  rsvp.Event
	Rows   []guestRow
	Counts statusCounts
	hostCtx
	Form      householdForm
	Error     string
	Notice    string
	MaxPaxCap int
	Sides     []rsvp.Side
}

// householdMessages maps household rule errors to catalog keys.
var householdMessages = map[error]string{
	rsvp.ErrHouseholdName: "err.hhname",
	rsvp.ErrSide:          "err.side",
	rsvp.ErrMaxPax:        "err.maxpax",
}

// householdMessage words a household rule error for the host; "" when err
// is not one of them.
func householdMessage(p i18n.Printer, err error) string {
	for known, key := range householdMessages {
		if errors.Is(err, known) {
			limit := rsvp.MaxPaxPerHousehold
			if known == rsvp.ErrHouseholdName {
				limit = rsvp.MaxHouseholdName
			}
			return p.T(key, "max", strconv.Itoa(limit))
		}
	}
	return ""
}

// inviteText is the WhatsApp message a host sends with each guest link, in
// the host's language (the guest page itself follows the guest's language).
func inviteText(p i18n.Printer, e rsvp.Event, h rsvp.Household, link string) string {
	key := "invite.text"
	if e.Venue != "" {
		key = "invite.venue"
	}
	return p.T(key, "name", h.Name, "event", e.Name, "date", p.Date(e.Date), "venue", e.Venue,
		"pax", p.Pax(h.MaxPax), "deadline", p.DateTime(e.Deadline), "link", link)
}

// loadGuestList reads the first event and its guest list.
func (s *Server) loadGuestList(r *http.Request) (rsvp.Event, []rsvp.GuestRow, error) {
	ctx := r.Context()
	e, err := s.store.FirstEvent(ctx)
	if err != nil {
		return e, nil, err
	}
	ss, err := s.store.Sessions(ctx, e.ID)
	if err != nil {
		return e, nil, err
	}
	hs, err := s.store.Households(ctx, e.ID)
	if err != nil {
		return e, nil, err
	}
	rs, err := s.store.Replies(ctx, e.ID)
	if err != nil {
		return e, nil, err
	}
	return e, rsvp.GuestList(ss, hs, rs), nil
}

func (s *Server) householdsPage(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	s.renderHouseholds(w, r, http.StatusOK, householdsData{hostCtx: hc, Form: householdForm{Side: string(rsvp.SideFamily), MaxPax: "2"}})
}

func (s *Server) renderHouseholds(w http.ResponseWriter, r *http.Request, status int, d householdsData) {
	e, rows, err := s.loadGuestList(r)
	if errors.Is(err, store.ErrNotFound) {
		s.render(w, http.StatusOK, "empty.html", d.hostCtx)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	base := s.baseURL(r)
	d.Event, d.MaxPaxCap = e, rsvp.MaxPaxPerHousehold
	d.Sides = []rsvp.Side{rsvp.SideBride, rsvp.SideGroom, rsvp.SideFamily}
	q := r.URL.Query()
	added, _ := strconv.ParseInt(q.Get("added"), 10, 64)
	updated, _ := strconv.ParseInt(q.Get("updated"), 10, 64)
	p := d.P
	if q.Get("removed") == "1" {
		d.Notice = p.T("guests.removed")
	}
	if n, err := strconv.Atoi(q.Get("imported")); err == nil && n > 0 {
		d.Notice = p.T("guests.imported", "inv", p.N("inv", n))
	}
	for _, row := range rows {
		link := base + "/i/" + row.Household.Code
		d.Rows = append(d.Rows, guestRow{
			GuestRow: row,
			Link:     link,
			WhatsApp: "https://wa.me/?text=" + strings.ReplaceAll(url.QueryEscape(inviteText(p, e, row.Household, link)), "+", "%20"),
		})
		switch row.Status {
		case rsvp.StatusAttending:
			d.Counts.Attending++
		case rsvp.StatusDeclined:
			d.Counts.Declined++
		case rsvp.StatusWaiting:
			d.Counts.Waiting++
		}
		switch id := row.Household.ID; {
		case added != 0 && id == added:
			d.Notice = p.T("guests.added", "name", row.Household.Name)
		case updated != 0 && id == updated:
			d.Notice = p.T("guests.updated", "name", row.Household.Name)
		}
	}
	s.render(w, status, "households.html", d)
}

func (s *Server) addHousehold(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	f := householdForm{Name: r.PostForm.Get("name"), Side: r.PostForm.Get("side"), MaxPax: r.PostForm.Get("max_pax")}
	e, err := s.store.FirstEvent(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	maxPax, convErr := strconv.Atoi(strings.TrimSpace(f.MaxPax))
	if convErr != nil {
		maxPax = 0 // reported as ErrMaxPax
	}
	h, err := rsvp.NewHousehold(e.ID, f.Name, rsvp.Side(f.Side), maxPax)
	if err == nil {
		h, err = s.store.AddHousehold(r.Context(), h)
		if err != nil {
			s.fail(w, err)
			return
		}
		http.Redirect(w, r, "/households?added="+strconv.FormatInt(h.ID, 10)+"#h"+strconv.FormatInt(h.ID, 10), http.StatusSeeOther)
		return
	}
	msg := householdMessage(hc.P, err)
	if msg == "" {
		s.fail(w, err)
		return
	}
	s.renderHouseholds(w, r, http.StatusUnprocessableEntity, householdsData{hostCtx: hc, Form: f, Error: msg})
}

// csvCell stops spreadsheet apps from running a guest's note or name as a
// formula (CSV injection).
func csvCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

// householdsCSV is the guest list for the caterer and for spreadsheets.
func (s *Server) householdsCSV(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	e, rows, err := s.loadGuestList(r)
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, hc.P.T("empty.title"), http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"kenduri-guests-%s.csv\"", s.now().In(myt).Format("2006-01-02")))
	// A UTF-8 byte order mark makes Excel read Malay and Chinese names correctly.
	_, _ = w.Write([]byte("\ufeff"))
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"household", "side", "invited_pax", "status", "attending_pax", "session", "session_time", "table", "note", "replied_at_myt"})
	for _, row := range rows {
		session, sessionTime, replied := "", "", ""
		if row.Session != nil {
			session, sessionTime = row.Session.Name, row.Session.Starts+"-"+row.Session.Ends
		}
		if row.Status != rsvp.StatusWaiting {
			replied = row.Reply.UpdatedAt.In(myt).Format("2006-01-02 15:04")
		}
		_ = cw.Write([]string{
			csvCell(row.Household.Name), string(row.Household.Side), strconv.Itoa(row.Household.MaxPax), string(row.Status),
			strconv.Itoa(row.Reply.Pax), csvCell(session), sessionTime, csvCell(row.Household.Table), csvCell(row.Reply.Note), replied,
		})
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		s.log.Error("csv", "event", e.ID, "err", err)
	}
}
