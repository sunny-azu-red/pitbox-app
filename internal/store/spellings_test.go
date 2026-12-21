package store_test

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

// TestSpellings: text that differs from a spelling in use only in case is
// saved in that spelling, the one its suggestion list shows; the record
// being saved and built-in defaults don't count.
func TestSpellings(t *testing.T) {
	s, pool, ctx := newStorePool(t)
	col := func(t *testing.T, sql string, id int64) string {
		t.Helper()
		var v string
		if err := pool.QueryRow(ctx, sql, id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	item := func(t *testing.T, in stock.ItemInput) int64 {
		t.Helper()
		in.Unit = stock.UnitPiece
		return mustItem(t, s, in)
	}

	t.Run("an item's brand, category, location and SKU brands", func(t *testing.T) {
		item(t, stock.ItemInput{Name: "Oil Filter", Brand: "KTM", Category: "Filters", Location: "Garage"})
		id := item(t, stock.ItemInput{Name: "Air Filter", Brand: "ktm", Category: "FILTERS", Location: "garage",
			SKUs: []stock.SKU{{Code: "A1", Kind: stock.SKUOEM, Brand: "ktM"}, {Code: "A2", Kind: stock.SKUOEM, Brand: "motorex"}}})
		got := col(t, `SELECT brand || '|' || category || '|' || location FROM items WHERE id = $1`, id)
		if got != "KTM|Filters|Garage" {
			t.Errorf("item = %q, want the spellings in use", got)
		}
		if got := col(t, `SELECT string_agg(brand, ',' ORDER BY code) FROM item_skus WHERE item_id = $1`, id); got != "KTM,motorex" {
			t.Errorf("SKU brands = %q, want KTM (the item's) and motorex (new)", got)
		}
		if got, _ := s.Locations(ctx); !slices.Equal(got, []string{"Garage"}) {
			t.Errorf("Locations = %v, want one spelling", got)
		}
	})

	t.Run("the only record with a spelling can change its case", func(t *testing.T) {
		in := stock.ItemInput{Name: "Chain Lube", Brand: "motul", Unit: stock.UnitPiece}
		id := item(t, in)
		in.Brand, in.Version = "Motul", cur(t, s, store.WhatItem, id)
		in.Normalize()
		if err := s.UpdateItem(ctx, id, in, time.Now()); err != nil {
			t.Fatal(err)
		}
		if got := col(t, `SELECT brand FROM items WHERE id = $1`, id); got != "Motul" {
			t.Errorf("brand = %q, want Motul", got)
		}
	})

	t.Run("a shop", func(t *testing.T) {
		id := item(t, stock.ItemInput{Name: "Brake Fluid"})
		for _, shop := range []string{"Asfalt Uscat", "ASFALT USCAT"} {
			if err := s.AddMovement(ctx, stock.MovementInput{ItemID: id, Kind: stock.MoveBought, Delta: 1, Supplier: shop}); err != nil {
				t.Fatal(err)
			}
		}
		if got := col(t, `SELECT string_agg(DISTINCT supplier, ',') FROM stock_movements WHERE item_id = $1`, id); got != "Asfalt Uscat" {
			t.Errorf("shops = %q, want Asfalt Uscat twice", got)
		}
		// Edited, a purchase's own shop doesn't count, the other one does.
		ms, err := s.ListMovements(ctx, store.MovementFilter{ItemID: id})
		if err != nil || len(ms) != 2 {
			t.Fatalf("movements = %v, %v", ms, err)
		}
		m := ms[0]
		edit := stock.MovementEdit{Amount: 1, Supplier: "asfalt uscat", OccurredOn: &m.OccurredOn, Version: m.Version}
		if err := s.UpdateMovement(ctx, m.ID, edit); err != nil {
			t.Fatal(err)
		}
		if got := col(t, `SELECT supplier FROM stock_movements WHERE id = $1`, m.ID); got != "Asfalt Uscat" {
			t.Errorf("edited shop = %q, want Asfalt Uscat", got)
		}
	})

	t.Run("a service's workshop shares the purchases' shops", func(t *testing.T) {
		v := mustVehicle(t, s, "KTM 390")
		service := func(workshop string) int64 {
			t.Helper()
			in := stock.ServiceInput{Odometer: ptr(0), VehicleID: v, Title: "Chain clean", Workshop: workshop, PerformedOn: time.Now()}
			in.Normalize()
			id, err := s.CreateService(ctx, in)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		// A purchase's spelling (the subtest above) for a service.
		if got := col(t, `SELECT workshop FROM service_records WHERE id = $1`, service(" asfalt uscat ")); got != "Asfalt Uscat" {
			t.Errorf("workshop = %q, want the purchases' Asfalt Uscat", got)
		}
		// A service's spelling for a purchase.
		service("moto24")
		id := item(t, stock.ItemInput{Name: "Coolant"})
		if err := s.AddMovement(ctx, stock.MovementInput{ItemID: id, Kind: stock.MoveBought, Delta: 1, Supplier: "MOTO24"}); err != nil {
			t.Fatal(err)
		}
		if got := col(t, `SELECT supplier FROM stock_movements WHERE item_id = $1`, id); got != "moto24" {
			t.Errorf("purchase's shop = %q, want the service's moto24", got)
		}
		for name, list := range map[string]func(context.Context) ([]string, error){"Suppliers": s.Suppliers, "Workshops": s.Workshops} {
			if got, err := list(ctx); err != nil || !slices.Equal(got, []string{"Asfalt Uscat", "moto24"}) {
				t.Errorf("%s = %v, %v, want [Asfalt Uscat moto24]", name, got, err)
			}
		}
		// Edited, a service's own workshop doesn't count; an empty one stays empty.
		own := service("Dealer")
		in := stock.ServiceInput{Odometer: ptr(0), VehicleID: v, Title: "Chain clean", Workshop: "DEALER", PerformedOn: time.Now(), Version: cur(t, s, store.WhatService, own)}
		in.Normalize()
		if err := s.UpdateService(ctx, own, in); err != nil {
			t.Fatal(err)
		}
		if got := col(t, `SELECT workshop FROM service_records WHERE id = $1`, own); got != "DEALER" {
			t.Errorf("edited workshop = %q, want DEALER", got)
		}
		if got := col(t, `SELECT workshop FROM service_records WHERE id = $1`, service("")); got != "" {
			t.Errorf("no workshop = %q, want empty", got)
		}
	})

	t.Run("a vehicle's make and model", func(t *testing.T) {
		for i, mm := range [][2]string{{"KTM", "390 Adventure"}, {"ktm", "390 ADVENTURE"}} {
			in := stock.VehicleInput{Name: "Bike " + strconv.Itoa(i), Make: mm[0], Model: mm[1]}
			in.Normalize()
			id, err := s.CreateVehicle(ctx, anchored(in))
			if err != nil {
				t.Fatal(err)
			}
			if got := col(t, `SELECT make || '|' || model FROM vehicles WHERE id = $1`, id); got != "KTM|390 Adventure" {
				t.Errorf("vehicle = %q, want KTM|390 Adventure", got)
			}
		}
	})

	t.Run("a kit's name and a service's title, not the built-in ones", func(t *testing.T) {
		v := mustVehicle(t, s, "KTM 1290")
		kit := func(name string) int64 {
			in := stock.KitInput{VehicleID: v, Name: name}
			in.Normalize()
			id, err := s.CreateKit(ctx, in)
			if err != nil {
				t.Fatal(err)
			}
			return id
		}
		if id := kit("oil service"); col(t, `SELECT name FROM service_kits WHERE id = $1`, id) != "oil service" {
			t.Error("a built-in spelling counted")
		}
		if id := kit("Oil SERVICE"); col(t, `SELECT name FROM service_kits WHERE id = $1`, id) != "oil service" {
			t.Error("the kit name in use didn't")
		}
		in := stock.ServiceInput{Odometer: ptr(0), VehicleID: v, Title: "OIL Service", PerformedOn: time.Now()}
		in.Normalize()
		id, err := s.CreateService(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if got := col(t, `SELECT title FROM service_records WHERE id = $1`, id); got != "oil service" {
			t.Errorf("title = %q, want the kit's oil service", got)
		}
	})

	t.Run("two SKUs of one item take one spelling", func(t *testing.T) {
		id := item(t, stock.ItemInput{Name: "Spark Plug", SKUs: []stock.SKU{{Code: "N1", Kind: stock.SKUOEM, Brand: "ngk"}, {Code: "N2", Kind: stock.SKUOEM, Brand: "NGK"}}})
		if got := col(t, `SELECT string_agg(brand, ',' ORDER BY code) FROM item_skus WHERE item_id = $1`, id); got != "ngk,ngk" {
			t.Errorf("SKU brands = %q, want ngk twice", got)
		}
	})

	t.Run("an update leaves out the record itself, and keeps what it didn't change", func(t *testing.T) {
		in := stock.VehicleInput{Name: "Car", Make: "skoda", Model: "Octavia"}
		in.Normalize()
		car, err := s.CreateVehicle(ctx, anchored(in))
		if err != nil {
			t.Fatal(err)
		}
		in.Make, in.Version = "Skoda", cur(t, s, store.WhatVehicle, car)
		if err := s.UpdateVehicle(ctx, car, anchored(in)); err != nil {
			t.Fatal(err)
		}
		if got := col(t, `SELECT make FROM vehicles WHERE id = $1`, car); got != "Skoda" {
			t.Errorf("make = %q, want Skoda (its own skoda doesn't count)", got)
		}

		kin := stock.KitInput{VehicleID: car, Name: "timing belt"}
		kin.Normalize()
		kit, err := s.CreateKit(ctx, kin)
		if err != nil {
			t.Fatal(err)
		}
		kin.Name, kin.Version = "Timing belt", cur(t, s, store.WhatKit, kit)
		if err := s.UpdateKit(ctx, kit, kin); err != nil {
			t.Fatal(err)
		}
		if got := col(t, `SELECT name FROM service_kits WHERE id = $1`, kit); got != "Timing belt" {
			t.Errorf("kit = %q, want Timing belt", got)
		}

		sin := stock.ServiceInput{Odometer: ptr(0), VehicleID: car, Title: "wipers", PerformedOn: time.Now()}
		sin.Normalize()
		svc, err := s.CreateService(ctx, sin)
		if err != nil {
			t.Fatal(err)
		}
		sin.Title, sin.Version = "Wipers", cur(t, s, store.WhatService, svc)
		if err := s.UpdateService(ctx, svc, sin); err != nil {
			t.Fatal(err)
		}
		if got := col(t, `SELECT title FROM service_records WHERE id = $1`, svc); got != "Wipers" {
			t.Errorf("title = %q, want Wipers", got)
		}

		// Spellings that already differ: an edit that doesn't touch the
		// brand keeps it, whichever the list shows.
		a := item(t, stock.ItemInput{Name: "Brake Disc", Brand: "Brembo"})
		b := item(t, stock.ItemInput{Name: "Brake Hose", Brand: "x"})
		if _, err := pool.Exec(ctx, `UPDATE items SET brand = 'brembo' WHERE id = $1`, b); err != nil {
			t.Fatal(err)
		}
		for _, id := range []int64{a, b} {
			it, err := s.GetItem(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			edit := stock.ItemInput{Name: it.Name, Brand: it.Brand, Unit: it.Unit, Quantity: it.Quantity, Notes: "edited", Version: it.Version}
			edit.Normalize()
			if err := s.UpdateItem(ctx, id, edit, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		if got := col(t, `SELECT string_agg(brand, ',' ORDER BY id) FROM items WHERE id IN ($1, `+strconv.FormatInt(b, 10)+`)`, a); got != "Brembo,brembo" {
			t.Errorf("brands = %q, want both kept", got)
		}
	})

	t.Run("spellings saved before differ: the list's wins", func(t *testing.T) {
		if _, err := pool.Exec(ctx, `UPDATE items SET brand = 'hiflo' WHERE name = 'Oil Filter'`); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE items SET brand = 'Hiflo' WHERE name = 'Air Filter'`); err != nil {
			t.Fatal(err)
		}
		id := item(t, stock.ItemInput{Name: "Fuel Filter", Brand: "HIFLO "})
		if got := col(t, `SELECT brand FROM items WHERE id = $1`, id); got != "Hiflo" {
			t.Errorf("brand = %q, want the Hiflo the list shows", got)
		}
		if got, _ := s.Brands(ctx); !slices.Contains(got, "Hiflo") || slices.Contains(got, "hiflo") {
			t.Errorf("Brands = %v, want Hiflo once", got)
		}
	})
}
