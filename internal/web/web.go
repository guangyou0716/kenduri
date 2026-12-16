// Package web serves the kenduri pages with html/template.
package web

import (
	"bytes"
	"embed"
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

var sideLabels = map[rsvp.Side]string{
	rsvp.SideBride:  "Bride's side (pihak perempuan)",
	rsvp.SideGroom:  "Groom's side (pihak lelaki)",
	rsvp.SideFamily: "Family / both",
}

var funcs = template.FuncMap{
	"myt": fmtMYT,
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
	"sideLabel": func(s rsvp.Side) string { return sideLabels[s] },
	"pax":       paxText,
	"plural":    plural,
	// englishHead feeds the shared "doc" template on the English-only host pages.
	"englishHead": englishHead,
}

func fmtMYT(t time.Time) string { return t.In(myt).Format("2 Jan 2006, 15:04") + " MYT" }

func paxText(n int) string {
	if n == 1 {
		return "1 person"
	}
	return strconv.Itoa(n) + " people"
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
	Closed  bool
	CSRF    string
}

type sideCount struct {
	Side rsvp.Side
	Pax  int
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request, csrf string) {
	ctx := r.Context()
	e, err := s.store.FirstEvent(ctx)
	if errors.Is(err, store.ErrNotFound) {
		s.render(w, http.StatusOK, "empty.html", csrf)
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
	d := dashboardData{Event: e, Summary: sum, Closed: !s.now().Before(e.Deadline), CSRF: csrf}
	for _, side := range []rsvp.Side{rsvp.SideBride, rsvp.SideGroom, rsvp.SideFamily} {
		d.Sides = append(d.Sides, sideCount{Side: side, Pax: sum.AttendingBySide[side]})
	}
	s.render(w, http.StatusOK, "dashboard.html", d)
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
