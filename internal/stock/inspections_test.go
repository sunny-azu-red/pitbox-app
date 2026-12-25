package stock

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// A manual's I, I, R row: the air filter inspected at 20 000 km / 12 months
// and 40 000 / 24, replaced at 60 000 / 36. Two inspections divide the
// interval into three equal steps, by distance and by time alike, and the
// full service takes over within half a step (10 000 km or half a year).
func TestInspections(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	insp := func(on time.Time, odo int) ServiceRef {
		return ServiceRef{ID: int64(odo), PerformedOn: on, Odometer: odo, Tier: TierInspection}
	}
	kit := func(since ...ServiceRef) Kit {
		return Kit{IntervalDistance: ptr(60000), IntervalMonths: ptr(36), Inspections: 2,
			VehiclePurchasedOn: d(2025, 1, 1), VehicleWarrantyEndsOn: ptr(d(2030, 12, 31)), InspectionsSinceFull: since}
	}
	first := insp(d(2026, 1, 1), 18000)
	second := insp(d(2027, 1, 1), 36000)
	full := ServiceRef{ID: 1, PerformedOn: d(2028, 1, 1), Odometer: 54000, Tier: TierFull}
	afterFull := kit()
	afterFull.LastService, afterFull.LastFullService = &full, &full

	tests := []struct {
		name      string
		k         Kit
		odo       int
		today     time.Time
		wantNext  string
		wantState DueState
		wantOdo   int
		wantDate  string
	}{
		{"nothing logged: the first inspection, a step from new", kit(), 5000, d(2025, 6, 1), "inspection", DueOK, 20000, "2026-01-01"},
		{"the first done: the second, a step after it", kit(first), 19000, d(2026, 2, 1), "inspection", DueOK, 38000, "2027-01-01"},
		{"both done: the full service, from new", kit(first, second), 37000, d(2027, 2, 1), "full", DueOK, 60000, "2028-01-01"},
		{"the second overdue, 200 days before the full: still it", kit(first), 45000, d(2027, 6, 15), "inspection", DueOverdue, 38000, "2027-01-01"},
		{"the second overdue, 175 days before the full: the full", kit(first), 45000, d(2027, 7, 10), "full", DueOK, 60000, "2028-01-01"},
		{"the second overdue, 10 001 km before the full: still it", kit(first), 49999, d(2027, 3, 1), "inspection", DueOverdue, 38000, "2027-01-01"},
		{"the second overdue, 9 999 km before the full: the full", kit(first), 50001, d(2027, 3, 1), "full", DueOK, 60000, "2028-01-01"},
		{"after the full: the first inspection, a step after it", afterFull, 55000, d(2028, 2, 1), "inspection", DueOK, 74000, "2029-01-01"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next := "full"
			if tt.k.NextIsInspection(tt.odo, tt.today) {
				next = "inspection"
			}
			due := tt.k.Due(tt.odo, tt.today)
			date := ""
			if due.DueDate != nil {
				date = due.DueDate.Format(time.DateOnly)
			}
			if next != tt.wantNext || due.State != tt.wantState || due.DueOdometer == nil || *due.DueOdometer != tt.wantOdo || date != tt.wantDate {
				t.Errorf("next %s, %s at %v by %q; want next %s, %s at %d by %q", next, due.State, deref(due.DueOdometer), date,
					tt.wantNext, tt.wantState, tt.wantOdo, tt.wantDate)
			}
		})
	}

	// An inspection takes no parts: the kit's readiness for it has none.
	k := kit()
	k.Lines = []KitLine{{ItemID: 1, Need: 1, Have: 0}}
	if lines := k.ActiveLines(5000, d(2025, 6, 1)); lines != nil {
		t.Errorf("an inspection's lines = %v, want none", lines)
	}
	if r := k.ReadinessAt(5000, d(2025, 6, 1)); r.Lines != 0 {
		t.Errorf("an inspection's readiness counts %d lines, want 0", r.Lines)
	}
	if got := afterFull.LastDone(); got == nil || got.ID != full.ID {
		t.Errorf("last done after the full = %v, want the full", got)
	}
	withInsp := afterFull
	withInsp.InspectionsSinceFull = []ServiceRef{insp(d(2029, 1, 1), 74000)}
	if got := withInsp.LastDone(); got == nil || got.Tier != TierInspection {
		t.Errorf("last done after an inspection = %v, want the inspection", got)
	}
}

// The full service takes over within half a step, so the count of
// inspections sets the window: a quarter of the interval with one, a sixth
// with two, an eighth with three. The last inspection on time, a whole step
// before the full service, always comes.
func TestInspectionWindow(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	for _, tt := range []struct {
		n        int
		halfStep int // km
	}{{1, 6000}, {2, 4000}, {3, 3000}} {
		k := Kit{IntervalDistance: ptr(24000), Inspections: tt.n, VehiclePurchasedOn: d(2025, 1, 1)}
		step := 24000 / (tt.n + 1)
		for i := 1; i < tt.n; i++ { // the earlier ones, done on time
			k.InspectionsSinceFull = append(k.InspectionsSinceFull, ServiceRef{ID: int64(i), PerformedOn: d(2025, 2, i), Odometer: i * step, Tier: TierInspection})
		}
		last := tt.n * step // the last inspection's reading
		if !k.NextIsInspection(last, d(2025, 3, 1)) {
			t.Errorf("%d inspections: the last one on time (at %d) isn't next", tt.n, last)
		}
		if !k.NextIsInspection(24000-tt.halfStep-1, d(2025, 3, 1)) {
			t.Errorf("%d inspections: the last one overdue, %d before the full, isn't next", tt.n, tt.halfStep+1)
		}
		if k.NextIsInspection(24000-tt.halfStep, d(2025, 3, 1)) {
			t.Errorf("%d inspections: the last one overdue, %d before the full, is still next", tt.n, tt.halfStep)
		}
	}
}

// While a new vehicle's break-in is waited for, it comes first: no
// inspection is next before it (kept so on 2026-12-09, FI3).
// While the break-in is waited for, an inspection comes when it is first:
// on a 15 000 km / 24 month kit with 2 inspections (every 5 000 km / 8
// months) and a break-in at 1 000, a normal rider reaches the break-in long
// before the check's months, a light one or a vehicle left standing doesn't.
// One overdue gives way to the break-in within half a step's days of it.
func TestInspectionsBeforeBreakIn(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	kit := func(insp ...ServiceRef) Kit {
		return Kit{IntervalDistance: ptr(15000), IntervalMonths: ptr(24), Inspections: 2, BreakInAt: ptr(1000), VehiclePurchasedOn: d(2025, 1, 1), InspectionsSinceFull: insp}
	}
	checked := ServiceRef{ID: 9, PerformedOn: d(2025, 9, 1), Odometer: 730, Tier: TierInspection}
	for _, tt := range []struct {
		name  string
		k     Kit
		odo   int
		today time.Time
		insp  bool
	}{
		{"30 km a day, the pace not known yet", kit(), 600, d(2025, 1, 21), false},
		{"30 km a day", kit(), 930, d(2025, 2, 1), false},
		{"3 km a day: the check's months come first", kit(), 180, d(2025, 3, 2), true},
		{"3 km a day, the check logged: the break-in", kit(checked), 820, d(2025, 10, 1), false},
		{"3 km a day, the check overdue, the break-in close", kit(), 780, d(2025, 9, 15), false},
		{"1 km a day, the check overdue, the break-in far", kit(), 257, d(2025, 9, 15), true},
		{"standing, not ridden", kit(), 0, d(2025, 8, 1), true},
		{"not ridden, kept under PaceDays", kit(), 0, d(2025, 1, 20), false},
	} {
		insp, bi := tt.k.NextIsInspection(tt.odo, tt.today), tt.k.NextIsBreakIn(tt.odo, tt.today)
		if insp != tt.insp || bi == tt.insp {
			t.Errorf("%s: inspection %v, break-in %v; want inspection %v", tt.name, insp, bi, tt.insp)
		}
		if due := tt.k.Due(tt.odo, tt.today); tt.insp && (due.DueDate == nil || !due.DueDate.Equal(d(2025, 9, 1))) {
			t.Errorf("%s: due %v, want the check's 1 Sep 2025", tt.name, due.DueDate)
		}
	}
}

func TestInspectionsValidate(t *testing.T) {
	ok := []KitInput{
		{VehicleID: 1, Name: "Air filter", IntervalDistance: ptr(60000), IntervalMonths: ptr(36), Inspections: 2},
		{VehicleID: 1, Name: "Brake fluid", IntervalDistance: ptr(40000), IntervalMonths: ptr(24), Inspections: 1},
		{VehicleID: 1, Name: "Cabin filter", IntervalMonths: ptr(24), Inspections: 3},
		{VehicleID: 1, Name: "Rear coolant", IntervalMonths: ptr(240), Inspections: 19},
		{VehicleID: 1, Name: "Oil", IntervalDistance: ptr(15000), Inspections: 2, BreakInAt: ptr(1000)},
	}
	for _, in := range ok {
		if errs := in.Validate(); errs.Any() {
			t.Errorf("%s: %v", in.Name, errs)
		}
	}
	for _, tt := range []struct {
		in         KitInput
		field, msg string
	}{
		{KitInput{VehicleID: 1, Name: "F", IntervalMonths: ptr(240), Inspections: 20}, "inspections", "Choose a step from the list: an interval splits into at most 20"},
		{KitInput{VehicleID: 1, Unit: UnitKm, Name: "F", IntervalDistance: ptr(40000), Inspections: 39}, "inspections", "Choose a step from the list: an interval splits into at most 20"},
		{KitInput{VehicleID: 1, Unit: UnitKm, Name: "F", IntervalDistance: ptr(18000), Inspections: 19}, "inspections", "Inspections come at least 1\u202f000 km apart: choose fewer"},
		{KitInput{VehicleID: 1, Unit: UnitMi, Name: "F", IntervalDistance: ptr(10000), Inspections: 19}, "inspections", "Inspections come at least 600 mi apart: choose fewer"},
		{KitInput{VehicleID: 1, Name: "F", IntervalMonths: ptr(12), Inspections: 3}, "inspections", "Inspections come at least 6 months apart: choose fewer"},
		{KitInput{VehicleID: 1, Unit: UnitKm, Name: "F", IntervalDistance: ptr(10000), IntervalMonths: ptr(12), BreakInAt: ptr(1000), BreakInMonths: ptr(12)}, "break_in_months", "The break-in comes before the first 12 months"},
		{KitInput{VehicleID: 1, Unit: UnitKm, Name: "F", IntervalDistance: ptr(10000), IntervalMonths: ptr(12), BreakInMonths: ptr(6)}, "break_in_at", "Enter Break-in at: Break-in by is its time"},
		{KitInput{VehicleID: 1, Unit: UnitKm, Name: "F", IntervalDistance: ptr(10000), BreakInAt: ptr(1000), BreakInMonths: ptr(0)}, "break_in_months", "Break-in by must be more than 0"},
		{KitInput{VehicleID: 1, Name: "F", IntervalDistance: ptr(40000), Halfway: true, Inspections: 1}, "inspections", "Choose Halfway or inspections, not both"},
		{KitInput{VehicleID: 1, Name: "F", Inspections: 1}, "interval_distance", "Enter a distance or time: the inspections divide it"},
		{KitInput{VehicleID: 1, Name: "F", IntervalDistance: ptr(50000), Inspections: 2}, "interval_distance",
			"Enter a distance that divides into 3 equal steps: an inspection comes at each"},
		{KitInput{VehicleID: 1, Name: "F", IntervalMonths: ptr(10), Inspections: 3}, "interval_months",
			"Enter a number of months that divides into 4 equal steps: an inspection comes at each"},
		{KitInput{VehicleID: 1, Unit: UnitKm, Name: "F", IntervalDistance: ptr(15000), Inspections: 2, BreakInAt: ptr(5000)}, "break_in_at",
			"The break-in comes before the first 5\u202f000 km: the first inspection is due there"},
	} {
		errs := tt.in.Validate()
		if got := errs[tt.field]; got != tt.msg {
			t.Errorf("%+v: %s = %q, want %q (all: %v)", tt.in, tt.field, got, tt.msg, errs)
		}
	}
}

// A used vehicle's distance and time can be at different steps: bought at
// 45 000 km on a 60 000 km / 36 month kit, registered that day, the next
// step's reading is the full service's, but its months are a year away.
// Which comes first depends on the pace: a light rider (10 km a day) gets
// both inspections the months ask for, then the full service; a heavy one
// (100 km a day) reaches 60 000 first, so the full service, with no
// inspection right before it. The mirror (bought at 0 on the day of the
// 36-month milestone's step, the inspection first by reading only): the
// light rider reaches the shared date first, so the full service then, not
// an inspection and the full service a day apart.
func TestInspectionsOnAUsedVehicle(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	ride := func(odoAt, perDay int) string {
		bought := d(2024, 7, 1)
		k := Kit{IntervalDistance: ptr(60000), IntervalMonths: ptr(36), Inspections: 2,
			VehicleFirstRegisteredOn: ptr(bought), VehiclePurchasedOn: bought, VehicleOdometerAtPurchase: odoAt}
		var done []string
		for day := range 365 * 3 {
			today, odo := bought.AddDate(0, 0, day), odoAt+perDay*day
			if s := k.Due(odo, today).State; s != DueSoon && s != DueOverdue {
				continue
			}
			ref := ServiceRef{ID: int64(day + 1), PerformedOn: today, Odometer: odo, Tier: TierFull}
			if k.NextIsInspection(odo, today) {
				ref.Tier = TierInspection
				k.InspectionsSinceFull = append(k.InspectionsSinceFull, ref)
				done = append(done, "I "+today.Format("2006-01"))
				continue
			}
			k.LastService, k.LastFullService, k.InspectionsSinceFull = &ref, &ref, nil
			if k.FirstService == nil {
				k.FirstService = &ref
			}
			done = append(done, "F "+today.Format("2006-01"))
		}
		return strings.Join(done, ", ")
	}
	for _, tt := range []struct {
		odoAt, perDay int
		want          string
	}{
		{5000, 10, "I 2025-06, I 2026-05, F 2027-06"},
		{45000, 10, "I 2025-06, I 2026-05, F 2026-12"},
		{45000, 100, "F 2024-09, I 2025-03, I 2025-09, F 2026-03, I 2026-09, I 2027-03"},
	} {
		if got := ride(tt.odoAt, tt.perDay); got != tt.want {
			t.Errorf("bought at %d, %d km a day: %s; want %s", tt.odoAt, tt.perDay, got, tt.want)
		}
	}
}

func TestInspectionsMirrorOnAUsedVehicle(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	bought := d(2025, 1, 1)
	k := Kit{IntervalDistance: ptr(60000), IntervalMonths: ptr(36), Inspections: 2,
		VehicleFirstRegisteredOn: ptr(d(2023, 12, 10)), VehiclePurchasedOn: bought, VehicleOdometerAtPurchase: 0}
	// The first inspection on 10 Dec 2025, by date: the next is due at
	// its reading + 20 000 km or 10 Dec 2026, the full service at 60 000 km
	// or 10 Dec 2026. Six months before the shared date:
	on := d(2026, 6, 10)
	days := int(on.Sub(bought).Hours() / 24)
	for _, tt := range []struct {
		perDay int
		want   bool
	}{{3, false}, {30, false}} {
		first := int(d(2025, 12, 10).Sub(bought).Hours()/24) * tt.perDay
		k.InspectionsSinceFull = []ServiceRef{{ID: 1, PerformedOn: d(2025, 12, 10), Odometer: first, Tier: TierInspection}}
		if got := k.NextIsInspection(tt.perDay*days, on); got != tt.want {
			t.Errorf("%d km a day (%d km, the next inspection at %d): inspection next %v, want %v", tt.perDay, tt.perDay*days, first+20000, got, tt.want)
		}
	}
}

// Before the first full service, the inspections that count are those since
// the Start's last milestone: a previous owner's from an earlier cycle (the
// service book) don't stand in for this one's, as the full service doesn't
// count that cycle either; one from this cycle does, as on the vehicle
// bought new.
func TestInspectionsFromBeforeTheStart(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	k := Kit{IntervalDistance: ptr(60000), IntervalMonths: ptr(36), Inspections: 2,
		VehicleFirstRegisteredOn: ptr(d(2018, 1, 1)), VehiclePurchasedOn: d(2024, 1, 1), VehicleOdometerAtPurchase: 121000}
	without := k.InspectionDue(139000, d(2025, 2, 1))
	k.InspectionsSinceFull = []ServiceRef{
		{ID: 1, PerformedOn: d(2022, 1, 1), Odometer: 100000, Tier: TierInspection},
		{ID: 2, PerformedOn: d(2022, 7, 1), Odometer: 110000, Tier: TierInspection}}
	with := k.InspectionDue(139000, d(2025, 2, 1))
	if !k.NextIsInspection(139000, d(2025, 2, 1)) || deref(with.DueOdometer) != 140000 || deref(without.DueOdometer) != 140000 {
		t.Errorf("with a previous cycle's inspections: next inspection %v, due at %v (%v without); want it, at 140 000",
			k.NextIsInspection(139000, d(2025, 2, 1)), deref(with.DueOdometer), deref(without.DueOdometer))
	}
	// This cycle's (from 120 000 km and 1 Jan 2024): the next is a step
	// after it.
	k.VehiclePurchasedOn = d(2024, 3, 1)
	k.InspectionsSinceFull = append(k.InspectionsSinceFull, ServiceRef{ID: 3, PerformedOn: d(2024, 1, 20), Odometer: 120500, Tier: TierInspection})
	if due := k.InspectionDue(130000, d(2024, 6, 1)); deref(due.DueOdometer) != 140500 {
		t.Errorf("after this cycle's inspection at 120 500: due at %v, want 140 500", deref(due.DueOdometer))
	}

	// Bought on the day of the 36-month milestone at 600 km: the first
	// owner's inspections at 12 and 24 months are the cycle before by date,
	// though not by distance (still under 60 000), so this cycle's
	// inspections are asked for, not three years with nothing.
	bought := d(2025, 1, 1)
	used := Kit{IntervalDistance: ptr(60000), IntervalMonths: ptr(36), Inspections: 2,
		VehicleFirstRegisteredOn: ptr(d(2022, 1, 1)), VehiclePurchasedOn: bought, VehicleOdometerAtPurchase: 600,
		InspectionsSinceFull: []ServiceRef{
			{ID: 1, PerformedOn: d(2023, 1, 1), Odometer: 200, Tier: TierInspection},
			{ID: 2, PerformedOn: d(2024, 1, 1), Odometer: 400, Tier: TierInspection}}}
	if due := used.InspectionDue(700, bought.AddDate(0, 0, 10)); !used.NextIsInspection(700, bought.AddDate(0, 0, 10)) || due.DueDate == nil || !due.DueDate.Equal(d(2026, 1, 1)) {
		t.Errorf("bought on the milestone: inspection next %v, due %v; want it, by 1 Jan 2026", used.NextIsInspection(700, bought.AddDate(0, 0, 10)), due.DueDate)
	}
}

// A step keeps the day of the month of what the full service counts from,
// so a chain of inspections through a short month keeps to the full
// service's day: from a full service on 31 Aug, every 3 months, 30 Nov,
// 28 Feb, then 31 May (not 28 May, 95 days before the full on 31 Aug); from
// one on 29 Aug, 29 May; from one on 28 Feb, 28 May (not the month's end).
// Before the first full service, the registration's day.
func TestInspectionStepKeepsTheFullsDay(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	kit := func(fullOn time.Time, since ...ServiceRef) Kit {
		k := Kit{IntervalMonths: ptr(12), Inspections: 3, VehiclePurchasedOn: d(2025, 1, 1), InspectionsSinceFull: since}
		if !fullOn.IsZero() {
			full := ServiceRef{ID: 1, PerformedOn: fullOn, Odometer: 1000, Tier: TierFull}
			k.LastService, k.LastFullService = &full, &full
		}
		return k
	}
	insp := func(on time.Time) ServiceRef {
		return ServiceRef{ID: on.Unix(), PerformedOn: on, Odometer: 1000, Tier: TierInspection}
	}
	aug31, aug29, feb28 := d(2025, 8, 31), d(2025, 8, 29), d(2026, 2, 28)
	used := kit(time.Time{}, insp(d(2025, 11, 30)), insp(d(2026, 2, 28)))
	used.VehicleFirstRegisteredOn = ptr(d(2024, 8, 31))
	tests := []struct {
		name  string
		k     Kit
		today time.Time
		want  string
	}{
		{"from the full on 31 Aug", kit(aug31), d(2025, 9, 1), "2025-11-30"},
		{"from 30 Nov, after a full on the 31st", kit(aug31, insp(d(2025, 11, 30))), d(2025, 12, 1), "2026-02-28"},
		{"from 28 Feb, after a full on the 31st", kit(aug31, insp(d(2025, 11, 30)), insp(d(2026, 2, 28))), d(2026, 3, 1), "2026-05-31"},
		{"from 28 Feb, after a full on the 29th", kit(aug29, insp(d(2025, 11, 29)), insp(d(2026, 2, 28))), d(2026, 3, 1), "2026-05-29"},
		{"from 27 Feb, not a month's last day", kit(aug31, insp(d(2025, 11, 30)), insp(d(2026, 2, 27))), d(2026, 3, 1), "2026-05-27"},
		{"from a full on 28 Feb, a month's last day", kit(feb28), d(2026, 3, 1), "2026-05-28"},
		{"before the first full, the registration's 31st", used, d(2026, 3, 1), "2026-05-31"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			due := tt.k.InspectionDue(1000, tt.today)
			if due.DueDate == nil || due.DueDate.Format(time.DateOnly) != tt.want {
				t.Errorf("inspection due %v, want %s", due.DueDate, tt.want)
			}
		})
	}
}

// The steps the kit form offers (InspectionChoices): whole steps of at
// least 1 000 km (600 mi) and 6 months, up to 20 steps, as Validate
// accepts them.
func TestInspectionSteps(t *testing.T) {
	counts := func(cs []InspectionChoice) []int {
		var out []int
		for _, c := range cs {
			out = append(out, c.Count)
		}
		return out
	}
	for _, tt := range []struct {
		name             string
		distance, months *int
		unit             DistanceUnit
		want             []int
	}{
		{"a rear coolant every 20 years: yearly checks at most", nil, ptr(240), UnitKm, []int{1, 2, 3, 4, 5, 7, 9, 11, 14, 15, 19}},
		{"120 000 km / 72 months: both divide", ptr(120000), ptr(72), UnitKm, []int{1, 2, 3, 5, 7, 11}},
		{"40 000 km alone", ptr(40000), nil, UnitKm, []int{1, 3, 4, 7, 9, 15, 19}},
		{"12 000 mi alone: steps of 600 mi", ptr(12000), nil, UnitMi, []int{1, 2, 3, 4, 5, 7, 9, 11, 14, 15, 19}},
		{"6 months: no step of 6 months fits", nil, ptr(6), UnitKm, nil},
		{"no interval", nil, nil, UnitKm, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cs := InspectionChoices(tt.distance, tt.months, tt.unit)
			if got := counts(cs); !slices.Equal(got, tt.want) {
				t.Errorf("counts %v, want %v", got, tt.want)
			}
			for _, c := range cs {
				in := KitInput{VehicleID: 1, Name: "Coolant", Unit: tt.unit, IntervalDistance: tt.distance, IntervalMonths: tt.months, Inspections: c.Count}
				if errs := in.Validate(); errs.Any() {
					t.Errorf("%d offered, refused: %v", c.Count, errs)
				}
			}
		})
	}
}

// A coolant checked every 2 years and replaced every 20 (240 months, 9
// inspections): each check a step after the one before, and the Full taking
// over within half a step of it.
func TestInspectionsOverTwentyYears(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	k := Kit{IntervalMonths: ptr(240), Inspections: 9, VehiclePurchasedOn: d(2025, 1, 1)}
	for i := 0; i < 9; i++ {
		due := k.Due(1000, d(2025+2*i, 2, 1))
		if !k.NextIsInspection(1000, d(2025+2*i, 2, 1)) || due.DueDate == nil || !due.DueDate.Equal(d(2027+2*i, 1, 1)) {
			t.Fatalf("check %d: next inspection %v, due %v; want an inspection by %d-01-01", i+1, k.NextIsInspection(1000, d(2025+2*i, 2, 1)), due.DueDate, 2027+2*i)
		}
		k.InspectionsSinceFull = append(k.InspectionsSinceFull, ServiceRef{ID: int64(i + 1), PerformedOn: d(2027+2*i, 1, 1), Odometer: 1000, Tier: TierInspection})
	}
	// All nine done: the Full, at 20 years from new.
	due := k.Due(1000, d(2043, 2, 1))
	if k.NextIsInspection(1000, d(2043, 2, 1)) || due.DueDate == nil || !due.DueDate.Equal(d(2045, 1, 1)) {
		t.Errorf("after nine: next inspection %v, due %v; want the Full by 2045-01-01", k.NextIsInspection(1000, d(2043, 2, 1)), due.DueDate)
	}
	// The ninth overdue 11 months before the Full (inside half a step): the Full.
	k.InspectionsSinceFull = k.InspectionsSinceFull[:8]
	if k.NextIsInspection(1000, d(2044, 2, 1)) {
		t.Error("the ninth overdue within half a step of the Full: want the Full")
	}
}

// What is next is a day's answer: the same at every hour of it.
func TestNextIsTheSameAllDay(t *testing.T) {
	bought := date(2025, 1, 1)
	k := Kit{IntervalDistance: ptr(12000), IntervalMonths: ptr(12), Inspections: 1, VehicleFirstRegisteredOn: ptr(bought),
		VehiclePurchasedOn: bought, VehicleOdometerAtPurchase: 45000, VehicleDistanceUnit: UnitKm}
	for day := date(2025, 4, 1); day.Before(date(2025, 7, 1)); day = day.AddDate(0, 0, 1) {
		for odo := 46000; odo < 48000; odo += 97 {
			first := k.NextIsInspection(odo, day)
			for _, h := range []int{9, 12, 23} {
				if got := k.NextIsInspection(odo, day.Add(time.Duration(h)*time.Hour)); got != first {
					t.Fatalf("%s at %d km: inspection next %v at midnight, %v at %d:00", day.Format(time.DateOnly), odo, first, got, h)
				}
			}
		}
	}
}
