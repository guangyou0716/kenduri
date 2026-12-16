package store

import (
	"errors"
	"testing"

	"github.com/guangyou0716/kenduri/internal/rsvp"
)

func TestUpdateHousehold(t *testing.T) {
	f := setup(t, ":memory:", 2, 25)
	h := f.families[0]
	_, err := f.s.SubmitReply(ctx, h.Code, attend(3, f.sesi1.ID), now)
	must(t, err)

	h.Name, h.Side, h.MaxPax = "Keluarga Pak Abu", rsvp.SideGroom, 3
	must(t, f.s.UpdateHousehold(ctx, h))
	got, err := f.s.HouseholdByCode(ctx, h.Code)
	must(t, err)
	if got != h {
		t.Errorf("after update got %+v, want %+v (code must not change)", got, h)
	}

	h.MaxPax = 2
	var below *PaxBelowReplyError
	if err := f.s.UpdateHousehold(ctx, h); !errors.As(err, &below) || below.Pax != 3 {
		t.Errorf("limit below a 3-person reply: err %v", err)
	}
	if got, _ := f.s.HouseholdByCode(ctx, h.Code); got.MaxPax != 3 {
		t.Errorf("refused update still changed the limit to %d", got.MaxPax)
	}

	// A "not coming" reply does not hold any places.
	_, err = f.s.SubmitReply(ctx, h.Code, rsvp.Reply{}, now)
	must(t, err)
	h.MaxPax = 1
	must(t, f.s.UpdateHousehold(ctx, h))

	if err := f.s.UpdateHousehold(ctx, rsvp.Household{ID: 9999, Name: "x", Side: rsvp.SideBride, MaxPax: 1}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: err %v", err)
	}
	if err := f.s.UpdateHousehold(ctx, rsvp.Household{ID: h.ID, Side: rsvp.SideBride, MaxPax: 1}); err == nil {
		t.Error("empty name accepted")
	}
}

func TestRemoveHousehold(t *testing.T) {
	f := setup(t, ":memory:", 2, 4)
	gone, stays := f.families[0], f.families[1]
	_, err := f.s.SubmitReply(ctx, gone.Code, attend(4, f.sesi1.ID), now)
	must(t, err)
	// The session is full until the household is removed.
	if _, err := f.s.SubmitReply(ctx, stays.Code, attend(1, f.sesi1.ID), now); err == nil {
		t.Fatal("expected the session to be full")
	}

	must(t, f.s.RemoveHousehold(ctx, gone.ID))
	if _, err := f.s.HouseholdByCode(ctx, gone.Code); !errors.Is(err, ErrNotFound) {
		t.Errorf("removed household still found: %v", err)
	}
	if _, ok, err := f.s.Reply(ctx, gone.ID); err != nil || ok {
		t.Errorf("reply left behind: ok %v err %v", ok, err)
	}
	if _, err := f.s.SubmitReply(ctx, stays.Code, attend(4, f.sesi1.ID), now); err != nil {
		t.Errorf("places did not come back: %v", err)
	}
	if err := f.s.RemoveHousehold(ctx, gone.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second remove: err %v", err)
	}
}
