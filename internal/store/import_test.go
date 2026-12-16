package store

import (
	"errors"
	"testing"

	"github.com/guangyou0716/kenduri/internal/rsvp"
)

func TestImportHouseholds(t *testing.T) {
	f := setup(t, ":memory:", 2, 25)
	in := []rsvp.Household{
		{Name: "Rakan Sekerja", Side: rsvp.SideBride, MaxPax: 2},
		{Name: "Jiran Demo", Side: rsvp.SideGroom, MaxPax: 3},
	}
	n, err := f.s.ImportHouseholds(ctx, f.event.ID, in)
	if err != nil || n != 2 {
		t.Fatalf("import: %d %v", n, err)
	}
	hs, err := f.s.Households(ctx, f.event.ID)
	must(t, err)
	if len(hs) != 4 {
		t.Fatalf("got %d households, want 4", len(hs))
	}
	codes := map[string]bool{}
	for _, h := range hs {
		if len(h.Code) != rsvp.CodeLen || codes[h.Code] {
			t.Errorf("bad or repeated code %q", h.Code)
		}
		codes[h.Code] = true
	}

	// One clash (case and spaces ignored) and nothing at all is stored.
	clash := []rsvp.Household{
		{Name: "Baru Satu", Side: rsvp.SideBride, MaxPax: 2},
		{Name: "keluarga   000", Side: rsvp.SideBride, MaxPax: 2},
	}
	if _, err := f.s.ImportHouseholds(ctx, f.event.ID, clash); !errors.Is(err, ErrNameTaken) {
		t.Errorf("clash with guest list: err %v", err)
	}
	dup := []rsvp.Household{
		{Name: "Baru Dua", Side: rsvp.SideBride, MaxPax: 2},
		{Name: "BARU DUA", Side: rsvp.SideGroom, MaxPax: 1},
	}
	if _, err := f.s.ImportHouseholds(ctx, f.event.ID, dup); !errors.Is(err, ErrNameTaken) {
		t.Errorf("clash inside import: err %v", err)
	}
	bad := []rsvp.Household{{Name: "Baru Tiga", Side: rsvp.SideBride, MaxPax: 2}, {Name: "x", Side: "uncle", MaxPax: 2}}
	if _, err := f.s.ImportHouseholds(ctx, f.event.ID, bad); err == nil {
		t.Error("unknown side was accepted")
	}
	if hs, _ := f.s.Households(ctx, f.event.ID); len(hs) != 4 {
		t.Errorf("failed imports left %d households, want 4 (all or nothing)", len(hs))
	}

	// Names only clash within the same event.
	other, err := f.s.Event(ctx, f.other.EventID)
	must(t, err)
	if _, err := f.s.ImportHouseholds(ctx, other.ID, []rsvp.Household{{Name: "Keluarga 000", Side: rsvp.SideFamily, MaxPax: 2}}); err != nil {
		t.Errorf("same name in another event: %v", err)
	}
}
