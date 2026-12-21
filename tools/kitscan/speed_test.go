package main

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// The scanner's speed-ups of 2026-12-20 (the book ridden once, the kit
// built once per service, the day's keys without fmt) must judge exactly as
// before: these hold each against the way it was done before.

// The keys as fmt and time.Format wrote them.
func oldDs(t time.Time) string { return t.Format("2006-01-02") }

func oldDueKey(d stock.Due) string {
	s := string(d.State)
	if d.DueOdometer != nil {
		s += fmt.Sprintf(" %d", *d.DueOdometer)
	}
	if d.DueDate != nil {
		s += " " + oldDs(*d.DueDate)
	}
	return s
}

func oldMissKey(m stock.WarrantyMiss) string {
	s := string(m.Tier)
	if m.DueOdometer != nil {
		s += fmt.Sprintf(" %d", *m.DueOdometer)
	}
	if m.DueDate != nil {
		s += " " + oldDs(*m.DueDate)
	}
	if m.Done != nil {
		s += fmt.Sprintf(" done %d %s", m.Done.Odometer, oldDs(m.Done.PerformedOn))
	}
	if m.Kinds {
		s += " kinds"
	}
	return s
}

func oldSchedKey(a ans) string {
	return strings.Join([]string{string(a.Next), oldDueKey(a.Due), oldDueKey(a.Inter), oldDueKey(a.Full), oldDueKey(a.BI), oldDueKey(a.Insp)}, "|")
}

func TestKeysAsBefore(t *testing.T) {
	states := []stock.DueState{stock.DueNone, stock.DueOK, stock.DueSoon, stock.DueOverdue}
	odos := []*int{nil, ip(0), ip(7), ip(1000), ip(31000), ip(-5)}
	n := 0
	for d := day("1996-01-01"); d.Before(day("2036-01-01")); d = d.AddDate(0, 0, 1) {
		if got, want := ds(d), oldDs(d); got != want {
			t.Fatalf("ds(%v) = %q, want %q", d, got, want)
		}
		st, odo := states[n%len(states)], odos[n%len(odos)]
		n++
		for _, date := range []*time.Time{nil, &d} {
			due := stock.Due{State: st, DueOdometer: odo, DueDate: date}
			if got, want := dueKey(due), oldDueKey(due); got != want {
				t.Fatalf("dueKey = %q, want %q", got, want)
			}
			for _, done := range []*stock.ServiceRef{nil, {Odometer: 10300, PerformedOn: d}} {
				m := stock.WarrantyMiss{Tier: stock.TierFull, DueOdometer: odo, DueDate: date, Done: done, Kinds: n%2 == 0}
				if got, want := missKey(m), oldMissKey(m); got != want {
					t.Fatalf("missKey = %q, want %q", got, want)
				}
			}
			a := ans{Next: tierInspection, Due: due, Inter: stock.Due{State: stock.DueNone}, Full: due, BI: stock.Due{State: st, DueDate: date}, Insp: stock.Due{State: st, DueOdometer: odo}}
			if got, want := a.schedKey(), oldSchedKey(a); got != want {
				t.Fatalf("schedKey = %q, want %q", got, want)
			}
		}
	}
	// Years time.Format pads or writes in full, outside the fast path too.
	for _, y := range []int{1, 999, 9999, 10000} {
		d := time.Date(y, 3, 9, 0, 0, 0, 0, time.UTC)
		if got, want := ds(d), oldDs(d); got != want {
			t.Errorf("ds(year %d) = %q, want %q", y, got, want)
		}
	}
}

// testShapes are kit shapes of every kind: halfway or not, break-in at or
// by, with 1, 3 or 9 inspections.
func testShapes(t *testing.T) []shape {
	t.Helper()
	want := []string{"10k / 12mo · halfway · break-in 1k", "no km / 12mo", "10k / no mo · break-in 1k", "10k / 12mo · break-in 1k or 3mo"}
	var out []shape
	for _, s := range shapes() {
		if slices.Contains(want, s.name()) {
			out = append(out, s)
		}
	}
	ins, _ := inspShapes()
	seen := map[int]bool{}
	for _, s := range ins {
		if (s.Insp == 1 || s.Insp == 3 || s.Insp == 9) && s.BI != nil && !seen[s.Insp] {
			seen[s.Insp] = true
			out = append(out, s)
		}
	}
	if len(out) != len(want)+3 {
		t.Fatalf("found %d shapes", len(out))
	}
	return out
}

func testVehicles(t *testing.T) []veh {
	t.Helper()
	want := []string{"new · warranty to 2029", "used 600 km · reg 3 years before · warranty to 2029",
		"used 7900 km · reg 4 months before · warranty to 2029", "used 31000 km · reg 3 years before · no warranty"}
	var out []veh
	for _, v := range vehicles() {
		if slices.Contains(want, v.Name) {
			out = append(out, v)
		}
	}
	if len(out) != len(want) {
		t.Fatalf("found %d vehicles", len(out))
	}
	return out
}

// TestBookFromOneRide: every profile cut from one ride, in any order, is
// the book on its own, and cutting never changes the ride.
func TestBookFromOneRide(t *testing.T) {
	books := 0
	for _, sh := range testShapes(t) {
		for _, v := range testVehicles(t) {
			if !v.bookDays() || v.Podo == 0 {
				continue
			}
			for _, req := range []bool{false, true} {
				s := sh.withReq(req)
				rides := map[int][]svc{}
				before := map[int][]svc{}
				for _, late := range []int{-1, 0, 1, 2} {
					rides[late] = ownerRide(s, v, late)
					before[late] = slices.Clone(rides[late])
				}
				ps := slices.Clone(profiles)
				slices.Reverse(ps) // another order than book's callers
				for _, p := range append(ps, profiles...) {
					if p == "none" {
						continue
					}
					got, gotOK := cutBook(rides[lateOf(p)], s, v, p)
					want, wantOK := book(s, v, p)
					if gotOK != wantOK || !reflect.DeepEqual(got, want) {
						t.Fatalf("%s · %s · %s: cut %v %v, book %v %v", s.name(), v.Name, p, gotOK, got, wantOK, want)
					}
					books++
				}
				for late, r := range rides {
					if !reflect.DeepEqual(r, before[late]) {
						t.Fatalf("%s · %s: cutting changed the ride (late %d)", s.name(), v.Name, late)
					}
				}
			}
		}
	}
	if books == 0 {
		t.Fatal("no book cut")
	}
}

// oldSim is sim as it was: the kit built afresh every day.
func oldSim(sh shape, v veh, r rider, book []svc, from time.Time, fromOdo, days int, each dayFn) []svc {
	all := append([]svc(nil), book...)
	id := int64(1000)
	for d := 0; d <= days; d++ {
		today := from.AddDate(0, 0, d)
		odo := fromOdo + int(r.Rate*float64(d))
		a, k := answer(sh, v, all, odo, today)
		if each != nil {
			each(d, today, odo, a, k, all)
		}
		if a.Due.State == stock.DueNone {
			continue
		}
		if r.Skip && a.Next == tierInspection {
			continue
		}
		lk, ld := lateBy(r, sh, a.Next)
		trig := (a.Due.DueOdometer != nil && odo >= *a.Due.DueOdometer+lk) || (a.Due.DueDate != nil && !today.Before(a.Due.DueDate.AddDate(0, 0, ld)))
		if !trig {
			continue
		}
		t := a.Next
		if canSave(sh, v, all, svc{Date: today, Odo: odo, Tier: t}) != "" && t == stock.TierBreakIn {
			t = stock.TierFull
		}
		if canSave(sh, v, all, svc{Date: today, Odo: odo, Tier: t}) != "" {
			continue
		}
		id++
		all = append(all, svc{ID: id, Date: today, Odo: odo, Tier: t})
	}
	return all
}

// TestKitMemoAsBefore: a rider's every day, and every rule's findings with
// I0's twin, are the same with the kit kept between services as with the
// kit built afresh every day.
func TestKitMemoAsBefore(t *testing.T) {
	if testing.Short() {
		t.Skip("follows riders for three years")
	}
	var rs []rider
	for _, r := range inspRiders() {
		if r.Rate == 3 || r.Rate == 60 {
			rs = append(rs, r) // light and heavy, on time, late, early, never inspecting
		}
	}
	days := 365*3 + 1
	for _, sh := range testShapes(t) {
		for _, v := range testVehicles(t) {
			var b []svc
			if v.bookDays() && v.Podo > 0 {
				b, _ = book(sh, v, "kept from new")
			}
			for _, r := range rs {
				type day struct {
					key string
					k   stock.Kit
				}
				run := func(simFn func(shape, veh, rider, []svc, time.Time, int, int, dayFn) []svc, fresh bool) ([]day, *scen, []svc) {
					s := newScen(sh, v, r, "")
					st := &state{}
					mo, last, _ := milestone(sh, regOf(v), v.Purchased, v.Podo)
					st.fullRef = &[2]any{mo, last}
					var out []day
					final := simFn(sh, v, r, b, v.Purchased, v.Podo, days, func(d int, today time.Time, odo int, a ans, k stock.Kit, all []svc) {
						out = append(out, day{a.key(), k})
						if fresh {
							s.twin = kitMemo{} // I0's twin kit built afresh too
						}
						s.check(st, d, today, odo, a, k, all, len(b))
					})
					return out, s, final
				}
				was, ws, wf := run(oldSim, true)
				got, gs, gf := run(sim, false)
				name := sh.name() + " · " + v.Name + " · " + r.Name
				if !reflect.DeepEqual(gf, wf) {
					t.Fatalf("%s: services %v, before %v", name, gf, wf)
				}
				for i := range was {
					if got[i].key != was[i].key || !reflect.DeepEqual(got[i].k, was[i].k) {
						t.Fatalf("%s, day %d: %s, before %s", name, i, got[i].key, was[i].key)
					}
				}
				gs.twin, ws.twin = kitMemo{}, kitMemo{}
				if !reflect.DeepEqual(gs, ws) {
					t.Fatalf("%s: findings %v %v, before %v %v", name, gs.broken, gs.events, ws.broken, ws.events)
				}
			}
		}
	}
}
