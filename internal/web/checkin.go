package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

type doorData struct {
	Event   rsvp.Event
	Door    rsvp.Door
	Total   int // households on the guest list
	Query   string
	CSRF    string
	Notice  string
	DoneID  int64 // household the notice belongs to
	InList  bool  // that household is on the page, so the notice is shown in its row
	Error   string
	ErrorID int64 // household the error belongs to
}

func (s *Server) doorPage(w http.ResponseWriter, r *http.Request, csrf string) {
	q := rsvp.NormalizeDoorQuery(r.URL.Query().Get("q"))
	done, _ := strconv.ParseInt(r.URL.Query().Get("done"), 10, 64)
	s.renderDoor(w, r, http.StatusOK, doorData{CSRF: csrf, Query: q}, done)
}

// renderDoor shows the door page. done is the household just saved (0 for
// none); its notice is built from the stored count, so reloading the page
// after a redirect shows the truth. The redirect scrolls to that household,
// so the notice goes in its row (or at the top when the search hides it).
func (s *Server) renderDoor(w http.ResponseWriter, r *http.Request, status int, d doorData, done int64) {
	e, rows, err := s.loadGuestList(r)
	if errors.Is(err, store.ErrNotFound) {
		s.render(w, http.StatusOK, "empty.html", d.CSRF)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	ctx := r.Context()
	ss, err := s.store.Sessions(ctx, e.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	arrived, err := s.store.Arrivals(ctx, e.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	d.Event, d.Total = e, len(rows)
	d.Door = rsvp.DoorList(ss, rows, arrived, d.Query)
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
				d.Notice = fmt.Sprintf("Checked in %s: %s.", row.Household.Name, paxText(n))
			} else {
				d.Notice = "Undid the check-in for " + row.Household.Name + "."
			}
		}
	}
	s.render(w, status, "checkin.html", d)
}

// checkIn sets how many people of a household have arrived. The "undo"
// button sends action=undo, which clears it.
func (s *Server) checkIn(w http.ResponseWriter, r *http.Request, csrf string) {
	q := rsvp.NormalizeDoorQuery(r.PostForm.Get("q"))
	id, convErr := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if convErr != nil {
		s.render(w, http.StatusNotFound, "notfound.html", nil)
		return
	}
	arrived := 0
	if r.PostForm.Get("action") != "undo" {
		n, err := strconv.Atoi(strings.TrimSpace(r.PostForm.Get("arrived")))
		if err != nil {
			n = -1 // reported as out of range
		}
		arrived = n
	}
	e, err := s.store.FirstEvent(r.Context())
	if errors.Is(err, store.ErrNotFound) {
		s.render(w, http.StatusNotFound, "notfound.html", nil)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	h, err := s.store.SetArrived(r.Context(), e.ID, id, arrived, s.now())
	switch {
	case err == nil:
		v := url.Values{"done": {strconv.FormatInt(id, 10)}}
		if q != "" {
			v.Set("q", q)
		}
		http.Redirect(w, r, "/checkin?"+v.Encode()+"#c"+strconv.FormatInt(id, 10), http.StatusSeeOther)
	case errors.Is(err, store.ErrNotFound):
		s.render(w, http.StatusNotFound, "notfound.html", nil)
	case errors.Is(err, rsvp.ErrArrivedRange):
		msg := fmt.Sprintf("Type a number from 0 to %d for %s (their invitation is for up to %s).", h.MaxPax, h.Name, paxText(h.MaxPax))
		s.renderDoor(w, r, http.StatusUnprocessableEntity, doorData{CSRF: csrf, Query: q, Error: msg, ErrorID: id}, 0)
	default:
		s.fail(w, err)
	}
}
