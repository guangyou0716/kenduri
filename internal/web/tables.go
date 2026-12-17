package web

import (
	"errors"
	"net/http"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

type tablesData struct {
	Event rsvp.Event
	Plan  rsvp.TablePlan
	hostCtx
}

// tablesPage is the host's seating list (read only): each table label with
// its households, the people expected there and the people checked in, then
// the households coming without a table. Labels are set on the edit page.
func (s *Server) tablesPage(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	e, rows, err := s.loadGuestList(r)
	if errors.Is(err, store.ErrNotFound) {
		s.render(w, http.StatusOK, "empty.html", hc)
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
	s.render(w, http.StatusOK, "tables.html", tablesData{Event: e, Plan: rsvp.TableList(rows, arrived), hostCtx: hc})
}

// tableGroupCtx is what the table-households template gets: one group and
// the page data (for the printer and side names).
type tableGroupCtx struct {
	G rsvp.TableGroup
	D tablesData
}

// Group pairs a table group with the page data.
func (d tablesData) Group(g rsvp.TableGroup) tableGroupCtx { return tableGroupCtx{G: g, D: d} }
