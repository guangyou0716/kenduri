package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/guangyou0716/kenduri/internal/rsvp"
)

// ErrNotAttending means a household has no "coming" reply, so it has no
// dietary needs to set (declining clears them).
var ErrNotAttending = errors.New("store: household has no coming reply")

// SetDiet replaces the dietary details of a household's "coming" reply, for
// a host correcting them (say the guest phoned). The reply is read and
// checked with the same rule as the guest form (rsvp.CheckDiet) and updated
// in one transaction, so a guest declining or lowering pax in between is
// seen. The reply's time stays the guest's, because the guest did not reply
// again. The other text is cleaned like the guest form's.
func (s *Store) SetDiet(ctx context.Context, householdID int64, d rsvp.Diet) error {
	d.Other = rsvp.CleanDietOther(d.Other)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	var attending bool
	var pax int
	err = tx.QueryRowContext(ctx, `SELECT attending, pax FROM replies WHERE household_id = ?`, householdID).Scan(&attending, &pax)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ErrNotAttending
	case err != nil:
		return err
	}
	if !attending {
		return ErrNotAttending
	}
	if err := rsvp.CheckDiet(d, true, pax); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE replies SET diet_vegetarian = ?, diet_no_beef = ?, diet_no_seafood = ?,
			diet_nut_allergy = ?, diet_other = ? WHERE household_id = ?`,
		d.Vegetarian, d.NoBeef, d.NoSeafood, d.NutAllergy, d.Other, householdID); err != nil {
		return fmt.Errorf("store: save dietary needs: %w", err)
	}
	return tx.Commit()
}
