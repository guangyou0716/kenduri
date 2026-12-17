package store

import (
	"context"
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

	res, err := tx.ExecContext(ctx, `UPDATE households SET table_label = ? WHERE id = ?`, label, householdID)
	if err != nil {
		return fmt.Errorf("store: set table: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}
