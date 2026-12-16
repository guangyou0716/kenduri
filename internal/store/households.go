package store

import (
	"context"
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

// UpdateHousehold changes a household's name, side and limit. The invite code
// and event stay the same, so links already sent keep working. The limit
// cannot go below the number of people in a "coming" reply; that check and
// the update share one transaction so a reply landing in between is seen.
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

// RemoveHousehold deletes a household and its reply. Its guest link stops
// working (404) and its places go back to the session.
func (s *Store) RemoveHousehold(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	if _, err := tx.ExecContext(ctx, `DELETE FROM replies WHERE household_id = ?`, id); err != nil {
		return fmt.Errorf("store: remove reply: %w", err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM households WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: remove household: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}
