package store_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

// Pages of stock changes and services follow each other without gaps or
// repeats, also where several share a day; the counts and labour total
// match what is listed.
func TestPagingAndTotals(t *testing.T) {
	s, ctx := newStore(t)
	day := func(d int) *time.Time { v := time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC); return &v }
	k390, k1290 := mustVehicle(t, s, "KTM 390"), mustVehicle(t, s, "KTM 1290")
	pads := mustItem(t, s, stock.ItemInput{Name: "Pads", Unit: stock.UnitPiece})
	for i := range 7 {
		// Two a day, so ties are broken by id.
		if err := s.AddMovement(ctx, stock.MovementInput{ItemID: pads, Kind: stock.MoveBought, Delta: 1, OccurredOn: day(1 + i/2)}); err != nil {
			t.Fatal(err)
		}
	}
	labor := 0.0
	for i := range 5 {
		vehicle, cost := k390, ptr(float64(10*(i+1)))
		if i == 4 {
			vehicle, cost = k1290, nil
		} else {
			labor += *cost
		}
		in := stock.ServiceInput{Odometer: ptr(0), VehicleID: vehicle, Title: "Check", PerformedOn: *day(1 + i/2), LaborCost: cost}
		in.Normalize()
		if _, err := s.CreateService(ctx, in); err != nil {
			t.Fatal(err)
		}
	}

	all, err := s.ListMovements(ctx, store.MovementFilter{ItemID: pads})
	if err != nil || len(all) != 7 {
		t.Fatalf("movements = %d, %v", len(all), err)
	}
	var paged []int64
	for off := 0; off < 10; off += 3 {
		page, err := s.ListMovements(ctx, store.MovementFilter{ItemID: pads, Limit: 3, Offset: off})
		if err != nil {
			t.Fatal(err)
		}
		if want := min(3, max(0, 7-off)); len(page) != want {
			t.Errorf("movements at %d: %d, want %d", off, len(page), want)
		}
		for _, m := range page {
			paged = append(paged, m.ID)
		}
	}
	var ids []int64
	for _, m := range all {
		ids = append(ids, m.ID)
	}
	if !slices.Equal(paged, ids) {
		t.Errorf("movement pages = %v, want %v", paged, ids)
	}

	svcs, err := s.ListServices(ctx, store.ServiceFilter{VehicleID: k390})
	if err != nil || len(svcs) != 4 {
		t.Fatalf("services = %d, %v", len(svcs), err)
	}
	var want, got []int64
	for _, r := range svcs {
		want = append(want, r.ID)
	}
	for off := 0; off < 6; off += 2 {
		page, err := s.ListServices(ctx, store.ServiceFilter{VehicleID: k390, Limit: 2, Offset: off})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page {
			got = append(got, r.ID)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("service pages = %v, want %v", got, want)
	}

	for _, tc := range []struct {
		vehicle int64
		count   int
		labor   float64
	}{
		{k390, 4, labor},
		{k1290, 1, 0},
		{0, 5, labor}, // every vehicle
		{k1290 + 100, 0, 0},
	} {
		n, err := s.CountServices(ctx, store.ServiceFilter{VehicleID: tc.vehicle})
		if err != nil || n != tc.count {
			t.Errorf("CountServices(%d) = %d, %v; want %d", tc.vehicle, n, err, tc.count)
		}
		total, err := s.LaborTotal(ctx, store.ServiceFilter{VehicleID: tc.vehicle})
		if err != nil || total != tc.labor {
			t.Errorf("LaborTotal(%d) = %v, %v; want %v", tc.vehicle, total, err, tc.labor)
		}
	}
}

// A vehicle's services split at its purchase day: its own on or after it,
// the previous owners' (the service book) before it. Every vehicle's are
// only their own, whatever Side asks for.
func TestServiceSides(t *testing.T) {
	s, ctx := newStore(t)
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	in := stock.VehicleInput{Name: "Car", Kind: stock.KindCar, Odometer: ptr(112300), OdometerAtPurchase: ptr(112250),
		PurchasedOn: ptr(day(2025, 3, 1)), FirstRegisteredOn: ptr(day(2012, 5, 10))}
	in.Normalize()
	car, err := s.CreateVehicle(ctx, anchored(in))
	if err != nil {
		t.Fatal(err)
	}
	other := mustVehicle(t, s, "KTM 390")
	ids := map[string]int64{}
	for _, c := range []struct {
		title   string
		vehicle int64
		on      time.Time
		odo     int
		labor   *float64
	}{
		{"Book 1", car, day(2020, 6, 1), 90000, ptr(25.0)}, // the previous owner's invoice
		{"Book 2", car, day(2025, 2, 28), 112000, nil},     // the day before the purchase
		{"Own 1", car, day(2025, 3, 1), 112250, ptr(40.0)}, // the purchase day is the user's
		{"Own 2", car, day(2025, 9, 1), 112300, ptr(60.0)},
		{"Other", other, day(2025, 9, 1), 0, ptr(5.0)},
	} {
		svc := stock.ServiceInput{VehicleID: c.vehicle, Title: c.title, PerformedOn: c.on, Odometer: ptr(c.odo), LaborCost: c.labor}
		svc.Normalize()
		if ids[c.title], err = s.CreateService(ctx, svc); err != nil {
			t.Fatalf("%s: %v", c.title, err)
		}
	}
	for _, tc := range []struct {
		name  string
		f     store.ServiceFilter
		want  []string
		labor float64
	}{
		{"both", store.ServiceFilter{VehicleID: car}, []string{"Own 2", "Own 1", "Book 2", "Book 1"}, 125},
		{"own", store.ServiceFilter{VehicleID: car, Side: store.OwnSide}, []string{"Own 2", "Own 1"}, 100},
		{"book", store.ServiceFilter{VehicleID: car, Side: store.BookSide}, []string{"Book 2", "Book 1"}, 25},
		{"book paged", store.ServiceFilter{VehicleID: car, Side: store.BookSide, Limit: 1, Offset: 1}, []string{"Book 1"}, 25}, // all of the book's
		{"every vehicle", store.ServiceFilter{}, []string{"Other", "Own 2", "Own 1"}, 105},                                     // a shared day: the newer first
		{"every vehicle's book", store.ServiceFilter{Side: store.BookSide}, []string{"Other", "Own 2", "Own 1"}, 105},
	} {
		list, err := s.ListServices(ctx, tc.f)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range list {
			got = append(got, r.Title)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: ListServices = %v, want %v", tc.name, got, tc.want)
		}
		count := tc.f
		count.Limit, count.Offset = 0, 0
		all, _ := s.ListServices(ctx, count)
		if n, err := s.CountServices(ctx, tc.f); err != nil || n != len(all) {
			t.Errorf("%s: CountServices = %d, %v; want %d", tc.name, n, err, len(all))
		}
		if total, err := s.LaborTotal(ctx, tc.f); err != nil || total != tc.labor {
			t.Errorf("%s: LaborTotal = %v, %v; want %v", tc.name, total, err, tc.labor)
		}
	}
}

// Visits are a vehicle's services on one day at one workshop (your own
// work, no workshop, a visit of its own): newest day first, then the
// higher reading, then the visit logged last; inside one, the order they
// were logged. Pages count visits, so none is split.
func TestVisitPages(t *testing.T) {
	s, ctx := newStore(t)
	day := func(d int) time.Time { return time.Date(2026, 10, d, 0, 0, 0, 0, time.UTC) }
	k390, k1290 := mustVehicle(t, s, "KTM 390"), mustVehicle(t, s, "KTM 1290")
	// In the order logged: ids 1 to 6.
	for _, sv := range []struct {
		vehicle  int64
		day, odo int
		workshop string
	}{
		{k390, 10, 100, "Moto24"},
		{k390, 10, 110, ""}, // the same day, your own work, a higher reading
		{k390, 10, 100, "Moto24"},
		{k390, 11, 200, ""},
		{k390, 9, 50, "Moto24"},
		{k1290, 10, 100, "Moto24"}, // the same day and workshop, another vehicle
	} {
		in := stock.ServiceInput{Odometer: ptr(sv.odo), VehicleID: sv.vehicle, Title: "Check", PerformedOn: day(sv.day), Workshop: sv.workshop}
		in.Normalize()
		if _, err := s.CreateService(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.ListServices(ctx, store.ServiceFilter{})
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]int64, len(all))
	for i, r := range all {
		ids[i] = r.ID
	}
	slices.Sort(ids)
	logged := map[int64]int{} // service id → the order it was logged in, from 1
	for i, id := range ids {
		logged[id] = i + 1
	}
	// Each visit written as the order its services were logged in.
	written := func(vs []stock.Visit) string {
		var out []string
		for _, v := range vs {
			var one []string
			for _, r := range v.Services {
				one = append(one, strconv.Itoa(logged[r.ID]))
			}
			out = append(out, strings.Join(one, "+"))
		}
		return strings.Join(out, " ")
	}
	for _, tc := range []struct {
		name string
		f    store.ServiceFilter
		want string
	}{
		{"one vehicle", store.ServiceFilter{VehicleID: k390}, "4 2 1+3 5"},
		{"every vehicle", store.ServiceFilter{}, "4 2 6 1+3 5"},
		{"a page", store.ServiceFilter{Limit: 2, Offset: 2}, "6 1+3"},
		{"the last page", store.ServiceFilter{Limit: 2, Offset: 4}, "5"},
		{"past the end", store.ServiceFilter{Limit: 2, Offset: 6}, ""},
	} {
		vs, err := s.ListVisits(ctx, tc.f)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := written(vs); got != tc.want {
			t.Errorf("%s: ListVisits = %q, want %q", tc.name, got, tc.want)
		}
	}
}
