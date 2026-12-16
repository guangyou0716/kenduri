package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

type editData struct {
	Event     rsvp.Event
	Row       rsvp.GuestRow
	CSRF      string
	Form      householdForm
	Error     string
	RemoveErr string
	MaxPaxCap int
	Sides     []rsvp.Side
}

// guestRowByID finds one household on the guest list. ok is false when the
// id is not a household of the event.
func (s *Server) guestRowByID(r *http.Request) (e rsvp.Event, row rsvp.GuestRow, ok bool, err error) {
	id, convErr := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if convErr != nil {
		return e, row, false, nil
	}
	e, rows, err := s.loadGuestList(r)
	if errors.Is(err, store.ErrNotFound) {
		return e, row, false, nil
	}
	if err != nil {
		return e, row, false, err
	}
	for _, row := range rows {
		if row.Household.ID == id {
			return e, row, true, nil
		}
	}
	return e, row, false, nil
}

// renderEdit shows the edit page for the household in the URL. A nil form
// means "fill it from the stored household".
func (s *Server) renderEdit(w http.ResponseWriter, r *http.Request, status int, d editData, form *householdForm) {
	e, row, ok, err := s.guestRowByID(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !ok {
		s.render(w, http.StatusNotFound, "notfound.html", nil)
		return
	}
	d.Event, d.Row, d.MaxPaxCap = e, row, rsvp.MaxPaxPerHousehold
	d.Sides = []rsvp.Side{rsvp.SideBride, rsvp.SideGroom, rsvp.SideFamily}
	if form != nil {
		d.Form = *form
	} else {
		h := row.Household
		d.Form = householdForm{Name: h.Name, Side: string(h.Side), MaxPax: strconv.Itoa(h.MaxPax)}
	}
	s.render(w, status, "edit.html", d)
}

func (s *Server) editPage(w http.ResponseWriter, r *http.Request, csrf string) {
	s.renderEdit(w, r, http.StatusOK, editData{CSRF: csrf}, nil)
}

func (s *Server) updateHousehold(w http.ResponseWriter, r *http.Request, csrf string) {
	f := householdForm{Name: r.PostForm.Get("name"), Side: r.PostForm.Get("side"), MaxPax: r.PostForm.Get("max_pax")}
	_, row, ok, err := s.guestRowByID(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !ok {
		s.render(w, http.StatusNotFound, "notfound.html", nil)
		return
	}
	maxPax, convErr := strconv.Atoi(strings.TrimSpace(f.MaxPax))
	if convErr != nil {
		maxPax = 0 // reported as ErrMaxPax
	}
	h, err := rsvp.NewHousehold(row.Household.EventID, f.Name, rsvp.Side(f.Side), maxPax)
	if err == nil {
		h.ID, h.Code = row.Household.ID, row.Household.Code
		err = s.store.UpdateHousehold(r.Context(), h)
	}
	var below *store.PaxBelowReplyError
	var arrived *store.PaxBelowArrivedError
	msg := ""
	switch {
	case err == nil:
		id := strconv.FormatInt(h.ID, 10)
		http.Redirect(w, r, "/households?updated="+id+"#h"+id, http.StatusSeeOther)
		return
	case errors.As(err, &below):
		msg = fmt.Sprintf("They already replied that %s are coming. Keep the limit at %d or more, or ask them to change their reply first.", paxText(below.Pax), below.Pax)
	case errors.As(err, &arrived):
		msg = fmt.Sprintf("%s already checked in at the door. Keep the limit at %d or more, or undo the check-in first.", paxText(arrived.Arrived), arrived.Arrived)
	case errors.Is(err, store.ErrNotFound):
		s.render(w, http.StatusNotFound, "notfound.html", nil)
		return
	default:
		for known, m := range householdMessages {
			if errors.Is(err, known) {
				msg = m
			}
		}
	}
	if msg == "" {
		s.fail(w, err)
		return
	}
	s.renderEdit(w, r, http.StatusUnprocessableEntity, editData{CSRF: csrf, Error: msg}, &f)
}

func (s *Server) removeHousehold(w http.ResponseWriter, r *http.Request, csrf string) {
	if r.PostForm.Get("confirm") != "yes" {
		s.renderEdit(w, r, http.StatusUnprocessableEntity, editData{CSRF: csrf, RemoveErr: "Tick the box to confirm, then press Remove."}, nil)
		return
	}
	_, row, ok, err := s.guestRowByID(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if ok {
		err = s.store.RemoveHousehold(r.Context(), row.Household.ID)
	}
	if !ok || errors.Is(err, store.ErrNotFound) {
		s.render(w, http.StatusNotFound, "notfound.html", nil)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, "/households?removed=1", http.StatusSeeOther)
}
