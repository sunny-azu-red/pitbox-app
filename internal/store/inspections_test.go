package store_test

import (
	"errors"
	"testing"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

// An inspection is a kit's own kind of service: only a kit with inspections
// takes one, and to every other rule (the break-in first, the Full's chain,
// the warranty) it is a service with no kit. ListKits leaves it out of
// every field but InspectionsSinceFull.
func TestInspectionsStore(t *testing.T) {
	s, ctx := newStore(t)
	v := mustVehicle(t, s, "KTM 390") // bought new on 1 Jan 2020
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	newKit := func(in stock.KitInput) int64 {
		t.Helper()
		in.VehicleID = v
		in.Normalize()
		id, err := s.CreateKit(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	log := func(kit int64, tier stock.KitTier, on time.Time, odo int) (int64, error) {
		in := stock.ServiceInput{VehicleID: v, KitID: &kit, KitTier: tier, Title: "Filter", PerformedOn: on, Odometer: ptr(odo)}
		in.Normalize()
		return s.CreateService(ctx, in)
	}
	mustLog := func(kit int64, tier stock.KitTier, on time.Time, odo int) int64 {
		t.Helper()
		id, err := log(kit, tier, on, odo)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	var conflict *store.ConflictError

	// A kit without inspections refuses one.
	plain := newKit(stock.KitInput{Name: "Coolant", IntervalMonths: ptr(24)})
	if _, err := log(plain, stock.TierInspection, day(2020, 3, 1), 500); !errors.As(err, &conflict) || conflict.Message != "This kit has no inspections" {
		t.Errorf("an inspection with a kit without: %v, want it refused", err)
	}

	// A kit with a break-in and inspections: an inspection may come before
	// the break-in, which is still the kit's first service.
	kit := newKit(stock.KitInput{Name: "Filter", IntervalDistance: ptr(15000), IntervalMonths: ptr(12), Inspections: 2, BreakInAt: ptr(1000)})
	early := mustLog(kit, stock.TierInspection, day(2020, 2, 1), 400)
	breakIn := mustLog(kit, stock.TierBreakIn, day(2020, 3, 1), 1000)
	i1 := mustLog(kit, stock.TierInspection, day(2020, 5, 1), 5000)
	full := mustLog(kit, stock.TierFull, day(2021, 1, 1), 15000)
	i2 := mustLog(kit, stock.TierInspection, day(2021, 5, 1), 20000)

	k, err := s.GetKit(ctx, kit)
	if err != nil {
		t.Fatal(err)
	}
	if k.Inspections != 2 {
		t.Errorf("inspections = %d, want 2", k.Inspections)
	}
	if k.FirstService == nil || k.FirstService.ID != breakIn || k.FirstServiceID != breakIn {
		t.Errorf("first service = %+v, want the break-in %d (not the inspection %d)", k.FirstService, breakIn, early)
	}
	if k.LastService == nil || k.LastService.ID != full {
		t.Errorf("last service = %+v, want the full %d (not the inspection %d)", k.LastService, full, i2)
	}
	if len(k.InspectionsSinceFull) != 1 || k.InspectionsSinceFull[0].ID != i2 || k.InspectionsSinceFull[0].Tier != stock.TierInspection {
		t.Errorf("inspections since the full = %+v, want only %d (not %d, %d)", k.InspectionsSinceFull, i2, early, i1)
	}
	if got := k.LastDone(); got == nil || got.ID != i2 {
		t.Errorf("last done = %+v, want the inspection %d", got, i2)
	}

	// Restoring an inspection dated before the break-in: it has no place
	// among the kit's services, so nothing keeps it out.
	trash, err := s.DeleteService(ctx, early, cur(t, s, store.WhatService, early))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestoreTrash(ctx, trash); err != nil {
		t.Errorf("restoring an inspection from before the break-in: %v, want it back", err)
	}

	// The kit drops its inspections: an inspection saves unchanged, but a
	// Full made one is refused.
	in := stock.KitInput{VehicleID: v, Name: "Filter", IntervalDistance: ptr(15000), IntervalMonths: ptr(12), BreakInAt: ptr(1000)}
	in.Normalize()
	if err := s.UpdateKit(ctx, kit, kitV(t, s, kit, in)); err != nil {
		t.Fatal(err)
	}
	edit := stock.ServiceInput{VehicleID: v, KitID: &kit, KitTier: stock.TierInspection, Title: "Filter", Notes: "clean", PerformedOn: day(2021, 5, 1), Odometer: ptr(20000)}
	if err := s.UpdateService(ctx, i2, serviceV(t, s, i2, edit)); err != nil {
		t.Errorf("an unchanged inspection: %v, want it saved", err)
	}
	edit = stock.ServiceInput{VehicleID: v, KitID: &kit, KitTier: stock.TierInspection, Title: "Filter", PerformedOn: day(2021, 1, 1), Odometer: ptr(15000)}
	if err := s.UpdateService(ctx, full, serviceV(t, s, full, edit)); !errors.As(err, &conflict) || conflict.Field != "kit_id" {
		t.Errorf("a full made an inspection on a kit without: %v, want it refused", err)
	}
}

// The warranty never reads an inspection: a kit ticked Required by the
// warranty counts its first service and its full ones without them.
func TestInspectionsLeaveTheWarrantyAlone(t *testing.T) {
	s, ctx := newStore(t)
	in := stock.VehicleInput{Name: "Outlander", WarrantyEndsOn: ptr(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))}
	in.Normalize()
	v, err := s.CreateVehicle(ctx, anchored(in))
	if err != nil {
		t.Fatal(err)
	}
	kitIn := stock.KitInput{VehicleID: v, Name: "Air filter", IntervalDistance: ptr(60000), IntervalMonths: ptr(36), Inspections: 2, WarrantyRequired: true}
	kitIn.Normalize()
	kit, err := s.CreateKit(ctx, kitIn)
	if err != nil {
		t.Fatal(err)
	}
	sin := stock.ServiceInput{VehicleID: v, KitID: &kit, KitTier: stock.TierInspection, Title: "Air filter (Inspection)",
		PerformedOn: time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC), Odometer: ptr(20000)}
	sin.Normalize()
	insp, err := s.CreateService(ctx, sin)
	if err != nil {
		t.Fatal(err)
	}
	k, err := s.GetKit(ctx, kit)
	if err != nil {
		t.Fatal(err)
	}
	if len(k.VehicleWarrantyKits) != 1 {
		t.Fatalf("warranty kits = %+v, want the one", k.VehicleWarrantyKits)
	}
	w := k.VehicleWarrantyKits[0]
	if w.First != nil || len(w.Services) != 0 {
		t.Errorf("the warranty's kit: first %+v, services %+v; want neither (the inspection %d is no kit service to it)", w.First, w.Services, insp)
	}
	var read bool
	for _, r := range w.Readings {
		read = read || r.ID == insp
	}
	if !read {
		t.Errorf("readings %+v leave out the inspection %d: it still dates a reading, as a service with no kit does", w.Readings, insp)
	}
}
