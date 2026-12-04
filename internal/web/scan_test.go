package web

import (
	"context"
	"net/http"
	"testing"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

// barcodeItem adds an item with a barcode, for the vehicles given.
func barcodeItem(t *testing.T, a *testApp, name, code string, vehicles ...int64) int64 {
	t.Helper()
	in := stock.ItemInput{Name: name, Unit: stock.UnitPiece, VehicleIDs: vehicles, SKUs: []stock.SKU{{Code: code, Kind: stock.SKUBarcode}}}
	in.Normalize()
	id, err := a.store.CreateItem(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// A scan opens the item with that barcode, also one for another vehicle
// than the one worked on, or archived; its UPC-A form finds its EAN-13.
// Anything else is a search for it: the digits in notes or in a part
// number never open an item.
func TestScanOpensTheItem(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()
	k390, k1290 := a.seed()
	coolant := barcodeItem(t, a, "Coolant", "7611197108900", k1290)
	expectRedirect(t, a.get("/stock?scan=7611197108900"), itemPath(coolant))
	expectRedirect(t, a.get("/stock?scan=7611+197108+900"), itemPath(coolant))
	expectRedirect(t, a.getWorking("/stock?scan=7611197108900", itoa(k390)), itemPath(coolant))
	upc := barcodeItem(t, a, "Chain lube", "0036000291452")
	expectRedirect(t, a.get("/stock?scan=036000291452"), itemPath(upc))
	if _, err := a.store.ArchiveItem(ctx, upc, cur(t, a.store, store.WhatItem, upc)); err != nil {
		t.Fatal(err)
	}
	expectRedirect(t, a.get("/stock?scan=036000291452"), itemPath(upc))

	// The barcode opens its item, though a part number has the digits too.
	pads := barcodeItem(t, a, "Pads", "4006381333931")
	for _, in := range []stock.ItemInput{
		{Name: "Pads (old)", Unit: stock.UnitPiece, SKUs: []stock.SKU{{Code: "4006381333931", Kind: stock.SKUOEM}}},
		{Name: "Grease", Unit: stock.UnitPiece, Notes: "Replaces 5901234123457"},
	} {
		in.Normalize()
		if _, err := a.store.CreateItem(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	expectRedirect(t, a.get("/stock?scan=4006381333931"), itemPath(pads))
	// The digits only in notes: a search, which lists it.
	expectRedirect(t, a.get("/stock?scan=5901234123457"), "/stock?q=5901234123457")
	expect(t, a.get("/stock?q=5901234123457"), http.StatusOK, "Grease")

	// None: a search that offers a new item with it.
	expectRedirect(t, a.get("/stock?scan=9501101530003"), "/stock?q=9501101530003")
	rec := a.get("/stock?q=9501101530003")
	expect(t, rec, http.StatusOK, "Nothing in stock has 9501101530003.", `href="/items/new?barcode=9501101530003"`, "Add item with this barcode", "Clear filters")
}

// The new item's offer is only for a barcode nothing in stock has: not
// a part number, and not one a filter, the vehicle worked on or its UPC-A
// form hides.
func TestAddItemWithThisBarcodeOnlyWhenNoneHasIt(t *testing.T) {
	a := newApp(t)
	k390, k1290 := a.seed()
	barcodeItem(t, a, "Coolant", "7611197108900", k1290)
	barcodeItem(t, a, "Chain lube", "0036000291452")
	for _, path := range []string{"/stock?q=7611197108900&v=" + itoa(k390), "/stock?q=7611197108900&cat=Brakes", "/stock?q=7611197108901", "/stock?q=M30",
		"/stock?q=00036000291452"} {
		rec := a.get(path)
		expect(t, rec, http.StatusOK)
		expectNot(t, rec, "Add item with this barcode")
	}
	// Working on the KTM 390: the page that follows it.
	rec := a.getWorking("/stock?q=7611197108900&v="+itoa(k390)+"&general=1", itoa(k390))
	expect(t, rec, http.StatusOK, "1 more in other vehicles")
	expectNot(t, rec, "Add item with this barcode")
}

// ?barcode= starts the new item with it in a Barcode row; a code that
// isn't one starts as usual.
func TestNewItemWithABarcode(t *testing.T) {
	a := newApp(t)
	rec := a.get("/items/new?barcode=5901234123457")
	expect(t, rec, http.StatusOK, `value="5901234123457"`, `<option value="barcode" selected>`)
	expectNot(t, a.get("/items/new?barcode=5901234123458"), "5901234123458")
}

// Every page has the scanner; the stock search and each SKU row a scan
// button, which CSS shows where the device can scan.
func TestScanButtons(t *testing.T) {
	a := newApp(t)
	a.seed()
	expect(t, a.get("/stock"), http.StatusOK, `id="scanner"`, `data-scan-btn="lookup"`)
	expect(t, a.get("/items/new"), http.StatusOK, `data-scan-btn="fill"`)
}
