package stock

import (
	"fmt"
	"testing"
	"time"
)

func TestWarrantyOf(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	today := day(2026, 11, 22)
	tests := []struct {
		name   string
		endsOn *time.Time
		endsAt *int
		odo    int
		want   WarrantyState
	}{
		{name: "none entered", odo: 12000, want: WarrantyNone},
		{name: "date far off", endsOn: ptr(day(2028, 3, 1)), want: WarrantyActive},
		{name: "date in 31 days", endsOn: ptr(day(2026, 12, 23)), want: WarrantyActive},
		{name: "date in 30 days is soon", endsOn: ptr(day(2026, 12, 22)), want: WarrantySoon},
		{name: "its last day still counts", endsOn: ptr(today), want: WarrantySoon},
		{name: "the day after, ended", endsOn: ptr(day(2026, 11, 21)), want: WarrantyEnded},
		{name: "reading far off", endsAt: ptr(100000), odo: 12000, want: WarrantyActive},
		{name: "reading 1 000 km off is soon", endsAt: ptr(13000), odo: 12000, want: WarrantySoon},
		{name: "reading 1 001 km off", endsAt: ptr(13001), odo: 12000, want: WarrantyActive},
		{name: "at the reading still counts", endsAt: ptr(12000), odo: 12000, want: WarrantySoon},
		{name: "past the reading, ended", endsAt: ptr(11999), odo: 12000, want: WarrantyEnded},
		{name: "past the reading ends it before the date", endsOn: ptr(day(2028, 3, 1)), endsAt: ptr(11000), odo: 12000, want: WarrantyEnded},
		{name: "past the date ends it before the reading", endsOn: ptr(day(2026, 11, 1)), endsAt: ptr(100000), odo: 12000, want: WarrantyEnded},
		{name: "soon by date, far by reading: soon", endsOn: ptr(day(2026, 12, 15)), endsAt: ptr(100000), odo: 12000, want: WarrantySoon},
		{name: "soon by both", endsOn: ptr(day(2026, 11, 24)), endsAt: ptr(12800), odo: 12000, want: WarrantySoon},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := WarrantyOf(tt.endsOn, tt.endsAt, UnitKm, tt.odo, today)
			if w.State != tt.want {
				t.Errorf("state = %s, want %s", w.State, tt.want)
			}
			if w.Runs() != (tt.want == WarrantyActive || tt.want == WarrantySoon) {
				t.Errorf("Runs() = %v for %s", w.Runs(), w.State)
			}
		})
	}
}

// The day counts in the app's zone: just after local midnight is already
// the next day, whatever the instant is in UTC.
func TestWarrantyOfCountsDays(t *testing.T) {
	plus3 := time.FixedZone("UTC+3", 3*3600)
	endsOn := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
	justAfterMidnight := time.Date(2026, 11, 24, 0, 30, 0, 0, plus3) // 23 Nov in UTC
	if got := WarrantyOf(&endsOn, nil, UnitKm, 0, justAfterMidnight).State; got != WarrantyEnded {
		t.Errorf("at 00:30 on the day after, state = %s, want ended", got)
	}
}

// What is left of it, or how long ago it ended, by each limit entered; once
// ended only by those that passed.
func TestWarrantyLeft(t *testing.T) {
	day := func(y int, m time.Month, d int) *time.Time {
		return ptr(time.Date(y, m, d, 0, 0, 0, 0, time.UTC))
	}
	today := *day(2026, 12, 25)
	tests := []struct {
		name   string
		endsOn *time.Time
		endsAt *int
		want   string
	}{
		{"none", nil, nil, ""},
		{"by date", day(2028, 3, 1), nil, "14 months left"},
		{"by date, soon", day(2027, 1, 15), nil, "21 days left"},
		{"by date, tomorrow", day(2026, 12, 26), nil, "1 day left"},
		{"its last day", day(2026, 12, 25), nil, "Last day today"},
		{"its last day, far by reading", day(2026, 12, 25), ptr(100000), "Last day today"},
		{"by reading", nil, ptr(60000), "41\u202f580 km left"},
		{"at the reading", nil, ptr(18420), "0 km left"},
		{"by both", day(2028, 3, 1), ptr(60000), "14 months or 41\u202f580 km left"},
		{"ended by date", day(2026, 12, 3), nil, "22 days ago"},
		{"ended by date, the reading not reached", day(2026, 12, 3), ptr(100000), "22 days ago"},
		{"ended by reading, the date to come", day(2028, 3, 1), ptr(18000), "420 km ago"},
		{"ended by both", day(2023, 12, 25), ptr(2000), "3 years or 16\u202f420 km ago"},
	}
	for _, tt := range tests {
		if got := WarrantyOf(tt.endsOn, tt.endsAt, UnitKm, 18420, today).Left(18420, today); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestWarrantyLabels(t *testing.T) {
	for s, want := range map[WarrantyState]string{
		WarrantyNone: "", WarrantyActive: "Under warranty", WarrantySoon: "Warranty ends soon", WarrantyEnded: "Warranty ended",
		WarrantyLost: "Warranty lost",
	} {
		if got := s.Label(); got != want {
			t.Errorf("%s.Label() = %q, want %q", s, got, want)
		}
	}
}

func TestVehicleWarrantyValidate(t *testing.T) {
	day := func(y int, m time.Month, d int) *time.Time { t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC); return &t }
	base := func(edit func(*VehicleInput)) Errors {
		in := VehicleInput{Name: "A", Kind: KindMotorcycle, DistanceUnit: UnitKm, Color: "#ffffff", Make: "KTM", Model: "390", Year: ptr(2024), VIN: "SMPTEST0123456789",
			Odometer: ptr(10000), Bought: BoughtNew, PurchasedOn: day(2024, 1, 1), OdometerAtPurchase: ptr(0)}
		edit(&in)
		return in.Validate()
	}
	tests := []struct {
		name  string
		errs  Errors
		field string // "" for no error
	}{
		{"ticked with nothing", base(func(in *VehicleInput) { in.HasWarranty = true }), "warranty_ends_on"},
		{"ticked with a date", base(func(in *VehicleInput) { in.HasWarranty, in.WarrantyEndsOn = true, day(2028, 3, 1) }), ""},
		// The day is required; the reading is optional.
		{"ticked with a reading only", base(func(in *VehicleInput) { in.HasWarranty, in.WarrantyEndsAt = true, ptr(100000) }), "warranty_ends_on"},
		{"ticked with both", base(func(in *VehicleInput) {
			in.HasWarranty, in.WarrantyEndsOn, in.WarrantyEndsAt = true, day(2028, 3, 1), ptr(100000)
		}), ""},
		{"unticked with nothing", base(func(in *VehicleInput) {}), ""},
		// Bought used: its warranty may have ended before it was bought.
		{"date before the purchase", base(func(in *VehicleInput) {
			in.HasWarranty, in.PurchasedOn, in.WarrantyEndsOn = true, day(2024, 7, 9), day(2023, 11, 18)
			in.Bought, in.OdometerAtPurchase, in.FirstRegisteredOn = BoughtUsed, ptr(2350), day(2021, 11, 18)
		}), ""},
		{"date year out of range", base(func(in *VehicleInput) { in.HasWarranty, in.WarrantyEndsOn = true, day(2101, 1, 1) }), "warranty_ends_on"},
		{"reading 0", base(func(in *VehicleInput) { in.HasWarranty, in.WarrantyEndsAt = true, ptr(0) }), "warranty_ends_at"},
		{"reading over the maximum", base(func(in *VehicleInput) { in.HasWarranty, in.WarrantyEndsAt = true, ptr(MaxOdometer+1) }), "warranty_ends_at"},
		{"reading below the purchase reading", base(func(in *VehicleInput) {
			in.HasWarranty, in.OdometerAtPurchase, in.WarrantyEndsOn, in.WarrantyEndsAt = true, ptr(5000), day(2028, 3, 1), ptr(4000)
			in.Bought, in.FirstRegisteredOn = BoughtUsed, day(2023, 6, 1)
		}), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.field == "" {
				if len(tt.errs) > 0 {
					t.Errorf("errors %v, want none", tt.errs)
				}
				return
			}
			if tt.errs[tt.field] == "" {
				t.Errorf("no error on %s (errors %v)", tt.field, tt.errs)
			}
		})
	}
}

// A warranty is lost when a kit it asks for (WarrantyKit) had its break-in
// or a full service done past its limit and the grace (10% of the distance,
// 30 days), or is past them and not done. Logging the missing services on
// time (backfilling) gets it back, and halfway services never count.
func TestWarrantyLost(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	bought := day(2025, 1, 1)
	svc := func(tier KitTier, on time.Time, odo int) ServiceRef {
		return ServiceRef{ID: int64(odo) + 1, PerformedOn: on, Odometer: odo, Tier: tier}
	}
	oil := func(dist int, breakIn *int, s ...ServiceRef) WarrantyKit {
		return WarrantyKit{KitID: 1, Name: "Oil", IntervalDistance: ptr(dist), IntervalMonths: ptr(12), BreakInAt: breakIn, Services: s}
	}
	b := ptr(1000)
	tests := []struct {
		name     string
		kits     []WarrantyKit
		endsOn   time.Time
		odo      int
		today    time.Time
		want     WarrantyState
		wantTier KitTier
	}{
		{"break-in on time", []WarrantyKit{oil(10000, b, svc(TierBreakIn, day(2025, 2, 1), 1000))}, day(2030, 1, 1), 3000, day(2025, 4, 1), WarrantyActive, ""},
		{"break-in at 1 100, the grace", []WarrantyKit{oil(10000, b, svc(TierBreakIn, day(2025, 2, 1), 1100))}, day(2030, 1, 1), 3000, day(2025, 4, 1), WarrantyActive, ""},
		{"B6 break-in done at 6 000, logged as Full", []WarrantyKit{oil(10000, b, svc(TierFull, day(2025, 6, 1), 6000))}, day(2030, 1, 1), 6200, day(2025, 6, 6), WarrantyLost, TierBreakIn},
		{"break-in at 1 101", []WarrantyKit{oil(10000, b, svc(TierBreakIn, day(2025, 2, 1), 1101))}, day(2030, 1, 1), 3000, day(2025, 4, 1), WarrantyLost, TierBreakIn},
		{"no break-in yet at 1 100", []WarrantyKit{oil(10000, b)}, day(2030, 1, 1), 1100, day(2025, 2, 1), WarrantyActive, ""},
		{"B10 kit added late, nothing logged at 10 500", []WarrantyKit{oil(10000, b)}, day(2030, 1, 1), 10500, day(2025, 10, 1), WarrantyLost, TierBreakIn},
		{"B10 backfilled on time", []WarrantyKit{oil(10000, b, svc(TierBreakIn, day(2025, 2, 1), 1000), svc(TierFull, day(2025, 9, 1), 9800))}, day(2030, 1, 1), 10500, day(2025, 10, 1), WarrantyActive, ""},
		{"a Full first at 10 000: the break-in missed", []WarrantyKit{oil(10000, b, svc(TierFull, day(2025, 12, 1), 10000))}, day(2030, 1, 1), 10200, day(2025, 12, 5), WarrantyLost, TierBreakIn},
		{"L13 a halfway service first: the break-in missed", []WarrantyKit{oil(10000, b, svc(TierHalfway, day(2025, 6, 1), 900))}, day(2030, 1, 1), 1200, day(2025, 6, 5), WarrantyLost, TierBreakIn},
		{"a Full by 1 100 counts as the break-in", []WarrantyKit{oil(10000, b, svc(TierFull, day(2025, 10, 1), 700))}, day(2030, 1, 1), 1500, day(2025, 11, 1), WarrantyActive, ""},
		{"full at 11 000, the grace", []WarrantyKit{oil(10000, nil, svc(TierFull, day(2025, 10, 1), 11000))}, day(2030, 1, 1), 12000, day(2025, 11, 1), WarrantyActive, ""},
		{"full at 11 001", []WarrantyKit{oil(10000, nil, svc(TierFull, day(2025, 10, 1), 11001))}, day(2030, 1, 1), 12000, day(2025, 11, 1), WarrantyLost, TierFull},
		{"Falcon: full at 16 500 on a 15 000 kit", []WarrantyKit{oil(15000, nil, svc(TierFull, day(2025, 10, 1), 16500))}, day(2030, 1, 1), 17000, day(2025, 11, 1), WarrantyActive, ""},
		{"Falcon: full at 16 501", []WarrantyKit{oil(15000, nil, svc(TierFull, day(2025, 10, 1), 16501))}, day(2030, 1, 1), 17000, day(2025, 11, 1), WarrantyLost, TierFull},
		{"full 30 days past the year", []WarrantyKit{oil(10000, nil, svc(TierFull, day(2026, 1, 31), 4000))}, day(2030, 1, 1), 4500, day(2026, 2, 5), WarrantyActive, ""},
		{"full 31 days past the year", []WarrantyKit{oil(10000, nil, svc(TierFull, day(2026, 2, 1), 4000))}, day(2030, 1, 1), 4500, day(2026, 2, 5), WarrantyLost, TierFull},
		{"no full yet, 30 days past the year", []WarrantyKit{oil(10000, nil)}, day(2030, 1, 1), 4000, day(2026, 1, 31), WarrantyActive, ""},
		{"no full yet, 31 days past the year", []WarrantyKit{oil(10000, nil)}, day(2030, 1, 1), 4000, day(2026, 2, 1), WarrantyLost, TierFull},
		{"the second full counts from the first", []WarrantyKit{oil(10000, nil, svc(TierFull, day(2025, 9, 1), 9000), svc(TierFull, day(2026, 6, 1), 20001))}, day(2030, 1, 1), 21000, day(2026, 7, 1), WarrantyLost, TierFull},
		{"halfway services never count", []WarrantyKit{oil(10000, nil, svc(TierHalfway, day(2025, 6, 1), 9000))}, day(2030, 1, 1), 9500, day(2025, 7, 1), WarrantyActive, ""},
		{"a second kit missed", []WarrantyKit{oil(10000, nil), {KitID: 2, Name: "Brake fluid", IntervalMonths: ptr(24)}}, day(2030, 1, 1), 5000, day(2027, 3, 1), WarrantyLost, TierFull},
		{"ended shows over lost", []WarrantyKit{oil(10000, b)}, day(2025, 9, 30), 10500, day(2025, 10, 1), WarrantyEnded, ""},
		{"no warranty: never lost", []WarrantyKit{oil(10000, b)}, time.Time{}, 10500, day(2025, 10, 1), WarrantyNone, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var endsOn *time.Time
			if !tt.endsOn.IsZero() {
				endsOn = &tt.endsOn
			}
			v := Vehicle{Odometer: tt.odo, PurchasedOn: bought, WarrantyEndsOn: endsOn, WarrantyKits: tt.kits}
			w := v.Warranty(tt.today)
			if w.State != tt.want {
				t.Fatalf("state = %s, want %s (missed %+v)", w.State, tt.want, firstMiss(w))
			}
			if (firstMiss(w) != nil) != (tt.want == WarrantyLost) || (firstMiss(w) != nil && firstMiss(w).Tier != tt.wantTier) {
				t.Errorf("missed = %+v, want a %q", firstMiss(w), tt.wantTier)
			}
		})
	}
}

// firstMiss is the miss that lost the warranty, the earliest; nil when it
// isn't lost.
func firstMiss(w Warranty) *WarrantyMiss {
	if len(w.Misses) == 0 {
		return nil
	}
	return &w.Misses[0]
}

// Once lost, the kits are scheduled as without a warranty: services take
// turns from the last one (B6: a Full at 6 000, the halfway service at 11 000,
// the full one at 16 000).
func TestWarrantyLostSchedulesInTurns(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	full := ServiceRef{ID: 1, PerformedOn: day(2025, 6, 1), Odometer: 6000, Tier: TierFull}
	k := Kit{IntervalDistance: ptr(10000), IntervalMonths: ptr(12), Halfway: true, BreakInAt: ptr(1000),
		VehiclePurchasedOn: day(2025, 1, 1), VehicleWarrantyEndsOn: ptr(day(2030, 12, 31)),
		LastService: &full, LastFullService: &full, FirstServiceID: 1}
	k.VehicleWarrantyKits = []WarrantyKit{{KitID: 1, Name: "Oil", IntervalDistance: k.IntervalDistance, IntervalMonths: k.IntervalMonths,
		BreakInAt: k.BreakInAt, Services: []ServiceRef{full}}}
	today := day(2025, 6, 6)
	if got := k.Warranty(6200, today).State; got != WarrantyLost {
		t.Fatalf("state = %s, want lost", got)
	}
	if k.UnderWarranty(6200, today) {
		t.Error("lost: want no longer under warranty")
	}
	checkNext(t, k, 6200, today, "halfway", DueOK, ptr(11000), "2026-06-01")
	if f := k.FullDue(6200, today); f.DueOdometer == nil || *f.DueOdometer != 16000 {
		t.Errorf("full due = %v, want 16 000", deref(f.DueOdometer))
	}
}

// With several kits the warranty asks for, the miss it names is the
// earliest (TestWarrantyMisses runs both orders).
func TestWarrantyLostNamesTheEarliestMiss(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	full := func(on time.Time, odo int) ServiceRef {
		return ServiceRef{ID: int64(odo), PerformedOn: on, Odometer: odo, Tier: TierFull}
	}
	oil := WarrantyKit{KitID: 1, Name: "Oil", IntervalDistance: ptr(10000), Services: []ServiceRef{full(day(2026, 3, 1), 12000)}}
	coolant := WarrantyKit{KitID: 2, Name: "Coolant", IntervalMonths: ptr(12), Services: []ServiceRef{full(day(2026, 2, 15), 11000)}}
	v := Vehicle{Odometer: 13000, PurchasedOn: day(2025, 1, 1), WarrantyEndsOn: ptr(day(2030, 1, 1)), WarrantyKits: []WarrantyKit{oil, coolant}}
	w := v.Warranty(day(2026, 4, 1))
	if w.State != WarrantyLost || firstMiss(w) == nil || firstMiss(w).Kit != "Coolant" {
		t.Errorf("state %s, missed %+v; want lost by Coolant (1 Feb, before Oil's 1 Mar)", w.State, firstMiss(w))
	}
}

// Misses lists every service the warranty asked for that was missed, the
// first to lose it first: a miss is dated the day after its date limit and
// the grace when the date was missed, else the day the overdue service was
// done (a reading tells only that it was by then), else today. A service
// still not done no longer passes behind one done overdue since.
func TestWarrantyMisses(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	full := func(on time.Time, odo int) ServiceRef {
		return ServiceRef{ID: int64(odo), PerformedOn: on, Odometer: odo, Tier: TierFull}
	}
	type want struct {
		kit    string
		tier   KitTier
		done   int // the overdue service's reading, 0 when not done
		lostOn time.Time
		latest string // latestOdometer / latestDate
	}
	check := func(t *testing.T, w Warranty, wants []want) {
		t.Helper()
		if len(w.Misses) != len(wants) {
			t.Fatalf("misses = %+v, want %d", w.Misses, len(wants))
		}
		for i, m := range w.Misses {
			wt := wants[i]
			done := 0
			if m.Done != nil {
				done = m.Done.Odometer
			}
			latest := fmt.Sprint(deref(m.latestOdometer))
			if m.latestDate != nil {
				latest += " / " + m.latestDate.Format(time.DateOnly)
			}
			if m.Kit != wt.kit || m.Tier != wt.tier || done != wt.done || !m.lostOn.Equal(wt.lostOn) || latest != wt.latest {
				t.Errorf("miss %d = %s %s done %d lost %s latest %s; want %+v", i, m.Kit, m.Tier, done,
					m.lostOn.Format(time.DateOnly), latest, wt)
			}
		}
	}
	ends := ptr(day(2029, 12, 31))
	bought := day(2025, 1, 1)

	// The explainer's two kits: the oil change never done (past 11 000 km
	// in December, past its date on 31 Jan), the valve check done overdue on
	// 1 Jun. The oil change lost it first.
	oil := WarrantyKit{KitID: 1, Name: "Oil Service", IntervalDistance: ptr(10000), IntervalMonths: ptr(12)}
	valve := WarrantyKit{KitID: 2, Name: "Valve Check", IntervalDistance: ptr(15000), Services: []ServiceRef{full(day(2026, 6, 1), 16953)}}
	for _, kits := range [][]WarrantyKit{{oil, valve}, {valve, oil}} {
		w := Vehicle{Odometer: 23000, PurchasedOn: bought, WarrantyEndsOn: ends, WarrantyKits: kits}.Warranty(day(2026, 11, 26))
		check(t, w, []want{
			{"Oil Service", TierFull, 0, day(2026, 2, 1), "11000 / 2026-01-31"},
			{"Valve Check", TierFull, 16953, day(2026, 6, 1), "16500"},
		})
	}

	// One kit, every miss: the break-in done at 1 500, a Full overdue by its
	// date only, the next counted from it and overdue by distance, and
	// the one after not done, past its reading only (today).
	k := WarrantyKit{KitID: 1, Name: "Oil Service", IntervalDistance: ptr(10000), IntervalMonths: ptr(12), BreakInAt: ptr(1000),
		Services: []ServiceRef{{ID: 1, PerformedOn: day(2025, 3, 1), Odometer: 1500, Tier: TierBreakIn},
			full(day(2026, 3, 1), 9000), full(day(2026, 12, 1), 20500)}}
	w := Vehicle{Odometer: 31600, PurchasedOn: bought, WarrantyEndsOn: ends, WarrantyKits: []WarrantyKit{k}}.Warranty(day(2027, 6, 1))
	check(t, w, []want{
		{"Oil Service", TierBreakIn, 1500, day(2025, 3, 1), "1100 / 2026-01-31"},
		{"Oil Service", TierFull, 9000, day(2026, 2, 1), "11000 / 2026-01-31"},
		{"Oil Service", TierFull, 20500, day(2026, 12, 1), "20000 / 2027-03-31"},
		{"Oil Service", TierFull, 0, day(2027, 6, 1), "31500 / 2027-12-31"},
	})
	// Each names only the limits it missed (the page's "Was due by"): the
	// break-in and the overdue-by-distance Full their readings, the Full overdue
	// by its date that date, the one not done (past 31 500, not yet past
	// 31 Dec 2027) its reading.
	for i, want := range []struct{ odo, date bool }{{true, false}, {false, true}, {true, false}, {true, false}} {
		if m := w.Misses[i]; (m.DueOdometer != nil) != want.odo || (m.DueDate != nil) != want.date {
			t.Errorf("miss %d: due %v / %v, want a reading %v, a date %v", i, deref(m.DueOdometer), m.DueDate, want.odo, want.date)
		}
	}
	if firstMiss(w) == nil || firstMiss(w).Tier != TierBreakIn {
		t.Errorf("first miss = %+v, want the break-in", firstMiss(w))
	}
	// A reading passed with nothing logged: dated by the first service
	// logged past it, with any kit (a tyre change at 17 200 on 3 Jun 2026),
	// by that day; with none, today.
	air := WarrantyKit{KitID: 3, Name: "Air Filter", IntervalDistance: ptr(15000),
		Readings: []ServiceRef{{PerformedOn: day(2026, 3, 1), Odometer: 14000}, {PerformedOn: day(2026, 6, 3), Odometer: 17200}}}
	w = Vehicle{Odometer: 18000, PurchasedOn: bought, WarrantyEndsOn: ends, WarrantyKits: []WarrantyKit{air}}.Warranty(day(2026, 7, 1))
	if m := firstMiss(w); m == nil || !m.lostOn.Equal(day(2026, 6, 3)) {
		t.Errorf("dated by a reading: %+v, want by 3 Jun 2026", m)
	}
	air.Readings = nil
	w = Vehicle{Odometer: 18000, PurchasedOn: bought, WarrantyEndsOn: ends, WarrantyKits: []WarrantyKit{air}}.Warranty(day(2026, 7, 1))
	if m := firstMiss(w); m == nil || !m.lostOn.Equal(day(2026, 7, 1)) {
		t.Errorf("no reading past it: %+v, want today", m)
	}
	// Not lost: no misses.
	if w := (Vehicle{Odometer: 500, PurchasedOn: bought, WarrantyEndsOn: ends, WarrantyKits: []WarrantyKit{oil}}).Warranty(day(2025, 6, 1)); w.Misses != nil || firstMiss(w) != nil {
		t.Errorf("not lost: misses = %+v", w.Misses)
	}
}

// The warranty's first limit for a kit is its first milestone after the
// purchase (Start): Lark's Valve Check was due at 15 000 (16 500 with
// the grace), so the one done at 21 640 missed it. Milestones before the
// purchase were the first owner's: no miss falls before it.
func TestWarrantyMissesFromStart(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	valve := WarrantyKit{KitID: 1, Name: "Valve Check", IntervalDistance: ptr(15000),
		Services: []ServiceRef{{ID: 1, PerformedOn: day(2025, 10, 7), Odometer: 21640, Tier: TierFull}}}
	lj := Vehicle{Odometer: 27102, PurchasedOn: day(2024, 7, 9), OdometerAtPurchase: 2350,
		WarrantyEndsOn: ptr(day(2032, 11, 11)), WarrantyKits: []WarrantyKit{valve}}
	for _, tt := range []struct {
		registered  *time.Time
		due, latest int
		lostOn      time.Time
	}{
		{ptr(day(2021, 11, 18)), 15000, 16500, day(2025, 10, 7)},
		{nil, 15000, 16500, day(2025, 10, 7)}, // the distance grid needs no date
	} {
		v := lj
		v.FirstRegisteredOn = tt.registered
		w := v.Warranty(day(2026, 11, 27))
		if len(w.Misses) != 1 {
			t.Fatalf("misses = %+v, want the Valve Check", w.Misses)
		}
		m := w.Misses[0]
		if deref(m.DueOdometer) != tt.due || deref(m.latestOdometer) != tt.latest || m.Done == nil || m.Done.Odometer != 21640 || !m.lostOn.Equal(tt.lostOn) {
			t.Errorf("miss due %v, latest %v, done %+v, lost %s; want %d, %d, 21 640, %s", deref(m.DueOdometer), deref(m.latestOdometer),
				m.Done, m.lostOn.Format(time.DateOnly), tt.due, tt.latest, tt.lostOn.Format(time.DateOnly))
		}
	}

	// Bought at 20 000 three years after the first registration: 10 000 and
	// 20 000 and two anniversaries passed before the purchase. Nothing is
	// missed until 30 000 or the next anniversary (+ the grace).
	oil := WarrantyKit{KitID: 2, Name: "Oil Service", IntervalDistance: ptr(10000), IntervalMonths: ptr(12)}
	v := Vehicle{Odometer: 20100, PurchasedOn: day(2025, 1, 1), OdometerAtPurchase: 20000, FirstRegisteredOn: ptr(day(2021, 11, 18)),
		WarrantyEndsOn: ptr(day(2029, 12, 31)), WarrantyKits: []WarrantyKit{oil}}
	if w := v.Warranty(day(2025, 1, 2)); w.State != WarrantyActive {
		t.Errorf("the day after buying it: %s %+v, want active", w.State, w.Misses)
	}
	v.Odometer = 29000
	if w := v.Warranty(day(2025, 12, 18)); w.State != WarrantyActive {
		t.Errorf("by 18 Dec 2025 (18 Nov + 30 days): %s, want active", w.State)
	}
	if w := v.Warranty(day(2025, 12, 19)); w.State != WarrantyLost || firstMiss(w).latestOdometer == nil || *firstMiss(w).latestOdometer != 31000 {
		t.Errorf("19 Dec 2025: %s %+v, want lost, latest 31 000", w.State, firstMiss(w))
	}
}

// A miss names its kind (Oil Service · full service) only on a kit with
// more than one: halfway, or a break-in on the vehicle. Spark plugs every
// 15 000 km have one kind, and are named alone.
func TestWarrantyMissKinds(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	for _, tt := range []struct {
		name     string
		kit      WarrantyKit
		boughtAt int
		want     bool
	}{
		{"one kind", WarrantyKit{IntervalDistance: ptr(15000)}, 0, false},
		{"halfway", WarrantyKit{IntervalDistance: ptr(8000), IntervalMonths: ptr(12), Halfway: true}, 0, true},
		{"a break-in on the vehicle", WarrantyKit{IntervalDistance: ptr(8000), BreakInAt: ptr(1000)}, 0, true},
		{"bought past Break-in at: one kind", WarrantyKit{IntervalDistance: ptr(8000), BreakInAt: ptr(1000)}, 2350, false},
	} {
		tt.kit.KitID, tt.kit.Name = 1, "Kit"
		v := Vehicle{Odometer: tt.boughtAt + 20000, PurchasedOn: day(2025, 1, 1), OdometerAtPurchase: tt.boughtAt,
			WarrantyEndsOn: ptr(day(2029, 12, 31)), WarrantyKits: []WarrantyKit{tt.kit}}
		w := v.Warranty(day(2025, 6, 1))
		if len(w.Misses) == 0 {
			t.Fatalf("%s: no miss", tt.name)
		}
		for _, m := range w.Misses {
			if m.Kinds != tt.want {
				t.Errorf("%s: %s miss Kinds = %v, want %v", tt.name, m.Tier, m.Kinds, tt.want)
			}
		}
	}
}

// The service book is judged like the user's own services (the matrix's
// H10–H12): a Full in it past the interval and the grace loses the
// warranty, logging the one missing in between gives it back, and the
// kit's first service is never judged (nothing before it is known).
func TestWarrantyFromServiceBook(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	full := func(id int64, on time.Time, odo int) ServiceRef {
		return ServiceRef{ID: id, PerformedOn: on, Odometer: odo, Tier: TierFull}
	}
	kit := func(services ...ServiceRef) WarrantyKit {
		k := WarrantyKit{KitID: 1, Name: "Oil Service", IntervalDistance: ptr(10000), IntervalMonths: ptr(12), Services: services, Readings: services}
		if len(services) > 0 {
			k.First = &services[0]
		}
		return k
	}
	v := Vehicle{Odometer: 25050, PurchasedOn: d(2025, 6, 1), OdometerAtPurchase: 25000, FirstRegisteredOn: ptr(d(2023, 1, 15)),
		WarrantyEndsOn: ptr(d(2027, 1, 14))}
	today := d(2025, 6, 2)

	// 20 800 after 9 200: 1 600 km past the interval, more than the grace.
	v.WarrantyKits = []WarrantyKit{kit(full(1, d(2023, 8, 1), 9200), full(2, d(2024, 5, 20), 20800))}
	w := v.Warranty(today)
	if w.State != WarrantyLost || len(w.Misses) != 1 {
		t.Fatalf("a Full 1 600 km late in the book: %s %+v, want lost by one", w.State, w.Misses)
	}
	if m := w.Misses[0]; deref(m.DueOdometer) != 19200 || m.Done == nil || m.Done.ID != 2 || m.lostOn.After(v.PurchasedOn) {
		t.Errorf("the miss: due %v, done %+v, lost %s; want 19 200, the 20 800 Full, before the purchase", deref(m.DueOdometer), m.Done, m.lostOn.Format(time.DateOnly))
	}
	// The missing Full at 18 400 logged: back.
	v.WarrantyKits = []WarrantyKit{kit(full(1, d(2023, 8, 1), 9200), full(3, d(2024, 3, 1), 18400), full(2, d(2024, 5, 20), 20800))}
	if w := v.Warranty(today); w.State != WarrantyActive {
		t.Errorf("the missing Full logged: %s %+v, want under warranty", w.State, w.Misses)
	}
	// The book starts with a Full at 11 600: never judged; the next from it.
	v.WarrantyKits = []WarrantyKit{kit(full(1, d(2023, 11, 1), 11600), full(2, d(2024, 9, 20), 21000))}
	if w := v.Warranty(today); w.State != WarrantyActive {
		t.Errorf("the book starting late: %s %+v, want under warranty", w.State, w.Misses)
	}
}

// The kit page's warranty judges each kit from its own first service: a
// kit with a book doesn't move another's Start. Bought at 12 000, the
// Spark Plugs (never logged) are due at the 20 000 milestone; counted from
// the Oil Service's first service (3 000, from the book) they would have
// been due at 10 000, and missed.
func TestKitWarrantyEachFromItsOwnStart(t *testing.T) {
	d := func(y int, m time.Month, dd int) time.Time { return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC) }
	early := ServiceRef{ID: 1, PerformedOn: d(2023, 3, 1), Odometer: 3000, Tier: TierFull}
	oil := WarrantyKit{KitID: 1, Name: "Oil Service", IntervalDistance: ptr(10000), First: &early, Services: []ServiceRef{early}, Readings: []ServiceRef{early}}
	plugs := WarrantyKit{KitID: 2, Name: "Spark Plugs", IntervalDistance: ptr(10000), Readings: []ServiceRef{early}}
	k := Kit{ID: 1, Name: "Oil Service", IntervalDistance: ptr(10000), FirstService: &early, FirstServiceID: 1, LastService: &early, LastFullService: &early,
		VehiclePurchasedOn: d(2025, 6, 1), VehicleOdometerAtPurchase: 12000, VehicleFirstRegisteredOn: ptr(d(2023, 1, 15)),
		VehicleWarrantyEndsOn: ptr(d(2027, 1, 14)), VehicleWarrantyKits: []WarrantyKit{oil, plugs}, WarrantyRequired: true}
	if w := k.Warranty(12100, d(2025, 6, 2)); w.State != WarrantyActive {
		t.Errorf("the Oil Service's page: %s %+v, want under warranty (the plugs due at 20 000)", w.State, w.Misses)
	}
}

// While a vehicle is archived its services aren't judged, however late they
// are: only the day (or reading) its warranty ends counts. Restored, it is
// judged as if it had never been archived.
func TestWarrantyOfAnArchivedVehicle(t *testing.T) {
	v := Vehicle{PurchasedOn: date(2025, 1, 1), DistanceUnit: UnitKm, Odometer: 4000, WarrantyEndsOn: ptr(date(2028, 1, 1)),
		WarrantyKits: []WarrantyKit{{KitID: 1, Name: "Oil", IntervalDistance: ptr(10000), IntervalMonths: ptr(12)}}}
	for _, tc := range []struct {
		name     string
		archived *time.Time
		today    time.Time
		want     WarrantyState
	}{
		{"in use, past its first service", nil, date(2026, 6, 1), WarrantyLost},
		{"archived before that", ptr(date(2025, 9, 1)), date(2026, 6, 1), WarrantyActive},
		{"archived after that", ptr(date(2026, 3, 1)), date(2026, 6, 1), WarrantyActive},
		{"archived, about to end", ptr(date(2025, 9, 1)), date(2027, 12, 20), WarrantySoon},
		{"archived, and ended since", ptr(date(2025, 9, 1)), date(2028, 1, 2), WarrantyEnded},
	} {
		v.ArchivedAt = tc.archived
		k := Kit{VehiclePurchasedOn: v.PurchasedOn, VehicleDistanceUnit: UnitKm, VehicleWarrantyEndsOn: v.WarrantyEndsOn, VehicleWarrantyKits: v.WarrantyKits, VehicleArchived: v.Archived()}
		for of, w := range map[string]Warranty{"it": v.Warranty(tc.today), "its kit": k.Warranty(4000, tc.today)} {
			if w.State != tc.want || (len(w.Misses) > 0) != (tc.want == WarrantyLost) {
				t.Errorf("%s: %s says %s, %d missed; want %s", tc.name, of, w.State, len(w.Misses), tc.want)
			}
		}
	}
}
