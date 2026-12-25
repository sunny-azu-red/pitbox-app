package store_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

// spentThisYear is the dashboard's figure on today, for every vehicle.
func spentThisYear(t *testing.T, s *store.Store, today time.Time) float64 {
	t.Helper()
	spent, err := s.Spent(context.Background(), today)
	if err != nil {
		t.Fatal(err)
	}
	return stock.SpentIn(spent, today.Year(), 0)
}

func TestSpent(t *testing.T) {
	s, ctx := newStore(t)
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	today := day(2030, 3, 10)
	vehicle := func(name string, bought time.Time) int64 {
		in := stock.VehicleInput{Name: name, PurchasedOn: &bought, FirstRegisteredOn: ptr(day(2019, 1, 1))}
		in.Normalize()
		id, err := s.CreateVehicle(ctx, anchored(in))
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b := vehicle("Falcon", day(2028, 6, 1)), vehicle("Lark", day(2020, 1, 1))
	item := func(name string, vehicles ...int64) int64 {
		return mustItem(t, s, stock.ItemInput{Name: name, Unit: stock.UnitPiece, VehicleIDs: vehicles})
	}
	buy := func(id int64, on time.Time, price *float64) {
		t.Helper()
		if err := s.AddMovement(ctx, stock.MovementInput{ItemID: id, Kind: stock.MoveBought, Delta: 4, TotalPrice: price, OccurredOn: &on}); err != nil {
			t.Fatal(err)
		}
	}
	service := func(v int64, on time.Time, labour *float64, parts ...int64) {
		t.Helper()
		in := stock.ServiceInput{Odometer: ptr(0), VehicleID: v, Title: "Work", PerformedOn: on, LaborCost: labour}
		for _, p := range parts {
			in.Parts = append(in.Parts, stock.KitLineInput{ItemID: p, Quantity: 1})
		}
		if _, err := s.CreateService(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	check := func(what string, want ...string) {
		t.Helper()
		spent, err := s.Spent(ctx, today)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, sp := range spent {
			who := map[int64]string{0: "shared", a: "Falcon", b: "Lark"}[sp.VehicleID]
			got = append(got, fmt.Sprintf("%s %s %g+%g book %g", sp.Day.Format(time.DateOnly), who, sp.Items, sp.Labour, sp.Book))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", what, got, want)
		}
	}
	check("nothing yet")

	mine, both, general, booked := item("Chain", a), item("Oil", a, b), item("Rags"), item("Old filter", b)
	buy(mine, day(2029, 1, 1), ptr(10.0))
	buy(both, day(2029, 1, 1), ptr(3.0))
	buy(general, day(2029, 1, 1), ptr(4.0))
	buy(mine, today, ptr(20.0))
	buy(mine, day(2030, 3, 11), ptr(1000.0)) // tomorrow doesn't count yet
	buy(mine, day(2029, 2, 1), ptr(0.0))     // a gift
	buy(mine, day(2029, 2, 1), nil)
	service(a, day(2029, 1, 1), ptr(50.0), mine)   // its part was paid for when bought
	service(a, day(2028, 6, 1), ptr(60.0))         // the day it was bought is the user's own
	service(a, day(2030, 3, 11), ptr(1000.0))      // tomorrow
	buy(booked, day(2027, 5, 1), ptr(30.0))        // the invoice's part, whatever it is tagged with now
	buy(both, day(2027, 5, 1), ptr(8.0))           // on that day, but no part of it
	service(a, day(2027, 5, 1), ptr(70.0), booked) // from the book
	service(a, day(2027, 5, 1), nil, booked)       // twice that day: the purchase still counts once
	service(b, day(2026, 5, 1), ptr(5.0))          // Lark was the user's then
	want := []string{
		"2026-05-01 Lark 0+5 book 0",
		"2027-05-01 shared 8+0 book 0",
		"2027-05-01 Falcon 0+0 book 100",
		"2028-06-01 Falcon 0+60 book 0",
		"2029-01-01 shared 7+0 book 0",
		"2029-01-01 Falcon 10+50 book 0",
		"2030-03-10 Falcon 20+0 book 0",
	}
	check("all", want...)

	// Archived, they cost what they did.
	if _, err := s.ArchiveItem(ctx, mine, cur(t, s, store.WhatItem, mine)); err != nil {
		t.Fatal(err)
	}
	if err := s.ArchiveVehicle(ctx, a, cur(t, s, store.WhatVehicle, a)); err != nil {
		t.Fatal(err)
	}
	check("archived", want...)
}
