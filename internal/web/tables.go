package web

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

type tablesData struct {
	Event rsvp.Event
	Plan  rsvp.TablePlan
	hostCtx
	MaxSeats int
	// Seat form state: the notice after a save, and for a refused save the
	// table it was for (TableKey), what the host typed and the error.
	SeatNotice string
	SeatFor    string
	SeatIn     string
	SeatErr    string
}

// tablesPage is the host's seating list: each table label with its
// households, the people expected there, the people checked in and, when the
// host gave the table a seat count, how full it is; then the households
// coming without a table. Labels are set on the edit page, seat counts here.
func (s *Server) tablesPage(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	d := tablesData{hostCtx: hc}
	if r.URL.Query().Get("seats") == "saved" {
		d.SeatNotice = hc.P.T("seats.saved")
	}
	s.renderTables(w, r, http.StatusOK, d)
}

func (s *Server) renderTables(w http.ResponseWriter, r *http.Request, status int, d tablesData) {
	e, rows, err := s.loadGuestList(r)
	if errors.Is(err, store.ErrNotFound) {
		s.render(w, http.StatusOK, "empty.html", d.hostCtx)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	arrived, err := s.store.Arrivals(r.Context(), e.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	seats, err := s.store.TableSeats(r.Context(), e.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	d.Event, d.Plan, d.MaxSeats = e, rsvp.TableList(rows, arrived, seats), rsvp.MaxSeats
	s.render(w, status, "tables.html", d)
}

// updateSeats sets or clears (empty field) the seat count of one table.
// A refused count shows the page again with the error at that table (422);
// a table no household has any more (moved in another tab) gives 409.
func (s *Server) updateSeats(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	e, err := s.store.FirstEvent(r.Context())
	if errors.Is(err, store.ErrNotFound) {
		s.hostNotFound(w, hc)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	label, typed := r.PostForm.Get("table"), r.PostForm.Get("seats")
	d := tablesData{hostCtx: hc, SeatFor: rsvp.TableKey(label), SeatIn: typed}
	n, err := rsvp.ParseSeats(typed)
	if err == nil {
		err = s.store.SetSeats(r.Context(), e.ID, label, n)
	}
	switch {
	case err == nil:
		http.Redirect(w, r, "/tables?seats=saved", http.StatusSeeOther)
	case errors.Is(err, rsvp.ErrSeats):
		d.SeatErr = hc.P.T("err.seats", "max", strconv.Itoa(rsvp.MaxSeats))
		s.renderTables(w, r, http.StatusUnprocessableEntity, d)
	case errors.Is(err, rsvp.ErrTableLabel), errors.Is(err, store.ErrNotFound):
		d.SeatFor, d.SeatIn = "", ""
		d.SeatErr = hc.P.T("seats.gone")
		s.renderTables(w, r, http.StatusConflict, d)
	default:
		s.fail(w, err)
	}
}

// tableGroupCtx is what the table-households template gets: one group and
// the page data (for the printer and side names).
type tableGroupCtx struct {
	G rsvp.TableGroup
	D tablesData
}

// Group pairs a table group with the page data.
func (d tablesData) Group(g rsvp.TableGroup) tableGroupCtx { return tableGroupCtx{G: g, D: d} }

// Key is rsvp.TableKey for the template (to match a refused seat form).
func (d tablesData) Key(label string) string { return rsvp.TableKey(label) }

// SeatValue is what a table's seat field shows: what the host typed when
// the save was refused, else the stored count, else empty.
func (d tablesData) SeatValue(g rsvp.TableGroup) string {
	if d.SeatErr != "" && d.SeatFor != "" && d.SeatFor == rsvp.TableKey(g.Label) {
		return d.SeatIn
	}
	if g.Seats > 0 {
		return strconv.Itoa(g.Seats)
	}
	return ""
}

// tableSeatCtx is what the table-seats template gets: the page data, one
// table and its index on the page (for element IDs).
type tableSeatCtx struct {
	D tablesData
	G rsvp.TableGroup
	I int
}

// Seat pairs a table with the page data for its seat form.
func (d tablesData) Seat(i int, g rsvp.TableGroup) tableSeatCtx {
	return tableSeatCtx{D: d, G: g, I: i}
}
