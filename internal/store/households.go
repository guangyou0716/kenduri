package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/guangyou0716/kenduri/internal/rsvp"
)

// PaxBelowReplyError means a household already replied with more people than
// the new limit. Pax is how many they said are coming.
type PaxBelowReplyError struct{ Pax int }

func (e *PaxBelowReplyError) Error() string {
	return fmt.Sprintf("store: household already replied with %d people", e.Pax)
}

// PaxBelowArrivedError means more people of a household are already checked
// in at the door than the new limit.
type PaxBelowArrivedError struct{ Arrived int }

func (e *PaxBelowArrivedError) Error() string {
	return fmt.Sprintf("store: %d people of this household are already checked in", e.Arrived)
}

// UpdateHousehold changes a household's name, side and limit. The invite code
// and event stay the same, so links already sent keep working. The limit
// cannot go below the number of people in a "coming" reply or already
// checked in at the door; those checks and the update share one transaction
// so a reply or check-in landing in between is seen.
func (s *Store) UpdateHousehold(ctx context.Context, h rsvp.Household) error {
	if h.Name == "" || h.MaxPax <= 0 || !rsvp.ValidSide(h.Side) {
		return errors.New("store: household needs a name, a known side and a pax limit above 0")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	var replied int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(pax), 0) FROM replies WHERE household_id = ? AND attending = 1`, h.ID).Scan(&replied); err != nil {
		return err
	}
	if replied > h.MaxPax {
		return &PaxBelowReplyError{Pax: replied}
	}
	var arrived int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(arrived), 0) FROM checkins WHERE household_id = ?`, h.ID).Scan(&arrived); err != nil {
		return err
	}
	if arrived > h.MaxPax {
		return &PaxBelowArrivedError{Arrived: arrived}
	}
	res, err := tx.ExecContext(ctx, `UPDATE households SET name = ?, side = ?, max_pax = ? WHERE id = ?`,
		h.Name, string(h.Side), h.MaxPax, h.ID)
	if err != nil {
		return fmt.Errorf("store: update household: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// RemoveHousehold deletes a household, its reply and its check-in. Its
// guest link stops working (404) and its places go back to the session.
func (s *Store) RemoveHousehold(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	if _, err := tx.ExecContext(ctx, `DELETE FROM checkins WHERE household_id = ?`, id); err != nil {
		return fmt.Errorf("store: remove check-in: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM replies WHERE household_id = ?`, id); err != nil {
		return fmt.Errorf("store: remove reply: %w", err)
	}
	var eventID int64
	var table string
	err = tx.QueryRowContext(ctx, `SELECT event_id, table_label FROM households WHERE id = ?`, id).Scan(&eventID, &table)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("store: remove household: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM households WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: remove household: %w", err)
	}
	// If that was the table's last household, the table is gone with it.
	if table != "" {
		if err := dropUnusedSeats(ctx, tx, eventID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ErrNameTaken means an imported household has the same name (see
// rsvp.NameKey) as one already invited, so nothing was imported.
var ErrNameTaken = errors.New("store: a household with that name is already invited")

// ImportHouseholds adds households to an event all at once: either every one
// is stored, each with a new invite code, or none is. Names are checked
// against the guest list inside the same transaction, so a household added
// after the host's preview makes the whole import fail with ErrNameTaken.
func (s *Store) ImportHouseholds(ctx context.Context, eventID int64, hs []rsvp.Household) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	taken := map[string]bool{}
	rows, err := tx.QueryContext(ctx, `SELECT name FROM households WHERE event_id = ?`, eventID)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return 0, err
		}
		taken[rsvp.NameKey(name)] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, h := range hs {
		if h.Name == "" || h.MaxPax <= 0 || !rsvp.ValidSide(h.Side) {
			return 0, errors.New("store: household needs a name, a known side and a pax limit above 0")
		}
		key := rsvp.NameKey(h.Name)
		if taken[key] {
			return 0, fmt.Errorf("%w: %q", ErrNameTaken, h.Name)
		}
		taken[key] = true
		if err := insertWithNewCode(ctx, tx, eventID, h); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(hs), nil
}

func insertWithNewCode(ctx context.Context, tx *sql.Tx, eventID int64, h rsvp.Household) error {
	for attempt := 0; attempt < 5; attempt++ {
		code, err := rsvp.NewCode()
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO households (event_id, code, name, side, max_pax) VALUES (?,?,?,?,?)`,
			eventID, code, h.Name, string(h.Side), h.MaxPax)
		if err == nil {
			return nil
		}
		if !isUniqueViolation(err) {
			return fmt.Errorf("store: import household: %w", err)
		}
	}
	return errors.New("store: could not find a free invite code")
}
