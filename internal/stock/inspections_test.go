package stock

import (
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
func TestInspectionsWaitForBreakIn(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	k := Kit{IntervalDistance: ptr(15000), IntervalMonths: ptr(12), Inspections: 2, BreakInAt: ptr(1000), VehiclePurchasedOn: d(2025, 1, 1)}
	if k.NextIsInspection(600, d(2025, 6, 1)) || !k.NextIsBreakIn(600, d(2025, 6, 1)) {
		t.Errorf("600 km on a new bike: break-in %v, inspection %v; want the break-in", k.NextIsBreakIn(600, d(2025, 6, 1)), k.NextIsInspection(600, d(2025, 6, 1)))
	}
}

func TestInspectionsValidate(t *testing.T) {
	ok := []KitInput{
		{VehicleID: 1, Name: "Air filter", IntervalDistance: ptr(60000), IntervalMonths: ptr(36), Inspections: 2},
		{VehicleID: 1, Name: "Brake fluid", IntervalDistance: ptr(40000), IntervalMonths: ptr(24), Inspections: 1},
		{VehicleID: 1, Name: "Cabin filter", IntervalMonths: ptr(12), Inspections: 3},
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
		{KitInput{VehicleID: 1, Name: "F", IntervalDistance: ptr(50000), Inspections: 4}, "inspections", "Choose up to 3 inspections"},
		{KitInput{VehicleID: 1, Name: "F", IntervalDistance: ptr(40000), Intermediate: true, Inspections: 1}, "inspections", "Choose Halfway or inspections, not both"},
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
