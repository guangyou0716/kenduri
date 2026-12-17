package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

type editData struct {
	Event rsvp.Event
	Row   rsvp.GuestRow
	hostCtx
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
		s.hostNotFound(w, d.hostCtx)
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

func (s *Server) editPage(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	s.renderEdit(w, r, http.StatusOK, editData{hostCtx: hc}, nil)
}

func (s *Server) updateHousehold(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	f := householdForm{Name: r.PostForm.Get("name"), Side: r.PostForm.Get("side"), MaxPax: r.PostForm.Get("max_pax")}
	_, row, ok, err := s.guestRowByID(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !ok {
		s.hostNotFound(w, hc)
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
		msg = hc.P.T("edit.err.reply", "pax", hc.P.Pax(below.Pax), "n", strconv.Itoa(below.Pax))
	case errors.As(err, &arrived):
		msg = hc.P.T("edit.err.arrived", "pax", hc.P.Pax(arrived.Arrived), "n", strconv.Itoa(arrived.Arrived))
	case errors.Is(err, store.ErrNotFound):
		s.hostNotFound(w, hc)
		return
	default:
		msg = householdMessage(hc.P, err)
	}
	if msg == "" {
		s.fail(w, err)
		return
	}
	s.renderEdit(w, r, http.StatusUnprocessableEntity, editData{hostCtx: hc, Error: msg}, &f)
}

func (s *Server) removeHousehold(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	if r.PostForm.Get("confirm") != "yes" {
		s.renderEdit(w, r, http.StatusUnprocessableEntity, editData{hostCtx: hc, RemoveErr: hc.P.T("edit.err.tick")}, nil)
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
		s.hostNotFound(w, hc)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	http.Redirect(w, r, "/households?removed=1", http.StatusSeeOther)
}
