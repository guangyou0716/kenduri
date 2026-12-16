package seed

import (
	"context"
	"testing"
	"time"

	"github.com/guangyou0716/kenduri/internal/store"
)

func TestLoadOnceAndFits(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// Late in the evening UTC is already the next day in Malaysia.
	now := time.Date(2027, 1, 31, 20, 0, 0, 0, time.UTC)
	loaded, err := Load(ctx, st, now)
	if err != nil || !loaded {
		t.Fatalf("first load: %v %v", loaded, err)
	}
	loaded, err = Load(ctx, st, now)
	if err != nil || loaded {
		t.Fatalf("second load should do nothing: %v %v", loaded, err)
	}
	e, err := st.FirstEvent(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if e.Date != "2027-03-13" { // 1 Feb MYT + 40 days
		t.Fatalf("date %s", e.Date)
	}
	if !now.Before(e.Deadline) {
		t.Fatal("deadline must be in the future so the demo accepts replies")
	}
	sum, err := st.Summary(ctx, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sum.Sessions {
		if s.Taken > s.Session.Capacity {
			t.Fatalf("seed overbooks %s", s.Session.Name)
		}
	}
	if sum.Households != len(families) || sum.Replied != 9 {
		t.Fatalf("summary %+v", sum)
	}
}
