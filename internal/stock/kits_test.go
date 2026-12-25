package stock

import (
	"slices"
	"testing"
	"time"
)

func ptr[T any](v T) *T { return &v }

func TestKitReadiness(t *testing.T) {
	k := Kit{Lines: []KitLine{
		{ItemName: "Oil filter", Unit: UnitPiece, Need: 1, Have: 2},
		{ItemName: "Oil", Unit: UnitML, Need: 1700, Have: 525},
		{ItemName: "O-ring", Unit: UnitPiece, Need: 2, Have: 2},
	}}
	r := k.ReadinessAt(k.VehicleOdometer, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
	if r.Lines != 3 || r.ShortLines != 1 || r.Ready() {
		t.Errorf("readiness = %+v ready=%v", r, r.Ready())
	}
	if s := k.Lines[1].Short(); s != 1175 {
		t.Errorf("short = %v, want 1175", s)
	}
	if (Kit{}).ReadinessAt(0, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)).Ready() {
		t.Error("an empty kit must not be ready")
	}
}

func TestKitDue(t *testing.T) {
	today := time.Date(2026, 10, 29, 15, 0, 0, 0, time.UTC)
	last := func(daysAgo, odo int) *ServiceRef {
		return &ServiceRef{PerformedOn: today.AddDate(0, 0, -daysAgo), Odometer: odo}
	}
	tests := []struct {
		name       string
		kit        Kit
		currentOdo int
		want       DueState
	}{
		{"no interval", Kit{}, 0, DueNone},
		{"ok by distance", Kit{IntervalDistance: ptr(6000), LastService: last(10, 10000)}, 11000, DueOK},
		{"soon by distance (threshold 600)", Kit{IntervalDistance: ptr(6000), LastService: last(10, 10000)}, 15500, DueSoon},
		{"due exactly at the odometer target is not over yet", Kit{IntervalDistance: ptr(6000), LastService: last(10, 10000)}, 16000, DueSoon},
		{"overdue by distance", Kit{IntervalDistance: ptr(6000), LastService: last(10, 10000)}, 16001, DueOverdue},
		{"ok by date", Kit{IntervalMonths: ptr(12), LastService: last(100, 0)}, 0, DueOK},
		{"soon by date", Kit{IntervalMonths: ptr(12), LastService: last(350, 0)}, 0, DueSoon},
		{"overdue by date", Kit{IntervalMonths: ptr(12), LastService: last(400, 0)}, 0, DueOverdue},
		{"date overdue wins over distance ok", Kit{IntervalDistance: ptr(6000), IntervalMonths: ptr(12), LastService: last(400, 10000)}, 10100, DueOverdue},
		{"short interval is not soon right after", Kit{IntervalDistance: ptr(300), LastService: last(1, 10000)}, 10010, DueOK},
		{"monthly is not soon right after", Kit{IntervalMonths: ptr(1), LastService: last(0, 0)}, 0, DueOK},
		{"monthly is soon in its second half", Kit{IntervalMonths: ptr(1), LastService: last(20, 0)}, 0, DueSoon},
		{"new vehicle ok by distance",
			Kit{IntervalDistance: ptr(6000), VehicleOdometerAtPurchase: 0}, 1000, DueOK},
		{"new vehicle soon by distance",
			Kit{IntervalDistance: ptr(6000), VehicleOdometerAtPurchase: 0}, 5500, DueSoon},
		{"new vehicle overdue by distance",
			Kit{IntervalDistance: ptr(6000), VehicleOdometerAtPurchase: 0}, 6001, DueOverdue},
		{"new vehicle ok by date",
			Kit{IntervalMonths: ptr(12), VehiclePurchasedOn: today.AddDate(0, 0, -100)}, 0, DueOK},
		{"new vehicle soon by date",
			Kit{IntervalMonths: ptr(12), VehiclePurchasedOn: today.AddDate(0, 0, -350)}, 0, DueSoon},
		{"new vehicle overdue by date",
			Kit{IntervalMonths: ptr(12), VehiclePurchasedOn: today.AddDate(0, 0, -400)}, 0, DueOverdue},
		{"new vehicle date overdue wins over distance ok",
			Kit{IntervalDistance: ptr(6000), IntervalMonths: ptr(12), VehicleOdometerAtPurchase: 0, VehiclePurchasedOn: today.AddDate(0, 0, -400)}, 1000, DueOverdue},
		{"past service ignores vehicle purchase baseline",
			Kit{IntervalDistance: ptr(6000), VehicleOdometerAtPurchase: 0, LastService: last(10, 10000)}, 11000, DueOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.kit.Due(tt.currentOdo, today)
			if got.State != tt.want {
				t.Errorf("state = %s, want %s (due %+v)", got.State, tt.want, got)
			}
		})
	}
}

func TestDueSummary(t *testing.T) {
	d := Due{DistanceLeft: ptr(1200), DaysLeft: ptr(45), Unit: UnitKm}
	if got := d.Summary(); got != "in 1 200 km · in 45 days" {
		t.Errorf("got %q", got)
	}
	d = Due{DistanceLeft: ptr(-300), DaysLeft: ptr(-1), Unit: UnitKm}
	if got := d.Summary(); got != "300 km overdue · 1 day overdue" {
		t.Errorf("got %q", got)
	}
	if got := (Due{DaysLeft: ptr(0)}).Summary(); got != "due today" {
		t.Errorf("got %q", got)
	}
}

func TestFormatInt(t *testing.T) {
	for in, want := range map[int]string{0: "0", 999: "999", 1000: "1 000", 1234567: "1 234 567", -4500: "-4 500"} {
		if got := FormatInt(in); got != want {
			t.Errorf("FormatInt(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestAddMonthsClampsToMonthEnd(t *testing.T) {
	d := func(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }
	tests := []struct {
		from, want time.Time
		n          int
	}{
		{d(2026, 1, 31), d(2026, 2, 28), 1},
		{d(2028, 1, 31), d(2028, 2, 29), 1},
		{d(2026, 8, 31), d(2027, 2, 28), 6},
		{d(2026, 3, 15), d(2027, 3, 15), 12},
	}
	for _, tt := range tests {
		if got := addMonths(tt.from, tt.n); !got.Equal(tt.want) {
			t.Errorf("addMonths(%s, %d) = %s, want %s", tt.from.Format("2006-01-02"), tt.n, got.Format("2006-01-02"), tt.want.Format("2006-01-02"))
		}
	}
}

// TestAddMonthsAndDateOnlyAsBefore checks the arithmetic addMonths and
// DateOnly's UTC shortcut against time.Date's normalising, which they
// replaced for speed: every day from 1996 to 2036 and every n from -60 to
// 300 months, in UTC and in a zone with summer time; and DateOnly on every
// hour of those days. (A time in UTC has no monotonic reading: UTC and In
// drop it.)
func TestAddMonthsAndDateOnlyAsBefore(t *testing.T) {
	oldAddMonths := func(t time.Time, n int) time.Time {
		y, m, d := t.Date()
		first := time.Date(y, m+time.Month(n), 1, 0, 0, 0, 0, t.Location())
		last := first.AddDate(0, 1, -1).Day()
		return time.Date(first.Year(), first.Month(), min(d, last), 0, 0, 0, 0, t.Location())
	}
	oldDateOnly := func(t time.Time) time.Time {
		y, m, d := t.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	bucharest, err := time.LoadLocation("Europe/Bucharest")
	if err != nil {
		t.Fatal(err)
	}
	for _, loc := range []*time.Location{time.UTC, bucharest} {
		for day := time.Date(1996, 1, 1, 0, 0, 0, 0, loc); day.Year() < 2036; day = day.AddDate(0, 0, 1) {
			for n := -60; n <= 300; n++ {
				if got, want := addMonths(day, n), oldAddMonths(day, n); got != want {
					t.Fatalf("addMonths(%s, %d) = %s, want %s", day, n, got, want)
				}
			}
			for h := range 24 {
				at := day.Add(time.Duration(h)*time.Hour + 1234*time.Millisecond)
				if got, want := DateOnly(at), oldDateOnly(at); got != want {
					t.Fatalf("DateOnly(%s) = %s, want %s", at, got, want)
				}
			}
		}
	}
}

func TestReadinessIgnoresArchivedLines(t *testing.T) {
	tests := []struct {
		name         string
		lines        []KitLine
		lines2       int
		short, ready bool
	}{
		{"archived short line", []KitLine{{Need: 1, Have: 0, Archived: true}, {Need: 1, Have: 1}}, 1, false, true},
		{"only archived lines", []KitLine{{Need: 1, Have: 5, Archived: true}}, 0, false, false},
		{"active short line", []KitLine{{Need: 2, Have: 1}, {Need: 1, Have: 0, Archived: true}}, 1, true, false},
	}
	for _, tt := range tests {
		r := Kit{Lines: tt.lines}.ReadinessAt(0, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
		if r.Lines != tt.lines2 || (r.ShortLines > 0) != tt.short || r.Ready() != tt.ready {
			t.Errorf("%s: %+v ready=%v", tt.name, r, r.Ready())
		}
	}
}

func TestDueSummaryAtTheDueOdometer(t *testing.T) {
	for left, want := range map[int]string{-300: "300 km overdue", 0: "due now", 1200: "in 1 200 km"} {
		if got := (Due{DistanceLeft: &left, Unit: UnitKm}).Summary(); got != want {
			t.Errorf("%d left: %q, want %q", left, got, want)
		}
	}
}

// A vehicle's distance unit only labels its distances: the numbers stay
// as they are. Without one (no vehicle picked yet) the number stands alone.
func TestFormatDistanceUnit(t *testing.T) {
	for u, want := range map[DistanceUnit]string{UnitKm: "12\u202f000 km", UnitMi: "12\u202f000 mi", "": "12\u202f000"} {
		if got := FormatDistance(12000, u); got != want {
			t.Errorf("FormatDistance(12000, %q) = %q, want %q", u, got, want)
		}
	}
	d := Due{DistanceLeft: ptr(1200), DaysLeft: ptr(45), Unit: UnitMi}
	if got := d.Summary(); got != "in 1\u202f200 mi · in 45 days" {
		t.Errorf("got %q", got)
	}
	if got := (Due{DistanceLeft: ptr(-300), Unit: UnitMi}).Summary(); got != "300 mi overdue" {
		t.Errorf("got %q", got)
	}
	// A kit's due carries its vehicle's unit.
	k := Kit{IntervalDistance: ptr(10000), VehicleDistanceUnit: UnitMi}
	if got := k.Due(9000, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)).Summary(); got != "in 1\u202f000 mi" {
		t.Errorf("kit due: %q", got)
	}
}

func TestSortKitLines(t *testing.T) {
	lines := []KitLine{
		{ItemID: 1, ItemName: "Oil filter", Unit: UnitPiece, Need: 1, Have: 0},    // short 1
		{ItemID: 2, ItemName: "engine oil", Unit: UnitML, Need: 1700, Have: 500},  // short 1200
		{ItemID: 3, ItemName: "Crush washer", Unit: UnitPiece, Need: 2, Have: 10}, // covered
		{ItemID: 4, ItemName: "Old gasket", Unit: UnitPiece, Need: 3, Have: 0, Archived: true},
		{ItemID: 5, ItemName: "Oil filter", Unit: UnitPiece, Need: 1, Have: 1},      // covered, same name
		{ItemID: 6, ItemName: "Assembly grease", Unit: UnitGram, Need: 10, Have: 5}, // short 5
	}
	tests := []struct {
		key  string
		desc bool
		want []int64
	}{
		{"", false, []int64{1, 2, 3, 4, 5, 6}}, // the kit's own order
		{"bogus", true, []int64{1, 2, 3, 4, 5, 6}},
		// Names ignore case; the two oil filters go by id.
		{KitSortItem, false, []int64{6, 3, 2, 1, 5, 4}},
		{KitSortItem, true, []int64{4, 5, 1, 2, 3, 6}},
		// Pieces, volumes, weights both ways (SortKey), the amounts within
		// each following the direction; equal amounts by name.
		{KitSortNeed, true, []int64{4, 3, 1, 5, 2, 6}},
		{KitSortNeed, false, []int64{1, 5, 3, 4, 2, 6}},
		{KitSortHave, true, []int64{3, 5, 1, 4, 2, 6}},
		{KitSortHave, false, []int64{1, 4, 5, 3, 2, 6}},
		// The short lines first, by kind and amount, then the covered ones
		// (the archived one among them) by name.
		{KitSortMissing, true, []int64{1, 2, 6, 3, 5, 4}},
		{KitSortMissing, false, []int64{3, 5, 4, 1, 2, 6}},
	}
	for _, tt := range tests {
		var got []int64
		for _, l := range SortKitLines(lines, tt.key, tt.desc) {
			got = append(got, l.ItemID)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%q desc=%v: got %v, want %v", tt.key, tt.desc, got, tt.want)
		}
	}
	if lines[0].ItemID != 1 || lines[5].ItemID != 6 {
		t.Error("SortKitLines changed the kit's own lines")
	}
}

func TestHalfwayStep(t *testing.T) {
	for _, tt := range []struct {
		distance *int
		halfway  bool
		want     *int
	}{
		{ptr(8000), true, ptr(4000)},
		{ptr(15000), true, ptr(7500)},
		{ptr(8000), false, nil},
		{nil, true, nil},
	} {
		got := Kit{IntervalDistance: tt.distance, Halfway: tt.halfway}.HalfwayStep()
		if (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
			t.Errorf("HalfwayStep(%v, %v) = %v, want %v", deref(tt.distance), tt.halfway, deref(got), deref(tt.want))
		}
	}
}

func tierOf(halfway bool) KitTier {
	if halfway {
		return TierHalfway
	}
	return TierFull
}

func deref(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

// The schedule the app is meant for: an odometer kept up to date, a full
// service every 8 000 km or 12 months and one halfway (4 000 km, the same
// 12 months), counted from a logged service or the purchase. While the
// warranty runs, the full service comes every 12 months from the last full
// one, whether a half service was done in between or not; once it has
// ended, or without one, nothing forces a full one: services take turns,
// each a step and 12 months after the one before.
func TestFullAndHalfService(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	svc := func(on time.Time, odo int, halfway bool) *ServiceRef {
		return &ServiceRef{ID: 1, PerformedOn: on, Odometer: odo, Tier: tierOf(halfway)}
	}
	firstFull := svc(d(2025, 1, 1), 0, false)
	// kit is the bike bought new on 1 Jan 2024 and fully serviced on
	// 1 Jan 2025 at 0 km; then the services in history, the last full one
	// last among the full ones.
	kit := func(warrantyOn time.Time, history ...*ServiceRef) Kit {
		k := Kit{VehicleWarrantyEndsOn: &warrantyOn, IntervalDistance: ptr(8000), IntervalMonths: ptr(12), Halfway: true,
			VehiclePurchasedOn: d(2024, 1, 1), VehicleOdometerAtPurchase: 0}
		for _, s := range append([]*ServiceRef{firstFull}, history...) {
			k.LastService = s
			if s.Halfway() {
				k.HalfwaySinceFull = true
			} else {
				k.LastFullService, k.HalfwaySinceFull = s, false
			}
		}
		return k
	}
	runs, ended := d(2030, 1, 1), d(2024, 12, 31)
	half := svc(d(2025, 8, 1), 4000, true)
	overdueHalf := svc(d(2025, 9, 1), 5000, true)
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
		{"warranty, after a full: the half one at 4 000 km", kit(runs), 3000, d(2025, 3, 1), "halfway", DueOK, 4000, "2026-01-01"},
		{"warranty, low use, no half done: the full one at the year", kit(runs), 3000, d(2025, 12, 10), "full", DueSoon, 8000, "2026-01-01"},
		{"warranty, after a half: the full one at 8 000 km or its year", kit(runs, half), 6000, d(2025, 9, 1), "full", DueOK, 8000, "2026-01-01"},
		{"warranty, an overdue half doesn't push the full one back", kit(runs, overdueHalf), 6000, d(2025, 12, 10), "full", DueSoon, 8000, "2026-01-01"},
		{"warranty, after the next full: the half one counts from it", kit(runs, half, svc(d(2025, 12, 20), 7900, false)), 8500, d(2026, 2, 1), "halfway", DueOK, 11900, "2026-12-20"},
		{"no warranty, low use: the half one at the year, no full one forced", kit(ended), 3000, d(2025, 12, 10), "halfway", DueSoon, 4000, "2026-01-01"},
		{"no warranty, after a half: the full one a half step later", kit(ended, half), 6000, d(2025, 12, 10), "full", DueOK, 8000, "2026-08-01"},
		{"no warranty, low use, a half at the year: the full one a year later", kit(ended, svc(d(2026, 1, 1), 3000, true)), 4500, d(2026, 6, 1), "full", DueOK, 7000, "2027-01-01"},
		{"warranty ended after the half: the full one no longer by the warranty's year", kit(d(2025, 11, 30), overdueHalf), 6000, d(2025, 12, 10), "full", DueOK, 9000, "2026-09-01"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkNext(t, tt.k, tt.odo, tt.today, tt.wantNext, tt.wantState, &tt.wantOdo, tt.wantDate)
		})
	}
	// While it isn't its turn, the full one's due counts the two steps from
	// the last full service: 8 000 km, 24 months.
	if f := kit(ended).FullDue(3000, d(2025, 3, 1)); f.DueOdometer == nil || *f.DueOdometer != 8000 || f.DueDate == nil || !f.DueDate.Equal(d(2027, 1, 1)) {
		t.Errorf("no warranty, full due two steps on = %v / %v, want 8 000 km / 2027-01-01", deref(f.DueOdometer), f.DueDate)
	}
}

// dueBefore compares two reminders by distance and by date: one comes
// first when it is earlier in either, or has a deadline in one the other
// has none in; a tie in one goes by the other, a tie in all to b.
func TestDueBefore(t *testing.T) {
	day := func(m time.Month) *time.Time { t := time.Date(2026, m, 1, 0, 0, 0, 0, time.UTC); return &t }
	due := func(odo *int, date *time.Time) Due { return Due{DueOdometer: odo, DueDate: date} }
	for _, tt := range []struct {
		name string
		a, b Due
		want bool
	}{
		{"sooner by distance", due(ptr(5000), day(9)), due(ptr(8000), day(9)), true},
		{"later by distance, sooner by date", due(ptr(9000), day(3)), due(ptr(8000), day(9)), true},
		{"a tie by distance goes by the date", due(ptr(8000), day(3)), due(ptr(8000), day(9)), true},
		{"a tie in all goes to b", due(ptr(8000), day(9)), due(ptr(8000), day(9)), false},
		{"later in both", due(ptr(9000), day(10)), due(ptr(8000), day(9)), false},
		{"b has no date", due(ptr(9000), day(10)), due(ptr(8000), nil), true},
		{"b has no distance", due(ptr(9000), day(10)), due(nil, day(9)), true},
		{"a has neither", due(nil, nil), due(ptr(8000), day(9)), false},
	} {
		if got := dueBefore(tt.a, tt.b); got != tt.want {
			t.Errorf("%s: dueBefore = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// A new bike's break-in (1 000 km, "at or before" in its manual) is reminded
// until something is logged with the kit, takes the full parts, and the full
// schedule doesn't count from it: under warranty the first full service is
// still 8 000 km or 12 months from the purchase, not from the break-in.
func TestBreakIn(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	bought := d(2025, 4, 8)
	kit := func() Kit {
		return Kit{VehicleWarrantyEndsOn: ptr(d(2028, 4, 7)), IntervalDistance: ptr(8000), IntervalMonths: ptr(12), Halfway: true, BreakInAt: ptr(1000),
			VehiclePurchasedOn: bought, VehicleOdometerAtPurchase: 0,
			Lines: []KitLine{{ItemID: 1, Need: 1, Have: 1}}, HalfwayLines: []KitLine{{ItemID: 2, Need: 1, Have: 0}}}
	}
	k := kit()
	if !k.NextIsBreakIn(300, d(2025, 4, 20)) || k.NextIsHalfway(300, d(2025, 4, 20)) {
		t.Fatal("a new kit with a break-in reading: want the break-in next")
	}
	// Due at Break-in at or the kit's year, whichever comes first.
	checkNext(t, k, 300, d(2025, 4, 20), "full", DueOK, ptr(1000), "2026-04-08")
	checkNext(t, k, 600, d(2025, 4, 25), "full", DueSoon, ptr(1000), "2026-04-08")
	checkNext(t, k, 1100, d(2025, 5, 5), "full", DueOverdue, ptr(1000), "2026-04-08")
	if r := k.ReadinessAt(300, d(2025, 4, 20)); !r.Ready() {
		t.Errorf("the break-in takes the full parts, which are in stock: %+v", r)
	}
	// Logged (at 960 km): no schedule counts from it. The half one next,
	// from the purchase (4 000 km, a year on); the full one at 8 000 km or
	// 4 Apr 2026, not 8 960.
	breakIn := &ServiceRef{ID: 1, PerformedOn: d(2025, 5, 2), Odometer: 960, Tier: TierBreakIn}
	k.LastService, k.FirstServiceID = breakIn, breakIn.ID
	if k.NextIsBreakIn(2000, d(2025, 6, 1)) {
		t.Error("after the break-in: want it no longer next")
	}
	checkNext(t, k, 2000, d(2025, 6, 1), "halfway", DueOK, ptr(4000), "2026-04-08")
	// Without a warranty, the same: they take turns from the purchase.
	noWarranty := k
	noWarranty.VehicleWarrantyEndsOn = nil
	checkNext(t, noWarranty, 2000, d(2025, 6, 1), "halfway", DueOK, ptr(4000), "2026-04-08")
	if f := noWarranty.FullDue(2000, d(2025, 6, 1)); f.DueOdometer == nil || *f.DueOdometer != 8000 {
		t.Errorf("no warranty, full due after the break-in = %v, want 8 000 km", deref(f.DueOdometer))
	}
	if f := k.FullDue(2000, d(2025, 6, 1)); f.DueOdometer == nil || *f.DueOdometer != 8000 || f.DueDate == nil || !f.DueDate.Equal(d(2026, 4, 8)) {
		t.Errorf("full due after the break-in = %v / %v, want 8 000 km / 2026-04-08", deref(f.DueOdometer), f.DueDate)
	}
	// Without a halfway service, the same: the full one from the purchase.
	k.Halfway, k.HalfwayLines = false, nil
	checkNext(t, k, 2000, d(2025, 6, 1), "full", DueOK, ptr(8000), "2026-04-08")
	// And without a warranty too: the schedule runs from the purchase.
	k.VehicleWarrantyEndsOn = nil
	checkNext(t, k, 2000, d(2025, 6, 1), "full", DueOK, ptr(8000), "2026-04-08")

	// A vehicle bought used, past the break-in reading: no break-in.
	used := kit()
	used.VehicleOdometerAtPurchase = 2350
	if used.NextIsBreakIn(2500, d(2025, 6, 1)) {
		t.Error("bought at 2 350 km: want no break-in")
	}
	// A kit added long after: the vehicle is past its first full distance.
	overdue := kit()
	overdue.VehicleOdometer = 8000
	if overdue.NextIsBreakIn(overdue.VehicleOdometer, d(2025, 6, 1)) {
		t.Error("at 8 000 km, a kit's first full distance: want no break-in")
	}
	// Past Break-in at and its 10% grace, a break-in can't be logged at
	// the reading: the full service is next, overdue since 1 000 km.
	overdue.VehicleOdometer = 1100
	if !overdue.NextIsBreakIn(overdue.VehicleOdometer, d(2025, 6, 1)) {
		t.Error("at 1 100 km, the grace: want the break-in still next (overdue)")
	}
	for _, odo := range []int{1101, 7999} {
		overdue.VehicleOdometer = odo
		if overdue.NextIsBreakIn(odo, d(2025, 6, 1)) || overdue.NextIsHalfway(odo, d(2025, 6, 1)) {
			t.Errorf("at %d km: want the break-in missed and the full service next", odo)
		}
		checkNext(t, overdue, odo, d(2025, 6, 1), "full", DueOverdue, ptr(1000), "2026-04-08")
	}
	// A light rider: the year comes before Break-in at. The break-in stays
	// next, due by the year too, so its date doesn't pass unseen.
	slow := kit()
	if !slow.NextIsBreakIn(700, d(2026, 1, 3)) || slow.NextIsHalfway(700, d(2026, 1, 3)) {
		t.Error("700 km, 91 days before the year: want the break-in still")
	}
	checkNext(t, slow, 700, d(2026, 1, 3), "full", DueSoon, ptr(1000), "2026-04-08")
	// Archived: none either.
	archived := kit()
	archived.ArchivedAt = ptr(d(2025, 5, 1))
	if archived.NextIsBreakIn(300, d(2025, 5, 1)) || archived.Due(300, d(2025, 5, 1)).State != DueNone {
		t.Error("archived kit: want no break-in")
	}
}

// checkNext checks which schedule the kit offers next and when it is due.
// While the break-in is waited for, the full service counts the kit's own
// interval from the purchase, with a warranty or without: the first
// service is the break-in (or, past its grace, the Full), never a
// halfway service, so nothing takes turns yet. The break-in itself is due by
// the kit's year too, and stays next, also once the warranty is lost.
func TestBreakInWaitOwnInterval(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	kit := func() Kit {
		return Kit{IntervalDistance: ptr(10000), IntervalMonths: ptr(12), Halfway: true, BreakInAt: ptr(1000),
			VehiclePurchasedOn: d(2025, 1, 1)}
	}
	// No warranty: the full service at 10 000 km or 1 Jan 2026 (not 2027).
	k := kit()
	if f := k.FullDue(450, d(2025, 10, 7)); f.DueDate == nil || !f.DueDate.Equal(d(2026, 1, 1)) || *f.DueOdometer != 10000 {
		t.Errorf("full due = %v / %v, want 10 000 km / 2026-01-01", deref(f.DueOdometer), f.DueDate)
	}
	// The break-in next all along, due by 1 000 km or the year.
	checkNext(t, k, 450, d(2025, 10, 7), "full", DueOK, ptr(1000), "2026-01-01")
	checkNext(t, k, 610, d(2026, 1, 2), "full", DueOverdue, ptr(1000), "2026-01-01")
	if !k.NextIsBreakIn(610, d(2026, 1, 2)) {
		t.Error("610 km, past the year: want the break-in, overdue")
	}
	// Ticked, under warranty, nothing done a month past the year: lost. The
	// break-in stays next, overdue, through its grace (10% of its time, at
	// most 30 days: to 31 Jan 2026, by date; to 1 100 km by reading); past
	// either, it was missed, and the full service is due in its place.
	lost := kit()
	lost.VehicleWarrantyEndsOn = ptr(d(2029, 12, 31))
	lost.VehicleWarrantyKits = []WarrantyKit{{KitID: 1, Name: "Oil", IntervalDistance: lost.IntervalDistance, IntervalMonths: lost.IntervalMonths, BreakInAt: lost.BreakInAt}}
	if got := lost.Warranty(651, d(2026, 2, 1)).State; got != WarrantyLost {
		t.Fatalf("state = %s, want lost", got)
	}
	for _, at := range []struct {
		odo     int
		day     time.Time
		breakIn bool
	}{{651, d(2026, 1, 31), true}, {651, d(2026, 2, 1), false}, {1100, d(2025, 12, 1), true}, {1101, d(2025, 12, 1), false}} {
		if got := lost.NextIsBreakIn(at.odo, at.day); got != at.breakIn {
			t.Errorf("%d km on %s: break-in %v, want %v", at.odo, at.day.Format(time.DateOnly), got, at.breakIn)
		}
		if got := lost.BreakInMissed(at.odo, at.day); got == at.breakIn {
			t.Errorf("%d km on %s: missed %v, want %v", at.odo, at.day.Format(time.DateOnly), got, !at.breakIn)
		}
	}
	checkNext(t, lost, 651, d(2026, 2, 1), "full", DueOverdue, ptr(1000), "2026-01-01")
	checkNext(t, lost, 1101, d(2026, 11, 2), "full", DueOverdue, ptr(1000), "2026-01-01")
	// The very light rider's break-in on the year's date, at 600: it is the
	// yearly service too, so the time counts from it (the distance from the
	// purchase): the halfway service at 5 000 km or a year on, the Full
	// two steps on (no warranty).
	breakIn := &ServiceRef{ID: 1, PerformedOn: d(2026, 1, 1), Odometer: 600, Tier: TierBreakIn}
	k.LastService, k.BreakIn, k.FirstServiceID = breakIn, breakIn, 1
	checkNext(t, k, 700, d(2026, 3, 1), "halfway", DueOK, ptr(5000), "2027-01-01")
	if f := k.FullDue(700, d(2026, 3, 1)); f.DueDate == nil || !f.DueDate.Equal(d(2028, 1, 1)) || *f.DueOdometer != 10000 {
		t.Errorf("full due = %v / %v, want 10 000 km / 2028-01-01", deref(f.DueOdometer), f.DueDate)
	}
}

// The break-in window: the kit's first service by Break-in at + 10% is its
// break-in (the store refuses a Full there). A break-in done once the first
// Full's time is close (its last quarter) is that Full too: the time counts
// from it, the distance still from the purchase (a break-in at 1 000 km
// never moves the Full past 10 000). A normal rider's, in the first months,
// restarts nothing.
func TestBreakInWindow(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	bought := d(2025, 1, 1)
	for _, tt := range []struct {
		on   time.Time
		want bool
	}{{d(2025, 2, 13), false}, {d(2025, 10, 1), false}, {d(2025, 10, 7), true}, {d(2026, 1, 1), true}, {d(2026, 3, 1), true}} {
		if got := BreakInIsFull(ServiceRef{PerformedOn: tt.on}, Start{Registered: bought, Purchased: bought}, ptr(12)); got != tt.want {
			t.Errorf("break-in on %s: is full = %v, want %v", tt.on.Format(time.DateOnly), got, tt.want)
		}
	}
	if BreakInIsFull(ServiceRef{PerformedOn: d(2026, 3, 1)}, Start{Registered: bought, Purchased: bought}, nil) {
		t.Error("a kit without months: want never")
	}
	// Whatever Due soon is set to: a reminder's setting never moves the next
	// Full or brings a lost warranty back.
	for _, days := range []int{0, 30, 150, 365} {
		useSettings(t, func(s *Settings) { s.DueSoonDays = days })
		s := ServiceRef{ID: 1, PerformedOn: d(2025, 8, 15), Odometer: 900, Tier: TierBreakIn}
		k := bookKit(Kit{ID: 1, Name: "Oil Service", IntervalDistance: ptr(10000), IntervalMonths: ptr(12), BreakInAt: ptr(1000),
			WarrantyRequired: true, VehiclePurchasedOn: bought, VehicleWarrantyEndsOn: ptr(d(2027, 1, 1))}, true, s)
		if f := k.FullDue(5000, d(2026, 3, 1)); f.State != DueOverdue || f.DueDate == nil || !f.DueDate.Equal(d(2026, 1, 1)) {
			t.Errorf("Due soon %d days: the Full is %s, due %v, want overdue since 2026-01-01", days, f.State, f.DueDate)
		}
		if got := k.Warranty(5000, d(2026, 3, 1)).State; got != WarrantyLost {
			t.Errorf("Due soon %d days: the warranty is %s, want lost", days, got)
		}
	}
	useSettings(t, func(*Settings) {})
	kit := func() Kit {
		k := Kit{IntervalDistance: ptr(10000), IntervalMonths: ptr(12), Halfway: true, BreakInAt: ptr(1000),
			VehiclePurchasedOn: bought, VehicleDistanceUnit: UnitKm, VehicleWarrantyEndsOn: ptr(d(2029, 12, 31)), WarrantyRequired: true}
		k.VehicleWarrantyKits = []WarrantyKit{{KitID: 1, Name: "Oil", IntervalDistance: k.IntervalDistance, IntervalMonths: k.IntervalMonths, BreakInAt: k.BreakInAt}}
		return k
	}
	logged := func(k Kit, br ServiceRef) Kit {
		k.LastService, k.BreakIn, k.FirstServiceID = &br, &br, br.ID
		k.VehicleWarrantyKits[0].Services = []ServiceRef{br}
		return k
	}
	// A light rider (100 km a month): the break-in next at 900 km on 7 Oct,
	// in 100 km or 86 days.
	light := kit()
	if !light.NextIsBreakIn(900, d(2025, 10, 7)) {
		t.Error("900 km on 7 Oct: want the break-in")
	}
	if due := light.Due(900, d(2025, 10, 7)); due.Summary() != "in 100 km · in 3 months" {
		t.Errorf("summary = %q", due.Summary())
	}
	// Logged at 1 000 on 2 Nov: also the first Full. Next the halfway service
	// service at 5 000 km or 2 Nov 2026, the Full at 10 000 or 2 Nov 2026;
	// the warranty counts from it too (not lost on 1 Feb 2026).
	light = logged(light, ServiceRef{ID: 1, PerformedOn: d(2025, 11, 2), Odometer: 1000, Tier: TierBreakIn})
	checkNext(t, light, 1200, d(2025, 12, 2), "halfway", DueOK, ptr(5000), "2026-11-02")
	if f := light.FullDue(1200, d(2025, 12, 2)); *f.DueOdometer != 10000 || !f.DueDate.Equal(d(2026, 11, 2)) {
		t.Errorf("full due = %v / %v, want 10 000 km / 2026-11-02", deref(f.DueOdometer), f.DueDate)
	}
	if got := light.Warranty(2000, d(2026, 6, 1)).State; got != WarrantyActive {
		t.Errorf("light rider, 1 Jun 2026: %s, want active", got)
	}
	if w := light.Warranty(2300, d(2026, 12, 3)); w.State != WarrantyLost || firstMiss(w).DueDate == nil || !firstMiss(w).DueDate.Equal(d(2026, 11, 2)) {
		t.Errorf("light rider, no Full a month past 2 Nov 2026: %+v, want lost by that Full", w)
	}
	// A normal rider's break-in on 13 Feb, at 1 000: nothing restarts.
	normal := logged(kit(), ServiceRef{ID: 1, PerformedOn: d(2025, 2, 13), Odometer: 1000, Tier: TierBreakIn})
	checkNext(t, normal, 2000, d(2025, 3, 1), "halfway", DueOK, ptr(5000), "2026-01-01")
	if f := normal.FullDue(2000, d(2025, 3, 1)); *f.DueOdometer != 10000 || !f.DueDate.Equal(d(2026, 1, 1)) {
		t.Errorf("full due = %v / %v, want 10 000 km / 2026-01-01", deref(f.DueOdometer), f.DueDate)
	}
	if got := normal.Warranty(8000, d(2026, 2, 1)).State; got != WarrantyLost {
		t.Errorf("normal rider, no Full a month past 1 Jan 2026: %s, want lost", got)
	}
}

func checkNext(t *testing.T, k Kit, odo int, today time.Time, wantNext string, wantState DueState, wantOdo *int, wantDate string) {
	t.Helper()
	next := "full"
	if k.NextIsHalfway(odo, today) {
		next = "halfway"
	}
	due := k.Due(odo, today)
	date := ""
	if due.DueDate != nil {
		date = due.DueDate.Format(time.DateOnly)
	}
	odoOK := (due.DueOdometer == nil) == (wantOdo == nil) && (wantOdo == nil || *due.DueOdometer == *wantOdo)
	if next != wantNext || due.State != wantState || !odoOK || date != wantDate {
		t.Errorf("next %s, due %s at %v by %q; want next %s, %s at %v by %q", next, due.State, deref(due.DueOdometer), date, wantNext, wantState, deref(wantOdo), wantDate)
	}
}

func TestKitLineListed(t *testing.T) {
	listed := map[int64]float64{1: 2, 2: 1.5, 3: 5}
	tests := []struct {
		name string
		line KitLine
		want bool
	}{
		{"listed more", KitLine{ItemID: 3, Need: 2, Have: 0}, true},
		{"listed exactly", KitLine{ItemID: 1, Need: 3.5, Have: 1.5}, true},
		{"listed less", KitLine{ItemID: 2, Need: 3.5, Have: 1.5}, false},
		{"not on the list", KitLine{ItemID: 4, Need: 1, Have: 0}, false},
		{"misses nothing", KitLine{ItemID: 3, Need: 1, Have: 1}, false},
		{"archived", KitLine{ItemID: 3, Need: 2, Have: 0, Archived: true}, false},
	}
	lines := make([]KitLine, len(tests))
	for i, tt := range tests {
		if got := tt.line.Listed(listed); got != tt.want {
			t.Errorf("%s: Listed = %v, want %v", tt.name, got, tt.want)
		}
		lines[i] = tt.line
	}
	// Listed less and not on the list are left to add.
	if n := ToList(lines, listed); n != 2 {
		t.Errorf("ToList = %d, want 2", n)
	}
	if n := ToList(lines, nil); n != 4 {
		t.Errorf("ToList with nothing listed = %d, want 4", n)
	}
}

// The full service takes over from the halfway one in the last quarter
// of the kit's interval (2 500 km or about 3 months on 10 000 km / 12
// months), with a warranty or without: a light rider sees the full service
// three months ahead, and a skipped halfway service doesn't stay next
// until the full one is overdue.
func TestFullTakesOver(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	kit := func(warranty bool, last *ServiceRef) Kit {
		k := Kit{IntervalDistance: ptr(10000), IntervalMonths: ptr(12), Halfway: true,
			VehiclePurchasedOn: d(2025, 1, 1), VehicleOdometerAtPurchase: 0}
		if warranty {
			k.VehicleWarrantyEndsOn = ptr(d(2030, 12, 31))
		}
		if last != nil {
			k.LastService, k.LastFullService = last, last
		}
		return k
	}
	fullAt := func(on time.Time, odo int) *ServiceRef {
		return &ServiceRef{ID: 1, PerformedOn: on, Odometer: odo, Tier: TierFull}
	}
	light := fullAt(d(2026, 1, 1), 3600)   // W11, W12
	normal := fullAt(d(2025, 9, 1), 10000) // W1, W7, W8, N6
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
		{"W11 light rider, 92 days before the year: still the halfway service", kit(true, light), 6600, d(2026, 10, 1), "halfway", DueOK, 8600, "2027-01-01"},
		{"W11 light rider, 91 days before the year: the full one", kit(true, light), 6600, d(2026, 10, 2), "full", DueOK, 13600, "2027-01-01"},
		{"W12 light rider, 25 days before", kit(true, light), 7100, d(2026, 12, 7), "full", DueSoon, 13600, "2027-01-01"},
		{"W1 normal rider: the halfway service at 15 000", kit(true, normal), 12000, d(2025, 10, 1), "halfway", DueOK, 15000, "2026-09-01"},
		{"W8 halfway overdue, full 4 000 away: still the halfway service", kit(true, normal), 16000, d(2026, 1, 1), "halfway", DueOverdue, 15000, "2026-09-01"},
		{"halfway skipped, 2 501 before the full: the halfway service", kit(true, normal), 17499, d(2026, 2, 1), "halfway", DueOverdue, 15000, "2026-09-01"},
		{"halfway skipped, 2 500 before the full: the full one", kit(true, normal), 17500, d(2026, 2, 1), "full", DueOK, 20000, "2026-09-01"},
		{"N6 no warranty, halfway skipped, at 19 200: the full one", kit(false, normal), 19200, d(2026, 4, 1), "full", DueSoon, 20000, "2027-09-01"},
		{"N6 no warranty, at 17 000: still the halfway service", kit(false, normal), 17000, d(2026, 4, 1), "halfway", DueOverdue, 15000, "2026-09-01"},
		{"B11 no warranty, nothing logged, at 10 500: the full one", kit(false, nil), 10500, d(2025, 10, 1), "full", DueOverdue, 10000, "2027-01-01"},
		{"N9 no warranty, light rider: the halfway service at the year", kit(false, light), 6600, d(2026, 11, 1), "halfway", DueOK, 8600, "2027-01-01"},
		{"no warranty, light rider, halfway skipped: still it 93 days before the Full's 24 months", kit(false, light), 9000, d(2027, 9, 30), "halfway", DueOverdue, 8600, "2027-01-01"},
		{"no warranty, light rider: the Full in the last quarter of a year before its 24 months", kit(false, light), 9000, d(2027, 10, 5), "full", DueOK, 13600, "2028-01-01"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkNext(t, tt.k, tt.odo, tt.today, tt.wantNext, tt.wantState, &tt.wantOdo, tt.wantDate)
		})
	}
}

// A kit with a time only (Coolant every 48 months) has its halfway service
// service halfway through the time: at 24 months, then the Full, taking
// turns. With a distance, the halfway service is halfway through the
// distance at the full time, as before.
func TestHalfwayByTime(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	in := KitInput{VehicleID: 1, Name: "Coolant", IntervalMonths: ptr(48), Halfway: true}
	if errs := in.Validate(); errs.Any() {
		t.Fatalf("48 months, halfway: %v", errs)
	}
	for _, tt := range []struct {
		in         KitInput
		field, msg string
	}{
		{KitInput{VehicleID: 1, Name: "Coolant", IntervalMonths: ptr(9), Halfway: true}, "interval_months",
			"Enter an even number of months: Halfway divides the time in two"},
		{KitInput{VehicleID: 1, Name: "Coolant", Halfway: true}, "interval_distance",
			"Enter a distance or time: Halfway divides it in two"},
	} {
		if got := tt.in.Validate()[tt.field]; got != tt.msg {
			t.Errorf("%+v: %s = %q, want %q", tt.in, tt.field, got, tt.msg)
		}
	}

	coolant := func(warranty bool) Kit {
		k := Kit{IntervalMonths: ptr(48), Halfway: true, VehiclePurchasedOn: d(2025, 1, 1)}
		if warranty {
			k.VehicleWarrantyEndsOn = ptr(d(2034, 12, 31))
		}
		return k
	}
	if m := coolant(false).HalfwayMonths(); m == nil || *m != 24 {
		t.Errorf("HalfwayMonths = %v, want 24", deref(m))
	}
	// Nothing logged: the halfway service at 24 months, with a
	// warranty or without.
	for _, w := range []bool{false, true} {
		checkNext(t, coolant(w), 0, d(2025, 6, 1), "halfway", DueOK, nil, "2027-01-01")
	}
	// Done overdue (1 Jul 2027): under warranty the Full keeps its 48 months
	// from the purchase; without, it is a step (24 months) after it.
	halfway := ServiceRef{ID: 1, PerformedOn: d(2027, 7, 1), Tier: TierHalfway}
	for _, tt := range []struct {
		warranty bool
		want     string
	}{{true, "2029-01-01"}, {false, "2029-07-01"}} {
		k := coolant(tt.warranty)
		k.LastService, k.HalfwaySinceFull, k.FirstServiceID = &halfway, true, 1
		checkNext(t, k, 0, d(2027, 8, 1), "full", DueOK, nil, tt.want)
	}
	// Skipped under warranty: overdue, until the Full's last quarter (its
	// last 12 months), when the Full takes over.
	w := coolant(true)
	checkNext(t, w, 0, d(2027, 6, 1), "halfway", DueOverdue, nil, "2027-01-01")
	checkNext(t, w, 0, d(2028, 1, 2), "full", DueOK, nil, "2029-01-01")
	// After a Full without a warranty: the halfway service 24 months
	// on, the Full 48.
	full := ServiceRef{ID: 2, PerformedOn: d(2029, 1, 1), Tier: TierFull}
	n := coolant(false)
	n.LastService, n.LastFullService, n.FirstServiceID = &full, &full, 2
	checkNext(t, n, 0, d(2029, 3, 1), "halfway", DueOK, nil, "2031-01-01")
	if f := n.FullDue(0, d(2029, 3, 1)); f.DueDate == nil || !f.DueDate.Equal(d(2033, 1, 1)) {
		t.Errorf("full due = %v, want 2033-01-01", f.DueDate)
	}
	// With a distance, halfway is by distance, at the full time.
	km := coolant(false)
	km.IntervalDistance = ptr(10000)
	if m := km.HalfwayMonths(); m == nil || *m != 48 {
		t.Errorf("with a distance: HalfwayMonths = %v, want 48", deref(m))
	}
	checkNext(t, km, 0, d(2025, 6, 1), "halfway", DueOK, ptr(5000), "2029-01-01")
	// Ticked: only the Fulls count. The halfway service overdue or not
	// done never loses the warranty; a Full 31 days past its 48 months does.
	wk := WarrantyKit{KitID: 1, Name: "Coolant", IntervalMonths: ptr(48)}
	v := Vehicle{PurchasedOn: d(2025, 1, 1), WarrantyEndsOn: ptr(d(2034, 12, 31)), WarrantyKits: []WarrantyKit{wk}}
	if got := v.Warranty(d(2028, 6, 1)).State; got != WarrantyActive {
		t.Errorf("halfway never done: %s, want active", got)
	}
	if got := v.Warranty(d(2029, 2, 1)).State; got != WarrantyLost {
		t.Errorf("no Full 31 days past 48 months: %s, want lost", got)
	}
}

// Before the first service with a kit, its schedule counts from the
// manual's milestones (Start): from 0 and the day the vehicle was first
// registered, the next one after the purchase. A vehicle bought new (first
// registered when bought, at 0) counts as before.
func TestScheduleStart(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	bought := d(2025, 1, 1)
	for _, tt := range []struct {
		name       string
		dist, mo   *int
		halfway    bool
		breakIn    *int
		boughtAt   int
		registered *time.Time
		today      time.Time
		odo        int
		next       string // break-in, halfway or full
		state      DueState
		dueOdo     *int
		dueDate    string
	}{
		{"new: as before", ptr(10000), ptr(12), true, nil, 0, nil, d(2025, 2, 1), 600, "halfway", DueOK, ptr(5000), "2026-01-01"},
		{"new, first registered when bought: the same", ptr(10000), ptr(12), true, nil, 0, ptr(bought), d(2025, 2, 1), 600, "halfway", DueOK, ptr(5000), "2026-01-01"},
		{"Lark's Valve Check: 15 000, not 17 350", ptr(15000), nil, false, nil, 2350, ptr(d(2021, 11, 18)), d(2025, 2, 1), 2500, "full", DueOK, ptr(15000), ""},
		{"bought at 20 000: the next at 30 000", ptr(15000), nil, false, nil, 20000, ptr(d(2021, 11, 18)), d(2025, 2, 1), 20100, "full", DueOK, ptr(30000), ""},
		{"bought exactly at a milestone: the next one", ptr(15000), nil, false, nil, 15000, nil, d(2025, 2, 1), 15100, "full", DueOK, ptr(30000), ""},
		{"used, halfway: the halfway service at 4 000 and the registration's anniversary", ptr(8000), ptr(12), true, nil, 2350, ptr(d(2021, 11, 18)), d(2025, 2, 1), 2500, "halfway", DueOK, ptr(4000), "2025-11-18"},
		{"halfway, bought past the halfway service milestone: the Full at 8 000", ptr(8000), nil, true, nil, 5000, nil, d(2025, 2, 1), 5100, "full", DueOK, ptr(8000), ""},
		{"time only, halfway: the next of either is the 4-year Full", nil, ptr(48), true, nil, 2350, ptr(d(2021, 11, 18)), d(2025, 2, 1), 2500, "full", DueOK, nil, "2025-11-18"},
		{"registered on the 31st: the anniversary is a month after the purchase", nil, ptr(12), false, nil, 2350, ptr(d(2024, 1, 31)), bought, 2350, "full", DueSoon, nil, "2025-01-31"},
		{"month ends don't drift: 31 May + 12 months, though + 6 is 30 Nov", nil, ptr(6), false, nil, 2350, ptr(d(2024, 5, 31)), d(2025, 2, 1), 2500, "full", DueOK, nil, "2025-05-31"},
		{"demo registered 4 months before: the break-in by the registration's year", ptr(10000), ptr(12), true, ptr(1000), 350, ptr(d(2024, 9, 1)), d(2025, 2, 1), 500, "break-in", DueOK, ptr(1000), "2025-09-01"},
		{"bought at 600: the break-in soon within half of the 400 km left", ptr(10000), ptr(12), true, ptr(1000), 600, nil, d(2025, 2, 1), 790, "break-in", DueOK, ptr(1000), "2026-01-01"},
		{"bought at 600: soon from 800", ptr(10000), ptr(12), true, ptr(1000), 600, nil, d(2025, 2, 1), 800, "break-in", DueSoon, ptr(1000), "2026-01-01"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			k := Kit{IntervalDistance: tt.dist, IntervalMonths: tt.mo, Halfway: tt.halfway, BreakInAt: tt.breakIn,
				VehiclePurchasedOn: bought, VehicleOdometerAtPurchase: tt.boughtAt, VehicleFirstRegisteredOn: tt.registered,
				VehicleWarrantyEndsOn: ptr(d(2029, 12, 31))}
			next := "full"
			switch {
			case k.NextIsBreakIn(tt.odo, tt.today):
				next = "break-in"
			case k.NextIsHalfway(tt.odo, tt.today):
				next = "halfway"
			}
			due := k.Due(tt.odo, tt.today)
			date := ""
			if due.DueDate != nil {
				date = due.DueDate.Format(time.DateOnly)
			}
			odoOK := (due.DueOdometer == nil) == (tt.dueOdo == nil) && (tt.dueOdo == nil || *due.DueOdometer == *tt.dueOdo)
			if next != tt.next || due.State != tt.state || !odoOK || date != tt.dueDate {
				t.Errorf("next %s, %s at %v by %q; want %s, %s at %v by %q", next, due.State, deref(due.DueOdometer), date,
					tt.next, tt.state, deref(tt.dueOdo), tt.dueDate)
			}
		})
	}

	// The demo's break-in done early restarts nothing: the halfway service and
	// the Full keep the registration's year.
	k := Kit{IntervalDistance: ptr(10000), IntervalMonths: ptr(12), Halfway: true, BreakInAt: ptr(1000),
		VehiclePurchasedOn: bought, VehicleOdometerAtPurchase: 350, VehicleFirstRegisteredOn: ptr(d(2024, 9, 1)),
		VehicleWarrantyEndsOn: ptr(d(2029, 12, 31))}
	br := &ServiceRef{ID: 1, PerformedOn: d(2025, 3, 1), Odometer: 1000, Tier: TierBreakIn}
	k.LastService, k.BreakIn, k.FirstServiceID = br, br, 1
	checkNext(t, k, 1200, d(2025, 3, 10), "halfway", DueOK, ptr(5000), "2025-09-01")
	if f := k.FullDue(1200, d(2025, 3, 10)); deref(f.DueOdometer) != 10000 || f.DueDate.Format(time.DateOnly) != "2025-09-01" {
		t.Errorf("Full due %v / %v, want 10 000 km / 2025-09-01", deref(f.DueOdometer), f.DueDate)
	}
}

// SortKey puts US and metric amounts of one kind in one order: 64 fl oz
// (1 893 ml) between 1.5 L and 2 L, 1 lb (454 g) between 400 g and 500 g.
func TestSortKey(t *testing.T) {
	lines := []KitLine{
		{ItemID: 1, ItemName: "Coolant", Unit: UnitML, Need: 2000},
		{ItemID: 2, ItemName: "Motor oil", Unit: UnitFlOz, Need: 64},
		{ItemID: 3, ItemName: "Fork oil", Unit: UnitML, Need: 1500},
		{ItemID: 4, ItemName: "Grease", Unit: UnitOz, Need: 16},
		{ItemID: 5, ItemName: "Paste", Unit: UnitGram, Need: 500},
		{ItemID: 6, ItemName: "Wax", Unit: UnitGram, Need: 400},
		{ItemID: 7, ItemName: "Pads", Unit: UnitPiece, Need: 2},
	}
	var got []int64
	for _, l := range SortKitLines(lines, KitSortNeed, false) {
		got = append(got, l.ItemID)
	}
	if want := []int64{7, 3, 2, 1, 6, 4, 5}; !slices.Equal(got, want) {
		t.Errorf("by need: %v, want %v", got, want)
	}
}

// bookKit is a kit with its services on its vehicle, oldest first, filled
// in as store.ListKits does; required adds it to the vehicle's warranty
// kits, as loadWarrantyKits does.
func bookKit(k Kit, required bool, services ...ServiceRef) Kit {
	for i := range services {
		s := &services[i]
		if i == 0 {
			k.FirstService, k.FirstServiceID = s, s.ID
		}
		k.LastService = s
		switch s.Tier {
		case TierFull:
			k.LastFullService = s
			k.HalfwaySinceFull = false
		case TierBreakIn:
			k.BreakIn = s
		case TierHalfway:
			k.HalfwaySinceFull = true
		}
	}
	if required {
		k.WarrantyRequired = true
		w := WarrantyKit{KitID: k.ID, Name: k.Name, IntervalDistance: k.IntervalDistance, IntervalMonths: k.IntervalMonths,
			Halfway: k.Halfway, BreakInAt: k.BreakInAt, First: k.FirstService}
		for _, s := range services {
			if s.Tier == TierFull || s.Tier == TierBreakIn {
				w.Services = append(w.Services, s)
			}
			w.Readings = append(w.Readings, ServiceRef{ID: s.ID, PerformedOn: s.PerformedOn, Odometer: s.Odometer})
		}
		k.VehicleWarrantyKits = append(k.VehicleWarrantyKits, w)
	}
	return k
}

// Services from before the purchase (the service book; the matrix's H
// cases): a kit whose first service is from before the purchase counts
// from it in place of the purchase (Start.from), so a book kept to the
// manual leaves the schedule where the milestones put it, and the last
// service in the book is where the next one counts from. A break-in in the
// book restarts nothing.
func TestServiceBook(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	svc := func(id int64, tier KitTier, on time.Time, odo int) ServiceRef {
		return ServiceRef{ID: id, PerformedOn: on, Odometer: odo, Tier: tier}
	}
	// Lark: bought at 2 350 on 9 Jul 2024, first registered 18 Nov 2021.
	lj := Kit{ID: 1, Name: "Oil Service", IntervalDistance: ptr(10000), IntervalMonths: ptr(12), Halfway: true, BreakInAt: ptr(1000),
		VehiclePurchasedOn: d(2024, 7, 9), VehicleOdometerAtPurchase: 2350, VehicleFirstRegisteredOn: ptr(d(2021, 11, 18)),
		VehicleWarrantyEndsOn: ptr(d(2032, 11, 11))}
	breakIn := svc(1, TierBreakIn, d(2022, 3, 2), 980)
	full22 := svc(2, TierFull, d(2022, 11, 8), 1650)
	full23 := svc(3, TierFull, d(2023, 11, 6), 2010)
	day := d(2024, 7, 5)

	// No book: no break-in here (bought past it), the milestones.
	k := bookKit(lj, true)
	if k.HasBreakIn() {
		t.Error("no book: a break-in, want none (bought past Break-in at)")
	}
	checkNext(t, k, 2160, day, "halfway", DueOK, ptr(5000), "2024-11-18")
	// The whole book: from the last Full, as a dealer resets the dash.
	k = bookKit(lj, true, breakIn, full22, full23)
	if !k.HasBreakIn() {
		t.Error("the book's break-in: none on the vehicle, want one")
	}
	checkNext(t, k, 2160, day, "halfway", DueOK, ptr(7010), "2024-11-06")
	if f := k.FullDue(2160, day); deref(f.DueOdometer) != 12010 || f.DueDate.Format(time.DateOnly) != "2024-11-06" {
		t.Errorf("the whole book: Full due %v / %v, want 12 010 km / 2024-11-06", deref(f.DueOdometer), f.DueDate)
	}
	if w := k.Warranty(2160, day); w.State != WarrantyActive {
		t.Errorf("the whole book: %s %+v, want under warranty", w.State, w.Misses)
	}
	// The 2023 Full missing: lost by the book, so services take turns.
	k = bookKit(lj, true, breakIn, full22)
	if w := k.Warranty(2160, day); w.State != WarrantyLost {
		t.Errorf("the 2023 Full missing: %s, want lost", w.State)
	}
	checkNext(t, k, 2160, day, "halfway", DueOverdue, ptr(6650), "2023-11-08")
	// The break-in alone, bought in June 2022: it restarts nothing.
	early := lj
	early.VehiclePurchasedOn = d(2022, 6, 1)
	k = bookKit(early, true, breakIn)
	checkNext(t, k, 2160, d(2022, 6, 2), "halfway", DueOK, ptr(5000), "2022-11-18")
	if f := k.FullDue(2160, d(2022, 6, 2)); deref(f.DueOdometer) != 10000 || f.DueDate.Format(time.DateOnly) != "2022-11-18" {
		t.Errorf("the break-in alone: Full due %v / %v, want 10 000 km / 2022-11-18", deref(f.DueOdometer), f.DueDate)
	}

	// The car: 15 000 km / 12 months, bought at 112 150 on 1 Mar 2025.
	car := Kit{ID: 1, Name: "Oil Service", IntervalDistance: ptr(15000), IntervalMonths: ptr(12),
		VehiclePurchasedOn: d(2025, 3, 1), VehicleOdometerAtPurchase: 112150, VehicleFirstRegisteredOn: ptr(d(2012, 5, 10))}
	checkNext(t, bookKit(car, false), 112300, d(2025, 3, 2), "full", DueOK, ptr(120000), "2025-05-10")
	// The 105 500 km stamp logged as the kit's Full: it counts from it.
	checkNext(t, bookKit(car, false, svc(1, TierFull, d(2024, 3, 20), 105500)), 112300, d(2025, 3, 2), "full", DueSoon, ptr(120500), "2025-03-20")
}

// A kit has a break-in on its vehicle when the vehicle was bought below
// Break-in at, or the kit's first service is from before the purchase and
// read by Break-in at and its grace (the window: that is the break-in).
func TestHasBreakInWithServiceBook(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	k := Kit{IntervalDistance: ptr(10000), BreakInAt: ptr(1000),
		VehiclePurchasedOn: d(2024, 7, 9), VehicleOdometerAtPurchase: 2350, VehicleFirstRegisteredOn: ptr(d(2021, 11, 18))}
	for _, tt := range []struct {
		name  string
		first *ServiceRef
		want  bool
	}{
		{"nothing logged", nil, false},
		{"first in the book at 980", &ServiceRef{PerformedOn: d(2022, 3, 2), Odometer: 980, Tier: TierBreakIn}, true},
		{"first in the book at 1 100, the window's edge", &ServiceRef{PerformedOn: d(2022, 3, 2), Odometer: 1100, Tier: TierBreakIn}, true},
		{"first in the book at 1 101", &ServiceRef{PerformedOn: d(2022, 3, 2), Odometer: 1101, Tier: TierFull}, false},
		{"first after the purchase", &ServiceRef{PerformedOn: d(2024, 7, 9), Odometer: 2350, Tier: TierFull}, false},
		// A break-in logged stays one, judged by the numbers as they are
		// now: Break-in at lowered past it, or the purchase reading raised.
		{"a break-in in the book at 1 101 (Break-in at lowered)", &ServiceRef{PerformedOn: d(2022, 3, 2), Odometer: 1101, Tier: TierBreakIn}, true},
		{"a break-in after the purchase (its reading raised)", &ServiceRef{PerformedOn: d(2024, 7, 9), Odometer: 2350, Tier: TierBreakIn}, true},
		{"one being saved, no kind yet", &ServiceRef{PerformedOn: d(2024, 7, 9), Odometer: 2350}, false},
	} {
		k.FirstService = tt.first
		if got := k.HasBreakIn(); got != tt.want {
			t.Errorf("%s: HasBreakIn = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// A previous owner's break-in counts as the first full service as it would
// on a bike bought new (breakInStart): one done just past the year counts as
// that year's, so the next Full counts a year from it.
func TestBookBreakInIsFull(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	kit := Kit{ID: 1, Name: "Oil Service", IntervalDistance: ptr(10000), IntervalMonths: ptr(12), Halfway: true, BreakInAt: ptr(1000),
		VehicleWarrantyEndsOn: ptr(d(2030, 1, 1))}
	bought := kit
	bought.VehiclePurchasedOn = d(2023, 1, 1)
	used := kit
	used.VehiclePurchasedOn, used.VehicleOdometerAtPurchase, used.VehicleFirstRegisteredOn = d(2024, 6, 1), 1500, ptr(d(2023, 1, 1))
	for _, tt := range []struct {
		on       time.Time
		full     string
		warranty WarrantyState
	}{
		{d(2023, 11, 20), "2024-11-20", WarrantyLost}, // the year's last quarter: the Full, its next a year on
		{d(2024, 1, 10), "2025-01-10", WarrantyLost},  // past the year, inside the grace
		{d(2024, 1, 25), "2025-01-25", WarrantyActive},
		{d(2024, 1, 31), "2025-01-31", WarrantyActive},
	} {
		s := ServiceRef{ID: 1, PerformedOn: tt.on, Odometer: 1050, Tier: TierBreakIn}
		for name, k := range map[string]Kit{"bought new": bookKit(bought, true, s), "from the book": bookKit(used, true, s)} {
			if f := k.FullDue(1500, d(2024, 6, 2)); f.DueDate == nil || f.DueDate.Format(time.DateOnly) != tt.full || deref(f.DueOdometer) != 10000 {
				t.Errorf("break-in on %s, %s: Full due %v / %v, want 10 000 km / %s", tt.on.Format(time.DateOnly), name, deref(f.DueOdometer), f.DueDate, tt.full)
			}
			if w := k.Warranty(1500, d(2025, 2, 10)); w.State != tt.warranty {
				t.Errorf("break-in on %s, %s: %s on 10 Feb 2025 %+v, want %s", tt.on.Format(time.DateOnly), name, w.State, w.Misses, tt.warranty)
			}
		}
	}
}

// Once Halfway is taken off a kit, the halfway services logged while it had
// them count for nothing.
func TestHalfwayTakenOff(t *testing.T) {
	bought := date(2024, 1, 1)
	full := ServiceRef{ID: 1, PerformedOn: date(2025, 1, 10), Odometer: 10000, Tier: TierFull}
	half := ServiceRef{ID: 2, PerformedOn: date(2025, 6, 10), Odometer: 15000, Tier: TierHalfway}
	kit := func(services ...ServiceRef) Kit {
		k := Kit{IntervalDistance: ptr(10000), IntervalMonths: ptr(12), VehiclePurchasedOn: bought, VehicleDistanceUnit: UnitKm}
		for _, s := range services {
			k.LastService = &s
			if k.FirstService == nil {
				k.FirstService = &s
			}
			switch s.Tier {
			case TierFull:
				k.LastFullService, k.HalfwaySinceFull = &s, false
			case TierHalfway:
				k.HalfwaySinceFull = true
			case TierBreakIn:
				k.BreakIn = &s
			}
		}
		return k
	}
	for _, tc := range []struct {
		name string
		k    Kit
		odo  int
		date string
	}{
		{"after a full and a halfway one", kit(full, half), 20000, "2026-01-10"},
		{"only a halfway one: the milestone", kit(half), 10000, "2025-01-01"},
		{"a break-in and a halfway one: the milestone", kit(ServiceRef{ID: 3, PerformedOn: date(2024, 2, 1), Odometer: 1000, Tier: TierBreakIn}, half), 10000, "2025-01-01"},
		{"a full one since", kit(half, ServiceRef{ID: 4, PerformedOn: date(2025, 9, 1), Odometer: 18000, Tier: TierFull}), 28000, "2026-09-01"},
	} {
		due := tc.k.FullDue(15500, date(2025, 7, 1))
		if due.DueOdometer == nil || *due.DueOdometer != tc.odo || due.DueDate == nil || due.DueDate.Format("2006-01-02") != tc.date {
			t.Errorf("%s: due %v, %v; want %d, %s", tc.name, deref(due.DueOdometer), due.DueDate, tc.odo, tc.date)
		}
	}
	// Whatever was done before, it is as if the halfway services weren't.
	kinds := []KitTier{TierFull, TierHalfway, TierInspection}
	for mix := range 81 {
		var all, rest []ServiceRef
		for n, m := 0, mix; n < 4; n, m = n+1, m/3 {
			s := ServiceRef{ID: int64(n + 1), PerformedOn: date(2024, 6+5*n, 10), Odometer: 4000 * (n + 1), Tier: kinds[m%3]}
			if s.Tier == TierInspection {
				continue // no service was logged then
			}
			all = append(all, s)
			if s.Tier == TierFull {
				rest = append(rest, s)
			}
		}
		for _, required := range []*time.Time{nil, ptr(date(2027, 1, 1))} {
			a, b := kit(all...), kit(rest...)
			a.VehicleWarrantyEndsOn, b.VehicleWarrantyEndsOn = required, required
			x, y := a.FullDue(17000, date(2025, 12, 1)), b.FullDue(17000, date(2025, 12, 1))
			if *x.DueOdometer != *y.DueOdometer || !x.DueDate.Equal(*y.DueDate) || x.State != y.State {
				t.Errorf("after %v: due %d, %v; without the halfway ones %d, %v", all, *x.DueOdometer, x.DueDate, *y.DueOdometer, y.DueDate)
			}
		}
	}
	// With Halfway still on, services take turns as before.
	k := kit(full, half)
	k.Halfway = true
	if due := k.FullDue(15500, date(2025, 7, 1)); *due.DueOdometer != 20000 {
		t.Errorf("with Halfway: due at %d", *due.DueOdometer)
	}
	// And inspections in its place count from the full one too.
	k = kit(full, half)
	k.Inspections = 1
	if due := k.InspectionDue(15500, date(2025, 7, 1)); *due.DueOdometer != 15000 {
		t.Errorf("inspection due at %d, want 15000", *due.DueOdometer)
	}
}

// Until the vehicle is past the break-in's window the kit waits for it,
// also past its first full distance: a Full is refused there.
func TestBreakInNearTheFullDistance(t *testing.T) {
	bought := date(2025, 1, 1)
	for _, tt := range []struct {
		every, at, odo int
		want           bool
	}{
		{1000, 950, 990, true}, {1000, 950, 1020, true}, {1000, 950, 1045, true}, {1000, 950, 1046, false},
		{1000, 900, 1020, false}, // missed at 990, and past the first Full's distance
		{10000, 1000, 1100, true}, {10000, 1000, 1101, false},
	} {
		k := Kit{IntervalDistance: ptr(tt.every), BreakInAt: ptr(tt.at), VehiclePurchasedOn: bought, VehicleDistanceUnit: UnitKm}
		if got := k.NextIsBreakIn(tt.odo, date(2025, 2, 1)); got != tt.want {
			t.Errorf("every %d, break-in at %d, now %d: break-in next %v, want %v", tt.every, tt.at, tt.odo, got, tt.want)
		}
	}
}
