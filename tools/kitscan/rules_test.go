package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// The matrix page shows, for every rule, its text, how many scenarios
// checked it and how many broke it (results.Checked, RuleScen). A small run
// of each scan must count every rule it checks, and every rule it counts or
// breaks must have its text (-mode rules).
func TestEveryRuleIsCountedAndListed(t *testing.T) {
	if testing.Short() {
		t.Skip("runs a small scan")
	}
	pick := func(all []shape, names ...string) []shape {
		var out []shape
		for _, s := range all {
			if slices.Contains(names, s.name()) {
				out = append(out, s)
			}
		}
		if len(out) != len(names) {
			t.Fatalf("shapes %v: found %d", names, len(out))
		}
		return out
	}
	vehs := func(names ...string) []veh {
		var out []veh
		for _, v := range vehicles() {
			if slices.Contains(names, v.Name) {
				out = append(out, v)
			}
		}
		if len(out) != len(names) {
			t.Fatalf("vehicles %v: found %d", names, len(out))
		}
		return out
	}
	// A light and a heavy rider of each kind.
	some := func(rs []rider) []rider {
		var out []rider
		for _, r := range rs {
			if r.Rate == 10 || r.Rate == 60 {
				out = append(out, r)
			}
		}
		return out
	}
	R := newResults()
	days := 365*3 + 1
	vs := vehs("new · warranty to 2029", "used 7900 km · reg 4 months before · warranty to 2029",
		"used 31000 km · reg 3 years before · no warranty")
	for _, s := range pick(shapes(), "10k / 12mo · halfway · break-in 1k", "no km / 12mo", "10k / no mo · break-in 1k", "10k / 12mo · break-in 1k or 3mo") {
		for _, v := range vs {
			for _, r := range some(riders()) {
				runOne(R, s, v, r, "", nil, days, v.Group)
			}
		}
	}
	ins, _ := inspShapes()
	for _, s := range pick(ins, "60k / 36mo · 2 insp", "15k / 24mo · 2 insp · break-in 1k") {
		for _, v := range vs {
			for _, r := range some(inspRiders()) {
				runOne(R, s, v, r, "", nil, days, v.Group)
			}
		}
	}
	t.Setenv("SCAN_VEH", "used 7900 km · reg 10 Dec 2023 · warranty to 2029")
	bookScanOf(R, pick(shapes(), "10k / 12mo · halfway · break-in 1k"), bookRiders()[:1])

	text := map[string]bool{}
	for _, r := range ruleText {
		text[r[0]] = true
	}
	for _, m := range []map[string]int{R.Checked, R.RuleScen} {
		for id := range m {
			if !text[id] {
				t.Errorf("%s is checked or broken but has no text (ruleText)", id)
			}
		}
	}
	var unchecked []string
	for _, r := range ruleText {
		if r[0] != "I7" && R.Checked[r[0]] == 0 { // I7 is the kit form's, counted over every shape (an event)
			unchecked = append(unchecked, r[0])
		}
	}
	if len(unchecked) > 0 {
		t.Errorf("rules never counted as checked in %d scenarios: %s", R.Scenarios, strings.Join(unchecked, ", "))
	}
	// Broken: only FI3's I4 (decided 2026-12-09: kept), a light rider's
	// break-in after the first step's months.
	for id, n := range R.RuleScen {
		if id != "I4" {
			t.Errorf("%s broken in %d scenarios: %v", id, n, R.Examples)
		}
	}
}

// I3 holds an inspection next to the whole rule: it comes before the Full
// (by reading or by date; in days at the rider's pace when the two
// disagree), and the Full isn't overdue or within half a step.
func TestI3(t *testing.T) {
	sh := shape{Dist: ip(60000), Months: ip(36), Insp: 2}
	v := veh{Name: "used 45 000 km", Reg: dp("2025-01-01"), Purchased: day("2025-01-01"), Podo: 45000}
	at := func(r rider, d int) (time.Time, int, ans, stock.Kit) {
		today, odo := v.Purchased.AddDate(0, 0, d), v.Podo+int(r.Rate*float64(d))
		a, k := answer(sh, v, nil, odo, today)
		return today, odo, a, k
	}
	i3 := func(r rider, d int, a ans, today time.Time, odo int, k stock.Kit) int {
		s := newScen(sh, v, r, "")
		s.checkInsp(&state{}, d, today, odo, a, k, nil)
		return s.broken["I3"]
	}
	light, heavy := rider{Name: "light", Rate: 10}, rider{Name: "heavy", Rate: 60}

	// The code's own answers break nothing: the light rider's inspection
	// (first by date, the Full years away), the heavy rider's Full.
	today, odo, a, k := at(light, 40)
	if a.Next != tierInspection || i3(light, 40, a, today, odo, k) != 0 {
		t.Errorf("light rider: next %s, I3 broken %d", a.Next, i3(light, 40, a, today, odo, k))
	}
	today, odo, a, k = at(heavy, 40)
	if a.Next != stock.TierFull {
		t.Fatalf("heavy rider: next %s, want full", a.Next)
	}
	// An inspection next for the heavy rider: first by date only, but at
	// 60 km a day the Full's 60 000 km comes the same day (250 days away,
	// more than half a step): it doesn't come first.
	a.Next = tierInspection
	if i3(heavy, 40, a, today, odo, k) == 0 {
		t.Error("heavy rider: an inspection next on the day of the Full, not broken")
	}
	// An inspection next that comes after the Full by reading and by date.
	today, odo, a, k = at(light, 40)
	later := a.Full.DueDate.AddDate(0, 1, 0)
	a.Insp = stock.Due{State: stock.DueOK, DueOdometer: ip(*a.Full.DueOdometer + 1000), DueDate: &later}
	if i3(light, 40, a, today, odo, k) == 0 {
		t.Error("an inspection next after the Full by both measures, not broken")
	}
}

// I9 judges the gaps from the first Full on, by the app's months (a month's
// last day + 4 months ends on that month's last day), and counts rather
// than judges the cycle after a break-in that is the first Full: its time
// counts from the break-in and its distance from 0, so the two grids don't
// line up until the next Full.
func TestI9(t *testing.T) {
	sv := func(on string, odo int, tier stock.KitTier) svc {
		return svc{ID: int64(odo + 1), Date: day(on), Odo: odo, Tier: tier}
	}
	i9 := func(sh shape, v veh, r rider, days int, all ...svc) (int, map[string]int) {
		s := newScen(sh, v, r, "")
		start := stock.Start{Registered: regOf(v), Purchased: v.Purchased, Odo: v.Podo, Unit: stock.UnitKm}
		var marks []svc
		for _, x := range all {
			if x.Tier == stock.TierFull || x.Tier == stock.TierBreakIn && stock.BreakInIsFull(*ref(x), start, sh.Months) {
				marks = append(marks, x)
			}
		}
		s.i9(all, marks, days)
		return s.broken["I9"], s.events
	}
	// Registered on a 31st: Fulls on 31 Aug, inspections on 31 Dec and
	// 30 Apr (31 Dec + 4 months), the next Full on 31 Aug.
	reg31 := veh{Name: "reg on a 31st", Reg: dp("2024-08-31"), Purchased: day("2025-08-31")}
	if n, _ := i9(shape{Months: ip(12), Insp: 2}, reg31, rider{Rate: 3}, 365,
		sv("2025-08-31", 1, stock.TierFull), sv("2025-12-31", 366, tierInspection), sv("2026-04-30", 726, tierInspection), sv("2026-08-31", 1095, stock.TierFull)); n != 0 {
		t.Errorf("30 Apr to 31 Aug, a month's last day + 4 months: I9 broken %d", n)
	}
	// A new bike's break-in at 3 000 km on 28 Oct 2025, the first Full by
	// time: the inspections at 4 000 km (5 Feb) and 4 months on (5 Jun),
	// the Full 12 months from the break-in (28 Oct 2026).
	bi := shape{Dist: ip(12000), Months: ip(12), Insp: 2, BI: ip(3000)}
	newBike := veh{Name: "new", Purchased: day("2025-01-01")}
	n, ev := i9(bi, newBike, rider{Rate: 10}, 665,
		sv("2025-10-28", 3000, stock.TierBreakIn), sv("2026-02-05", 4000, tierInspection), sv("2026-06-05", 5200, tierInspection), sv("2026-10-28", 6650, stock.TierFull))
	if n != 0 || ev["I9 after a break-in that is the first Full (new): a gap over a step"] != 1 {
		t.Errorf("the cycle after a break-in that is the first Full: I9 broken %d, events %v", n, ev)
	}
	// After the Full that follows it, judged: 5 months to the next service.
	if n, _ := i9(bi, newBike, rider{Rate: 10}, 365*3,
		sv("2025-10-28", 3000, stock.TierBreakIn), sv("2026-02-05", 4000, tierInspection), sv("2026-06-05", 5200, tierInspection),
		sv("2026-10-28", 6650, stock.TierFull), sv("2027-03-28", 8150, tierInspection)); n == 0 {
		t.Error("5 months after a Full on a 4-month step: I9 not broken")
	}
}

// R10 lets the next kind turn from Full back to Inspection without a
// service when the vehicle's pace becomes known (or changes) on a kit whose
// inspection comes first by only one measure, and only then: the light
// rider on a used vehicle sees the Full while the Full is within half a step
// by distance, then the inspection the months bring first at its pace.
func TestR10Pace(t *testing.T) {
	sh := shape{Dist: ip(12000), Months: ip(12), Insp: 2}
	v := veh{Name: "used 9 800 km", Reg: dp("2025-01-01"), Purchased: day("2025-01-01"), Podo: 9800}
	light := rider{Name: "light", Rate: 10}

	s, st := newScen(sh, v, light, ""), &state{}
	sim(sh, v, light, nil, v.Purchased, v.Podo, 60, func(d int, today time.Time, odo int, a ans, k stock.Kit, all []svc) {
		s.check(st, d, today, odo, a, k, all, 0)
	})
	if n := s.broken["R10"]; n != 0 {
		t.Errorf("R10 broken on %d days: %v", n, s.examples)
	}
	if n := s.events[eventPaceKnown]; n != 1 {
		t.Errorf("%q counted %d times, want 1", eventPaceKnown, n)
	}

	// The same turn on a day the pace was known already and didn't change
	// is still broken.
	at := func(d int) (time.Time, int, ans, stock.Kit) {
		today, odo := v.Purchased.AddDate(0, 0, d), v.Podo+int(light.Rate*float64(d))
		a, k := answer(sh, v, nil, odo, today)
		return today, odo, a, k
	}
	_, _, full, _ := at(25)
	if full.Next != stock.TierFull {
		t.Fatalf("day 25: next %s, want the Full", full.Next)
	}
	today, odo, a, k := at(40)
	if a.Next != tierInspection {
		t.Fatalf("day 40: next %s, want an inspection", a.Next)
	}
	s = newScen(sh, v, light, "")
	s.check(&state{prev: &full, prevD: 39, prevOdo: odo - 10}, 40, today, odo, a, k, nil, 0)
	if s.broken["R10"] != 1 {
		t.Errorf("Full → Inspection with the pace known and unchanged: R10 not broken")
	}
}

// I9 and I5 on a chain of inspections through February from a 31st: a used
// vehicle registered on 31 Aug, every 3 months, the inspections on 30 Nov,
// 28 Feb and 31 May (a step from a month's last day ends on one), so the
// Full on 31 Aug comes a step after the last (28 May would be 95 days).
func TestInspectionsThroughFebruary(t *testing.T) {
	v := veh{Name: "used 0 km · reg on a 31st", Group: "Used at 0", Reg: dp("2024-08-31"), Purchased: day("2025-01-01")}
	for _, sh := range []shape{{Months: ip(12), Insp: 3}, {Months: ip(24), Insp: 2}, {Months: ip(24), Insp: 3}} {
		R := newResults()
		runOne(R, sh, v, rider{Name: "3 km/day, on time", Rate: 3}, "", nil, 365*4+1, v.Group)
		if len(R.RuleScen) != 0 {
			t.Errorf("%s: broken %v: %v", sh.name(), R.RuleScen, R.Examples)
		}
	}
}

// H8 on the pace (decided 2026-12-12): a used bike registered on
// 1 Jan 2022, its book kept from new by a first owner at about 28 km a day,
// bought on 1 Jan 2025 at 31 000 km by a rider at 10 km a day who logs late
// past the grace. On 15 Mar 2026 the inspection (37 370 km or 14 Jun) comes
// first by distance and the Full (40 630 km or 13 Jun) by date: at 10 km a
// day the Full is next, while the same bike bought new, at its 23 km a day
// since 2022, has the inspection. Counted, not broken; any other difference
// still breaks H8.
func TestH8Pace(t *testing.T) {
	sh := shape{Dist: ip(8000), Months: ip(12), Insp: 3}
	v := veh{Name: "used 31000 km · reg 3 years before", Reg: dp("2022-01-01"), Purchased: day("2025-01-01"), Podo: 31000}
	r := rider{Name: "10 km/day, late past it", Rate: 10, Late: 2}
	b, ok := book(sh, v, "kept from new")
	if !ok || len(kitServices(b)) == 0 {
		t.Fatal("no book")
	}
	R := newResults()
	equivNew(R, sh, v, r, "kept from new", b, 365*3+1)
	if n := R.RuleScen["H8"]; n != 0 {
		t.Errorf("H8 broken: %v", R.Examples)
	}
	if R.Events[eventPaceH8] == 0 {
		t.Errorf("%q not counted: %v", eventPaceH8, R.Events)
	}

	today, odo := day("2026-03-15"), 31000+10*438
	var svcs []svc
	sim(sh, v, r, b, v.Purchased, v.Podo, 438, func(d int, _ time.Time, _ int, _ ans, _ stock.Kit, all []svc) { svcs = all })
	a, _ := answer(sh, v, svcs, odo, today)
	o, _ := answer(sh, prevOwner(v), svcs, odo, today)
	if a.Next != stock.TierFull || o.Next != tierInspection || !paceSplit(sh, a, o) {
		t.Fatalf("15 Mar 2026: next %s with the book, %s bought new, want Full and Inspection told apart by the pace", a.Next, o.Next)
	}
	// Any other difference is not the pace's.
	moved := o
	d := *o.Full.DueDate
	d = d.AddDate(0, 0, 1)
	moved.Full.DueDate = &d
	if paceSplit(sh, a, moved) {
		t.Error("a different Full due counted as the pace's")
	}
	if paceSplit(shape{Dist: ip(8000), Insp: 3}, a, o) {
		t.Error("a kit without a time counted as the pace's")
	}
}
