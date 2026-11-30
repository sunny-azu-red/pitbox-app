package store_test

import (
	"errors"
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
