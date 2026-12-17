package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/guangyou0716/kenduri/internal/rsvp"
)

// SetTable sets (or, with an empty label, clears) the host's table label for
// a household. The label is cleaned and checked with rsvp.CleanTable first;
// the update runs in one transaction and returns ErrNotFound when the
// household does not exist (say it was removed in another tab).
func (s *Store) SetTable(ctx context.Context, householdID int64, label string) error {
	label, err := rsvp.CleanTable(label)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	var eventID int64
	var before string
	err = tx.QueryRowContext(ctx, `SELECT event_id, table_label FROM households WHERE id = ?`, householdID).Scan(&eventID, &before)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("store: set table: %w", err)
	}
	res, err := tx.ExecContext(ctx, `UPDATE households SET table_label = ? WHERE id = ?`, label, householdID)
	if err != nil {
		return fmt.Errorf("store: set table: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	// Moving the last household off a table removes that table, so its seat
	// count goes too; a table made again later with the same label starts
	// without a count.
	if before != "" && rsvp.TableKey(before) != rsvp.TableKey(label) {
		if err := dropUnusedSeats(ctx, tx, eventID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// dropUnusedSeats deletes the seat counts of eventID's tables that no
// household has any more. Table keys are made in Go (rsvp.TableKey folds
// case and spaces), so the labels are compared here rather than in SQL.
func dropUnusedSeats(ctx context.Context, tx *sql.Tx, eventID int64) error {
	used := map[string]bool{}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT table_label FROM households WHERE event_id = ? AND table_label <> ''`, eventID)
	if err != nil {
		return fmt.Errorf("store: unused seats: %w", err)
	}
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			rows.Close()
			return err
		}
		used[rsvp.TableKey(l)] = true
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = tx.QueryContext(ctx, `SELECT table_key FROM table_seats WHERE event_id = ?`, eventID)
	if err != nil {
		return fmt.Errorf("store: unused seats: %w", err)
	}
	var stale []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return err
		}
		if !used[k] {
			stale = append(stale, k)
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, k := range stale {
		if _, err := tx.ExecContext(ctx, `DELETE FROM table_seats WHERE event_id = ? AND table_key = ?`, eventID, k); err != nil {
			return fmt.Errorf("store: unused seats: %w", err)
		}
	}
	return nil
}

// dropAllUnusedSeats removes seat counts left behind by earlier builds, which
// kept a table's count after its last household moved away or was removed.
// It runs on every open; with no leftovers it changes nothing.
func (s *Store) dropAllUnusedSeats(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT event_id FROM table_seats`)
	if err != nil {
		return fmt.Errorf("store: unused seats: %w", err)
	}
	var events []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		events = append(events, id)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range events {
		if err := dropUnusedSeats(ctx, tx, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetSeats gives the table labelled label in eventID a seat count; 0 clears
// it. The label is cleaned and checked like a household's table label and
// must not be empty; seats must be 0..rsvp.MaxSeats. ErrNotFound means no
// household of the event has that table (say its last household was moved
// in another tab), so the count would not show anywhere.
func (s *Store) SetSeats(ctx context.Context, eventID int64, label string, seats int) error {
	label, err := rsvp.CleanTable(label)
	if err != nil {
		return err
	}
	if label == "" {
		return rsvp.ErrTableLabel
	}
	if seats < 0 || seats > rsvp.MaxSeats {
		return rsvp.ErrSeats
	}
	key := rsvp.TableKey(label)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT table_label FROM households WHERE event_id = ? AND table_label <> ''`, eventID)
	if err != nil {
		return fmt.Errorf("store: set seats: %w", err)
	}
	found := false
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			rows.Close()
			return err
		}
		found = found || rsvp.TableKey(l) == key
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !found {
		return ErrNotFound
	}
	if seats == 0 {
		_, err = tx.ExecContext(ctx, `DELETE FROM table_seats WHERE event_id = ? AND table_key = ?`, eventID, key)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO table_seats (event_id, table_key, seats) VALUES (?, ?, ?)
			ON CONFLICT (event_id, table_key) DO UPDATE SET seats = excluded.seats`, eventID, key, seats)
	}
	if err != nil {
		return fmt.Errorf("store: set seats: %w", err)
	}
	return tx.Commit()
}

// TableSeats returns the seat count of each table in eventID, keyed by
// rsvp.TableKey of the label.
func (s *Store) TableSeats(ctx context.Context, eventID int64) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT table_key, seats FROM table_seats WHERE event_id = ?`, eventID)
	if err != nil {
		return nil, fmt.Errorf("store: table seats: %w", err)
	}
	defer rows.Close()
	m := map[string]int{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		m[k] = n
	}
	return m, rows.Err()
}
