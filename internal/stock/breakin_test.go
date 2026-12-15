package stock

import (
	"testing"
	"time"
)

// A break-in's time is Break-in by, or the kit's months without it: due by
// its reading or its time, whichever comes first, and missed past either
// and its grace (10% of the time, at most 30 days), when the full service
// is due in its place.
func TestBreakInBy(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	kit := func(by *int) Kit {
		return Kit{IntervalDistance: ptr(10000), IntervalMonths: ptr(12), BreakInAt: ptr(1000), BreakInMonths: by, VehiclePurchasedOn: d(2025, 1, 1)}
	}
	for _, tt := range []struct {
		name     string
		k        Kit
		odo      int
		today    time.Time
		breakIn  bool
		state    DueState
		dueOdo   int
		dueDate  time.Time
		withDate bool
	}{
		// 1 000 km or 6 months: due 1 Jul 2025, 181 days, so 18 days' grace.
		{"6 months, in time", kit(ptr(6)), 300, d(2025, 5, 1), true, DueOK, 1000, d(2025, 7, 1), true},
		{"6 months, overdue in its grace", kit(ptr(6)), 600, d(2025, 7, 19), true, DueOverdue, 1000, d(2025, 7, 1), true},
		{"6 months, missed: the Full in its place", kit(ptr(6)), 600, d(2025, 7, 20), false, DueOverdue, 1000, d(2025, 7, 1), true},
		{"6 months, missed by reading", kit(ptr(6)), 1101, d(2025, 3, 1), false, DueOverdue, 1000, d(2025, 7, 1), true},
		// Empty: the kit's 12 months, so 30 days' grace.
		{"empty, the kit's months", kit(nil), 300, d(2025, 7, 20), true, DueOK, 1000, d(2026, 1, 1), true},
		{"empty, overdue in its grace", kit(nil), 900, d(2026, 1, 31), true, DueOverdue, 1000, d(2026, 1, 1), true},
		{"empty, missed", kit(nil), 900, d(2026, 2, 1), false, DueOverdue, 1000, d(2026, 1, 1), true},
	} {
		k := tt.k
		if got := k.NextIsBreakIn(tt.odo, tt.today); got != tt.breakIn {
			t.Errorf("%s: break-in %v, want %v", tt.name, got, tt.breakIn)
		}
		if got := k.BreakInMissed(tt.odo, tt.today); got == tt.breakIn {
			t.Errorf("%s: missed %v, want %v", tt.name, got, !tt.breakIn)
		}
		due := k.Due(tt.odo, tt.today)
		if due.State != tt.state || due.DueOdometer == nil || *due.DueOdometer != tt.dueOdo || due.DueDate == nil || !due.DueDate.Equal(tt.dueDate) {
			t.Errorf("%s: due %s at %v by %v; want %s at %d by %s", tt.name, due.State, deref(due.DueOdometer), due.DueDate, tt.state, tt.dueOdo, tt.dueDate.Format(time.DateOnly))
		}
	}

	// A break-in done once the year is close is still the first Full too.
	if !BreakInIsFull(ServiceRef{PerformedOn: d(2025, 11, 1), Odometer: 900, Tier: TierBreakIn}, kit(nil).bought(), ptr(12)) {
		t.Error("break-in in month 10 of 12: want it to count as the first Full")
	}

	// A used vehicle has a break-in only if bought below its reading and
	// before its day: registered 4 months before, yes (due 1 Sep 2025); 2
	// years before, no (the yearly services count from its milestones).
	used := func(reg time.Time, odo int, first *ServiceRef) Kit {
		k := kit(nil)
		k.VehicleFirstRegisteredOn, k.VehicleOdometerAtPurchase, k.FirstService = &reg, odo, first
		return k
	}
	if k := used(d(2024, 9, 1), 600, nil); !k.HasBreakIn() || !k.BreakInDate().Equal(d(2025, 9, 1)) {
		t.Errorf("registered 4 months before: break-in %v, by %v; want one by 2025-09-01", k.HasBreakIn(), k.BreakInDate())
	}
	if used(d(2023, 1, 1), 600, nil).HasBreakIn() {
		t.Error("registered 2 years before: want no break-in")
	}
	// The service book: a previous owner's first service inside the window
	// (950 km by 31 Jan 2024, the registration's year and 30 days) is the
	// break-in; one past its day isn't.
	if !used(d(2023, 1, 1), 5000, &ServiceRef{PerformedOn: d(2023, 6, 1), Odometer: 950}).HasBreakIn() {
		t.Error("book's first service at 950 in month 5: want a break-in")
	}
	if used(d(2023, 1, 1), 5000, &ServiceRef{PerformedOn: d(2024, 2, 1), Odometer: 950}).HasBreakIn() {
		t.Error("book's first service at 950 past the year and 30 days: want no break-in")
	}
}

// The time's grace is the distance's 10% of the months, at most the cap.
func TestWarrantyGraceDays(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	for _, tt := range []struct {
		due    time.Time
		months int
		want   int
	}{
		{d(2025, 4, 1), 3, 9},   // 90 days
		{d(2025, 7, 1), 6, 18},  // 181 days
		{d(2026, 1, 1), 12, 30}, // 36 days, capped
		{d(2029, 1, 1), 48, 30},
	} {
		if got := WarrantyGraceDays(tt.due, tt.months); got != tt.want {
			t.Errorf("%d months to %s: %d days, want %d", tt.months, tt.due.Format(time.DateOnly), got, tt.want)
		}
	}
}

// The warranty judges the break-in by its time too: not done by 1 000 km or
// 6 months and 18 days loses it, by the date alone (the reading still
// ahead isn't named); done in time keeps it.
func TestWarrantyBreakInByTime(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	k := WarrantyKit{KitID: 1, Name: "Oil", IntervalDistance: ptr(10000), IntervalMonths: ptr(12), BreakInAt: ptr(1000), BreakInMonths: ptr(6)}
	bought := startOf(nil, d(2025, 1, 1), 0, UnitKm)
	if m := k.misses(bought, 600, d(2025, 7, 19)); len(m) != 0 {
		t.Errorf("in its grace: %d misses, want none", len(m))
	}
	m := k.misses(bought, 600, d(2025, 7, 20))
	if len(m) != 1 || m[0].Tier != TierBreakIn || m[0].DueOdometer != nil || m[0].DueDate == nil || !m[0].DueDate.Equal(d(2025, 7, 1)) || !m[0].lostOn.Equal(d(2025, 7, 20)) {
		t.Fatalf("not done: %+v; want the break-in missed by 1 Jul 2025, lost on 20 Jul", m)
	}
	k.Services = []ServiceRef{{ID: 1, PerformedOn: d(2025, 6, 1), Odometer: 400, Tier: TierBreakIn}}
	if m := k.misses(bought, 600, d(2025, 9, 1)); len(m) != 0 {
		t.Errorf("done in time: %+v, want none", m)
	}
	k.Services = []ServiceRef{{ID: 1, PerformedOn: d(2025, 8, 1), Odometer: 500, Tier: TierFull}}
	if m := k.misses(bought, 600, d(2025, 9, 1)); len(m) != 1 || m[0].Tier != TierBreakIn || m[0].Done == nil {
		t.Errorf("a Full in its place, late: %+v; want the break-in missed, done", m)
	}
}
