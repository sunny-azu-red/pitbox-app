package store_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

// TestImperialItemKeepsItsSystem checks an item counted in fl oz: its
// stock changes add up in fl oz, and once it has history its system can't
// change, refused at In stock (where the unit is picked), while a change
// of kind is refused at Counted in.
func TestImperialItemKeepsItsSystem(t *testing.T) {
	s, ctx := newStore(t)
	oil := mustItem(t, s, stock.ItemInput{Name: "Motor oil", Unit: stock.UnitFlOz, Quantity: 160})
	if err := s.AddMovement(ctx, stock.MovementInput{ItemID: oil, Kind: stock.MoveBought, Delta: 128, TotalPrice: ptr(21.49)}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddMovement(ctx, stock.MovementInput{ItemID: oil, Kind: stock.MoveUsed, Delta: -40}); err != nil {
		t.Fatal(err)
	}
	if it := mustGet(t, s, oil); it.Unit != stock.UnitFlOz || it.Quantity != 248 {
		t.Errorf("oil = %v %s, want 248 fl oz", it.Quantity, it.Unit)
	}
	assertLedger(t, s)

	in := itemV(t, s, oil, stock.ItemInput{Name: "Motor oil", Unit: stock.UnitML, Quantity: 248})
	in.Normalize()
	err := s.UpdateItem(ctx, oil, in, time.Now())
	var conflict *store.ConflictError
	if !errors.As(err, &conflict) || conflict.Field != "quantity" {
		t.Errorf("fl oz to ml: %v, want a conflict at quantity", err)
	}
	wantConflict(t, "fl oz to ml", err, "This item is counted in fl oz, which cannot be changed")
	in = itemV(t, s, oil, stock.ItemInput{Name: "Motor oil", Unit: stock.UnitOz, Quantity: 248})
	in.Normalize()
	err = s.UpdateItem(ctx, oil, in, time.Now())
	if !errors.As(err, &conflict) || conflict.Field != "unit" {
		t.Errorf("fl oz to oz: %v, want a conflict at unit", err)
	}
	if it := mustGet(t, s, oil); it.Unit != stock.UnitFlOz {
		t.Errorf("oil unit = %s, want fl oz", it.Unit)
	}

	// Without history the system may change.
	fresh := mustItem(t, s, stock.ItemInput{Name: "Coolant", Unit: stock.UnitML})
	in = itemV(t, s, fresh, stock.ItemInput{Name: "Coolant", Unit: stock.UnitFlOz})
	in.Normalize()
	if err := s.UpdateItem(ctx, fresh, in, time.Now()); err != nil {
		t.Errorf("ml to fl oz without history: %v", err)
	}
}

// TestLinkImperialShopping checks linking a free-text entry in qt: to an
// item counted in fl oz it keeps its amount, to one in ml the amount is
// dropped, never converted.
func TestLinkImperialShopping(t *testing.T) {
	s, ctx := newStore(t)
	us := mustItem(t, s, stock.ItemInput{Name: "Motor oil", Unit: stock.UnitFlOz})
	metric := mustItem(t, s, stock.ItemInput{Name: "Fork oil", Unit: stock.UnitML})

	free, err := s.AddShopping(ctx, stock.ShoppingInput{FreeText: "motor oil", Quantity: ptr(64.0), Unit: stock.UnitFlOz})
	if err != nil {
		t.Fatal(err)
	}
	entry, dropped, err := s.LinkShopping(ctx, free, cur(t, s, store.WhatShopping, free), us)
	if err != nil || dropped {
		t.Fatalf("link to fl oz item = %d, %v, %v", entry, dropped, err)
	}
	if e, _ := s.GetShopping(ctx, entry); e.Quantity == nil || *e.Quantity != 64 || e.ItemUnit != stock.UnitFlOz {
		t.Errorf("linked entry = %+v, want 64 fl oz", e)
	}

	free, _ = s.AddShopping(ctx, stock.ShoppingInput{FreeText: "fork oil", Quantity: ptr(64.0), Unit: stock.UnitFlOz})
	entry, dropped, err = s.LinkShopping(ctx, free, cur(t, s, store.WhatShopping, free), metric)
	if err != nil || !dropped {
		t.Fatalf("link to ml item = %d, %v, %v; want the fl oz amount dropped", entry, dropped, err)
	}
	if e, _ := s.GetShopping(ctx, entry); e.Quantity != nil {
		t.Errorf("linked entry kept %v, want no amount", *e.Quantity)
	}
	// An amount in fl oz for the ml item is refused, not converted.
	if _, err := s.AddShopping(ctx, stock.ShoppingInput{ItemID: &metric, Quantity: ptr(16.0), Unit: stock.UnitFlOz}); err == nil {
		t.Error("16 fl oz for an ml item was accepted")
	}
}

// TestQuantitySortAcrossSystems checks Sort by Quantity with metric and US
// items: pieces, volumes, weights, and within each by how much there
// really is, so 64 fl oz (1 893 ml) goes between 1 500 ml and 2 000 ml.
func TestQuantitySortAcrossSystems(t *testing.T) {
	s, _ := newStore(t)
	ids := map[int64]string{}
	add := func(label string, in stock.ItemInput) { ids[mustItem(t, s, in)] = label }
	add("pads", stock.ItemInput{Name: "Pads", Unit: stock.UnitPiece, Quantity: 2})
	add("2 L", stock.ItemInput{Name: "Coolant", Unit: stock.UnitML, Quantity: 2000})
	add("64 fl oz", stock.ItemInput{Name: "Motor oil", Unit: stock.UnitFlOz, Quantity: 64})
	add("1.5 L", stock.ItemInput{Name: "Fork oil", Unit: stock.UnitML, Quantity: 1500})
	add("1 lb", stock.ItemInput{Name: "Grease", Unit: stock.UnitOz, Quantity: 16})
	add("500 g", stock.ItemInput{Name: "Paste", Unit: stock.UnitGram, Quantity: 500})
	add("400 g", stock.ItemInput{Name: "Wax", Unit: stock.UnitGram, Quantity: 400})
	for _, tt := range []struct {
		desc bool
		want []string
	}{
		{false, []string{"pads", "1.5 L", "64 fl oz", "2 L", "400 g", "1 lb", "500 g"}},
		{true, []string{"pads", "2 L", "64 fl oz", "1.5 L", "500 g", "1 lb", "400 g"}},
	} {
		var got []string
		for _, it := range mustList(t, s, store.ItemFilter{Sort: store.SortQuantity, Desc: tt.desc}) {
			got = append(got, ids[it.ID])
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("desc=%v: %v, want %v", tt.desc, got, tt.want)
		}
	}
}

// TestItemShownIn checks the unit an item is shown in: saved on create and
// edit, refused by the table for another unit's item, and an item restored
// from a snapshot taken before there was one reads as before (NULL, the
// largest unit that fits). A free-text shopping list entry keeps the unit it
// was typed in until it is linked.
func TestItemShownIn(t *testing.T) {
	s, pool, ctx := newStorePool(t)
	oil := mustItem(t, s, stock.ItemInput{Name: "Motor oil", Unit: stock.UnitFlOz, ShownIn: "qt", Quantity: 160})
	if it := mustGet(t, s, oil); it.ShownIn != "qt" || it.Qty(it.Quantity) != "5 qt" {
		t.Errorf("oil = %q, %s; want shown in qt, 5 qt", it.ShownIn, it.Qty(it.Quantity))
	}
	in := itemV(t, s, oil, stock.ItemInput{Name: "Motor oil", Unit: stock.UnitFlOz, ShownIn: "floz", Quantity: 160, QuantityWas: ptr(160.0)})
	in.Normalize()
	if err := s.UpdateItem(ctx, oil, in, time.Now()); err != nil {
		t.Fatal(err)
	}
	if it := mustGet(t, s, oil); it.ShownIn != "floz" || it.Qty(it.Quantity) != "160 fl oz" {
		t.Errorf("after the edit: %q, %s; want 160 fl oz", it.ShownIn, it.Qty(it.Quantity))
	}
	// The table refuses a unit of another item's kind or system.
	if _, err := s.CreateItem(ctx, stock.ItemInput{Name: "Fork oil", Unit: stock.UnitML, ShownIn: "qt"}); err == nil {
		t.Error("an ml item shown in qt was saved")
	}

	// An item deleted before there was a unit to show it in comes back
	// with none.
	old := mustItem(t, s, stock.ItemInput{Name: "Coolant", Unit: stock.UnitML, ShownIn: "ml", Quantity: 2000})
	trashID, err := s.DeleteItem(ctx, old, cur(t, s, store.WhatItem, old))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE trash SET payload = jsonb_set(payload, '{items,0}', (payload #> '{items,0}') - 'shown_in') WHERE id = $1`, trashID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestoreTrash(ctx, trashID); err != nil {
		t.Fatal(err)
	}
	if it := mustGet(t, s, old); it.ShownIn != "" || it.Qty(it.Quantity) != "2 L" {
		t.Errorf("restored = %q, %s; want none, 2 L", it.ShownIn, it.Qty(it.Quantity))
	}

	free, err := s.AddShopping(ctx, stock.ShoppingInput{FreeText: "coolant", Quantity: ptr(160.0), Unit: stock.UnitFlOz, Shown: "qt"})
	if err != nil {
		t.Fatal(err)
	}
	if e, _ := s.GetShopping(ctx, free); e.Qty(*e.Quantity) != "5 qt" {
		t.Errorf("free-text entry reads %s, want 5 qt", e.Qty(*e.Quantity))
	}
	entry, _, err := s.LinkShopping(ctx, free, cur(t, s, store.WhatShopping, free), oil)
	if err != nil {
		t.Fatal(err)
	}
	if e, _ := s.GetShopping(ctx, entry); e.Qty(*e.Quantity) != "160 fl oz" {
		t.Errorf("linked entry reads %s, want 160 fl oz (its item's unit)", e.Qty(*e.Quantity))
	}
}
