// Package store keeps kenduri data in SQLite (modernc.org/sqlite, pure Go).
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/guangyou0716/kenduri/internal/rsvp"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// ErrNotFound is returned when an invite code, event or session does not exist.
var ErrNotFound = errors.New("store: not found")

// Store wraps one SQLite database.
//
// The pool is limited to one connection, so every transaction runs alone.
// That is what makes the session capacity check safe: SubmitReply reads the
// seats taken and writes the reply in one transaction, and no other reply can
// slip in between. For a kenduri (hundreds of replies over weeks) one writer
// is plenty.
type Store struct {
	db *sql.DB
}

// Open opens (and creates or upgrades) the database at path.
// Use ":memory:" for tests.
func Open(path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	if path != ":memory:" {
		dsn += "&_pragma=journal_mode(WAL)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(0)
	db.SetConnMaxIdleTime(0)
	s := &Store{db: db}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.dropAllUnusedSeats(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

var migrations = []string{
	// 1: events, sessions, households, replies
	`CREATE TABLE events (
		id INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		venue TEXT NOT NULL DEFAULT '',
		date TEXT NOT NULL,
		deadline TEXT NOT NULL
	);
	CREATE TABLE sessions (
		id INTEGER PRIMARY KEY,
		event_id INTEGER NOT NULL REFERENCES events(id),
		name TEXT NOT NULL,
		starts TEXT NOT NULL,
		ends TEXT NOT NULL,
		capacity INTEGER NOT NULL CHECK (capacity > 0)
	);
	CREATE TABLE households (
		id INTEGER PRIMARY KEY,
		event_id INTEGER NOT NULL REFERENCES events(id),
		code TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL,
		side TEXT NOT NULL CHECK (side IN ('bride','groom','family')),
		max_pax INTEGER NOT NULL CHECK (max_pax > 0)
	);
	CREATE TABLE replies (
		household_id INTEGER PRIMARY KEY REFERENCES households(id),
		attending INTEGER NOT NULL CHECK (attending IN (0,1)),
		pax INTEGER NOT NULL CHECK (pax >= 0),
		session_id INTEGER REFERENCES sessions(id),
		note TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL
	);
	CREATE INDEX replies_session ON replies(session_id) WHERE attending = 1;`,
	// 2: door check-in (people of a household who have arrived)
	`CREATE TABLE checkins (
		household_id INTEGER PRIMARY KEY REFERENCES households(id),
		arrived INTEGER NOT NULL CHECK (arrived > 0),
		updated_at TEXT NOT NULL
	);`,
	// 3: dietary details of a reply (people per tag, plus a short free text).
	// Existing replies get zeros and an empty text.
	`ALTER TABLE replies ADD COLUMN diet_vegetarian INTEGER NOT NULL DEFAULT 0 CHECK (diet_vegetarian BETWEEN 0 AND pax);
	ALTER TABLE replies ADD COLUMN diet_no_beef INTEGER NOT NULL DEFAULT 0 CHECK (diet_no_beef BETWEEN 0 AND pax);
	ALTER TABLE replies ADD COLUMN diet_no_seafood INTEGER NOT NULL DEFAULT 0 CHECK (diet_no_seafood BETWEEN 0 AND pax);
	ALTER TABLE replies ADD COLUMN diet_nut_allergy INTEGER NOT NULL DEFAULT 0 CHECK (diet_nut_allergy BETWEEN 0 AND pax);
	ALTER TABLE replies ADD COLUMN diet_other TEXT NOT NULL DEFAULT '';`,
	// 4: the host's table label for a household (seating). Existing
	// households get none.
	`ALTER TABLE households ADD COLUMN table_label TEXT NOT NULL DEFAULT '' CHECK (length(table_label) <= 20);`,
	// 5: seat count per table. Tables are the labels on households, so a
	// row is keyed by rsvp.TableKey of the label ("t5" for "T5"; lower case
	// can be longer than the label, hence up to 40). Existing tables get no
	// seat count.
	`CREATE TABLE table_seats (
		event_id INTEGER NOT NULL REFERENCES events(id),
		table_key TEXT NOT NULL CHECK (length(table_key) BETWEEN 1 AND 40),
		seats INTEGER NOT NULL CHECK (seats BETWEEN 1 AND 50),
		PRIMARY KEY (event_id, table_key)
	);`,
}

// replyColumns is the column list scanReply expects.
const replyColumns = `r.household_id, r.attending, r.pax, COALESCE(r.session_id, 0), r.note,
	r.diet_vegetarian, r.diet_no_beef, r.diet_no_seafood, r.diet_nut_allergy, r.diet_other, r.updated_at`

func scanReply(row rowScanner) (rsvp.Reply, error) {
	var r rsvp.Reply
	var updated string
	d := &r.Diet
	if err := row.Scan(&r.HouseholdID, &r.Attending, &r.Pax, &r.SessionID, &r.Note,
		&d.Vegetarian, &d.NoBeef, &d.NoSeafood, &d.NutAllergy, &d.Other, &updated); err != nil {
		return r, err
	}
	var err error
	r.UpdatedAt, err = parseTime(updated)
	return r, err
}

func (s *Store) migrate(ctx context.Context) error {
	var v int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return fmt.Errorf("store: read schema version: %w", err)
	}
	if v > len(migrations) {
		return fmt.Errorf("store: database schema %d is newer than this build (%d)", v, len(migrations))
	}
	for i := v; i < len(migrations); i++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("store: migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func fmtTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTime(s string) (time.Time, error) { return time.Parse(time.RFC3339Nano, s) }

// CreateEvent stores e and returns it with its ID.
func (s *Store) CreateEvent(ctx context.Context, e rsvp.Event) (rsvp.Event, error) {
	if e.Name == "" || e.Date == "" || e.Deadline.IsZero() {
		return e, errors.New("store: event needs a name, date and deadline")
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO events (name, venue, date, deadline) VALUES (?,?,?,?)`,
		e.Name, e.Venue, e.Date, fmtTime(e.Deadline))
	if err != nil {
		return e, fmt.Errorf("store: create event: %w", err)
	}
	e.ID, err = res.LastInsertId()
	return e, err
}

// Event returns the event with the given ID.
func (s *Store) Event(ctx context.Context, id int64) (rsvp.Event, error) {
	return scanEvent(s.db.QueryRowContext(ctx, `SELECT id, name, venue, date, deadline FROM events WHERE id = ?`, id))
}

// FirstEvent returns the event with the lowest ID (the MVP hosts one event).
func (s *Store) FirstEvent(ctx context.Context) (rsvp.Event, error) {
	return scanEvent(s.db.QueryRowContext(ctx, `SELECT id, name, venue, date, deadline FROM events ORDER BY id LIMIT 1`))
}

type rowScanner interface{ Scan(...any) error }

func scanEvent(row rowScanner) (rsvp.Event, error) {
	var e rsvp.Event
	var deadline string
	if err := row.Scan(&e.ID, &e.Name, &e.Venue, &e.Date, &deadline); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return e, ErrNotFound
		}
		return e, err
	}
	d, err := parseTime(deadline)
	if err != nil {
		return e, fmt.Errorf("store: event %d deadline: %w", e.ID, err)
	}
	e.Deadline = d
	return e, nil
}

// AddSession stores a session for an existing event.
func (s *Store) AddSession(ctx context.Context, se rsvp.Session) (rsvp.Session, error) {
	if se.Name == "" || se.Capacity <= 0 {
		return se, errors.New("store: session needs a name and a capacity above 0")
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO sessions (event_id, name, starts, ends, capacity) VALUES (?,?,?,?,?)`,
		se.EventID, se.Name, se.Starts, se.Ends, se.Capacity)
	if err != nil {
		return se, fmt.Errorf("store: add session: %w", err)
	}
	se.ID, err = res.LastInsertId()
	return se, err
}

// Sessions lists an event's sessions in start order.
func (s *Store) Sessions(ctx context.Context, eventID int64) ([]rsvp.Session, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, event_id, name, starts, ends, capacity FROM sessions WHERE event_id = ? ORDER BY starts, id`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rsvp.Session
	for rows.Next() {
		var se rsvp.Session
		if err := rows.Scan(&se.ID, &se.EventID, &se.Name, &se.Starts, &se.Ends, &se.Capacity); err != nil {
			return nil, err
		}
		out = append(out, se)
	}
	return out, rows.Err()
}

// AddHousehold stores a household. When h.Code is empty a new random code is
// generated (retrying on the very unlikely clash).
func (s *Store) AddHousehold(ctx context.Context, h rsvp.Household) (rsvp.Household, error) {
	if h.Name == "" || h.MaxPax <= 0 || !rsvp.ValidSide(h.Side) {
		return h, errors.New("store: household needs a name, a known side and a pax limit above 0")
	}
	h.Code = rsvp.NormalizeCode(h.Code)
	generate := h.Code == ""
	for attempt := 0; attempt < 5; attempt++ {
		if generate {
			c, err := rsvp.NewCode()
			if err != nil {
				return h, err
			}
			h.Code = c
		}
		res, err := s.db.ExecContext(ctx, `INSERT INTO households (event_id, code, name, side, max_pax) VALUES (?,?,?,?,?)`,
			h.EventID, h.Code, h.Name, string(h.Side), h.MaxPax)
		if err != nil {
			if generate && isUniqueViolation(err) {
				continue
			}
			return h, fmt.Errorf("store: add household: %w", err)
		}
		h.ID, err = res.LastInsertId()
		return h, err
	}
	return h, errors.New("store: could not find a free invite code")
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// Households lists an event's households by name.
func (s *Store) Households(ctx context.Context, eventID int64) ([]rsvp.Household, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, event_id, code, name, side, max_pax, table_label FROM households WHERE event_id = ? ORDER BY name, id`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rsvp.Household
	for rows.Next() {
		var h rsvp.Household
		var side string
		if err := rows.Scan(&h.ID, &h.EventID, &h.Code, &h.Name, &side, &h.MaxPax, &h.Table); err != nil {
			return nil, err
		}
		h.Side = rsvp.Side(side)
		out = append(out, h)
	}
	return out, rows.Err()
}

// HouseholdByCode finds a household by its invite code (normalised first).
func (s *Store) HouseholdByCode(ctx context.Context, code string) (rsvp.Household, error) {
	return householdByCode(ctx, s.db, code)
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func householdByCode(ctx context.Context, q querier, code string) (rsvp.Household, error) {
	var h rsvp.Household
	var side string
	err := q.QueryRowContext(ctx, `SELECT id, event_id, code, name, side, max_pax, table_label FROM households WHERE code = ?`,
		rsvp.NormalizeCode(code)).Scan(&h.ID, &h.EventID, &h.Code, &h.Name, &side, &h.MaxPax, &h.Table)
	if errors.Is(err, sql.ErrNoRows) {
		return h, ErrNotFound
	}
	h.Side = rsvp.Side(side)
	return h, err
}

// Replies lists all replies for an event.
func (s *Store) Replies(ctx context.Context, eventID int64) ([]rsvp.Reply, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+replyColumns+`
		FROM replies r JOIN households h ON h.id = r.household_id WHERE h.event_id = ?`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rsvp.Reply
	for rows.Next() {
		r, err := scanReply(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Reply returns a household's current reply; ok is false when it has not replied.
func (s *Store) Reply(ctx context.Context, householdID int64) (r rsvp.Reply, ok bool, err error) {
	r, err = scanReply(s.db.QueryRowContext(ctx, `SELECT `+replyColumns+` FROM replies r WHERE r.household_id = ?`, householdID))
	if errors.Is(err, sql.ErrNoRows) {
		return rsvp.Reply{}, false, nil
	}
	if err != nil {
		return r, false, err
	}
	return r, true, nil
}

// SubmitReply records (or replaces) the reply of the household with the given
// invite code. The capacity check and the write happen in one transaction.
func (s *Store) SubmitReply(ctx context.Context, code string, r rsvp.Reply, now time.Time) (rsvp.Household, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return rsvp.Household{}, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	h, err := householdByCode(ctx, tx, code)
	if err != nil {
		return h, err
	}
	e, err := scanEvent(tx.QueryRowContext(ctx, `SELECT id, name, venue, date, deadline FROM events WHERE id = ?`, h.EventID))
	if err != nil {
		return h, err
	}
	r.HouseholdID = h.ID
	var session *rsvp.Session
	taken := 0
	if r.Attending && r.SessionID != 0 {
		var se rsvp.Session
		err := tx.QueryRowContext(ctx, `SELECT id, event_id, name, starts, ends, capacity FROM sessions WHERE id = ?`, r.SessionID).
			Scan(&se.ID, &se.EventID, &se.Name, &se.Starts, &se.Ends, &se.Capacity)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return h, rsvp.ErrWrongSession
		case err != nil:
			return h, err
		}
		session = &se
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(pax), 0) FROM replies WHERE session_id = ? AND attending = 1 AND household_id <> ?`,
			se.ID, h.ID).Scan(&taken); err != nil {
			return h, err
		}
	}
	if err := rsvp.Check(e, h, session, taken, r, now); err != nil {
		return h, err
	}
	var sessionID any
	if r.Attending {
		sessionID = r.SessionID
	}
	d := r.Diet
	if _, err := tx.ExecContext(ctx, `INSERT INTO replies (household_id, attending, pax, session_id, note,
			diet_vegetarian, diet_no_beef, diet_no_seafood, diet_nut_allergy, diet_other, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(household_id) DO UPDATE SET attending = excluded.attending, pax = excluded.pax,
			session_id = excluded.session_id, note = excluded.note,
			diet_vegetarian = excluded.diet_vegetarian, diet_no_beef = excluded.diet_no_beef,
			diet_no_seafood = excluded.diet_no_seafood, diet_nut_allergy = excluded.diet_nut_allergy,
			diet_other = excluded.diet_other, updated_at = excluded.updated_at`,
		h.ID, r.Attending, r.Pax, sessionID, r.Note,
		d.Vegetarian, d.NoBeef, d.NoSeafood, d.NutAllergy, d.Other, fmtTime(now)); err != nil {
		return h, fmt.Errorf("store: save reply: %w", err)
	}
	return h, tx.Commit()
}

// Summary builds the host dashboard numbers for an event.
func (s *Store) Summary(ctx context.Context, eventID int64) (rsvp.Summary, error) {
	sessions, err := s.Sessions(ctx, eventID)
	if err != nil {
		return rsvp.Summary{}, err
	}
	hs, err := s.Households(ctx, eventID)
	if err != nil {
		return rsvp.Summary{}, err
	}
	rs, err := s.Replies(ctx, eventID)
	if err != nil {
		return rsvp.Summary{}, err
	}
	return rsvp.Summarize(sessions, hs, rs), nil
}
