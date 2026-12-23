package stock

import (
	"testing"
	"time"
)

// How much of a limit is used: down to the percent below until it is due,
// up to the one above once it is past, never below 0.
func TestUsed(t *testing.T) {
	for _, c := range []struct{ left, interval, want int }{
		{10000, 10000, 0},
		{12000, 10000, 0}, // a reading below the last service's
		{5000, 10000, 50},
		{101, 10000, 98},
		{1, 10000, 99}, // never 100 before it is due
		{0, 10000, 100},
		{-1, 10000, 101}, // never 100 once overdue
		{-2500, 10000, 125},
		{-10000, 10000, 200},
		{-25000, 10000, 350},
		{0, 0, 100}, // no such interval
		{-1, 0, 200},
	} {
		if got := used(c.left, c.interval); got != c.want {
			t.Errorf("used(%d, %d) = %d, want %d", c.left, c.interval, got, c.want)
		}
	}
}

// What a kit's next service says, by the limit that leads (Due.Lead).
func TestDueWords(t *testing.T) {
	const sp = "\u202f"
	today := date(2026, 12, 23)
	kit := func(dist, months *int, done time.Time, odo int) Kit {
		return Kit{IntervalDistance: dist, IntervalMonths: months, VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2025, 5, 20),
			LastService: &ServiceRef{PerformedOn: done, Odometer: odo, Tier: TierFull}}
	}
	for name, c := range map[string]struct {
		kit                                  Kit
		odo                                  int
		used                                 int
		state                                DueState
		sentence, named, targets, toGo, byIs string
		distance, time                       DueState // each limit's own
	}{
		"both, the distance further along": {kit(ptr(10000), ptr(24), date(2026, 6, 23), 10000), 17000, 70, DueOK,
			"Due in 3" + sp + "000 km", "Halfway in 3" + sp + "000 km", "20" + sp + "000 km or 23 Jun 2028", "3" + sp + "000 km to go", "in 3" + sp + "000 km", DueOK, DueOK},
		"both, the time further along": {kit(ptr(10000), ptr(12), date(2026, 1, 10), 10000), 12000, 95, DueSoon,
			"Due in 18 days", "Halfway in 18 days", "10 Jan 2027 or 20" + sp + "000 km", "18 days to go", "in 18 days", DueOK, DueSoon},
		// 450 km are left and 5 months: the distance is what makes it due soon,
		// though the time is a little further along (79%): all of it is about
		// the distance, its share too.
		"due soon by the limit less far along": {kit(ptr(2000), ptr(24), date(2025, 5, 20), 10000), 11550, 77, DueSoon,
			"Due in 450 km", "Halfway in 450 km", "12" + sp + "000 km or 20 May 2027", "450 km to go", "in 450 km", DueSoon, DueOK},
		"distance only, just over": {kit(ptr(2000), nil, date(2026, 6, 23), 16000), 18001, 101, DueOverdue,
			"Overdue by 1 km", "Halfway overdue by 1 km", "was due at 18" + sp + "000 km", "1 km overdue", "by 1 km", DueOverdue, DueNone},
		"distance only, due now": {kit(ptr(2000), nil, date(2026, 6, 23), 16000), 18000, 100, DueSoon,
			"Due now", "Halfway due now", "18" + sp + "000 km", "due now", "due now", DueSoon, DueNone},
		"time only, today": {kit(nil, ptr(12), date(2025, 12, 23), 5000), 9000, 100, DueSoon,
			"Due today", "Halfway due today", "23 Dec 2026", "due today", "due today", DueNone, DueSoon},
		"time only, overdue": {kit(nil, ptr(24), date(2024, 11, 20), 5000), 9000, 105, DueOverdue,
			"Overdue by 33 days", "Halfway overdue by 33 days", "was due 20 Nov 2026", "33 days overdue", "by 33 days", DueNone, DueOverdue},
		"time only, years ahead": {kit(nil, ptr(48), date(2026, 2, 2), 5000), 9000, 22, DueOK,
			"Due in 3.1 years", "Halfway in 3.1 years", "2 Feb 2030", "3.1 years to go", "in 3.1 years", DueNone, DueOK},
	} {
		d := c.kit.Due(c.odo, today)
		l := d.Lead()
		if l == nil || d.Used() != c.used || d.State != c.state || d.DistanceState != c.distance || d.TimeState != c.time {
			t.Errorf("%s: %d%% %s (distance %s, time %s), want %d%% %s (%s, %s)", name, d.Used(), d.State, d.DistanceState, d.TimeState, c.used, c.state, c.distance, c.time)
			continue
		}
		for _, w := range [][2]string{{d.Sentence(""), c.sentence}, {d.Sentence("Halfway"), c.named}, {d.Targets(), c.targets}, {l.ToGo(), c.toGo}, {l.By(), c.byIs}} {
			if w[0] != w[1] {
				t.Errorf("%s: %q, want %q", name, w[0], w[1])
			}
		}
		if d.Used() != l.Used || l.State != d.State {
			t.Errorf("%s: %d%% %s, but its limit is %d%% %s", name, d.Used(), d.State, l.Used, l.State)
		}
		// Overdue exactly when over 100%.
		if (d.Used() > 100) != (d.State == DueOverdue) {
			t.Errorf("%s: %d%% and %s", name, d.Used(), d.State)
		}
	}
	none := kit(nil, nil, today, 0).Due(9000, today)
	if none.Lead() != nil || none.Other() != nil || none.Used() != -1 || none.Sentence("Full") != "" || none.Targets() != "" {
		t.Errorf("a kit without an interval says something: %+v", none)
	}
	// Level, the distance leads and the date is the other.
	level := kit(ptr(1000), ptr(12), today, 9000).Due(9000, today)
	if !level.Lead().ByDistance || level.Other() == nil || level.Other().ByDistance {
		t.Error("level limits: the distance doesn't lead")
	}
}

// A break-in counts its share from the purchase reading, and its time with
// it (Due.or).
func TestBreakInUsed(t *testing.T) {
	k := Kit{IntervalDistance: ptr(10000), IntervalMonths: ptr(12), BreakInAt: ptr(1000), VehicleDistanceUnit: UnitKm,
		VehiclePurchasedOn: date(2026, 11, 23), VehicleOdometerAtPurchase: 200}
	today := date(2026, 12, 23)
	d := k.Due(600, today)
	if k.NextTier(600, today) != TierBreakIn || d.Distance() == nil || d.Distance().Used != 50 || d.Time() == nil || d.Time().Used != 8 {
		t.Errorf("break-in: %s %+v %+v, want 50%% and 8%%", k.NextTier(600, today), d.Distance(), d.Time())
	}
}

// Whole years always read as years; other times in months up to the
// "“Months” up to" setting, longer ones in years. A set time is never
// rounded: one that isn't a whole tenth of a year stays in months.
func TestFormatMonths(t *testing.T) {
	for _, tt := range []struct {
		upTo int
		want map[int]string
	}{
		{23, map[int]string{0: "0 months", 1: "1 month", 6: "6 months", 12: "1 year", 13: "13 months", 18: "18 months", 23: "23 months",
			24: "2 years", 25: "25 months", 27: "27 months", 30: "2.5 years", 36: "3 years", 42: "3.5 years", 240: "20 years"}},
		{11, map[int]string{6: "6 months", 11: "11 months", 12: "1 year", 13: "13 months", 18: "1.5 years", 24: "2 years"}},
		{12, map[int]string{12: "1 year", 18: "1.5 years"}},
		{30, map[int]string{24: "2 years", 30: "30 months", 42: "3.5 years"}},
		{36, map[int]string{30: "30 months", 36: "3 years", 42: "3.5 years"}},
		{240, map[int]string{12: "1 year", 18: "18 months", 234: "234 months", 240: "20 years"}},
	} {
		useMonths(t, tt.upTo)
		for m, want := range tt.want {
			if got := FormatMonths(m); got != want {
				t.Errorf("up to %d: FormatMonths(%d) = %q, want %q", tt.upTo, m, got, want)
			}
		}
	}
}

// A counted time reads the same way, rounded to its nearest month or, over
// the setting, a tenth of a year.
func TestFormatSpan(t *testing.T) {
	for _, tt := range []struct {
		upTo int
		want map[int]string
	}{
		{23, map[int]string{0: "0 days", 1: "1 day", 59: "59 days", 60: "2 months", 142: "5 months", 349: "11 months", 351: "1 year", 365: "1 year", 380: "1 year",
			381: "13 months", 699: "23 months", 715: "23 months", 716: "2 years", 730: "2 years", 760: "2.1 years", 1096: "3 years", 1169: "3.2 years", 3653: "10 years"}},
		{12, map[int]string{334: "11 months", 365: "1 year", 383: "1 year", 400: "1.1 years", 548: "1.5 years", 730: "2 years"}},
		{36, map[int]string{365: "1 year", 730: "2 years", 760: "25 months", 1065: "35 months", 1096: "3 years", 1169: "3.2 years"}},
	} {
		useMonths(t, tt.upTo)
		for days, want := range tt.want {
			if got := FormatSpan(days); got != want {
				t.Errorf("up to %d: FormatSpan(%d) = %q, want %q", tt.upTo, days, got, want)
			}
		}
	}
	// The decimal mark in use.
	s := DefaultSettings()
	s.NumberFormat = NumberDotComma
	Use(s)
	if got := FormatSpan(1169); got != "3,2 years" {
		t.Errorf("decimal comma: %q", got)
	}
	if got := FormatMonths(30); got != "2,5 years" {
		t.Errorf("decimal comma: %q", got)
	}
}

// useMonths makes n the "“Months” up to" setting for the test.
func useMonths(t *testing.T, n int) {
	t.Helper()
	s := DefaultSettings()
	s.MonthsUpTo = n
	Use(s)
	t.Cleanup(func() { Use(DefaultSettings()) })
}
