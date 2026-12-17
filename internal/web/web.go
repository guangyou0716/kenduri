// Package web serves the kenduri pages with html/template.
package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

// Malaysia has no daylight saving, so a fixed zone avoids depending on the
// host's tzdata.
var myt = time.FixedZone("MYT", 8*3600)

var funcs = template.FuncMap{
	"pct": func(taken, capacity int) int {
		if capacity <= 0 {
			return 0
		}
		p := taken * 100 / capacity
		if p > 100 {
			p = 100
		}
		return p
	},
}

// Server holds what the handlers need.
type Server struct {
	store *store.Store
	now   func() time.Time
	tmpl  *template.Template
	log   *slog.Logger
	auth  *auth
	cfg   Config
}

// New builds the HTTP handler. now is injected so tests control the clock.
func New(st *store.Store, now func() time.Time, log *slog.Logger, cfg Config) (http.Handler, error) {
	if cfg.LiveEvery == 0 {
		cfg.LiveEvery = DefaultLiveEvery
	}
	if cfg.LiveEvery < time.Second || cfg.LiveEvery > time.Hour {
		return nil, ErrLiveEvery
	}
	a, err := newAuth(cfg, now)
	if err != nil {
		return nil, err
	}
	t, err := template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	s := &Server{store: st, now: now, tmpl: t, log: log, auth: a, cfg: cfg}
	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.host(s.dashboard))
	mux.HandleFunc("GET /households", s.host(s.householdsPage))
	mux.HandleFunc("POST /households", s.hostPost(s.addHousehold))
	mux.HandleFunc("GET /households.csv", s.host(s.householdsCSV))
	mux.HandleFunc("GET /households/import", s.host(s.importPage))
	mux.HandleFunc("POST /households/import", s.hostImport(maxUploadBytes, s.importPreview))
	mux.HandleFunc("POST /households/import/confirm", s.hostImport(maxConfirmBytes, s.importConfirm))
	mux.HandleFunc("GET /households/{id}/edit", s.host(s.editPage))
	mux.HandleFunc("POST /households/{id}", s.hostPost(s.updateHousehold))
	mux.HandleFunc("POST /households/{id}/remove", s.hostPost(s.removeHousehold))
	mux.HandleFunc("POST /households/{id}/diet", s.hostPost(s.updateDiet))
	mux.HandleFunc("POST /households/{id}/table", s.hostPost(s.updateTable))
	mux.HandleFunc("GET /tables", s.host(s.tablesPage))
	mux.HandleFunc("POST /tables/seats", s.hostPost(s.updateSeats))
	mux.HandleFunc("GET /dietary", s.host(s.dietaryPage))
	mux.HandleFunc("GET /dietary.csv", s.host(s.dietaryCSV))
	mux.HandleFunc("GET /checkin", s.host(s.doorPage))
	mux.HandleFunc("POST /checkin/{id}", s.hostPost(s.checkIn))
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.loginSubmit)
	mux.HandleFunc("POST /logout", s.logout)
	mux.HandleFunc("GET /i/{code}", s.guestPage)
	mux.HandleFunc("POST /i/{code}", s.guestSubmit)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	return securityHeaders(mux), nil
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		// Invite codes will be in URLs: never leak them to other sites.
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

type dashboardData struct {
	Event   rsvp.Event
	Summary rsvp.Summary
	Sides   []sideCount
	Arrived int // people checked in at the door
	Closed  bool
	hostCtx

	// Live totals (htmx polling, see dashboard).
	ETag      string // version of the totals on screen
	LiveEvery string // htmx interval, e.g. "15000ms"
	Fragment  bool   // answering a poll: only the totals and the announcement
}

// LiveHeaders is the hx-headers JSON that sends the ETag of the totals on
// screen with the next poll.
func (d dashboardData) LiveHeaders() (string, error) {
	b, err := json.Marshal(map[string]string{"If-None-Match": d.ETag})
	return string(b), err
}

type sideCount struct {
	Side rsvp.Side
	Pax  int
}

// dashboard shows the headcount. With JS, htmx asks for the same URL every
// LiveEvery (and when the tab is shown again) with HX-Request and the ETag
// of the totals on screen in If-None-Match. Unchanged totals answer 304, so
// nothing is swapped and screen readers hear nothing; changed totals answer
// just the "dash-live" part plus a short announcement.
func (s *Server) dashboard(w http.ResponseWriter, r *http.Request, hc hostCtx) {
	ctx := r.Context()
	htmx := isHTMX(r)
	e, err := s.store.FirstEvent(ctx)
	if errors.Is(err, store.ErrNotFound) {
		if htmx {
			// Nothing to poll any more: reload into the empty page.
			w.Header().Set("HX-Refresh", "true")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		s.render(w, http.StatusOK, "empty.html", hc)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	sum, err := s.store.Summary(ctx, e.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	arrived, err := s.store.Arrivals(ctx, e.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	d := dashboardData{
		Event: e, Summary: sum, Closed: !s.now().Before(e.Deadline), hostCtx: hc,
		LiveEvery: strconv.FormatInt(s.cfg.LiveEvery.Milliseconds(), 10) + "ms",
	}
	for _, n := range arrived {
		d.Arrived += n
	}
	for _, side := range []rsvp.Side{rsvp.SideBride, rsvp.SideGroom, rsvp.SideFamily} {
		d.Sides = append(d.Sides, sideCount{Side: side, Pax: sum.AttendingBySide[side]})
	}
	// The ETag is a hash of the rendered totals, so it changes with any
	// number, name or language on screen and with nothing else.
	var buf bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&buf, "dash-totals", d); err != nil {
		s.fail(w, fmt.Errorf("render dash-totals: %w", err))
		return
	}
	sum256 := sha256.Sum256(buf.Bytes())
	d.ETag = `"` + base64.RawURLEncoding.EncodeToString(sum256[:12]) + `"`
	if !htmx {
		s.render(w, http.StatusOK, "dashboard.html", d)
		return
	}
	w.Header().Set("ETag", d.ETag)
	if r.Header.Get("If-None-Match") == d.ETag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	d.Fragment = true
	s.render(w, http.StatusOK, "dash-live", d)
}

// render executes the template into a buffer first, so a template error
// becomes a plain 500 instead of a half-written page with a 200 status.
func (s *Server) render(w http.ResponseWriter, status int, name string, data any) {
	var buf bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		s.fail(w, fmt.Errorf("render %s: %w", name, err))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	s.log.Error("request failed", "err", err)
	http.Error(w, "Something went wrong. Please try again.", http.StatusInternalServerError)
}
