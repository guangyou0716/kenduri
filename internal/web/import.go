package web

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

// Request size limits for the two import posts. The upload carries the file
// plus multipart overhead; the confirm form carries the checked rows back,
// URL-encoded (a Chinese or Malay name can grow up to 9x).
const (
	maxUploadBytes  = rsvp.MaxImportBytes + 8<<10
	maxConfirmBytes = 9*rsvp.MaxImportBytes + 8<<10
)

type importData struct {
	Event   rsvp.Event
	CSRF    string
	Error   string
	Changed bool
	Preview *rsvp.ImportPreview
	Payload string // ready rows as CSV, sent back by the confirm form
	Skipped int
	MaxKB   int
	MaxRows int
}

var importMessages = map[error]string{
	rsvp.ErrImportEmpty:    "The file has no households in it.",
	rsvp.ErrImportTooBig:   "The file is too big. Split it into files of 64 KB or less.",
	rsvp.ErrImportTooMany:  "The file has more than 500 households. Split it into smaller files.",
	rsvp.ErrImportEncoding: "The file is not UTF-8 text. In Excel choose Save As → \"CSV UTF-8\".",
	rsvp.ErrImportHeader:   "The first row must name the columns household, side and invited_pax.",
}

// importMessage turns a whole-file error into words for the host.
func importMessage(err error) string {
	for known, m := range importMessages {
		if errors.Is(err, known) {
			return m
		}
	}
	return "The file could not be read as CSV. Check for a stray quote mark (\") and try again."
}

// hostImport is hostPost for the import posts: a bigger body limit, multipart
// for the file upload, and a friendly page when the file is too big.
func (s *Server) hostImport(limit int64, next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		sess, ok := s.auth.session(r)
		if !ok || !sameOrigin(r) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		var err error
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			err = r.ParseMultipartForm(limit)
		} else {
			err = r.ParseForm()
		}
		if mbe := (*http.MaxBytesError)(nil); errors.As(err, &mbe) {
			s.renderImport(w, r, http.StatusRequestEntityTooLarge, importData{CSRF: s.auth.csrfToken(sess), Error: importMessage(rsvp.ErrImportTooBig)})
			return
		}
		if err != nil || !s.auth.csrfOK(sess, r.PostForm.Get("csrf")) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll() //nolint:errcheck // temp files only
		}
		next(w, r, s.auth.csrfToken(sess))
	}
}

func (s *Server) renderImport(w http.ResponseWriter, r *http.Request, status int, d importData) {
	e, err := s.store.FirstEvent(r.Context())
	if errors.Is(err, store.ErrNotFound) {
		s.render(w, http.StatusOK, "empty.html", d.CSRF)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	d.Event, d.MaxKB, d.MaxRows = e, rsvp.MaxImportBytes>>10, rsvp.MaxImportRows
	if d.Preview != nil {
		d.Payload = rsvp.EncodeImport(d.Preview.Households())
		d.Skipped = len(d.Preview.Rows) - d.Preview.Ready
	}
	s.render(w, status, "import.html", d)
}

func (s *Server) importPage(w http.ResponseWriter, r *http.Request, csrf string) {
	s.renderImport(w, r, http.StatusOK, importData{CSRF: csrf})
}

// check parses data against the current guest list. fileErr is a problem
// with the host's file; err is a server problem.
func (s *Server) check(r *http.Request, data []byte) (e rsvp.Event, p rsvp.ImportPreview, fileErr, err error) {
	e, err = s.store.FirstEvent(r.Context())
	if err != nil {
		return e, p, nil, err
	}
	hs, err := s.store.Households(r.Context(), e.ID)
	if err != nil {
		return e, p, nil, err
	}
	existing := make(map[string]bool, len(hs))
	for _, h := range hs {
		existing[rsvp.NameKey(h.Name)] = true
	}
	p, fileErr = rsvp.ParseHouseholdsCSV(e.ID, data, existing)
	return e, p, fileErr, nil
}

// plural is "1 invitation" / "3 invitations".
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

func (s *Server) importPreview(w http.ResponseWriter, r *http.Request, csrf string) {
	f, _, err := r.FormFile("file")
	if err != nil {
		s.renderImport(w, r, http.StatusUnprocessableEntity, importData{CSRF: csrf, Error: "Choose a CSV file first."})
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, rsvp.MaxImportBytes+1))
	if err != nil {
		s.fail(w, err)
		return
	}
	_, p, fileErr, err := s.check(r, data)
	if err != nil {
		s.fail(w, err)
		return
	}
	if fileErr != nil {
		s.renderImport(w, r, http.StatusUnprocessableEntity, importData{CSRF: csrf, Error: importMessage(fileErr)})
		return
	}
	s.renderImport(w, r, http.StatusOK, importData{CSRF: csrf, Preview: &p})
}

func (s *Server) importConfirm(w http.ResponseWriter, r *http.Request, csrf string) {
	rows := []byte(r.PostForm.Get("rows"))
	e, p, fileErr, err := s.check(r, rows)
	if err != nil {
		s.fail(w, err)
		return
	}
	if fileErr != nil {
		s.renderImport(w, r, http.StatusUnprocessableEntity, importData{CSRF: csrf, Error: importMessage(fileErr)})
		return
	}
	// Someone added or renamed a household since the preview: show it again.
	if p.Ready != len(p.Rows) {
		s.renderImport(w, r, http.StatusConflict, importData{CSRF: csrf, Preview: &p, Changed: true})
		return
	}
	n, err := s.store.ImportHouseholds(r.Context(), e.ID, p.Households())
	if errors.Is(err, store.ErrNameTaken) {
		// Lost a race with another tab between check and import.
		if _, p, fileErr, err = s.check(r, rows); err == nil && fileErr == nil {
			s.renderImport(w, r, http.StatusConflict, importData{CSRF: csrf, Preview: &p, Changed: true})
			return
		}
		err = errors.Join(err, fileErr, store.ErrNameTaken)
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	s.log.Info("households imported", "event", e.ID, "count", n)
	http.Redirect(w, r, "/households?imported="+strconv.Itoa(n), http.StatusSeeOther)
}
