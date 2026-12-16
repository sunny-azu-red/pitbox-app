package main

import (
	"fmt"
	"os"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// The matrix's Inspections cases: one kit, one vehicle, one rider each, run
// through internal/stock; what Log service starts with at every service
// logged, and when the next kind changes without one.

type icStep struct {
	Day     string `json:"day"`
	Odo     int    `json:"odo"`
	Kind    string `json:"kind"`
	Note    string `json:"note,omitempty"`
	NextDue string `json:"next,omitempty"`
}

type icCase struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Kit     string   `json:"kit"`
	Vehicle string   `json:"vehicle"`
	Rider   string   `json:"rider"`
	Steps   []icStep `json:"steps"`
	End     string   `json:"end"`
	Lead    string   `json:"lead,omitempty"`
}

func kindWord(t stock.KitTier) string {
	if t == "" {
		return "Service (no kit)"
	}
	return t.Label()
}

func dueWords(a ans) string {
	d := a.Due
	s := kindWord(a.Next) + " due"
	if d.DueOdometer != nil {
		s += " by " + stock.FormatDistance(*d.DueOdometer, stock.UnitKm)
	}
	if d.DueDate != nil {
		if d.DueOdometer != nil {
			s += " or"
		} else {
			s += " by"
		}
		s += " " + d.DueDate.Format("2 Jan 2006")
	}
	if d.State != stock.DueOK {
		s += " (" + string(d.State) + ")"
	}
	return s
}

// icRun follows rider r on kit sh, vehicle v, for days days, with extra
// services forced on given days (kind ""), logging what the app asks; skip
// leaves out the n-th inspection asked for (1-based, 0 none).
func icRun(id, title, kitDesc, vehDesc, riderDesc string, sh shape, v veh, rate float64, late int, days int, skipNth int, forced map[int]stock.KitTier) icCase {
	c := icCase{ID: id, Title: title, Kit: kitDesc, Vehicle: vehDesc, Rider: riderDesc}
	var all []svc
	id64 := int64(1000)
	asked, skipping := 0, false
	var prev *ans
	prevN := 0
	r := rider{Rate: rate, Late: late}
	for d := 0; d <= days; d++ {
		today := v.Purchased.AddDate(0, 0, d)
		odo := v.Podo + int(rate*float64(d))
		a, _ := answer(sh, v, all, odo, today)
		if prev != nil && prevN == len(all) && prev.Next != a.Next {
			c.Steps = append(c.Steps, icStep{Day: today.Format("2 Jan 2006"), Odo: odo, Kind: "—", Note: fmt.Sprintf("Next turns from %s to %s with nothing logged", kindWord(prev.Next), kindWord(a.Next)), NextDue: dueWords(a)})
		}
		prev, prevN = &a, len(all)
		if t, ok := forced[d]; ok {
			id64++
			all = append(all, svc{ID: id64, Date: today, Odo: odo, Tier: t})
			b, _ := answer(sh, v, all, odo, today)
			c.Steps = append(c.Steps, icStep{Day: today.Format("2 Jan 2006"), Odo: odo, Kind: kindWord(t), Note: "logged off schedule", NextDue: dueWords(b)})
			prev, prevN = &b, len(all)
			continue
		}
		if a.Due.State == stock.DueNone {
			continue
		}
		lk, ld := lateBy(r, sh, a.Next)
		trig := (a.Due.DueOdometer != nil && odo >= *a.Due.DueOdometer+lk) || (a.Due.DueDate != nil && !today.Before(a.Due.DueDate.AddDate(0, 0, ld)))
		if !trig {
			continue
		}
		if a.Next != tierInspection {
			skipping = false
		} else if !skipping {
			asked++
			if asked == skipNth || skipNth == -2 {
				skipping = true
				c.Steps = append(c.Steps, icStep{Day: today.Format("2 Jan 2006"), Odo: odo, Kind: "—", Note: "this inspection isn't done", NextDue: dueWords(a)})
			}
		}
		if skipping {
			continue
		}
		t := a.Next
		if why := canSave(sh, v, all, svc{Date: today, Odo: odo, Tier: t}); why != "" {
			c.Steps = append(c.Steps, icStep{Day: today.Format("2 Jan 2006"), Odo: odo, Kind: "refused", Note: why})
			continue
		}
		id64++
		all = append(all, svc{ID: id64, Date: today, Odo: odo, Tier: t})
		b, _ := answer(sh, v, all, odo, today)
		c.Steps = append(c.Steps, icStep{Day: today.Format("2 Jan 2006"), Odo: odo, Kind: kindWord(t), NextDue: dueWords(b)})
		prev, prevN = &b, len(all)
	}
	end := v.Purchased.AddDate(0, 0, days)
	a, _ := answer(sh, v, all, v.Podo+int(rate*float64(days)), end)
	c.End = fmt.Sprintf("%s: %s · warranty %s", end.Format("2 Jan 2006"), dueWords(a), a.W.State)
	if len(a.W.Misses) > 0 {
		c.End += " (" + missesText(a.W) + ")"
	}
	return c
}

func runICases() {
	oldBike := veh{Name: "used, registered 2015", Reg: dp("2015-09-01"), Purchased: day("2024-08-10"), Podo: 112000}
	newCar := veh{Name: "new, warranty to 2029", Purchased: day("2025-01-01"), WOn: dp("2029-12-31")}
	newBike := newCar
	usedDemo := veh{Name: "demo", Reg: dp("2023-12-10"), Purchased: day("2025-01-01"), Podo: 0}
	reg29 := veh{Name: "used", Reg: dp("2020-02-29"), Purchased: day("2025-01-01"), Podo: 0}
	airFilter := shape{Dist: ip(60000), Months: ip(36), Insp: 2}
	brakeFluid := shape{Dist: ip(40000), Months: ip(24), Insp: 1}
	quarterly := shape{Dist: ip(20000), Months: ip(12), Insp: 3}
	bikeOil := shape{Dist: ip(15000), Months: ip(12), Insp: 2, BI: ip(1000)}
	reqAir := airFilter
	reqAir.Req = true
	var cs []icCase
	add := func(c icCase, lead string) { c.Lead = lead; cs = append(cs, c) }
	y := 365

	add(icRun("I1", "The manual's air filter: I, I, R", "Air Filter: 60 000 km / 36 months, 2 inspections (every 20 000 km / 12 months)", "used, bought 10 Aug 2024 at 112 000 km, first registered 1 Sep 2015, no warranty", "30 km a day, on time", airFilter, oldBike, 30, 0, 6*y, 0, nil),
		"Nothing logged with the kit: the schedule counts from the manual's milestones, as if the first owner had kept to them. Nine years (3 × 36 months) from the registration fall on 1 Sep 2024, three weeks after the purchase, so the first service is the replacement. Then two inspections and a replacement, each a step apart, whichever of the 20 000 km or the 12 months comes first.")
	add(icRun("I2", "Brake fluid: I, R", "Brake Fluid: 40 000 km / 24 months, 1 inspection (every 20 000 km / 12 months)", "the same used vehicle", "30 km a day, on time", brakeFluid, oldBike, 30, 0, 5*y, 0, nil),
		"One inspection halves the distance and the time alike: at 12 months, not 24 as Halfway would put it. Bought three weeks before the 12-month visit (1 Sep 2024) with the replacement's 120 000 km within half a step, the replacement shows next until the pace is known; from 9 Sep, at 30 km a day, the replacement is eight months off, so the overdue inspection is next (the pace becoming known, counted by R10) and is done that day.")
	add(icRun("I3", "Light use: the months decide", "Air Filter: 60 000 km / 36 months, 2 inspections", "new car, warranty to 2029", "8 km a day (about 3 000 km a year)", airFilter, newCar, 8, 0, 7*y, 0, nil),
		"The distance never comes first: an inspection every 12 months, the replacement every 36.")
	add(icRun("I4", "Three inspections: every 3 months", "Service: 20 000 km / 12 months, 3 inspections (every 5 000 km / 3 months)", "new car, warranty to 2029", "10 km a day", quarterly, newCar, 10, 0, 2*y+30, 0, nil),
		"The full service takes over within half a step (2 500 km or about 45 days here), so the third inspection, a whole step before it, always comes.")
	add(icRun("I5", "A heavy rider: the distance decides", "Service: 20 000 km / 12 months, 3 inspections", "new car, warranty to 2029", "60 km a day", quarterly, newCar, 60, 0, y+60, 0, nil),
		"Every 5 000 km, about every 12 weeks.")
	add(icRun("I6", "An inspection skipped", "Air Filter: 60 000 km / 36 months, 2 inspections", "new car, warranty to 2029", "8 km a day, doesn't do the second inspection asked for", airFilter, newCar, 8, 0, 4*y, 2, nil),
		"It stays next, overdue, until the replacement is within half a step (6 months); then the replacement is next and the inspection is left out. The replacement's own date doesn't move.")
	add(icRun("I7", "Late inspections count from the day they were done", "Air Filter: 60 000 km / 36 months, 2 inspections", "new car, warranty to 2029", "8 km a day, 45 days late every time", airFilter, newCar, 8, 2, 4*y, 0, nil),
		"Like a service indicator reset at each visit: the next inspection is 12 months from the one done, the replacement still 36 months from the last replacement.")
	add(icRun("I8", "Early inspections: never more than the kit has", "Air Filter: 60 000 km / 36 months, 2 inspections", "new car, warranty to 2029", "8 km a day, a month early every time", airFilter, newCar, 8, -1, 4*y, 0, nil),
		"Each counts from the day it was done, but after two the replacement is next: the kit has 2.")
	add(icRun("I9", "A used car between two milestones", "Air Filter: 60 000 km / 36 months, 2 inspections", "used, first registered 10 Dec 2023, bought 1 Jan 2025 at 0 km (a demo)", "60 km a day", airFilter, usedDemo, 60, 0, 3*y, 0, nil),
		"Bought after the first visit's milestone (Dec 2024): the first inspection is at 20 000 km; the second would fall within half a step of the replacement (Dec 2026), so it is left out. From the replacement on, two between replacements, the first on 9 Nov 2027.")
	add(icRun("I10", "A milestone on the replacement's day", "Kit: 60 000 km / 36 months, 1 inspection (every 30 000 km / 18 months)", "used, first registered 29 Feb 2020, bought 1 Jan 2025 at 0 km", "3 km a day", shape{Dist: ip(60000), Months: ip(36), Insp: 1}, reg29, 3, 0, 3*y, 0, nil),
		"The inspection's next milestone date (28 Feb 2026) is the replacement's, but its 30 000 km come before the replacement's 60 000: first by one measure only, so the pace decides. For the first 30 days the pace isn't known and the inspection is next (the replacement is more than half a step away by either measure); from 31 Jan 2025, at 3 km a day, the date brings the replacement long before the 30 000 km, so it is next. A rider who would reach 30 000 km first gets the inspection.")
	used45 := veh{Name: "used", Reg: dp("2024-07-01"), Purchased: day("2024-07-01"), Podo: 45000}
	add(icRun("I15", "Bought in the replacement's last step by distance", "Air Filter: 60 000 km / 36 months, 2 inspections (every 20 000 km / 12 months)", "used, first registered and bought 1 Jul 2024 at 45 000 km", "10 km a day", airFilter, used45, 10, 0, 3*y, 0, nil),
		"The next step's 60 000 km is the replacement's, but the months come first: first by date only, so the pace decides. At 10 km a day the 60 000 km are four years away and the months bring every visit first, so this light rider gets both inspections, then the replacement at 36 months, as the manual's grid says. (Option 1, the replacement taking over within half a step by either measure, took the second inspection: X10. A heavy rider whose 60 000 km come first gets the replacement first: TestInspectionsOnAUsedVehicle.)")
	add(icRun("I11", "A bike with a break-in", "Oil Service: 15 000 km / 12 months, 2 inspections (every 5 000 km / 4 months), break-in at 1 000 km", "new bike, warranty to 2029", "25 km a day", bikeOil, newBike, 25, 0, 2*y, 0, nil),
		"The break-in first, at 1 000 km; the inspections count from new (no schedule counts from the break-in), so the first is due at 5 000 km or 4 months from new, whichever comes first: 1 May, at 3 000 km.")
	add(icRun("I12", "A light rider's inspections come before the break-in", "Oil Service: 15 000 km / 12 months, 2 inspections, break-in at 1 000 km", "new bike, warranty to 2029", "3 km a day (1 000 km in month 11)", bikeOil, newBike, 3, 0, 3*y, 0, nil),
		"An inspection doesn't wait for the break-in: once the pace is known (day 30), the inspections the months bring first are next, on 1 May and 1 Sep, and the break-in comes at 1 000 km in month 11. It is in the first full service's last quarter, so it counts as that full service by time, and the inspections count from it: 1 Apr, 1 Aug, then the Full on 1 Dec 2026. (FI3, replaced on 2026-12-15, had kept both inspections waiting for the break-in.)")
	add(icRun("I13", "A missed inspection never loses the warranty", "Air Filter: 60 000 km / 36 months, 2 inspections, Required by the warranty", "new car, warranty to 2029", "8 km a day, never inspects", reqAir, newCar, 8, 0, 4*y, -2, nil),
		"Inspections are judged by nothing: only the replacement, on time.")
	lateRep := reqAir
	add(icRun("I14", "A late replacement does", "Air Filter: 60 000 km / 36 months, 2 inspections, Required by the warranty", "new car, warranty to 2029", "8 km a day, 45 days late every time (past the 30-day grace)", lateRep, newCar, 8, 2, 4*y, 0, nil),
		"The replacement is judged as on any kit; the inspections around it change nothing.")

	writeJSON(cs)
	fmt.Fprintf(os.Stderr, "%d cases\n", len(cs))
	_ = time.Now
}
