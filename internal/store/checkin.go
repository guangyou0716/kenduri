package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/guangyou0716/kenduri/internal/rsvp"
)

// Arrivals returns how many people of each household of the event are
// checked in at the door. Households nobody has checked in are left out.
func (s *Store) Arrivals(ctx context.Context, eventID int64) (map[int64]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.household_id, c.arrived
		FROM checkins c JOIN households h ON h.id = c.household_id WHERE h.event_id = ?`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// SetArrived records that arrived people of household householdID (of event
// eventID) are in; 0 clears the check-in (undo). The household is read and
// the limit checked in the same transaction as the write, so a limit edited
// at the same moment is respected. Setting a number (not adding to it) makes
// a repeated submit harmless. It returns the household for the host's notice.
func (s *Store) SetArrived(ctx context.Context, eventID, householdID int64, arrived int, now time.Time) (rsvp.Household, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return rsvp.Household{}, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	var h rsvp.Household
	var side string
	err = tx.QueryRowContext(ctx, `SELECT id, event_id, code, name, side, max_pax, table_label FROM households WHERE id = ? AND event_id = ?`,
		householdID, eventID).Scan(&h.ID, &h.EventID, &h.Code, &h.Name, &side, &h.MaxPax, &h.Table)
	if errors.Is(err, sql.ErrNoRows) {
		return h, ErrNotFound
	}
	if err != nil {
		return h, err
	}
	h.Side = rsvp.Side(side)
	if err := rsvp.CheckArrived(h, arrived); err != nil {
		return h, err
	}
	if arrived == 0 {
		_, err = tx.ExecContext(ctx, `DELETE FROM checkins WHERE household_id = ?`, h.ID)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO checkins (household_id, arrived, updated_at) VALUES (?,?,?)
			ON CONFLICT(household_id) DO UPDATE SET arrived = excluded.arrived, updated_at = excluded.updated_at`,
			h.ID, arrived, fmtTime(now))
	}
	if err != nil {
		return h, fmt.Errorf("store: save check-in: %w", err)
	}
	return h, tx.Commit()
}
