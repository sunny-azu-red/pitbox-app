package store_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

func TestVehicles(t *testing.T) {
	s, ctx := newStore(t)
	id := mustVehicle(t, s, "KTM 390")

	dup := stock.VehicleInput{Name: "ktm 390"}
	dup.Normalize()
	var conflict *store.ConflictError
	if _, err := s.CreateVehicle(ctx, anchored(dup)); !errors.As(err, &conflict) || conflict.Field != "name" {
		t.Fatalf("duplicate name: want ConflictError, got %v", err)
	}

	// An edit leaves the odometer (Odometer is Add vehicle's): it changes
	// with SetOdometer.
	upd := stock.VehicleInput{Name: "KTM 390 Duke", Kind: stock.KindMotorcycle, Make: "KTM", Year: ptr(2021), Color: "#ff6600", Odometer: ptr(12000)}
	if err := s.UpdateVehicle(ctx, id, anchored(vehicleV(t, s, id, upd))); err != nil {
		t.Fatal(err)
	}
	v, err := s.GetVehicle(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if v.Name != "KTM 390 Duke" || *v.Year != 2021 || v.Odometer != 0 || v.Subtitle() != "KTM (2021)" {
		t.Errorf("vehicle = %+v", v)
	}
	if err := s.SetOdometer(ctx, id, 12500); err != nil {
		t.Fatal(err)
	}

	itemID := mustItem(t, s, stock.ItemInput{Name: "Oil Filter", Unit: stock.UnitPiece, VehicleIDs: []int64{id}})
	list, _ := s.ListVehicles(ctx)
	if len(list) != 1 || list[0].ItemCount != 1 || list[0].Odometer != 12500 {
		t.Errorf("list = %+v", list)
	}

	if _, err := s.DeleteVehicle(ctx, id, cur(t, s, store.WhatVehicle, id)); err != nil {
		t.Fatal(err)
	}
	if it := mustGet(t, s, itemID); len(it.VehicleIDs) != 0 {
		t.Errorf("item should be untagged after vehicle delete, got %v", it.VehicleIDs)
	}
	if _, err := s.GetVehicle(ctx, id); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
	if _, err := s.DeleteVehicle(ctx, id, cur(t, s, store.WhatVehicle, id)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("double delete: want ErrNotFound, got %v", err)
	}
}

func TestVehicleCountsActiveItems(t *testing.T) {
	s, ctx := newStore(t)
	k390 := mustVehicle(t, s, "KTM 390")
	mustItem(t, s, stock.ItemInput{Name: "Pads", Unit: stock.UnitPiece, VehicleIDs: []int64{k390}})
	old := mustItem(t, s, stock.ItemInput{Name: "Old pads", Unit: stock.UnitPiece, VehicleIDs: []int64{k390}})
	if _, err := s.ArchiveItem(ctx, old, cur(t, s, store.WhatItem, old)); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.GetVehicle(ctx, k390); v.ItemCount != 1 {
		t.Errorf("item count = %d, want 1", v.ItemCount)
	}
}

func TestOdometerGuards(t *testing.T) {
	s, ctx := newStore(t)
	odo := 10000
	vin := stock.VehicleInput{Name: "KTM 390", Odometer: &odo}
	vin.Normalize()
	v, err := s.CreateVehicle(ctx, anchored(vin))
	if err != nil {
		t.Fatal(err)
	}
	day := func(d int) time.Time { return time.Date(2026, 9, d, 0, 0, 0, 0, time.UTC) }
	service := func(on time.Time, odo int) (int64, error) {
		in := stock.ServiceInput{VehicleID: v, Title: "Check", PerformedOn: on, Odometer: &odo}
		in.Normalize()
		return s.CreateService(ctx, in)
	}
	if _, err := service(day(10), 12000); err != nil {
		t.Fatal(err)
	}
	var conflict *store.ConflictError
	tests := []struct {
		name string
		on   time.Time
		odo  int
		ok   bool
	}{
		{"later and higher", day(20), 13000, true},
		{"later but lower", day(25), 11000, false},
		{"earlier and lower", day(1), 11000, true},
		{"earlier but higher", day(5), 12500, false},
		{"same day, either way", day(10), 11900, true},
	}
	for _, tt := range tests {
		_, err := service(tt.on, tt.odo)
		if tt.ok && err != nil {
			t.Errorf("%s: %v", tt.name, err)
		}
		if !tt.ok && (!errors.As(err, &conflict) || conflict.Field != "odometer") {
			t.Errorf("%s: want odometer conflict, got %v", tt.name, err)
		}
	}

	// The vehicle's reading can't go below a service's, but other edits
	// still save while it stays as it is.
	if err := s.SetOdometer(ctx, v, 12500); !errors.As(err, &conflict) || !strings.Contains(conflict.Message, "13\u202f000 km") {
		t.Errorf("lower than a service: want conflict naming 13,000 km, got %v", err)
	}
	if err := s.SetOdometer(ctx, v, 13500); err != nil {
		t.Fatal(err)
	}
	upd := vin
	upd.Name = "KTM 390 Duke"
	if err := s.UpdateVehicle(ctx, v, anchored(vehicleV(t, s, v, upd))); err != nil {
		t.Errorf("rename: %v", err)
	}
}

// The edit form has no odometer: an update leaves the reading as it is,
// also one set after the form was opened, whatever the input holds.
func TestVehicleUpdateLeavesTheOdometer(t *testing.T) {
	s, ctx := newStore(t)
	odo := 10000
	in := stock.VehicleInput{Name: "KTM 390", Odometer: &odo}
	in.Normalize()
	id, err := s.CreateVehicle(ctx, anchored(in))
	if err != nil {
		t.Fatal(err)
	}
	// The edit form was opened at 10,000; meanwhile the reading went to 12,000.
	if err := s.SetOdometer(ctx, id, 12000); err != nil {
		t.Fatal(err)
	}
	in.Plate = "B-123"
	if err := s.UpdateVehicle(ctx, id, anchored(vehicleV(t, s, id, in))); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.GetVehicle(ctx, id); v.Odometer != 12000 || v.Plate != "B-123" {
		t.Errorf("vehicle = %+v", v)
	}
	// The purchase reading can't go above it.
	in.OdometerAtPurchase = ptr(12001)
	var conflict *store.ConflictError
	if err := s.UpdateVehicle(ctx, id, anchored(vehicleV(t, s, id, in))); !errors.As(err, &conflict) || conflict.Field != "odometer_at_purchase" {
		t.Errorf("purchase above the odometer: want conflict, got %v", err)
	}
}

func TestVehicleMakesAndModels(t *testing.T) {
	s, ctx := newStore(t)
	makes, err := s.Makes(ctx)
	if err != nil || len(makes) != 0 {
		t.Fatalf("want empty makes, got %v (err %v)", makes, err)
	}
	models, err := s.Models(ctx)
	if err != nil || len(models) != 0 {
		t.Fatalf("want empty models, got %v (err %v)", models, err)
	}

	for _, v := range []stock.VehicleInput{
		{Name: "Bike 1", Make: "KTM", Model: "390 Adventure"},
		{Name: "Bike 2", Make: "KTM", Model: "1290 Super Adventure S"},
		{Name: "Car", Make: "Mitsubishi", Model: "Outlander PHEV"},
		{Name: "Blank", Make: "", Model: ""},
	} {
		v.Normalize()
		if _, err := s.CreateVehicle(ctx, anchored(v)); err != nil {
			t.Fatal(err)
		}
	}

	gotMakes, err := s.Makes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantMakes := []string{"KTM", "Mitsubishi"}
	if !slices.Equal(gotMakes, wantMakes) {
		t.Errorf("Makes = %v, want %v", gotMakes, wantMakes)
	}

	gotModels, err := s.Models(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantModels := []string{"1290 Super Adventure S", "390 Adventure", "Outlander PHEV"}
	if !slices.Equal(gotModels, wantModels) {
		t.Errorf("Models = %v, want %v", gotModels, wantModels)
	}
}

func TestVehiclePurchaseBaseline(t *testing.T) {
	s, ctx := newStore(t)
	pDate := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	purchaseOdo := 0
	currentOdo := 1000
	in := stock.VehicleInput{
		Name:               "GreyJoy",
		Kind:               stock.KindMotorcycle,
		PurchasedOn:        &pDate,
		OdometerAtPurchase: &purchaseOdo,
		Odometer:           &currentOdo,
	}
	in.Normalize()
	id, err := s.CreateVehicle(ctx, anchored(in))
	if err != nil {
		t.Fatalf("CreateVehicle: %v", err)
	}

	v, err := s.GetVehicle(ctx, id)
	if err != nil {
		t.Fatalf("GetVehicle: %v", err)
	}
	if !v.PurchasedOn.Equal(pDate) {
		t.Errorf("PurchasedOn = %v, want %v", v.PurchasedOn, pDate)
	}
	if v.OdometerAtPurchase != 0 {
		t.Errorf("OdometerAtPurchase = %v, want 0", v.OdometerAtPurchase)
	}

	// ListVehicles also scans them
	list, err := s.ListVehicles(ctx)
	if err != nil {
		t.Fatalf("ListVehicles: %v", err)
	}
	if len(list) != 1 || !list[0].PurchasedOn.Equal(pDate) || list[0].OdometerAtPurchase != 0 {
		t.Fatalf("ListVehicles = %+v", list)
	}

	// Create a kit for this vehicle
	kitID, err := s.CreateKit(ctx, stock.KitInput{
		VehicleID:        id,
		Name:             "Valve check",
		IntervalDistance: ptr(15000),
	})
	if err != nil {
		t.Fatalf("CreateKit: %v", err)
	}
	kit, err := s.GetKit(ctx, kitID)
	if err != nil {
		t.Fatalf("GetKit: %v", err)
	}
	if !kit.VehiclePurchasedOn.Equal(pDate) {
		t.Errorf("kit.VehiclePurchasedOn = %v, want %v", kit.VehiclePurchasedOn, pDate)
	}
	if kit.VehicleOdometerAtPurchase != 0 {
		t.Errorf("kit.VehicleOdometerAtPurchase = %v, want 0", kit.VehicleOdometerAtPurchase)
	}
	// Reminders count from 0 km: at 1000 km, 14000 km left -> DueOK
	due := kit.Due(v.Odometer, time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC))
	if due.State != stock.DueOK || due.DistanceLeft == nil || *due.DistanceLeft != 14000 {
		t.Errorf("kit.Due = %+v, want DueOK with 14000 km left", due)
	}

	// Log a service at 5000 km on 2026-06-01
	svcDate := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	svcOdo := 5000
	_, err = s.CreateService(ctx, stock.ServiceInput{
		VehicleID:   id,
		Title:       "Oil service",
		PerformedOn: svcDate,
		Odometer:    &svcOdo,
	})
	if err != nil {
		t.Fatalf("CreateService: %v", err)
	}

	// Try to update OdometerAtPurchase higher than the service reading (5000 km)
	badOdo := 6000
	upd := vehicleV(t, s, id, stock.VehicleInput{
		Name:               "GreyJoy",
		Kind:               stock.KindMotorcycle,
		PurchasedOn:        &pDate,
		OdometerAtPurchase: &badOdo,
		Odometer:           &svcOdo,
	})
	var conflict *store.ConflictError
	if err := s.UpdateVehicle(ctx, id, anchored(upd)); !errors.As(err, &conflict) || conflict.Field != "odometer_at_purchase" {
		t.Errorf("want ConflictError for odometer_at_purchase > service odometer, got %v", err)
	}

	// Try to update PurchasedOn later than the service date (2026-06-01)
	badDate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	upd = vehicleV(t, s, id, stock.VehicleInput{
		Name:               "GreyJoy",
		Kind:               stock.KindMotorcycle,
		PurchasedOn:        &badDate,
		OdometerAtPurchase: &purchaseOdo,
		Odometer:           &svcOdo,
	})
	if err := s.UpdateVehicle(ctx, id, anchored(upd)); !errors.As(err, &conflict) || conflict.Field != "purchased_on" {
		t.Errorf("want ConflictError for purchased_on > service date, got %v", err)
	}

	// Good update: earlier date and valid odometer
	goodDate := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	upd = stock.VehicleInput{
		Name:               "GreyJoy",
		Kind:               stock.KindMotorcycle,
		Color:              "#f97316",
		PurchasedOn:        &goodDate,
		OdometerAtPurchase: &purchaseOdo,
		Odometer:           &svcOdo,
	}
	upd.Normalize()
	if err := s.UpdateVehicle(ctx, id, anchored(vehicleV(t, s, id, upd))); err != nil {
		t.Fatalf("good UpdateVehicle: %v", err)
	}
	v, _ = s.GetVehicle(ctx, id)
	if !v.PurchasedOn.Equal(goodDate) {
		t.Errorf("updated PurchasedOn = %v, want %v", v.PurchasedOn, goodDate)
	}

	// Trash and restore on a standalone vehicle preserves purchased_on and odometer_at_purchase
	standalone := stock.VehicleInput{
		Name:               "KillJoy",
		Kind:               stock.KindMotorcycle,
		Color:              "#2563eb",
		PurchasedOn:        &goodDate,
		OdometerAtPurchase: &purchaseOdo,
	}
	standalone.Normalize()
	sID, err := s.CreateVehicle(ctx, anchored(standalone))
	if err != nil {
		t.Fatalf("CreateVehicle standalone: %v", err)
	}
	vStand, _ := s.GetVehicle(ctx, sID)
	trashID, err := s.DeleteVehicle(ctx, sID, vStand.Version)
	if err != nil {
		t.Fatalf("DeleteVehicle: %v", err)
	}
	if _, err := s.RestoreTrash(ctx, trashID); err != nil {
		t.Fatalf("RestoreTrash: %v", err)
	}
	vStand, err = s.GetVehicle(ctx, sID)
	if err != nil {
		t.Fatalf("GetVehicle after restore: %v", err)
	}
	if !vStand.PurchasedOn.Equal(goodDate) || vStand.OdometerAtPurchase != 0 {
		t.Errorf("restored vehicle = %+v", vStand)
	}
}

// Services from before the purchase (the service book): dated from the
// first registration to the day before the purchase, read at or below the
// purchase reading, with parts from stock and labour like the user's own
// (the previous owner's invoice), and they leave the odometer alone. A vehicle bought new has none. The vehicle form keeps every
// service on its side of the purchase: the purchase can't move before the
// book's last service or below its highest reading, the first registration
// can't move after its first, and the vehicle can't become one bought new.
// Deleted and restored, a book service comes back, with its parts and
// labour; an own service with parts may move across the purchase and back.
func TestServiceBookServices(t *testing.T) {
	s, ctx := newStore(t)
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	carIn := stock.VehicleInput{Name: "Car", Kind: stock.KindCar, Odometer: ptr(112300), OdometerAtPurchase: ptr(112250),
		PurchasedOn: ptr(day(2025, 3, 1)), FirstRegisteredOn: ptr(day(2012, 5, 10))}
	carIn.Normalize()
	car, err := s.CreateVehicle(ctx, anchored(carIn))
	if err != nil {
		t.Fatal(err)
	}
	filter := mustItem(t, s, stock.ItemInput{Name: "Oil filter", Unit: stock.UnitPiece, Quantity: 3})
	svc := func(on time.Time, odo int) stock.ServiceInput {
		in := stock.ServiceInput{VehicleID: car, Title: "Service book stamp", PerformedOn: on, Odometer: ptr(odo)}
		in.Normalize()
		return in
	}
	var conflict *store.ConflictError
	refused := func(what, field string, err error) {
		t.Helper()
		if !errors.As(err, &conflict) || conflict.Field != field {
			t.Errorf("%s: %v, want it refused on %s", what, err, field)
		}
	}

	stamp, err := s.CreateService(ctx, svc(day(2024, 3, 20), 105500))
	if err != nil {
		t.Fatalf("a stamp from the book: %v, want it saved", err)
	}
	if _, err := s.CreateService(ctx, svc(day(2025, 2, 28), 112250)); err != nil {
		t.Errorf("the day before the purchase at its reading: %v, want it saved", err)
	}
	if v, _ := s.GetVehicle(ctx, car); v.Odometer != 112300 {
		t.Errorf("odometer after the book's services: %d, want 112 300 (left alone)", v.Odometer)
	}
	_, err = s.CreateService(ctx, svc(day(2012, 5, 9), 10))
	refused("before the first registration", "performed_on", err)
	_, err = s.CreateService(ctx, svc(day(2024, 6, 1), 112251))
	refused("above the purchase reading", "odometer", err)
	invoice := svc(day(2024, 6, 1), 108000)
	invoice.LaborCost = ptr(80.0)
	invoice.Parts = []stock.KitLineInput{{ItemID: filter, Quantity: 1}}
	invoiced, err := s.CreateService(ctx, invoice)
	if err != nil {
		t.Fatalf("an invoice from the book, with labour and parts: %v, want it saved", err)
	}
	if it := mustGet(t, s, filter); it.Quantity != 2 {
		t.Errorf("the filter's stock: %v, want 2 (one taken)", it.Quantity)
	}
	if got, _ := s.GetService(ctx, invoiced); got.LaborCost == nil || *got.LaborCost != 80 || len(got.Parts) != 1 {
		t.Errorf("the invoice: labour %v, %d parts; want 80 and 1", got.LaborCost, len(got.Parts))
	}
	assertLedger(t, s)

	// An own service with parts moves before the purchase and back,
	// keeping them.
	own := svc(day(2025, 4, 1), 113000)
	own.Parts = []stock.KitLineInput{{ItemID: filter, Quantity: 1}}
	ownID, err := s.CreateService(ctx, own)
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []struct {
		on  time.Time
		odo int
	}{{day(2025, 1, 10), 111000}, {day(2025, 4, 1), 113000}} {
		own.PerformedOn, own.Odometer = at.on, ptr(at.odo)
		if err := s.UpdateService(ctx, ownID, serviceV(t, s, ownID, own)); err != nil {
			t.Errorf("an own service with parts moved to %s: %v, want it saved", at.on.Format(time.DateOnly), err)
		}
		if it := mustGet(t, s, filter); it.Quantity != 1 {
			t.Errorf("the filter's stock after the move to %s: %v, want 1", at.on.Format(time.DateOnly), it.Quantity)
		}
	}

	// The vehicle form keeps each service on its side.
	edit := func(purchased time.Time, odo int, registered *time.Time) error {
		in := carIn
		in.PurchasedOn, in.OdometerAtPurchase, in.FirstRegisteredOn = ptr(purchased), ptr(odo), registered
		in.Odometer = ptr(113000)
		return s.UpdateVehicle(ctx, car, anchored(vehicleV(t, s, car, in)))
	}
	refused("the purchase on the book's last day", "purchased_on", edit(day(2025, 2, 28), 112250, ptr(day(2012, 5, 10))))
	refused("the purchase after the own service", "purchased_on", edit(day(2025, 4, 2), 112250, ptr(day(2012, 5, 10))))
	refused("the purchase reading below the book's", "odometer_at_purchase", edit(day(2025, 3, 1), 112000, ptr(day(2012, 5, 10))))
	refused("the purchase reading above the own service's", "odometer_at_purchase", edit(day(2025, 3, 1), 113001, ptr(day(2012, 5, 10))))
	refused("first registered after the book's first", "first_registered_on", edit(day(2025, 3, 1), 112250, ptr(day(2024, 3, 21))))
	newIn := carIn
	newIn.Bought, newIn.FirstRegisteredOn, newIn.OdometerAtPurchase = stock.BoughtNew, nil, ptr(0)
	newIn.Odometer = ptr(113000)
	refused("bought new", "bought", s.UpdateVehicle(ctx, car, vehicleV(t, s, car, newIn)))
	if err := edit(day(2025, 3, 2), 112300, ptr(day(2024, 3, 20))); err != nil {
		t.Errorf("the purchase a day later, the registration on the book's first day: %v, want it saved", err)
	}

	// Deleted and restored: back. A vehicle bought new has none.
	trash, err := s.DeleteService(ctx, stamp, cur(t, s, store.WhatService, stamp))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestoreTrash(ctx, trash); err != nil {
		t.Errorf("restoring the stamp: %v, want it back", err)
	}
	trash, err = s.DeleteService(ctx, invoiced, cur(t, s, store.WhatService, invoiced))
	if err != nil {
		t.Fatal(err)
	}
	if it := mustGet(t, s, filter); it.Quantity != 2 {
		t.Errorf("the filter after deleting the invoice: %v, want 2 (back in stock)", it.Quantity)
	}
	if _, err := s.RestoreTrash(ctx, trash); err != nil {
		t.Errorf("restoring the invoice: %v, want it back", err)
	}
	if got, _ := s.GetService(ctx, invoiced); got.LaborCost == nil || *got.LaborCost != 80 || len(got.Parts) != 1 || mustGet(t, s, filter).Quantity != 1 {
		t.Errorf("the invoice restored: labour %v, %d parts, the filter at %v; want 80, 1 and 1", got.LaborCost, len(got.Parts), mustGet(t, s, filter).Quantity)
	}
	assertLedger(t, s)
	bike := mustVehicle(t, s, "GreyJoy") // bought new on 1 Jan 2020
	in := svc(day(2019, 12, 1), 0)
	in.VehicleID = bike
	_, err = s.CreateService(ctx, in)
	refused("before the purchase of a vehicle bought new", "performed_on", err)
}

// A VIN finds one vehicle: one another vehicle has, archived or not, is
// refused, naming it; two saves at once can't both take it; empty VINs are
// many. A deleted vehicle whose VIN was taken since doesn't restore.
func TestVehicleVINUnique(t *testing.T) {
	s, ctx := newStore(t)
	withVIN := func(name, vin string) stock.VehicleInput {
		in := stock.VehicleInput{Name: name, VIN: vin}
		in.Normalize()
		return anchored(in)
	}
	grey, err := s.CreateVehicle(ctx, withVIN("GreyJoy", "VBKTEST0123456789"))
	if err != nil {
		t.Fatal(err)
	}
	mustVehicle(t, s, "Pedal")
	mustVehicle(t, s, "Bike") // a second one without a VIN
	conflict := func(what string, err error, want string) {
		t.Helper()
		var c *store.ConflictError
		if !errors.As(err, &c) || c.Field != "vin" || c.Message != want {
			t.Errorf("%s: %v, want %q on vin", what, err, want)
		}
	}
	_, err = s.CreateVehicle(ctx, withVIN("LittleJoy", "vbktest0123456789"))
	conflict("a new vehicle", err, "GreyJoy has this VIN already")
	little, err := s.CreateVehicle(ctx, withVIN("LittleJoy", "VBKTEST1234567890"))
	if err != nil {
		t.Fatal(err)
	}
	conflict("an edit", s.UpdateVehicle(ctx, little, vehicleV(t, s, little, withVIN("LittleJoy", "VBKTEST0123456789"))),
		"GreyJoy has this VIN already")
	if err := s.UpdateVehicle(ctx, little, vehicleV(t, s, little, withVIN("LittleJoy", "VBKTEST1234567890"))); err != nil {
		t.Errorf("saving its own VIN again: %v", err)
	}
	if err := s.ArchiveVehicle(ctx, grey, cur(t, s, store.WhatVehicle, grey)); err != nil {
		t.Fatal(err)
	}
	_, err = s.CreateVehicle(ctx, withVIN("KillJoy", "VBKTEST0123456789"))
	conflict("an archived vehicle's VIN", err, "GreyJoy has this VIN already")

	// Two at once: one saves, the other is refused by the index.
	errs := make(chan error, 2)
	for _, name := range []string{"Twin A", "Twin B"} {
		go func() {
			_, err := s.CreateVehicle(ctx, withVIN(name, "VBKTEST2345678901"))
			errs <- err
		}()
	}
	var saved int
	for range 2 {
		var c *store.ConflictError
		switch err := <-errs; {
		case err == nil:
			saved++
		case errors.As(err, &c) && c.Field == "vin":
		default:
			t.Errorf("two at once: %v", err)
		}
	}
	if saved != 1 {
		t.Errorf("two at once: %d saved, want 1", saved)
	}

	// Deleted, its VIN taken, it doesn't come back until that changes.
	trashID, err := s.DeleteVehicle(ctx, little, cur(t, s, store.WhatVehicle, little))
	if err != nil {
		t.Fatal(err)
	}
	taker, err := s.CreateVehicle(ctx, withVIN("NewJoy", "VBKTEST1234567890"))
	if err != nil {
		t.Fatal(err)
	}
	var c *store.ConflictError
	if _, err := s.RestoreTrash(ctx, trashID); !errors.As(err, &c) || !strings.Contains(c.Message, "NewJoy has its VIN VBKTEST1234567890 now") {
		t.Errorf("restore into a taken VIN: %v", err)
	}
	if err := s.UpdateVehicle(ctx, taker, vehicleV(t, s, taker, withVIN("NewJoy", ""))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestoreTrash(ctx, trashID); err != nil {
		t.Errorf("restore once the VIN is free: %v", err)
	}
}
