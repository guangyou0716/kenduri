package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/guangyou0716/kenduri/internal/rsvp"
)

var (
	myt = time.FixedZone("MYT", 8*3600)
	now = time.Date(2027, 3, 1, 9, 0, 0, 0, myt)
	ctx = context.Background()
)

type fixture struct {
	s        *Store
	event    rsvp.Event
	sesi1    rsvp.Session
	sesi2    rsvp.Session
	other    rsvp.Session // belongs to a second event
	families []rsvp.Household
}

func setup(t *testing.T, path string, households int, capacity int) fixture {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	var f fixture
	f.s = s
	f.event, err = s.CreateEvent(ctx, rsvp.Event{Name: "Majlis Aina & Hakim", Venue: "Dewan Serbaguna", Date: "2027-03-20",
		Deadline: time.Date(2027, 3, 10, 0, 0, 0, 0, myt)})
	must(t, err)
	f.sesi1, err = s.AddSession(ctx, rsvp.Session{EventID: f.event.ID, Name: "Sesi 1", Starts: "12:00", Ends: "14:00", Capacity: capacity})
	must(t, err)
	f.sesi2, err = s.AddSession(ctx, rsvp.Session{EventID: f.event.ID, Name: "Sesi 2", Starts: "14:00", Ends: "16:00", Capacity: capacity})
	must(t, err)
	e2, err := s.CreateEvent(ctx, rsvp.Event{Name: "Rumah terbuka", Date: "2027-04-01", Deadline: time.Date(2027, 4, 1, 0, 0, 0, 0, myt)})
	must(t, err)
	f.other, err = s.AddSession(ctx, rsvp.Session{EventID: e2.ID, Name: "Petang", Starts: "15:00", Ends: "18:00", Capacity: 100})
	must(t, err)
	for i := 0; i < households; i++ {
		h, err := s.AddHousehold(ctx, rsvp.Household{EventID: f.event.ID, Name: fmt.Sprintf("Keluarga %03d", i), Side: rsvp.SideBride, MaxPax: 4})
		must(t, err)
		f.families = append(f.families, h)
	}
	return f
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func attend(pax int, session int64) rsvp.Reply {
	return rsvp.Reply{Attending: true, Pax: pax, SessionID: session}
}

func TestSubmitReplyRules(t *testing.T) {
	f := setup(t, ":memory:", 4, 6)
	a, b := f.families[0], f.families[1]

	if _, err := f.s.SubmitReply(ctx, a.Code, attend(4, f.sesi1.ID), now); err != nil {
		t.Fatal(err)
	}
	// b wants 3 but only 2 are left
	if _, err := f.s.SubmitReply(ctx, b.Code, attend(3, f.sesi1.ID), now); !errors.Is(err, rsvp.ErrSessionFull) {
		t.Fatalf("want ErrSessionFull, got %v", err)
	}
	// a changes its own answer from 4 to 6: its old 4 must not count against it
	if _, err := f.s.SubmitReply(ctx, a.Code, rsvp.Reply{Attending: true, Pax: 4, SessionID: f.sesi1.ID, Note: "1 vegetarian"}, now); err != nil {
		t.Fatalf("resubmitting the same answer: %v", err)
	}
	// a declines: seats are freed, so b now fits
	if _, err := f.s.SubmitReply(ctx, a.Code, rsvp.Reply{}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.SubmitReply(ctx, b.Code, attend(3, f.sesi1.ID), now); err != nil {
		t.Fatalf("after a declined: %v", err)
	}
	// session of another event
	if _, err := f.s.SubmitReply(ctx, b.Code, attend(1, f.other.ID), now); !errors.Is(err, rsvp.ErrWrongSession) {
		t.Fatalf("want ErrWrongSession, got %v", err)
	}
	// session that does not exist
	if _, err := f.s.SubmitReply(ctx, b.Code, attend(1, 9999), now); !errors.Is(err, rsvp.ErrWrongSession) {
		t.Fatalf("want ErrWrongSession, got %v", err)
	}
	// unknown code; lower-case code with a dash still finds the household
	if _, err := f.s.SubmitReply(ctx, "NOPE", rsvp.Reply{}, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	c := f.families[2].Code
	typed := c[:5] + "-" + c[5:]
	if _, err := f.s.SubmitReply(ctx, typed, attend(1, f.sesi2.ID), now); err != nil {
		t.Fatalf("typed code %q: %v", typed, err)
	}
	// deadline
	if _, err := f.s.SubmitReply(ctx, f.families[3].Code, rsvp.Reply{}, f.event.Deadline); !errors.Is(err, rsvp.ErrDeadlinePassed) {
		t.Fatalf("want ErrDeadlinePassed, got %v", err)
	}
	// a failed reply leaves the earlier answer untouched
	sum, err := f.s.Summary(ctx, f.event.ID)
	must(t, err)
	if sum.Sessions[0].Taken != 3 || sum.Sessions[1].Taken != 1 || sum.Replied != 3 || sum.Declined != 1 {
		t.Fatalf("summary: %+v", sum)
	}
	if len(sum.NotReplied) != 1 || sum.NotReplied[0].ID != f.families[3].ID {
		t.Fatalf("not replied: %+v", sum.NotReplied)
	}
}

func TestNoteAndTimesRoundTrip(t *testing.T) {
	f := setup(t, ":memory:", 1, 10)
	if _, err := f.s.SubmitReply(ctx, f.families[0].Code, rsvp.Reply{Attending: true, Pax: 2, SessionID: f.sesi2.ID, Note: "Alahan kacang · 花生过敏"}, now); err != nil {
		t.Fatal(err)
	}
	rs, err := f.s.Replies(ctx, f.event.ID)
	must(t, err)
	if len(rs) != 1 || rs[0].Note != "Alahan kacang · 花生过敏" || !rs[0].UpdatedAt.Equal(now) || rs[0].SessionID != f.sesi2.ID {
		t.Fatalf("reply: %+v", rs)
	}
	e, err := f.s.Event(ctx, f.event.ID)
	must(t, err)
	if !e.Deadline.Equal(f.event.Deadline) {
		t.Fatalf("deadline %v != %v", e.Deadline, f.event.Deadline)
	}
	if _, err := f.s.Event(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

// Many households reply at the same moment for one small session.
// The total booked must never go over capacity, and exactly the households
// that fit must succeed.
func TestConcurrentRepliesNeverOverbook(t *testing.T) {
	for _, path := range []string{":memory:", filepath.Join(t.TempDir(), "kenduri.db")} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			const households, capacity, pax = 60, 25, 2 // room for 12 households
			f := setup(t, path, households, capacity)
			var wg sync.WaitGroup
			var mu sync.Mutex
			ok, full := 0, 0
			start := make(chan struct{})
			for _, h := range f.families {
				wg.Add(1)
				go func(code string) {
					defer wg.Done()
					<-start
					_, err := f.s.SubmitReply(ctx, code, attend(pax, f.sesi1.ID), now)
					mu.Lock()
					defer mu.Unlock()
					switch {
					case err == nil:
						ok++
					case errors.Is(err, rsvp.ErrSessionFull):
						full++
					default:
						t.Errorf("unexpected error: %v", err)
					}
				}(h.Code)
			}
			close(start)
			wg.Wait()
			if ok != capacity/pax || full != households-capacity/pax {
				t.Fatalf("ok=%d full=%d, want %d/%d", ok, full, capacity/pax, households-capacity/pax)
			}
			sum, err := f.s.Summary(ctx, f.event.ID)
			must(t, err)
			if sum.Sessions[0].Taken != ok*pax || sum.Sessions[0].Taken > capacity {
				t.Fatalf("taken %d over capacity %d", sum.Sessions[0].Taken, capacity)
			}
		})
	}
}

func TestReopenKeepsDataAndRefusesNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "k.db")
	s, err := Open(path)
	must(t, err)
	e, err := s.CreateEvent(ctx, rsvp.Event{Name: "x", Date: "2027-01-01", Deadline: now})
	must(t, err)
	must(t, s.Close())

	s, err = Open(path)
	must(t, err)
	if _, err := s.Event(ctx, e.ID); err != nil {
		t.Fatalf("event lost after reopen: %v", err)
	}
	_, err = s.db.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(migrations)+1))
	must(t, err)
	must(t, s.Close())
	if _, err := Open(path); err == nil {
		t.Fatal("opening a newer schema should fail")
	}
}

func TestInputChecks(t *testing.T) {
	f := setup(t, ":memory:", 0, 5)
	if _, err := f.s.AddSession(ctx, rsvp.Session{EventID: f.event.ID, Name: "Zero", Capacity: 0}); err == nil {
		t.Fatal("capacity 0 accepted")
	}
	if _, err := f.s.AddHousehold(ctx, rsvp.Household{EventID: f.event.ID, Name: "X", Side: "friends", MaxPax: 2}); err == nil {
		t.Fatal("unknown side accepted")
	}
	if _, err := f.s.AddHousehold(ctx, rsvp.Household{EventID: 999, Name: "X", Side: rsvp.SideGroom, MaxPax: 2}); err == nil {
		t.Fatal("household for a missing event accepted (foreign keys off?)")
	}
	h, err := f.s.AddHousehold(ctx, rsvp.Household{EventID: f.event.ID, Code: "FIXEDCODE2", Name: "A", Side: rsvp.SideGroom, MaxPax: 2})
	must(t, err)
	if _, err := f.s.AddHousehold(ctx, rsvp.Household{EventID: f.event.ID, Code: h.Code, Name: "B", Side: rsvp.SideGroom, MaxPax: 2}); err == nil {
		t.Fatal("duplicate given code accepted")
	}
	typed, err := f.s.AddHousehold(ctx, rsvp.Household{EventID: f.event.ID, Code: "typed-code 7", Name: "C", Side: rsvp.SideBride, MaxPax: 1})
	must(t, err)
	if typed.Code != "TYPEDCODE7" {
		t.Fatalf("given code not normalised: %q", typed.Code)
	}
	if got, err := f.s.HouseholdByCode(ctx, "typedcode7"); err != nil || got.ID != typed.ID {
		t.Fatalf("lookup of a host-typed code: %+v %v", got, err)
	}
	if _, err := f.s.CreateEvent(ctx, rsvp.Event{Name: "no deadline", Date: "2027-01-01"}); err == nil {
		t.Fatal("event without deadline accepted")
	}
}
