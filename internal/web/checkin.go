package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

type doorData struct {
	Event rsvp.Event
	Door  rsvp.Door
	Total int // households on the guest list
	Query string
	hostCtx
	Notice  string
	DoneID  int64 // household the notice belongs to
	InList  bool  // that household is on the page, so the notice is shown in its row
	Error   string
	ErrorID int64 // household the error belongs to

	// Only for htmx partial answers (see isHTMX).
	Fragment bool         // rendering a part of the page, not the whole page
	Row      rsvp.DoorRow // door-saved: the household that was posted
	Saved    bool         // door-saved: the count changed, so totals are sent too
	Undone   bool         // door-saved: undo removed the focused button; focus "check in"
}

// doorRowCtx is what the door-row template gets: one row and the page data.
type doorRowCtx struct {
	R rsvp.DoorRow
	D doorData
}

// RowCtx pairs a row with the page data for the door-row template.
func (d doorData) RowCtx(r rsvp.DoorRow) doorRowCtx { return doorRowCtx{R: r, D: d} }

// isHTMX reports whether the request comes from htmx and wants a part of
// the page. A history restore (htmx reloading a page it has no snapshot of)
// needs the whole page, so it does not count.
func isHTMX(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true"
}

func (s *Server) doorPage(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	q := rsvp.NormalizeDoorQuery(r.URL.Query().Get("q"))
	if isHTMX(r) {
		// Search as you type: only the list, the match count and the
		// language links (which keep the search) change.
		d := doorData{hostCtx: hc, Query: q, Fragment: true}
		if s.loadDoor(w, r, &d, q, 0) {
			s.render(w, http.StatusOK, "door-results", d)
		}
		return
	}
	done, _ := strconv.ParseInt(r.URL.Query().Get("done"), 10, 64)
	s.renderDoor(w, r, http.StatusOK, doorData{hostCtx: hc, Query: q}, done)
}

// loadDoor fills d from the store: the door list filtered by filter and the
// notice for household done (0 for none). The notice is built from the
// stored count, so reloading the page after a redirect shows the truth. It
// writes the response and returns false when the page cannot be shown.
func (s *Server) loadDoor(w http.ResponseWriter, r *http.Request, d *doorData, filter string, done int64) bool {
	e, rows, err := s.loadGuestList(r)
	if errors.Is(err, store.ErrNotFound) {
		s.render(w, http.StatusOK, "empty.html", d.hostCtx)
		return false
	}
	if err != nil {
		s.fail(w, err)
		return false
	}
	ctx := r.Context()
	ss, err := s.store.Sessions(ctx, e.ID)
	if err != nil {
		s.fail(w, err)
		return false
	}
	arrived, err := s.store.Arrivals(ctx, e.ID)
	if err != nil {
		s.fail(w, err)
		return false
	}
	d.Event, d.Total = e, len(rows)
	d.Door = rsvp.DoorList(ss, rows, arrived, filter)
	if done != 0 {
		d.DoneID = done
		for _, row := range d.Door.Rows {
			d.InList = d.InList || row.Household.ID == done
		}
		for _, row := range rows {
			if row.Household.ID != done {
				continue
			}
			if n := arrived[done]; n > 0 {
				d.Notice = d.P.T("door.done", "name", row.Household.Name, "pax", d.P.Pax(n))
			} else {
				d.Notice = d.P.T("door.undone", "name", row.Household.Name)
			}
		}
	}
	return true
}

// renderDoor shows the whole door page. The redirect after a save scrolls
// to that household, so the notice goes in its row (or at the top when the
// search hides it).
func (s *Server) renderDoor(w http.ResponseWriter, r *http.Request, status int, d doorData, done int64) {
	if s.loadDoor(w, r, &d, d.Query, done) {
		s.render(w, status, "checkin.html", d)
	}
}

// renderDoorRow answers htmx after a check-in, an undo or a refused count:
// the household's row (with its notice or error), plus the totals when the
// count changed. The row is looked up in the whole list, so it is found even
// if the posted search no longer matches it.
func (s *Server) renderDoorRow(w http.ResponseWriter, r *http.Request, hc hostCtx, status int, d doorData, id int64) {
	done := int64(0)
	if d.Saved {
		done = id
	}
	if !s.loadDoor(w, r, &d, "", done) {
		return
	}
	for _, row := range d.Door.Rows {
		if row.Household.ID == id {
			d.Row = row
			s.render(w, status, "door-saved", d)
			return
		}
	}
	// Removed in the meantime: let htmx reload the whole page.
	s.doorNotFound(w, hc, true)
}

// checkIn sets how many people of a household have arrived. The "undo"
// button sends action=undo, which clears it. Without JS the answer is a
// redirect to the door page (POST-redirect-GET); htmx gets just the row.
func (s *Server) checkIn(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	q := rsvp.NormalizeDoorQuery(r.PostForm.Get("q"))
	htmx := isHTMX(r)
	id, convErr := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if convErr != nil {
		s.doorNotFound(w, hc, htmx)
		return
	}
	undo := r.PostForm.Get("action") == "undo"
	arrived := 0
	if !undo {
		n, err := strconv.Atoi(strings.TrimSpace(r.PostForm.Get("arrived")))
		if err != nil {
			n = -1 // reported as out of range
		}
		arrived = n
	}
	e, err := s.store.FirstEvent(r.Context())
	if errors.Is(err, store.ErrNotFound) {
		s.doorNotFound(w, hc, htmx)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	h, err := s.store.SetArrived(r.Context(), e.ID, id, arrived, s.now())
	switch {
	case err == nil && htmx:
		s.renderDoorRow(w, r, hc, http.StatusOK, doorData{hostCtx: hc, Query: q, Fragment: true, Saved: true, Undone: undo}, id)
	case err == nil:
		v := url.Values{"done": {strconv.FormatInt(id, 10)}}
		if q != "" {
			v.Set("q", q)
		}
		http.Redirect(w, r, "/checkin?"+v.Encode()+"#c"+strconv.FormatInt(id, 10), http.StatusSeeOther)
	case errors.Is(err, store.ErrNotFound):
		s.doorNotFound(w, hc, htmx)
	case errors.Is(err, rsvp.ErrArrivedRange):
		msg := hc.P.T("door.err.range", "max", strconv.Itoa(h.MaxPax), "name", h.Name, "pax", hc.P.Pax(h.MaxPax))
		d := doorData{hostCtx: hc, Query: q, Error: msg, ErrorID: id}
		if htmx {
			d.Fragment = true
			s.renderDoorRow(w, r, hc, http.StatusUnprocessableEntity, d, id)
			return
		}
		s.renderDoor(w, r, http.StatusUnprocessableEntity, d, 0)
	default:
		s.fail(w, err)
	}
}

// doorNotFound is the 404 for a household that is gone. htmx does not swap
// a 404, so it is told to reload the door page instead.
func (s *Server) doorNotFound(w http.ResponseWriter, hc hostCtx, htmx bool) {
	if htmx {
		w.Header().Set("HX-Refresh", "true")
	}
	s.hostNotFound(w, hc)
}
