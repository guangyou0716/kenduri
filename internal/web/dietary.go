package web

import (
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

type dietData struct {
	Event  rsvp.Event
	Report rsvp.DietReport
	Tags   []rsvp.DietTag
	hostCtx
}

// Diet is a dietary tag's label in the host's language.
func (h hostCtx) Diet(t rsvp.DietTag) string { return h.P.T("diet." + string(t)) }

// loadDietary reads the first event and builds the caterer's report.
func (s *Server) loadDietary(r *http.Request) (rsvp.Event, rsvp.DietReport, error) {
	ctx := r.Context()
	e, err := s.store.FirstEvent(ctx)
	if err != nil {
		return e, rsvp.DietReport{}, err
	}
	ss, err := s.store.Sessions(ctx, e.ID)
	if err != nil {
		return e, rsvp.DietReport{}, err
	}
	hs, err := s.store.Households(ctx, e.ID)
	if err != nil {
		return e, rsvp.DietReport{}, err
	}
	rs, err := s.store.Replies(ctx, e.ID)
	if err != nil {
		return e, rsvp.DietReport{}, err
	}
	return e, rsvp.Dietary(ss, rsvp.GuestList(ss, hs, rs)), nil
}

// dietaryPage shows the caterer's numbers: people per dietary tag for each
// session and in total, and the coming households with needs or notes.
func (s *Server) dietaryPage(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	e, rep, err := s.loadDietary(r)
	if errors.Is(err, store.ErrNotFound) {
		s.render(w, http.StatusOK, "empty.html", hc)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	s.render(w, http.StatusOK, "dietary.html", dietData{Event: e, Report: rep, Tags: rsvp.DietTags, hostCtx: hc})
}

// dietaryCSV is one row per coming household with dietary needs or a note,
// for the caterer. Columns sum to the totals on the dietary page. Headers
// and tag columns stay English like the guest list export.
func (s *Server) dietaryCSV(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	e, rep, err := s.loadDietary(r)
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, hc.P.T("empty.title"), http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"kenduri-dietary-%s.csv\"", s.now().In(myt).Format("2006-01-02")))
	_, _ = w.Write([]byte("\ufeff")) // Excel: read the file as UTF-8
	cw := csv.NewWriter(w)
	head := []string{"household", "side", "session", "session_time", "attending_pax"}
	for _, t := range rsvp.DietTags {
		head = append(head, string(t))
	}
	_ = cw.Write(append(head, "other_dietary", "note"))
	for _, row := range rep.Rows {
		session, sessionTime := "", ""
		if row.Session != nil {
			session, sessionTime = row.Session.Name, row.Session.Starts+"-"+row.Session.Ends
		}
		rec := []string{csvCell(row.Household.Name), string(row.Household.Side), csvCell(session), sessionTime, strconv.Itoa(row.Reply.Pax)}
		for _, t := range rsvp.DietTags {
			rec = append(rec, strconv.Itoa(row.Reply.Diet.Count(t)))
		}
		_ = cw.Write(append(rec, csvCell(row.Reply.Diet.Other), csvCell(row.Reply.Note)))
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		s.log.Error("csv", "event", e.ID, "err", err)
	}
}
