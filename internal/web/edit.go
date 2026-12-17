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
	// Dietary needs section (only for a coming household).
	DietTags   []rsvp.DietTag
	DietIn     map[string]string // shown values: tag name or "other" -> text
	DietErr    string
	DietNotice string
	// Table section: the shown label (stored, or what the host typed when
	// it was refused), its error and the saved notice.
	TableIn     string
	TableErr    string
	TableNotice string
	MaxTable    int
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
	d.DietTags = rsvp.DietTags
	if row.Status != rsvp.StatusAttending {
		d.DietNotice = "" // a stale ?diet=saved link after the guest declined
	}
	if d.DietIn == nil {
		d.DietIn = dietShown(row.Reply.Diet)
	}
	if d.TableErr == "" {
		d.TableIn = row.Household.Table
	}
	d.MaxTable = rsvp.MaxTableLen
	if form != nil {
		d.Form = *form
	} else {
		h := row.Household
		d.Form = householdForm{Name: h.Name, Side: string(h.Side), MaxPax: strconv.Itoa(h.MaxPax)}
	}
	s.render(w, status, "edit.html", d)
}

func (s *Server) editPage(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	d := editData{hostCtx: hc}
	if r.URL.Query().Get("diet") == "saved" {
		d.DietNotice = hc.P.T("diet.edit.saved")
	}
	if r.URL.Query().Get("table") == "saved" {
		d.TableNotice = hc.P.T("table.edit.saved")
	}
	s.renderEdit(w, r, http.StatusOK, d, nil)
}

// dietShown is the stored diet as form values (empty box for nobody).
func dietShown(d rsvp.Diet) map[string]string {
	in := map[string]string{"other": d.Other}
	for _, t := range rsvp.DietTags {
		if n := d.Count(t); n != 0 {
			in[string(t)] = strconv.Itoa(n)
		}
	}
	return in
}

// updateDiet lets the host correct a coming household's dietary counts and
// other needs (say the guest phoned). The fields and rules are the guest
// form's; the store re-reads the reply and checks it in one transaction.
func (s *Server) updateDiet(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	_, row, ok, err := s.guestRowByID(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !ok {
		s.hostNotFound(w, hc)
		return
	}
	in := map[string]string{"other": r.PostForm.Get("diet_other")}
	for _, t := range rsvp.DietTags {
		in[string(t)] = r.PostForm.Get("diet_" + string(t))
	}
	d, err := parseDiet(r)
	if err == nil {
		err = s.store.SetDiet(r.Context(), row.Household.ID, d)
	}
	status, msg := http.StatusUnprocessableEntity, ""
	switch {
	case err == nil:
		id := strconv.FormatInt(row.Household.ID, 10)
		http.Redirect(w, r, "/households/"+id+"/edit?diet=saved#diet", http.StatusSeeOther)
		return
	case errors.Is(err, store.ErrNotAttending):
		status, msg = http.StatusConflict, hc.P.T("diet.edit.gone")
	case errors.Is(err, rsvp.ErrDietPax), errors.Is(err, rsvp.ErrDietOther):
		msg = hc.P.T(guestMessage(err), "max", strconv.Itoa(rsvp.MaxDietOther))
	default:
		s.fail(w, err)
		return
	}
	s.renderEdit(w, r, status, editData{hostCtx: hc, DietErr: msg, DietIn: in}, nil)
}

// updateTable sets or clears the household's table label. The guest sees it
// once coming and the door page shows it; the store cleans and checks it.
func (s *Server) updateTable(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	_, row, ok, err := s.guestRowByID(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !ok {
		s.hostNotFound(w, hc)
		return
	}
	typed := r.PostForm.Get("table")
	err = s.store.SetTable(r.Context(), row.Household.ID, typed)
	switch {
	case err == nil:
		id := strconv.FormatInt(row.Household.ID, 10)
		http.Redirect(w, r, "/households/"+id+"/edit?table=saved#table", http.StatusSeeOther)
	case errors.Is(err, rsvp.ErrTableLabel):
		msg := hc.P.T("err.table", "max", strconv.Itoa(rsvp.MaxTableLen))
		s.renderEdit(w, r, http.StatusUnprocessableEntity, editData{hostCtx: hc, TableErr: msg, TableIn: typed}, nil)
	case errors.Is(err, store.ErrNotFound):
		s.hostNotFound(w, hc)
	default:
		s.fail(w, err)
	}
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
