// Package seed loads a made-up demo kenduri. All names are invented.
package seed

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/guangyou0716/kenduri/internal/rsvp"
	"github.com/guangyou0716/kenduri/internal/store"
)

var families = []struct {
	name string
	side rsvp.Side
	max  int
}{
	{"Keluarga Pak Long Ismail", rsvp.SideGroom, 6},
	{"Mak Cik Rosnah & family", rsvp.SideBride, 5},
	{"Tan family (office)", rsvp.SideBride, 3},
	{"Rakan sekolah Hakim", rsvp.SideGroom, 4},
	{"Keluarga Encik Rahman", rsvp.SideGroom, 5},
	{"Puan Devi & Mr Kumar", rsvp.SideBride, 2},
	{"Jiran Taman Sentosa", rsvp.SideFamily, 4},
	{"Keluarga Tok Wan", rsvp.SideFamily, 8},
	{"Aina's university friends", rsvp.SideBride, 4},
	{"Lim & Wong (badminton)", rsvp.SideGroom, 2},
	{"Keluarga Cikgu Salmah", rsvp.SideBride, 4},
	{"Surau committee", rsvp.SideFamily, 6},
}

// Load creates the demo event if the database has no event yet. Deadline and
// replies are relative to now, so the demo looks the same on any date.
// It returns false when an event already existed (nothing changed).
func Load(ctx context.Context, st *store.Store, now time.Time) (bool, error) {
	if _, err := st.FirstEvent(ctx); err == nil {
		return false, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return false, err
	}
	myt := time.FixedZone("MYT", 8*3600)
	day := now.In(myt).AddDate(0, 0, 40)
	e, err := st.CreateEvent(ctx, rsvp.Event{
		Name:     "Majlis Perkahwinan Aina & Hakim",
		Venue:    "Dewan Serbaguna Taman Sentosa (demo)",
		Date:     day.Format("2006-01-02"),
		Deadline: time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, myt).AddDate(0, 0, -10),
	})
	if err != nil {
		return false, err
	}
	var sessions []rsvp.Session
	for _, s := range []rsvp.Session{
		{Name: "Sesi 1", Starts: "11:00", Ends: "13:00", Capacity: 20},
		{Name: "Sesi 2", Starts: "13:00", Ends: "15:00", Capacity: 30},
		{Name: "Sesi 3", Starts: "15:00", Ends: "17:00", Capacity: 25},
	} {
		s.EventID = e.ID
		s, err := st.AddSession(ctx, s)
		if err != nil {
			return false, err
		}
		sessions = append(sessions, s)
	}
	var hs []rsvp.Household
	for _, f := range families {
		h, err := st.AddHousehold(ctx, rsvp.Household{EventID: e.ID, Name: f.name, Side: f.side, MaxPax: f.max})
		if err != nil {
			return false, err
		}
		hs = append(hs, h)
	}
	replies := []struct {
		i, pax, session int // session index; pax 0 = declined
		note            string
		diet            rsvp.Diet
	}{
		{0, 6, 0, "", rsvp.Diet{NoBeef: 2}}, {1, 5, 0, "2 kanak-kanak", rsvp.Diet{}},
		{2, 3, 1, "", rsvp.Diet{Vegetarian: 1}}, {3, 4, 1, "", rsvp.Diet{NoSeafood: 1}},
		{4, 5, 0, "", rsvp.Diet{}}, {5, 0, 0, "Outstation that weekend, sorry!", rsvp.Diet{}},
		{6, 4, 2, "", rsvp.Diet{NutAllergy: 1, Other: "1 tidak makan pedas"}}, {7, 8, 1, "", rsvp.Diet{}},
		{9, 2, 0, "", rsvp.Diet{}},
	}
	for _, r := range replies {
		reply := rsvp.Reply{Note: r.note}
		if r.pax > 0 {
			reply = rsvp.Reply{Attending: true, Pax: r.pax, SessionID: sessions[r.session].ID, Note: r.note, Diet: r.diet}
		}
		if _, err := st.SubmitReply(ctx, hs[r.i].Code, reply, now); err != nil {
			return false, fmt.Errorf("seed reply %d: %w", r.i, err)
		}
	}
	return true, nil
}
