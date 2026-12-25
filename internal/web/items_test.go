package web

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

func TestStockFilterAndExport(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()

	rec := a.get("/stock?v=" + itoa(k390))
	expect(t, rec, http.StatusOK, "KTM 390 stock", "Rear Brake Pads", "M3.0 Ready To Use",
		`data-copy-url="/stock/export.txt?v=`+itoa(k390)+`"`, `href="/stock/export.csv?v=`+itoa(k390)+`"`)
	if strings.Contains(rec.Body.String(), "Hiflofiltro") {
		t.Error("KTM 1290-only item shown in KTM 390 filter")
	}

	want := "KTM 390\n------------\n1 pcs - OEM Rear Brake Pads\n525 ml - Silkolene 15W50 PRO 4 XP\n\n\n" +
		"KTM 390 + KTM 1290\n------------------\n640 ml - Motorex M3.0 Ready To Use\n6 pcs - OEM Oil Filter O-Ring\n"
	rec = a.get("/stock/export.txt?v=" + itoa(k390))
	expect(t, rec, http.StatusOK)
	if rec.Body.String() != want {
		t.Errorf("export.txt =\n%s\nwant\n%s", rec.Body.String(), want)
	}

	oil := itemID(t, a.store, "Silkolene")
	expect(t, a.post("/items/"+itoa(oil)+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "amount_unit": {"l"},
		"total_price": {"19.90"}, "supplier": {"Moto shop"}, "occurred_on": {"2026-10-29"}}), http.StatusSeeOther)
	rec = a.get("/stock/export.csv")
	expect(t, rec, http.StatusOK, "id,brand,name", "last_price,price_per,stock_value,last_bought_on,last_shop", "Hiflofiltro",
		",19.90,L,30.35,2026-10-29,Moto shop")
	if ct := rec.Header().Get("Content-Disposition"); !strings.Contains(ct, "stock-2026-10-29.csv") {
		t.Errorf("Content-Disposition = %q", ct)
	}
	expect(t, a.get("/stock?q=nothing-like-this"), http.StatusOK, "Nothing matches")
}

func TestItemFormFlow(t *testing.T) {
	// Another search engine and a prefix, as the Settings page sets them.
	useSettings(t, func(s *stock.Settings) {
		s.SKUSearchURL, s.SKUSearchPrefix = "https://duckduckgo.com/?q={q}", "site:de"
	})
	a := newApp(t)
	k390, k1290 := a.seed()

	// Validation errors re-render the form with the typed values.
	rec := a.post("/items", url.Values{"name": {""}, "unit": {"ml"}, "quantity": {"2 kg"}, "brand": {"Motul"}})
	expect(t, rec, http.StatusUnprocessableEntity, "Name is required", "Can&#39;t use kg for an item counted in ml", `value="Motul"`)

	form := url.Values{
		"name": {"7100 10W50"}, "brand": {"Motul"}, "unit": {"ml"}, "quantity": {"4"}, "quantity_unit": {"l"},
		"min_quantity": {"1"}, "min_unit": {"l"}, "vehicle": {itoa(k390), itoa(k1290)},
		"sku_code": {"104098", "104100", ""}, "sku_kind": {"manufacturer", "manufacturer", "oem"},
		"sku_brand": {"Motul", "Motul", ""}, "sku_pack": {"1", "4", ""}, "sku_pack_unit": {"l", "l", "ml"},
	}
	rec = a.post("/items", form)
	expect(t, rec, http.StatusSeeOther)
	loc := rec.Header().Get("Location")
	expect(t, a.get(loc), http.StatusOK, "Motul 7100 10W50", "4 L", "104100", "keep at least 1 L",
		`href="https://duckduckgo.com/?q=Motul&#43;104100&#43;site%3Ade" target="_blank"`, `">Search on duckduckgo.com (site:de)</span>`)
	expect(t, a.get("/stock"), http.StatusOK, `— Search on duckduckgo.com (site:de)</span>`)

	it, err := a.store.GetItem(context.Background(), itemID(t, a.store, "104098"))
	if err != nil {
		t.Fatal(err)
	}
	if it.Quantity != 4000 || len(it.SKUs) != 2 || *it.SKUs[1].PackSize != 4000 || len(it.VehicleIDs) != 2 {
		t.Errorf("saved item = %+v", it)
	}

	// Duplicate SKUs are rejected on update.
	form.Set("sku_code", "")
	form["sku_code"] = []string{"104098", "104098", ""}
	expect(t, a.post(loc, form), http.StatusUnprocessableEntity, "This code is listed twice")

	// Save & add another keeps vehicles and unit.
	for _, k := range []string{"sku_code", "sku_brand", "sku_pack"} {
		form[k] = []string{"", "", ""}
	}
	form.Set("name", "Another oil")
	form.Set("next", "new")
	rec = a.post("/items", form)
	expect(t, rec, http.StatusSeeOther)
	if l := rec.Header().Get("Location"); !strings.HasPrefix(l, "/items/new?") || !strings.Contains(l, "unit=ml") {
		t.Errorf("next location = %q", l)
	}

	// Duplicate starts a new item without saving anything, then delete.
	before, _ := a.store.ListItems(context.Background(), store.ItemFilter{})
	dup := a.get("/items/new?from=" + loc[len("/items/"):])
	expect(t, dup, http.StatusOK, `value="7100 10W50 (copy)"`, `value="Motul"`, `value="104098"`, `name="quantity" value=""`)
	after, _ := a.store.ListItems(context.Background(), store.ItemFilter{})
	if len(after) != len(before) {
		t.Errorf("duplicate saved an item: %d → %d", len(before), len(after))
	}
	expect(t, a.postV(loc+"/delete", nil), http.StatusSeeOther)
	expect(t, a.get(loc), http.StatusNotFound)
}

// itemAtMax creates an item holding stock.MaxQuantity pieces.
func itemAtMax(t *testing.T, a *testApp) int64 {
	t.Helper()
	in := stock.ItemInput{Name: "Washers", Unit: stock.UnitPiece, Quantity: stock.MaxQuantity}
	in.Normalize()
	id, err := a.store.CreateItem(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestStockFilterDetails(t *testing.T) {
	a := newApp(t)
	k390, k1290 := a.seed()
	// Duplicate ids must not break "fits all".
	expect(t, a.get("/stock?v="+itoa(k390)+"&v="+itoa(k390)+"&match=all"), http.StatusOK, "Rear Brake Pads")
	// The parts htmx swaps out of band are always present.
	rec := a.get("/stock?v=" + itoa(k390) + "&v=" + itoa(k1290))
	expect(t, rec, http.StatusOK, `id="page-head"`, `id="filter-all"`, `id="match-toggle"`, "Fits all")
}

func TestItemEditFormDoesNotUndoStockChanges(t *testing.T) {
	a := newApp(t)
	a.seed()
	id := itemID(t, a.store, "Silkolene")
	path := "/items/" + itoa(id)
	edit := a.get(path + "/edit")
	expect(t, edit, http.StatusOK, `name="quantity_was" value="525"`)
	version := formVersion(t, edit.Body.String(), path)
	// Someone uses 25 ml, and quick-adds some, while the form is open...
	expect(t, a.post(path+"/movements", url.Values{"kind": {"used"}, "amount": {"25"}}), http.StatusSeeOther)
	expect(t, a.post(path+"/adjust", url.Values{"dir": {"up"}}), http.StatusSeeOther)
	expect(t, a.post(path+"/adjust", url.Values{"dir": {"down"}}), http.StatusSeeOther)
	// ...then the form is saved with the quantity it showed. Stock changes
	// don't make the form stale.
	form := url.Values{"name": {"15W50 PRO 4 XP"}, "brand": {"Silkolene"}, "unit": {"ml"}, "quantity": {"525"},
		"quantity_unit": {"ml"}, "quantity_was": {"525"}, "notes": {"Changed"}, "version": {version}}
	expect(t, a.post(path, form), http.StatusSeeOther)
	if it, _ := a.store.GetItem(context.Background(), id); it.Quantity != 500 || it.Notes != "Changed" {
		t.Errorf("quantity = %v notes = %q, want 500 and Changed", it.Quantity, it.Notes)
	}
}

func TestItemShow_SKUDisplayOrder(t *testing.T) {
	a := newApp(t)
	p1L := 1000.0
	p4L := 4000.0
	in := stock.ItemInput{
		Name: "Engine Oil 15W50", Brand: "Silkolene", Unit: stock.UnitML, Quantity: 5000,
		SKUs: []stock.SKU{
			{Code: "MOTO-4L", Kind: stock.SKUManufacturer, Brand: "Motorex", PackSize: &p4L},
			{Code: "MOTO-1L", Kind: stock.SKUManufacturer, Brand: "Motorex", PackSize: &p1L},
			{Code: "SILK-4L", Kind: stock.SKUManufacturer, Brand: "Silkolene", PackSize: &p4L},
			{Code: "SILK-1L", Kind: stock.SKUManufacturer, Brand: "Silkolene", PackSize: &p1L},
			{Code: "2031131762350", Kind: stock.SKUBarcode, Brand: "Silkolene", PackSize: &p1L},
			{Code: "2011197012811", Kind: stock.SKUBarcode, Brand: "Motorex", PackSize: &p1L},
		},
	}
	in.Normalize()
	id, err := a.store.CreateItem(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}

	// 1. With Brand = "Silkolene", Silkolene 1L part -> 1L barcode -> 4L part -> Motorex
	rec := a.get(itemPath(id))
	expect(t, rec, http.StatusOK)
	body := rec.Body.String()
	wantOrder := []string{"SILK-1L", "2031131762350", "SILK-4L", "MOTO-1L", "2011197012811", "MOTO-4L"}
	lastIdx := 0
	for _, code := range wantOrder {
		idx := strings.Index(body[lastIdx:], `>`+code+`</a>`)
		if idx < 0 {
			t.Fatalf("code %q not found after index %d in body", code, lastIdx)
		}
		lastIdx += idx
	}

	// 2. Change Brand to "Motorex"
	curItem, err := a.store.GetItem(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	in.Brand = "Motorex"
	in.Version = curItem.Version
	if err := a.store.UpdateItem(context.Background(), id, in, time.Now()); err != nil {
		t.Fatal(err)
	}
	rec = a.get(itemPath(id))
	expect(t, rec, http.StatusOK)
	body = rec.Body.String()
	wantMotorexFirst := []string{"MOTO-1L", "2011197012811", "MOTO-4L", "SILK-1L", "2031131762350", "SILK-4L"}
	lastIdx = 0
	for _, code := range wantMotorexFirst {
		idx := strings.Index(body[lastIdx:], `>`+code+`</a>`)
		if idx < 0 {
			t.Fatalf("code %q not found after index %d in body", code, lastIdx)
		}
		lastIdx += idx
	}
}

// TestItemForm_SKUOrder: the edit and duplicate forms list SKUs by brand,
// the OEM's first, then the item's, each by pack size
// (stock.SortFormSKUs), not in the order they were added.
func TestItemForm_SKUOrder(t *testing.T) {
	a := newApp(t)
	p1L, p4L := 1000.0, 4000.0
	in := stock.ItemInput{
		Name: "Engine Oil 10W-50", Brand: "Motorex", Unit: stock.UnitML, Quantity: 1500,
		SKUs: []stock.SKU{
			{Code: "MX 014621", Kind: stock.SKURetailer, Brand: "Motorex", PackSize: &p4L},
			{Code: "405664", Kind: stock.SKUManufacturer, Brand: "Motorex", PackSize: &p4L},
			{Code: "W6913033", Kind: stock.SKUOEM, Brand: "KTM", PackSize: &p4L},
			{Code: "MX 014614", Kind: stock.SKURetailer, Brand: "Motorex", PackSize: &p1L},
			{Code: "2011197124415", Kind: stock.SKUBarcode, Brand: "Motorex", PackSize: &p1L},
			{Code: "408249", Kind: stock.SKUManufacturer, Brand: "Motorex", PackSize: &p1L},
			{Code: "W6920032", Kind: stock.SKUOEM, Brand: "KTM", PackSize: &p1L},
		},
	}
	in.Normalize()
	id, err := a.store.CreateItem(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"W6920032", "W6913033", "408249", "2011197124415", "MX 014614", "405664", "MX 014621"}
	for _, page := range []string{itemPath(id) + "/edit", "/items/new?from=" + itoa(id)} {
		rec := a.get(page)
		expect(t, rec, http.StatusOK)
		var got []string
		for _, m := range regexp.MustCompile(`name="sku_code" value="([^"]+)"`).FindAllStringSubmatch(rec.Body.String(), -1) {
			got = append(got, m[1])
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: SKU rows\n got %v\nwant %v", page, got, want)
		}
	}
	// A save that comes back with errors keeps the rows as typed.
	edit := a.get(itemPath(id) + "/edit")
	typed := []string{"MX 014621", "W6920032", "408249"}
	form := url.Values{"name": {""}, "brand": {"Motorex"}, "unit": {"ml"}, "quantity": {"1500"}, "quantity_unit": {"ml"},
		"quantity_was": {"1500"}, "version": {formVersion(t, edit.Body.String(), itemPath(id))},
		"sku_code": typed, "sku_kind": {"retailer", "oem", "manufacturer"}, "sku_brand": {"Motorex", "KTM", "Motorex"},
		"sku_pack": {"4", "1", "1"}, "sku_pack_unit": {"l", "l", "l"}}
	rec := a.post(itemPath(id), form)
	expect(t, rec, http.StatusUnprocessableEntity)
	var got []string
	for _, m := range regexp.MustCompile(`name="sku_code" value="([^"]+)"`).FindAllStringSubmatch(rec.Body.String(), -1) {
		got = append(got, m[1])
	}
	if !slices.Equal(got, typed) {
		t.Errorf("422: SKU rows\n got %v\nwant %v", got, typed)
	}

	// The item page reads them with the item's brand first.
	rec = a.get(itemPath(id))
	body := rec.Body.String()
	last := 0
	for _, code := range []string{"408249", "2011197124415", "MX 014614", "405664", "MX 014621", "W6920032", "W6913033"} {
		i := strings.Index(body[last:], `>`+code+`</a>`)
		if i < 0 {
			t.Fatalf("item page: %q not found in order", code)
		}
		last += i
	}
}

func TestSKUErrorsLandOnTheirRow(t *testing.T) {
	a := newApp(t)
	form := url.Values{"name": {"Filter"}, "unit": {"piece"},
		"sku_code": {"   ", "123"}, "sku_kind": {"oem", "barcode"}, "sku_brand": {"", ""}, "sku_pack": {"", ""}, "sku_pack_unit": {"pcs", "pcs"}}
	rec := a.post("/items", form)
	expect(t, rec, http.StatusUnprocessableEntity, "Not a valid barcode")
	body := rec.Body.String()
	row := strings.Index(body, `value="123"`)
	msg := strings.Index(body, "Not a valid barcode")
	if row < 0 || msg < row {
		t.Errorf("barcode error is not on the row with the code (row at %d, message at %d)", row, msg)
	}
}

func TestNewItemBoughtJustNow(t *testing.T) {
	a := newApp(t)
	expect(t, a.get("/items/new"), http.StatusOK, "<h2>Purchase</h2>", "Bought it just now?", `name="bought_on" value="2026-10-29"`, `name="bought_note"`)

	form := url.Values{"name": {"M3.0 Ready To Use"}, "brand": {"Motorex"}, "unit": {"ml"}, "quantity": {"1"}, "quantity_unit": {"l"},
		"total_price": {"67"}, "supplier": {"moto24"}, "bought_on": {"2026-10-29"}, "bought_note": {"promo pack"}}
	rec := a.post("/items", form)
	expect(t, rec, http.StatusSeeOther)
	page := a.get(rec.Header().Get("Location"))
	expect(t, page, http.StatusOK, "<dt>Last price</dt><dd>67.00 <span class=\"nowrap\">EUR / L</span></dd>", "moto24", "promo pack")
	// The app clock, which the purchase is dated by: not the real one.
	expect(t, a.get("/"), http.StatusOK, moneyTileOf("Stock value", "67.00"), moneyTileOf("Spent in 2026", "67.00"))

	// A price needs an amount, and a purchase can't be in the future.
	bad := url.Values{"name": {"Coolant"}, "unit": {"ml"}, "total_price": {"20"}}
	expect(t, a.post("/items", bad), http.StatusUnprocessableEntity, "Enter how much you bought", `value="20"`)
	bad = url.Values{"name": {"Coolant"}, "unit": {"ml"}, "quantity": {"1"}, "supplier": {"Shop"}, "bought_on": {"2026-11-05"}}
	expect(t, a.post("/items", bad), http.StatusUnprocessableEntity, "That is in the future")

	// Without a price or shop it is stock that was already there.
	expect(t, a.post("/items", url.Values{"name": {"Old grease"}, "unit": {"g"}, "quantity": {"300"}, "bought_on": {"2026-10-29"}}), http.StatusSeeOther)
	grease := a.get("/items/" + itoa(itemID(t, a.store, "Old grease")))
	expect(t, grease, http.StatusOK, "Starting stock")
	expectNot(t, grease, "Prices <span", "Last price")
}

func TestItemEditForm(t *testing.T) {
	a := newApp(t)
	a.seed()
	id := itemID(t, a.store, "Silkolene")
	path := "/items/" + itoa(id)
	rec := a.get(path + "/edit")
	expect(t, rec, http.StatusOK)
	expectNot(t, rec, "<h2>Purchase</h2>", "Bought it just now?", `name="total_price"`)

	// A blank quantity must not silently empty the stock.
	form := url.Values{"name": {"15W50 PRO 4 XP"}, "brand": {"Silkolene"}, "unit": {"ml"}, "quantity": {""},
		"quantity_unit": {"ml"}, "quantity_was": {"525"}}
	expect(t, a.postV(path, form), http.StatusUnprocessableEntity, "Enter the amount in stock (0 if none)")
	form.Set("quantity", "0")
	expect(t, a.postV(path, form), http.StatusSeeOther)
	if it, _ := a.store.GetItem(context.Background(), id); it.Quantity != 0 {
		t.Errorf("quantity = %v, want 0 after an explicit 0", it.Quantity)
	}
}

func TestItemPageCountsAllPurchases(t *testing.T) {
	a := newApp(t)
	a.seed()
	id := itemID(t, a.store, "Rear Brake")
	// More purchases than the item page loads history rows for.
	for range 101 {
		if err := a.store.AddMovement(context.Background(), stock.MovementInput{ItemID: id, Kind: stock.MoveBought, Delta: 1, TotalPrice: ptr(9.5)}); err != nil {
			t.Fatal(err)
		}
	}
	expect(t, a.get("/items/"+itoa(id)), http.StatusOK, "· 101 purchases</span>")
}

func TestEmptyItemsAreNotExpiring(t *testing.T) {
	a := newApp(t)
	expired := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	in := stock.ItemInput{Name: "Used up coolant", Unit: stock.UnitML, ExpiresOn: &expired}
	in.Normalize()
	id, err := a.store.CreateItem(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, a.get("/"), http.StatusOK, `Expiring</span><span class="value">0</span>`)
	expectNot(t, a.get("/items/"+itoa(id)), "Expired")
}

func TestArchiveItemFlow(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	ctx := context.Background()
	oil := itemID(t, a.store, "Silkolene")
	ring := itemID(t, a.store, "O-Ring")
	path := "/items/" + itoa(oil)

	// Unused: Delete, no Archive.
	page := a.get(path)
	expect(t, page, http.StatusOK, `action="`+path+`/delete"`)
	expectNot(t, page, `action="`+path+`/archive"`)

	// In a kit: Archive instead of Delete.
	rec := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Oil service"},
		"line_item": {itoa(oil), itoa(ring)}, "line_qty": {"1.7 L", "1"}})
	expect(t, rec, http.StatusSeeOther)
	kit := rec.Header().Get("Location")
	page = a.get(path)
	expect(t, page, http.StatusOK, `action="`+path+`/archive"`, "stays in 1 kit")
	expectNot(t, page, `action="`+path+`/delete"`)
	rec = a.post(path+"/delete", url.Values{"version": {a.versionOf(path + "/archive")}}) // a hand-made POST
	expect(t, rec, http.StatusSeeOther)
	if l := rec.Header().Get("Location"); l != path {
		t.Errorf("refused delete went to %q", l)
	}
	if _, err := a.store.GetItem(ctx, oil); err != nil {
		t.Fatalf("item in a kit was deleted: %v", err)
	}

	rec = a.postV(path+"/archive", nil)
	if f := flashOf(t, rec); !strings.HasSuffix(f.Message, ". Its stock changes stay; restore it any time.") {
		t.Errorf("flash = %+v", f)
	}
	expect(t, a.get(path), http.StatusOK, "Archived", "Its stock changes stay, and it stays in 1 kit.", `action="`+path+`/restore"`)
	stockPage := a.get("/stock")
	expectNot(t, stockPage, "15W50 PRO 4 XP")
	expectNot(t, a.get("/stock?archived=1"), "Everything on the shelf")
	expect(t, a.get("/stock?archived=1&general=1"), http.StatusOK, "<h1>Archived items</h1>", "Archived General items <")
	expect(t, a.get("/stock?archived=1&v="+itoa(k390)), http.StatusOK, "<title>KTM 390 archived items ·", "<h1>KTM 390 archived items</h1>", "Archived items for KTM 390 <")
	expect(t, a.get("/stock?archived=1"), http.StatusOK, "<title>Archived items ·", "<h1>Archived items</h1>", "<span>Items you no longer keep. Open one to restore it.</span>", "All archived items <", "15W50 PRO 4 XP", `<span class="badge badge-muted" data-hint="Archived `, `<svg class="icon" aria-hidden="true"><use href="#i-archive"></use></svg> <span class="badge-word">Archived</span></span>`)
	expect(t, a.get(kit), http.StatusOK, "15W50 PRO 4 XP", `Edit the kit to replace or remove it."><svg class="icon" aria-hidden="true"><use href="#i-archive"></use></svg> Archived</span>`)

	// Saving the kit keeps the archived line.
	expect(t, a.get(kit+"/edit"), http.StatusOK, `value="`+itoa(oil)+`" `)
	expect(t, a.postV(kit, url.Values{"vehicle_id": {itoa(k390)}, "name": {"Oil service"},
		"line_item": {itoa(oil), itoa(ring)}, "line_qty": {"1.7 L", "1"}}), http.StatusSeeOther)
	if k, _ := a.store.GetKit(ctx, mustID(t, kit)); len(k.Lines) != 2 {
		t.Errorf("kit lines after save = %+v", k.Lines)
	}
	// Its shortfall is not bought again.
	expect(t, a.post(kit+"/shortfall", nil), http.StatusSeeOther)
	if list, _ := a.store.ListShopping(ctx); len(list) != 0 {
		t.Errorf("shopping = %+v", list)
	}

	expect(t, a.postV(path+"/restore", nil), http.StatusSeeOther)
	expect(t, a.get("/stock"), http.StatusOK, "15W50 PRO 4 XP")

	// On the shopping list: archiving says where the entry went.
	expect(t, a.post(path+"/shopping", nil), http.StatusSeeOther)
	rec = a.postV(path+"/archive", nil)
	if f := flashOf(t, rec); !strings.Contains(f.Message, "shopping list entry is in the trash") {
		t.Errorf("flash = %+v", f)
	}
	expect(t, a.get("/trash"), http.StatusOK, "Shopping list: ")
}

func TestArchivedItemsTakeNoStockChanges(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	ctx := context.Background()
	pads := itemID(t, a.store, "Rear Brake")
	item := "/items/" + itoa(pads)
	if _, err := a.store.ArchiveItem(ctx, pads, cur(t, a.store, store.WhatItem, pads)); err != nil {
		t.Fatal(err)
	}
	page := a.get(item)
	expect(t, page, http.StatusOK, "Restore this item to record purchases")
	expectNot(t, page, `id="panel-purchase"`)
	expectNot(t, a.get("/stock?archived=1"), `action="`+item+`/adjust"`)

	rec := a.post(item+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}})
	expect(t, rec, http.StatusSeeOther)
	if f := flashOf(t, rec); f.Kind != "error" {
		t.Errorf("flash = %+v", f)
	}
	rec = a.post(item+"/adjust", url.Values{"dir": {"up"}}, "HX-Request", "true")
	expect(t, rec, http.StatusOK)
	if !strings.Contains(rec.Header().Get("HX-Trigger"), " is archived; restore it first.") {
		t.Errorf("toast = %q", rec.Header().Get("HX-Trigger"))
	}
	if it, _ := a.store.GetItem(ctx, pads); it.Quantity != 1 {
		t.Errorf("quantity = %v, want 1", it.Quantity)
	}

	// A kit that only misses the archived part is ready, and logging it
	// from the kit leaves that part out.
	rec = a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Brakes"},
		"line_item": {itoa(pads), itoa(itemID(t, a.store, "O-Ring"))}, "line_qty": {"4", "1"}})
	expect(t, rec, http.StatusSeeOther)
	kit := rec.Header().Get("Location")
	kitPage := a.get(kit)
	expect(t, kitPage, http.StatusOK, "Parts ready")
	expectNot(t, kitPage, `/shortfall"`)
	form := a.get("/services/new?kit=" + kit[len("/kits/"):])
	ring := itoa(itemID(t, a.store, "O-Ring"))
	expect(t, form, http.StatusOK, `<input type="hidden" name="part_item" value="`+ring+`" data-item-id>`)
	expectNot(t, form, `<input type="hidden" name="part_item" value="`+itoa(pads)+`" data-item-id>`)
}

func TestQuickAdjustRowKeepsChipsHidden(t *testing.T) {
	a := newApp(t)
	a.seed()
	pads := itemID(t, a.store, "Rear Brake")
	rec := a.post("/items/"+itoa(pads)+"/adjust", url.Values{"dir": {"up"}, "hide_chips": {"1"}}, "HX-Request", "true")
	expect(t, rec, http.StatusOK, `name="hide_chips" value="1"`)
	expectNot(t, rec, `class="chip`)
	rec = a.post("/items/"+itoa(pads)+"/adjust", url.Values{"dir": {"up"}}, "HX-Request", "true")
	expect(t, rec, http.StatusOK, `class="chip`)
}

func TestAmountErrorsSayWhy(t *testing.T) {
	a := newApp(t)
	a.seed()
	pads := itemID(t, a.store, "Rear Brake")
	expect(t, a.post("/items/"+itoa(pads)+"/movements", url.Values{"kind": {"used"}, "amount": {"1.5"}}),
		http.StatusUnprocessableEntity, "Pieces must be a whole number")
	expect(t, a.post("/items/"+itoa(pads)+"/movements", url.Values{"kind": {"used"}, "amount": {""}}),
		http.StatusUnprocessableEntity, "Enter an amount, e.g. 2")
}

// worthPlace is what follows the count in Stock's heading: the place of what
// the items are worth, there also when it says nothing.
const worthPlace = `<span id="stock-worth" `

// Stock's heading says what the items listed are worth: the amount of the
// dashboard's Stock value tile, which opens it, and of any filter's; a quick
// -/+ makes it ask for the new one.
func TestStockSaysWhatItIsWorth(t *testing.T) {
	a := newApp(t)
	k390, k1290 := a.seed()
	oil, pads := itemID(t, a.store, "Silkolene"), itemID(t, a.store, "Rear Brake")
	worth := func(rec *httptest.ResponseRecorder) string {
		t.Helper()
		expect(t, rec, http.StatusOK)
		m := regexp.MustCompile(`<span id="stock-worth" [^>]*>(?: · worth <span class="nowrap">([^<]*)</span>)?</span>`).FindStringSubmatch(rec.Body.String())
		if m == nil {
			t.Fatal("no place for what the stock is worth")
		}
		return m[1]
	}
	if got := worth(a.get("/stock")); got != "" {
		t.Errorf("nothing was paid for, worth %q", got)
	}
	// All of an item is worth its last price: the oil 20 a litre, a pad 10.
	expect(t, a.post(itemPath(oil)+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "amount_unit": {"l"}, "total_price": {"20"}}), http.StatusSeeOther)
	expect(t, a.post(itemPath(pads)+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "total_price": {"10"}}), http.StatusSeeOther)
	value := func(ids ...int64) string {
		var sum float64
		for _, id := range ids {
			it, err := a.store.GetItem(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			sum += it.Quantity * map[int64]float64{oil: .02, pads: 10}[id]
		}
		return stock.FormatDecimal(sum) + " EUR"
	}
	tile := func(rec *httptest.ResponseRecorder) string {
		t.Helper()
		m := regexp.MustCompile(`href="(/stock\?[^"]*instock=1[^"]*)">.*?<span class="value money"[^>]*>([^ <]*) <span class="tile-notes"><span>EUR`).FindStringSubmatch(rec.Body.String())
		if m == nil {
			t.Fatal("no Stock value tile")
		}
		if got := worth(a.get(html.UnescapeString(m[1]))); got != m[2]+" EUR" && (got != "" || m[2] != "0.00") {
			t.Errorf("the tile says %s, the stock it opens %q", m[2], got)
		}
		return m[2] + " EUR"
	}
	if got, want := tile(a.get("/")), value(oil, pads); got != want {
		t.Errorf("Stock value %s, want %s", got, want)
	}
	for _, v := range []int64{k390, k1290} {
		tile(a.get("/?v=" + itoa(v)))
	}
	for query, want := range map[string]string{
		"?q=silkolene": value(oil), "?q=brake": value(pads), "?q=silkolene&general=1&v=" + itoa(k390): value(oil), "?q=no+such+thing": "",
	} {
		if got := worth(a.get("/stock" + query)); got != want {
			t.Errorf("%s is worth %q, want %q", query, got, want)
		}
	}

	page := a.get("/stock").Body.String()
	ask := regexp.MustCompile(`hx-get="(/stock/worth\?listed=[\d,]+)" hx-trigger="stock-changed from:document`).FindStringSubmatch(page)
	if ask == nil {
		t.Fatal("the heading doesn't ask again what the stock is worth")
	}
	asked := func(address string) string {
		t.Helper()
		rec := a.get(address)
		expect(t, rec, http.StatusOK)
		expectNot(t, rec, "<html")
		return strings.TrimSuffix(strings.TrimPrefix(rec.Body.String(), ` · worth <span class="nowrap">`), "</span>")
	}
	quick := func(id int64, dir string) {
		t.Helper()
		rec := a.post(itemPath(id)+"/adjust", url.Values{"dir": {dir}}, "HX-Request", "true")
		expect(t, rec, http.StatusOK)
		if trigger := rec.Header().Get("HX-Trigger"); !strings.Contains(trigger, `"stock-changed":{}`) || !strings.Contains(trigger, `"toast":`) {
			t.Errorf("HX-Trigger = %s", trigger)
		}
	}
	before := value(oil, pads)
	quick(pads, "up")
	if got, want := asked(ask[1]), value(oil, pads); got != want || got == before {
		t.Errorf("after a + the stock is worth %s, want %s (it was %s)", got, want, before)
	}
	quick(pads, "down")
	if got, want := asked("/stock/worth?listed="+itoa(pads)), value(pads); got != want {
		t.Errorf("after a - on a page of one item it is worth %s, want %s", got, want)
	}
	for _, listed := range []string{"", "?listed=", "?listed=x,-1,,99999"} {
		if got := asked("/stock/worth" + listed); got != "" {
			t.Errorf("%q is worth %q", listed, got)
		}
	}

	// Archived stock isn't valued, as the tile doesn't.
	expect(t, a.postV(itemPath(oil)+"/archive", nil), http.StatusSeeOther)
	if got := worth(a.get("/stock?archived=1")); got != "" {
		t.Errorf("archived items are worth %q", got)
	}
	if got, want := worth(a.get("/stock")), value(pads); got != want {
		t.Errorf("without the archived item: %s, want %s", got, want)
	}
}

func TestStockFilterLinks(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	rec := a.get("/stock?v=" + itoa(k390) + "&q=oil&sort=quantity&cat=FILTERS")
	expect(t, rec, http.StatusOK,
		`id="filter-all" href="/stock?cat=FILTERS&amp;q=oil&amp;sort=quantity"`,
		`href="/stock?sort=quantity">Clear filters`,
		`<option value="quantity" selected>Quantity</option>`, "<option selected>Filters</option>")
}

// Grouped or List is this device's choice, kept in a cookie as History's
// view is, so every way to the stock keeps it: a chip's link used to go back
// to Grouped.
func TestStockView(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	rec := a.post("/stock-view", url.Values{"view": {"list"}}, "HX-Request", "true")
	expect(t, rec, http.StatusNoContent)
	if c := rec.Result().Cookies(); len(c) != 1 || c[0].Name != "stock_view" || c[0].Value != "list" || c[0].MaxAge < 300*24*60*60 {
		t.Fatalf("cookies %+v", c)
	}
	// Without app.js it goes back to the stock as it was filtered.
	expectRedirect(t, a.post("/stock-view", url.Values{"view": {"list"}}, "Referer", "http://example.com/stock?low=1"), "/stock?low=1")
	for _, v := range []string{"grouped", "nonsense"} {
		if c := a.post("/stock-view", url.Values{"view": {v}}).Result().Cookies(); len(c) != 1 || c[0].MaxAge >= 0 {
			t.Errorf("%s: cookies %+v, want it forgotten", v, c)
		}
	}

	const list, grouped = `value="list" aria-pressed="true"`, `value="grouped" aria-pressed="true"`
	for _, path := range []string{"/stock", "/stock?v=" + itoa(k390), "/stock?cat=Filters", "/stock?low=1", "/stock?sort=recent"} {
		rec := a.getList(path)
		expect(t, rec, http.StatusOK, `data-view="list"`, list)
		expectNot(t, rec, "section-shared", "view=list")
		// The address has no say, an old one with it neither.
		expect(t, a.get(path), http.StatusOK, `data-view="grouped"`, grouped)
	}
	expect(t, a.get("/stock?view=list"), http.StatusOK, grouped)
	expect(t, a.getList("/stock?view=grouped"), http.StatusOK, list)
	expect(t, a.getList("/stock?general=1&v="+itoa(k390), itoa(k390)), http.StatusOK, list)

	// The filter's answer is in it too.
	req := httptest.NewRequest(http.MethodGet, "/stock?v="+itoa(k390)+"&sort=name&dir=asc&was_sort=name&was_dir=asc", nil)
	req.Header.Set("HX-Request", "true")
	req.AddCookie(&http.Cookie{Name: stockView.cookie, Value: "list"})
	rec = a.do(req)
	expect(t, rec, http.StatusOK, list)
	if got := rec.Header().Get("HX-Push-Url"); got != "/stock?v="+itoa(k390) {
		t.Errorf("HX-Push-Url %q", got)
	}
}

func TestArchivedItemHistoryAndExports(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	ctx := context.Background()
	pads := itemID(t, a.store, "Rear Brake")
	moves, _ := a.store.ListMovements(ctx, store.MovementFilter{ItemID: pads})
	if _, err := a.store.ArchiveItem(ctx, pads, cur(t, a.store, store.WhatItem, pads)); err != nil {
		t.Fatal(err)
	}
	rec := a.get("/movements/" + itoa(moves[0].ID) + "/edit")
	expect(t, rec, http.StatusSeeOther)
	if f := flashOf(t, rec); f.Kind != "error" || !strings.HasSuffix(f.Message, " is archived; restore it first.") {
		t.Errorf("flash = %+v", f)
	}
	// A hand-made POST, as the page isn't shown.
	expect(t, a.post("/movements/"+itoa(moves[0].ID)+"/delete", url.Values{"version": {strconv.Itoa(moves[0].Version)}}), http.StatusSeeOther)
	if it, _ := a.store.GetItem(ctx, pads); it.Quantity != 1 {
		t.Errorf("quantity = %v", it.Quantity)
	}

	// An archived vehicle keeps its name in the exports.
	if err := a.store.ArchiveVehicle(ctx, k390, cur(t, a.store, store.WhatVehicle, k390)); err != nil {
		t.Fatal(err)
	}
	expect(t, a.get("/stock/export.csv"), http.StatusOK, "KTM 390; KTM 1290")
	expect(t, a.get("/stock/export.txt"), http.StatusOK, "KTM 390 + KTM 1290")
}

func TestDuplicateKeepsBarcodesButNotExpiry(t *testing.T) {
	a := newApp(t)
	exp := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	in := stock.ItemInput{Name: "Coolant", Unit: stock.UnitML, Quantity: 1000, ExpiresOn: &exp,
		SKUs: []stock.SKU{{Code: "2011197108903", Kind: stock.SKUBarcode}, {Code: "M30", Kind: stock.SKUManufacturer}}}
	in.Normalize()
	id, err := a.store.CreateItem(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	rec := a.get("/items/new?from=" + itoa(id))
	expect(t, rec, http.StatusOK, `value="M30"`, `value="2011197108903"`, `name="expires_on" value=""`)

	// Saved as it came, the barcode is refused at its row: a scan finds
	// one item. Another barcode saves.
	form := url.Values{"name": {"Coolant 5 L"}, "unit": {"ml"}, "quantity": {"0"},
		"sku_code": {"M30", "2011197108903"}, "sku_kind": {"manufacturer", "barcode"}, "sku_brand": {"", ""}, "sku_pack": {"", ""}}
	rec = a.post("/items", form)
	expect(t, rec, http.StatusUnprocessableEntity, "Already on Coolant. A barcode belongs to one item.", "Check the highlighted rows")
	form["sku_code"] = []string{"M30", "4006381333931"}
	expect(t, a.post("/items", form), http.StatusSeeOther)
}

// An edit can't add a barcode another item has, archived too or in its
// UPC-A or EAN-13 form, but keeps one the item had already.
func TestABarcodeBelongsToOneItem(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()
	mk := func(name, code string) int64 {
		in := stock.ItemInput{Name: name, Unit: stock.UnitPiece, SKUs: []stock.SKU{{Code: code, Kind: stock.SKUBarcode}}}
		in.Normalize()
		id, err := a.store.CreateItem(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	old := mk("Old filter", "2011197108903")
	if _, err := a.store.ArchiveItem(ctx, old, cur(t, a.store, store.WhatItem, old)); err != nil {
		t.Fatal(err)
	}
	filter := mk("Filter", "4006381333931")
	edit := func(code string) *httptest.ResponseRecorder {
		return a.postV("/items/"+itoa(filter), url.Values{"name": {"Filter"}, "unit": {"piece"}, "quantity": {"0"}, "quantity_was": {"0"},
			"sku_code": {code}, "sku_kind": {"barcode"}, "sku_brand": {""}, "sku_pack": {""}})
	}
	expect(t, edit("2011 197108 903"), http.StatusUnprocessableEntity, "Already on Old filter (archived).")
	expect(t, edit("4006381333931"), http.StatusSeeOther)
	// A UPC-A and its EAN-13 are one product.
	mk("Chain lube", "0036000291452")
	expect(t, edit("036000291452"), http.StatusUnprocessableEntity, "Already on Chain lube.")
}

// Blanking the name of something being edited keeps its saved name in
// the heading and title.
func TestEditHeadingsKeepTheSavedName(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	pads := itemID(t, a.store, "Rear Brake")
	rec := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Brakes"}})
	expect(t, rec, http.StatusSeeOther)
	kit := rec.Header().Get("Location")
	rec = a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Chain clean"}, "performed_on": {"2026-10-29"}})
	expect(t, rec, http.StatusSeeOther)
	svc := rec.Header().Get("Location")
	for _, tt := range []struct{ path, want, heading string }{
		{"/items/" + itoa(pads), "Edit OEM Rear Brake Pads", ""},
		{"/garage/" + itoa(k390), "Edit KTM 390", ""},
		{kit, "Edit Brakes", ""},
		// The heading names the action; the vehicle is a chip on its line.
		{svc, "Edit service · KTM 390", "Edit service"},
	} {
		if tt.heading == "" {
			tt.heading = tt.want
		}
		expect(t, a.get(tt.path+"/edit"), http.StatusOK, "<title>"+tt.want)
		page := a.post(tt.path, url.Values{"vehicle_id": {itoa(k390)}, "unit": {"piece"}, "quantity": {"1"}, "performed_on": {"2026-10-29"}})
		expect(t, page, http.StatusUnprocessableEntity, "<title>"+tt.want)
		expect(t, page, http.StatusUnprocessableEntity, "<h1>"+tt.heading+"</h1>")
	}
}

// An archived item, kit or vehicle says so first on the line under its
// heading, before its vehicle chips and other badges.
func TestArchivedLeadsTheLine(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	ctx := context.Background()
	oil := itemID(t, a.store, "Silkolene")
	in := stock.KitInput{VehicleID: k390, Name: "Oil service", IntervalDistance: ptr(5000),
		Lines: []stock.KitLineInput{{ItemID: oil, Quantity: 500, Unit: stock.UnitML}}}
	in.Normalize()
	kit, err := a.store.CreateKit(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	k, err := a.store.GetKit(ctx, kit)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.store.ArchiveKit(ctx, kit, k.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.ArchiveItem(ctx, oil, cur(t, a.store, store.WhatItem, oil)); err != nil {
		t.Fatal(err)
	}
	if err := a.store.ArchiveVehicle(ctx, k390, cur(t, a.store, store.WhatVehicle, k390)); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/items/" + itoa(oil), "/kits/" + itoa(kit), "/garage/" + itoa(k390)} {
		rec := a.get(path)
		expect(t, rec, http.StatusOK)
		head := pageHead(t, rec)
		archived := strings.Index(head, "Archived ")
		if archived < 0 {
			t.Errorf("%s: no Archived badge in the header", path)
			continue
		}
		for _, later := range []string{`class="chip"`, `class="badge badge-muted" href`, "<span>"} {
			if i := strings.Index(head, later); i >= 0 && i < archived {
				t.Errorf("%s: %s comes before the Archived badge", path, later)
			}
		}
	}
}

func TestStockRowCategoryAndSKUThreshold(t *testing.T) {
	a := newApp(t)
	a.seed()

	// Create an item with a category and 4 SKUs
	rec := a.post("/items", url.Values{
		"name":     {"Air Filter Pro"},
		"brand":    {"TwinAir"},
		"category": {"Filters"},
		"unit":     {"piece"},
		"sku_code": {"TA-001", "TA-002", "TA-003", "TA-004"},
		"sku_kind": {"manufacturer", "manufacturer", "manufacturer", "manufacturer"},
	})
	expect(t, rec, http.StatusSeeOther)

	// In the stock list, the row displays:
	// 1. The category badge linking to /stock?cat=Filters
	// 2. The first 2 SKUs visible, and remaining hidden with "+2 more"
	stockPage := a.get("/stock")
	expect(t, stockPage, http.StatusOK,
		`href="/stock?cat=Filters"`,
		`">Show all Filters in stock</span>`,
		`Filters</a>`,
		`>TA-001</a>`,
		`>TA-002</a>`,
		`hidden>TA-003</a>`,
		`hidden>TA-004</a>`,
		`+2 more</a>`,
	)
}

// A form refused with 422 keeps what was typed in the fields added since
// 81a2fc6: an SKU's brand and the starting stock's note on the item form,
// the purchase date and odometer on the vehicle form, and the halfway service
// schedule and its parts on the kit form.
func TestRefusedFormsKeepNewFields(t *testing.T) {
	a := newApp(t)
	a.seed()
	k390 := a.vehicle(t, "KTM 390")
	oil := itemID(t, a.store, "Silkolene")

	// No name: refused.
	expect(t, a.post("/items", url.Values{
		"unit": {"ml"}, "quantity": {"1"}, "quantity_unit": {"l"}, "total_price": {"20"}, "bought_note": {"Spring sale"},
		"sku_code": {"408100"}, "sku_kind": {"manufacturer"}, "sku_brand": {"Motorex"}, "sku_pack": {"1"}, "sku_pack_unit": {"l"},
	}), http.StatusUnprocessableEntity, `name="sku_brand" value="Motorex"`, "Spring sale")

	// A purchase odometer above the odometer: refused.
	expect(t, a.post("/garage", url.Values{
		"name": {"Duke"}, "kind": {"motorcycle"}, "odometer": {"100"}, "purchased_on": {"2026-06-01"}, "odometer_at_purchase": {"500"},
	}), http.StatusUnprocessableEntity, `name="purchased_on" value="2026-06-01"`, `name="odometer_at_purchase" value="500"`)

	// No name: refused.
	rec := a.post("/kits", url.Values{
		"vehicle_id": {itoa(k390)}, "interval_distance": {"4000"},
		"between":           {"halfway"},
		"halfway_line_item": {itoa(oil)}, "halfway_line_qty": {"1 L"},
	})
	expect(t, rec, http.StatusUnprocessableEntity, `name="between" value="halfway" autocomplete="off" checked`)
	if !regexp.MustCompile(`(?s)id="halfway-lines".*?name="halfway_line_item" value="` + itoa(oil) + `" data-item-id>.*?id="halfway-line-template"`).MatchString(rec.Body.String()) {
		t.Error("the kit form lost the halfway part")
	}
}

// A brand, category, location or shop typed in another case than one in
// use is saved as the list spells it (store/spellings.go), so the list and
// the stock show one "Motorex".
func TestItemFormTakesTheSpellingInUse(t *testing.T) {
	a := newApp(t)
	a.seed()
	rec := a.post("/items", url.Values{"name": {"Chain Clean"}, "brand": {"motorex"}, "unit": {"ml"}, "quantity": {"500"},
		"total_price": {"9"}, "supplier": {"asfalt uscat"}})
	expect(t, rec, http.StatusSeeOther)
	page := a.get(rec.Header().Get("Location"))
	expect(t, page, http.StatusOK, "Motorex Chain Clean")
	expectNot(t, page, "motorex")
	// Then a shop in use: the next purchase's "ASFALT USCAT" is that "asfalt uscat".
	expect(t, a.post("/items", url.Values{"name": {"Chain Wax"}, "unit": {"piece"}, "quantity": {"1"}, "total_price": {"5"}, "supplier": {"ASFALT USCAT"}}),
		http.StatusSeeOther)
	shops, err := a.store.Suppliers(context.Background())
	if err != nil || !slices.Equal(shops, []string{"asfalt uscat"}) {
		t.Errorf("shops = %v, %v; want asfalt uscat once", shops, err)
	}
}

// With nothing to copy or download the buttons stay where they are, faded:
// pressing one replaced what was on the clipboard with nothing.
func TestNothingToExportIsFaded(t *testing.T) {
	a := newApp(t)
	a.seed()
	const copyOff = `<button class="btn btn-sm" type="button" disabled><svg class="icon" aria-hidden="true"><use href="#i-copy"></use></svg> Copy as text</button>`
	const csvOff = `<button class="btn btn-sm" type="button" disabled><svg class="icon" aria-hidden="true"><use href="#i-download"></use></svg> CSV</button>`
	for _, rec := range []*httptest.ResponseRecorder{a.get("/stock?q=zzz"), a.getList("/stock?q=zzz")} {
		expect(t, rec, http.StatusOK, copyOff, csvOff)
		expectNot(t, rec, "/stock/export")
	}
	rec := a.get("/stock")
	expect(t, rec, http.StatusOK, "data-copy-url=")
	expectNot(t, rec, copyOff, csvOff)
	// A vehicle without any.
	empty, err := a.store.CreateVehicle(context.Background(), anchored(stock.VehicleInput{Name: "Moped", Kind: stock.KindMotorcycle, Color: "#336699"}))
	if err != nil {
		t.Fatal(err)
	}
	rec = a.get("/stock?v=" + itoa(empty))
	expect(t, rec, http.StatusOK, copyOff, "Nothing in stock for Moped", "Add the parts and fluids you keep for it.")
	expectNot(t, rec, "/stock/export")
	if err := a.store.ArchiveVehicle(context.Background(), empty, cur(t, a.store, store.WhatVehicle, empty)); err != nil {
		t.Fatal(err)
	}
	rec = a.get("/stock?v=" + itoa(empty))
	expect(t, rec, http.StatusOK, "Nothing in stock for Moped")
	expectNot(t, rec, "Add the parts and fluids you keep for it.")
}

// A vehicle, or General, without any stock says so on Stock: choosing it
// isn't a search that found nothing. A search in it is.
func TestEmptyVehicleOnStock(t *testing.T) {
	a := newApp(t)
	a.seed()
	id, err := a.store.CreateVehicle(context.Background(), anchored(stock.VehicleInput{Name: "Moped", Kind: stock.KindMotorcycle, Color: "#336699"}))
	if err != nil {
		t.Fatal(err)
	}
	v := itoa(id)
	const none, add = "<h3>Nothing in stock for Moped</h3>", "Add the parts and fluids you keep for it."
	for _, path := range []string{"/stock?v=" + v, "/stock?v=" + v + "&general=1"} {
		for _, rec := range []*httptest.ResponseRecorder{a.get(path), a.getList(path)} {
			expect(t, rec, http.StatusOK, none, add, `href="/items/new?vehicle=`+v+`"`)
			expectNot(t, rec, "Nothing matches")
		}
	}
	// Several, too; what fits all of them is a search.
	second, err := a.store.CreateVehicle(context.Background(), anchored(stock.VehicleInput{Name: "Quad", Kind: stock.KindMotorcycle, Color: "#336699"}))
	if err != nil {
		t.Fatal(err)
	}
	both := "/stock?v=" + v + "&v=" + itoa(second)
	rec := a.get(both)
	expect(t, rec, http.StatusOK, "<h3>Nothing in stock for Moped and Quad</h3>", "Add the parts and fluids you keep for them.")
	expectNot(t, rec, "Nothing matches")
	for _, path := range []string{both + "&match=all", both + "&low=1"} {
		expect(t, a.get(path), http.StatusOK, "Nothing matches")
	}
	expect(t, a.get("/stock?general=1"), http.StatusOK, "<h3>No general stock yet</h3>", "aren&#39;t tied to a vehicle")
	for _, path := range []string{"/stock?v=" + v + "&q=pads", "/stock?v=" + v + "&low=1", "/stock?general=1&instock=1&q=zzz"} {
		rec := a.get(path)
		expect(t, rec, http.StatusOK, "Nothing matches")
		expectNot(t, rec, none, "No general stock yet")
	}
	if err := a.store.ArchiveVehicle(context.Background(), id, cur(t, a.store, store.WhatVehicle, id)); err != nil {
		t.Fatal(err)
	}
	rec = a.get("/stock?v=" + v)
	expect(t, rec, http.StatusOK, none+"</div>") // no text or button after it
	expectNot(t, rec, add)
}

// Nothing new for an archived vehicle: an item can't be tagged with it, on any
// way in, but one that is keeps it.
func TestItemsForAnArchivedVehicle(t *testing.T) {
	a := newApp(t)
	k390, k1290 := a.seed()
	oil := itemID(t, a.store, "Silkolene")
	before, err := a.store.GetItem(context.Background(), oil)
	if err != nil || !slices.Contains(before.VehicleIDs, k390) {
		t.Fatalf("oil = %+v, %v", before, err)
	}
	stockOf := "/stock?v=" + itoa(k390)
	made := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Chain"}})
	expect(t, made, http.StatusSeeOther)
	kit := made.Header().Get("Location")
	expect(t, a.get(kit+"/edit"), http.StatusOK, `href="/items/new?vehicle=`+itoa(k390)+`" target="_blank"`)
	add := `href="/items/new?vehicle=` + itoa(k390) + `"`
	expect(t, a.get(stockOf), http.StatusOK, add)
	if err := a.store.ArchiveVehicle(context.Background(), k390, cur(t, a.store, store.WhatVehicle, k390)); err != nil {
		t.Fatal(err)
	}

	// No button for it; with an active one too, there is.
	expectNot(t, a.get(stockOf), add, `class="btn btn-primary" href="/items/new`)
	expect(t, a.get(stockOf+"&v="+itoa(k1290)), http.StatusOK, `class="btn btn-primary" href="/items/new"`)
	// General has one too, for no vehicle.
	expect(t, a.get(stockOf+"&general=1"), http.StatusOK, `class="btn btn-primary" href="/items/new"`)
	// Its dashboard, from an old address, offers nothing new either.
	rec := a.get("/?v=" + itoa(k390))
	expect(t, rec, http.StatusOK, "KTM 390 dashboard", "<h3>Nothing is due</h3><p>An archived vehicle has no reminders.</p>")
	expectNot(t, rec, `class="btn btn-primary" href="/items/new`, "new?vehicle="+itoa(k390), "No kits yet", "No active kits")
	// Its kit's edit form names the item form without it.
	rec = a.get(kit + "/edit")
	expect(t, rec, http.StatusOK, `href="/items/new" target="_blank"`)
	// An old address goes to its page, which says so.
	for _, form := range []string{"/items/new?vehicle=", "/kits/new?vehicle=", "/services/new?vehicle="} {
		rec := a.get(form + itoa(k390))
		expect(t, rec, http.StatusSeeOther)
		if to, f := rec.Header().Get("Location"), flashOf(t, rec); to != vehiclePath(k390) || f.Kind != "error" || f.Message != "KTM 390 is archived; restore it first." {
			t.Errorf("%s: to %s, %+v", form, to, f)
		}
	}
	// A form opened before is refused, keeping what was typed.
	rec = a.post("/items", url.Values{"name": {"Chain Lube"}, "unit": {"piece"}, "vehicle": {itoa(k390)}})
	expect(t, rec, http.StatusUnprocessableEntity, "<span>KTM 390 is archived; restore it first, or untick it.</span>", `value="Chain Lube"`)
	// An item it fits already is edited and keeps it; another doesn't get it.
	edit := func(id int64, name string, vehicles ...int64) *httptest.ResponseRecorder {
		it, err := a.store.GetItem(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		form := url.Values{"name": {name}, "unit": {string(it.Unit)}, "quantity": {stock.FormatNumber(it.Quantity)}, "quantity_was": {stock.FormatNumber(it.Quantity)}}
		for _, v := range vehicles {
			form.Add("vehicle", itoa(v))
		}
		return a.postV(itemPath(id), form)
	}
	expect(t, edit(oil, "Silkolene 15W50", before.VehicleIDs...), http.StatusSeeOther)
	if it, _ := a.store.GetItem(context.Background(), oil); !slices.Equal(it.VehicleIDs, before.VehicleIDs) {
		t.Errorf("oil's vehicles = %v, want %v", it.VehicleIDs, before.VehicleIDs)
	}
	other, err := a.store.CreateItem(context.Background(), stock.ItemInput{Name: "Rags", Unit: stock.UnitPiece})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, edit(other, "Rags", k390), http.StatusUnprocessableEntity, "KTM 390 is archived")
	// A copy of what fits it isn't for it.
	rec = a.get("/items/new?from=" + itoa(oil))
	expect(t, rec, http.StatusOK, `<div class="flash flash-info" role="status">`, "<span>KTM 390 is archived, so this copy isn&#39;t for it. Pick a vehicle, or the item will be General.</span>")
	expectNot(t, rec, `name="vehicle" value="`+itoa(k390)+`"`)
	// The note stays while the form has something to correct, as its vehicles
	// stand then.
	form := url.Values{"copy_of": {itoa(oil)}, "name": {""}, "unit": {"ml"}}
	expect(t, a.post("/items", form), http.StatusUnprocessableEntity, `name="copy_of" value="`+itoa(oil)+`"`, "Pick a vehicle, or the item will be General.</span>")
	form.Set("vehicle", itoa(k1290))
	expect(t, a.post("/items", form), http.StatusUnprocessableEntity, "<span>KTM 390 is archived, so this copy isn&#39;t for it.</span>")
	// One for an active vehicle too is still for that one; for no archived
	// one there is nothing to say.
	expectNot(t, a.get("/items/new?from="+itoa(other)), "flash-info")
	rec = a.get("/items/new?from=" + itoa(itemID(t, a.store, "O-Ring")))
	expect(t, rec, http.StatusOK, "<span>KTM 390 is archived, so this copy isn&#39;t for it.</span>", `name="vehicle" value="`+itoa(k1290)+`" checked`)
}

// An archived item warns of nothing: it isn't kept in stock.
func TestArchivedItemWarnsOfNothing(t *testing.T) {
	a := newApp(t)
	in := stock.ItemInput{Name: "Grease", Unit: stock.UnitPiece, Quantity: 1, MinQuantity: ptr(5.0), ExpiresOn: ptr(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))}
	id, err := a.store.CreateItem(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	pages := []string{itemPath(id), "/stock?archived=1"}
	expect(t, a.get(pages[0]), http.StatusOK, "Low · min", "Expired", "big-qty low")
	it, _ := a.store.GetItem(context.Background(), id)
	if _, err := a.store.ArchiveItem(context.Background(), id, it.Version); err != nil {
		t.Fatal(err)
	}
	// The archived ones are a list of their own, not a search in the stock:
	// counted as one, and its files say what they are.
	expect(t, a.getList(pages[1]), http.StatusOK, `All archived items <span class="muted small">· 1 item`+worthPlace)
	expect(t, a.get("/stock?archived=1&q=grease"), http.StatusOK, `All archived items <span class="muted small">· 1 item matches`+worthPlace)
	text := a.get("/stock/export.txt?archived=1").Body.String()
	if !strings.HasPrefix(text, "Archived items\n\nGeneral\n") {
		t.Errorf("export.txt = %q", text)
	}
	if got := a.get("/stock/export.csv?archived=1").Header().Get("Content-Disposition"); got != `attachment; filename="archived-stock-2026-10-29.csv"` {
		t.Errorf("Content-Disposition = %q", got)
	}
	for _, page := range pages {
		rec := a.getList(page)
		expect(t, rec, http.StatusOK, "Grease")
		expectNot(t, rec, "Low · min", "Expired", "big-qty low", `class="qty low"`, "badge-warn", "badge-danger")
	}
	// Nor do the filters find it.
	for _, filter := range []string{"low=1", "exp=1"} {
		expectNot(t, a.get("/stock?archived=1&"+filter), "Grease")
		expectNot(t, a.get("/stock/export.txt?archived=1&"+filter), "Grease")
	}
}

// Nothing archived is no failed search, unless there is one.
func TestNoArchivedItems(t *testing.T) {
	a := newApp(t)
	k390, k1290 := a.seed()
	one, two := "v="+itoa(k390), "&v="+itoa(k1290)
	for query, want := range map[string]string{
		"":                       "No archived items",
		"&general=1":             "No archived General items",
		"&" + one:                "No archived items for KTM 390",
		"&" + one + two:          "No archived items for KTM 390 and KTM 1290",
		"&" + one + "&general=1": "No archived items for KTM 390 and General",
		"&" + one + "&match=all": "No archived items for KTM 390", // the second vehicle was unticked
	} {
		rec := a.get("/stock?archived=1" + query)
		expect(t, rec, http.StatusOK, "<h3>"+want+"</h3>", "Clear filters", "· 0 items"+worthPlace)
		expectNot(t, rec, "Nothing matches")
	}
	for _, query := range []string{"&q=chain", "&low=1", "&instock=1", "&match=all&" + one + two} {
		expect(t, a.get("/stock?archived=1"+query), http.StatusOK, "<h3>Nothing matches</h3>")
	}
}

// What a gift or a warranty replacement cost, 0, isn't what the item is
// worth: the last price paid is.
func TestAFreePurchaseIsNotThePrice(t *testing.T) {
	a := newApp(t)
	made := a.post("/items", url.Values{"name": {"Spark Plug"}, "unit": {"piece"}, "quantity": {"2"}, "total_price": {"20"}, "bought_on": {"2026-10-01"}, "supplier": {"Moto24"}})
	expect(t, made, http.StatusSeeOther)
	page := made.Header().Get("Location")
	expect(t, a.post(page+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "total_price": {"0"}, "occurred_on": {"2026-10-20"}}), http.StatusSeeOther)
	rec := a.get(page)
	expect(t, rec, http.StatusOK, "3 pcs", "worth about 30.00", "<dt>Last price</dt><dd>10.00 <span class=\"nowrap\">EUR / piece</span></dd>", `<td class="num">0.00`)
	expect(t, a.get("/"), http.StatusOK, moneyTileOf("Stock value", "30.00"))
	expect(t, a.get("/stock/export.csv"), http.StatusOK, ",10.00,piece,30.00,2026-10-01,Moto24")
	// Only ever free: no price, and nothing it is worth.
	made = a.post("/items", url.Values{"name": {"Sticker"}, "unit": {"piece"}, "quantity": {"2"}, "total_price": {"0"}, "bought_on": {"2026-10-01"}})
	expect(t, made, http.StatusSeeOther)
	rec = a.get(made.Header().Get("Location"))
	expect(t, rec, http.StatusOK, "2 pcs")
	expectNot(t, rec, "worth about", "Prices <span", "Last price")
	expect(t, a.get("/"), http.StatusOK, moneyTileOf("Stock value", "30.00"))
}

// An archived item keeps only what it has: one with a kit and no stock
// changes said its stock changes stay.
func TestArchivedItemNamesWhatItKeeps(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	made := a.post("/items", url.Values{"name": {"Gasket"}, "unit": {"piece"}})
	expect(t, made, http.StatusSeeOther)
	page := made.Header().Get("Location")
	id := strings.TrimPrefix(page, "/items/")
	expect(t, a.get(page), http.StatusOK, "<h3>No activity yet</h3>", "<h3>No SKUs yet</h3>")
	expect(t, a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Head"}, "line_item": {id}, "line_qty": {"1"}, "line_unit": {"pcs"}}), http.StatusSeeOther)
	rec := a.postV(page+"/archive", nil)
	if f := flashOf(t, rec); f.Message != "Archived Gasket. Restore it any time." {
		t.Errorf("message = %q", f.Message)
	}
	expect(t, a.get(page), http.StatusOK, "Left out of stock, part lists and suggestions. It stays in 1 kit.", "<h3>No activity</h3></div>", "<h3>No SKUs</h3></div>")
}

// In stock can't be empty on the edit form, and says so; on a new item
// empty is 0.
func TestInStockIsRequiredOnTheEditForm(t *testing.T) {
	a := newApp(t)
	a.seed()
	box := regexp.MustCompile(`<input class="input" id="quantity"[^>]* required`)
	const star = `<label for="quantity">In stock</label><span class="req"`
	rec := a.get(itemPath(itemID(t, a.store, "Silkolene")) + "/edit")
	expect(t, rec, http.StatusOK, star)
	if !box.MatchString(rec.Body.String()) {
		t.Error("the edit form's In stock isn't required")
	}
	rec = a.get("/items/new")
	expectNot(t, rec, star)
	if box.MatchString(rec.Body.String()) {
		t.Error("the new item's In stock is required")
	}
}

// The side column: the photo, the facts, the SKUs, which can be many, then
// the kits.
func TestItemPageOrder(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	oil := itemID(t, a.store, "Silkolene")
	expect(t, a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Oil service"}, "line_item": {itoa(oil)}, "line_qty": {"1"}, "line_unit": {"l"}}), http.StatusSeeOther)
	rec := a.get("/items/" + itoa(oil))
	expect(t, rec, http.StatusOK)
	inOrder(t, rec.Body.String(), "photo-card", `<dl class="facts">`, "</svg> SKUs</h2>", "</svg> Service kits</h2>")
}

// An item saved for a vehicle deleted in another tab isn't saved: it
// quietly became a General one, or lost that vehicle.
func TestItemForADeletedVehicle(t *testing.T) {
	a := newApp(t)
	k390, k1290 := a.seed()
	oil := itemPath(itemID(t, a.store, "Motorex 10W50"))
	version := a.versionOf(oil)
	expect(t, a.postV(vehiclePath(k1290)+"/delete", nil), http.StatusSeeOther)

	form := url.Values{"name": {"Rags"}, "unit": {"piece"}, "vehicle": {itoa(k1290)}}
	const gone = "A vehicle you picked was deleted meanwhile. Check the vehicles and save again."
	expect(t, a.post("/items", form), http.StatusUnprocessableEntity, gone, `value="Rags"`)
	form["vehicle"] = []string{itoa(k390), itoa(k1290)}
	expect(t, a.post("/items", form), http.StatusUnprocessableEntity, gone)
	expect(t, a.post(oil, url.Values{"name": {"10W50"}, "unit": {"ml"}, "quantity": {"1500"}, "quantity_unit": {"ml"}, "quantity_was": {"1500"}, "version": {version}, "vehicle": {itoa(k1290)}}), http.StatusUnprocessableEntity, gone)
	// Without it, or with one picked twice, it saves.
	form["vehicle"] = []string{itoa(k390), itoa(k390)}
	expect(t, a.post("/items", form), http.StatusSeeOther)
}

// A refused pack size is marked itself, so the form starts there, and the
// rows' error says where to look, as a kit's parts' does.
func TestRefusedPackSize(t *testing.T) {
	a := newApp(t)
	for pack, msg := range map[string]string{"lots": "Pack size: ", "0": "Pack size must be more than 0"} {
		expect(t, a.post("/items", url.Values{"name": {"Oil"}, "unit": {"ml"}, "sku_code": {"MO-1"}, "sku_kind": {"oem"}, "sku_pack": {pack}, "sku_pack_unit": {"l"}}),
			http.StatusUnprocessableEntity, `<p class="field-error">Check the highlighted rows</p>`, msg, `aria-label="Pack size" aria-invalid="true"`)
	}
	expectNot(t, a.post("/items", url.Values{"name": {"Oil"}, "unit": {"ml"}, "sku_code": {""}, "sku_brand": {"Motorex"}, "sku_kind": {"oem"}}), `aria-invalid="true"`)
}

// A name that starts with its brand shows it once in the stock list, and
// sorts by what it shows.
func TestABrandInTheNameShowsOnce(t *testing.T) {
	a := newApp(t)
	for _, it := range []stock.ItemInput{
		{Name: "Motul Chain Lube", Brand: "Motul", Unit: stock.UnitPiece},
		{Name: "Air Filter", Brand: "Motul", Unit: stock.UnitPiece},
		{Name: "Grease", Brand: "Motul", Unit: stock.UnitPiece},
	} {
		it.Normalize()
		if _, err := a.store.CreateItem(context.Background(), it); err != nil {
			t.Fatal(err)
		}
	}
	rec := a.get("/stock")
	expect(t, rec, http.StatusOK, `<span class="brand">Motul</span> Air Filter`)
	expectNot(t, rec, `<span class="brand">Motul</span> Motul Chain Lube`)
	body := rec.Body.String()
	air, chain, grease := strings.Index(body, "> Air Filter"), strings.Index(body, "Motul Chain Lube"), strings.Index(body, "> Grease")
	if air < 0 || air > chain || chain > grease {
		t.Errorf("Air Filter at %d, Chain Lube at %d, Grease at %d", air, chain, grease)
	}
}

// Shown in follows In stock's unit until another is picked: a refused save
// and "add another" keep what it was.
func TestShownInFollowsUntilPicked(t *testing.T) {
	a := newApp(t)
	field := func(rec *httptest.ResponseRecorder) string {
		t.Helper()
		m := regexp.MustCompile(`<select[^>]*name="shown_in"[^>]*>`).FindString(rec.Body.String())
		if m == "" {
			t.Fatal("no Shown in on the form")
		}
		return m
	}
	if s := field(a.get("/items/new")); !strings.Contains(s, "data-follow") {
		t.Errorf("a new item's: %s", s)
	}
	// As the browser sends it: Counted in is the kind, the unit beside the
	// amount says which system.
	form := url.Values{"name": {""}, "unit": {"ml"}, "quantity": {"5"}, "quantity_unit": {"qt"}}
	for _, c := range []struct {
		shown   string
		follows bool
	}{{"qt", true}, {"gal", false}, {"", false}} {
		form.Set("shown_in", c.shown)
		rec := a.post("/items", form)
		expect(t, rec, http.StatusUnprocessableEntity)
		if s := field(rec); strings.Contains(s, "data-follow") != c.follows {
			t.Errorf("sent back with %q picked: %s", c.shown, s)
		}
	}
	form.Set("name", "Oil")
	form.Set("shown_in", "qt")
	form.Set("next", "new")
	rec := a.post("/items", form)
	expect(t, rec, http.StatusSeeOther)
	next := a.get(rec.Header().Get("Location"))
	if s := regexp.MustCompile(`(?s)<select[^>]*name="shown_in".*?</select>`).FindString(next.Body.String()); !strings.Contains(s, `value="qt" data-base="fl_oz" data-kind="ml" data-imperial selected`) {
		t.Errorf("the next item's Shown in = %s", s)
	}
}

// An adjustment's note has the length every stock change's has.
func TestAdjustNoteLength(t *testing.T) {
	a := newApp(t)
	a.seed()
	oil := itemID(t, a.store, "Silkolene")
	form := url.Values{"kind": {"adjusted"}, "amount": {"1"}, "amount_unit": {"l"}, "note": {strings.Repeat("x", 201)}}
	expect(t, a.post(itemPath(oil)+"/movements", form), http.StatusUnprocessableEntity, "Note is too long")
	form.Set("note", strings.Repeat("x", 200))
	expect(t, a.post(itemPath(oil)+"/movements", form), http.StatusSeeOther)
}

// Save and add another keeps the unit picked: five more typed is five more
// quarts, not fluid ounces.
func TestAddAnotherKeepsTheUnit(t *testing.T) {
	a := newApp(t)
	for _, c := range []struct{ base, sub, shown string }{
		{"ml", "l", ""}, {"ml", "qt", "qt"}, {"ml", "ml", ""}, {"g", "lb", "lb"}, {"g", "kg", ""}, {"piece", "pcs", ""},
	} {
		rec := a.post("/items", url.Values{"name": {"Oil in " + c.sub}, "unit": {c.base}, "quantity": {"5"}, "quantity_unit": {c.sub}, "shown_in": {c.shown}, "next": {"new"}})
		expect(t, rec, http.StatusSeeOther)
		page := a.get(rec.Header().Get("Location")).Body.String()
		for name, want := range map[string]string{"quantity_unit": c.sub, "min_unit": c.sub, "shown_in": c.shown} {
			field := regexp.MustCompile(`(?s)<select[^>]*name="` + name + `".*?</select>`).FindString(page)
			m := regexp.MustCompile(`value="([^"]*)"[^>]*\bselected`).FindStringSubmatch(field)
			if m == nil && want == "" { // Auto, the first
				continue
			}
			if m == nil || m[1] != want {
				t.Errorf("after %s, %s starts on %v, want %q", c.sub, name, m, want)
			}
		}
	}
}

// Chrome's date box turns a year typed as 28 into 0028.
func TestBestBeforeYear(t *testing.T) {
	a := newApp(t)
	a.seed()
	oil := itemPath(itemID(t, a.store, "Silkolene"))
	entry, err := a.store.AddShopping(t.Context(), stock.ShoppingInput{ItemID: ptr(itemID(t, a.store, "Silkolene"))})
	if err != nil {
		t.Fatal(err)
	}
	for on, says := range map[string]string{"0028-06-01": "That is too far in the past", "2201-06-01": "That is too far in the future"} {
		expect(t, a.post(oil+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "expires_on": {on}}), http.StatusUnprocessableEntity, says)
		expect(t, a.post("/items", url.Values{"name": {"Glue"}, "unit": {"piece"}, "expires_on": {on}}), http.StatusUnprocessableEntity, says)
		expect(t, a.postV("/shopping/"+itoa(entry)+"/bought", url.Values{"amount": {"1"}, "expires_on": {on}}), http.StatusUnprocessableEntity, says)
	}
	// Long past is a date all the same: an old tin.
	expect(t, a.post(oil+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "expires_on": {"2015-06-01"}}), http.StatusSeeOther)
}

// Sent back with a mistake, the edit form still offers the archived vehicle
// the item has, though it was unticked: the store would still take it.
func TestArchivedTagStaysOnARefusedEdit(t *testing.T) {
	a := newApp(t)
	k390, k1290 := a.seed()
	ring := itemPath(itemID(t, a.store, "O-Ring"))
	if err := a.store.ArchiveVehicle(t.Context(), k1290, cur(t, a.store, store.WhatVehicle, k1290)); err != nil {
		t.Fatal(err)
	}
	chip := `name="vehicle" value="` + itoa(k1290) + `"`
	expect(t, a.get(ring+"/edit"), http.StatusOK, chip)
	rec := a.postV(ring, url.Values{"name": {""}, "unit": {"piece"}, "quantity": {"6"}, "quantity_was": {"6"}, "vehicle": {itoa(k390)}})
	expect(t, rec, http.StatusUnprocessableEntity, chip)
	if regexp.MustCompile(chip + `[^>]*checked`).MatchString(rec.Body.String()) {
		t.Error("it was unticked")
	}
}

// A scanner may type a UPC-A with its leading 0, as an EAN-13.
func TestSearchFindsABarcodeInEitherLength(t *testing.T) {
	a := newApp(t)
	expect(t, a.post("/items", url.Values{"name": {"Chain lube"}, "unit": {"piece"}, "quantity": {"1"}, "sku_code": {"036000291452"}, "sku_kind": {"barcode"}, "sku_brand": {""}, "sku_pack": {""}, "sku_pack_unit": {""}}), http.StatusSeeOther)
	for _, code := range []string{"036000291452", "0036000291452", "0 036000 291452", "00036000291452"} {
		rec := a.get("/stock?q=" + url.QueryEscape(code))
		expect(t, rec, http.StatusOK, "Chain lube")
		expectNot(t, rec, "Nothing matches")
	}
	expect(t, a.get("/stock?q=5901234123457"), http.StatusOK, "Add item with this barcode")
}

// With everything archived there were items: the empty stock leads to them.
func TestStockWithEverythingArchived(t *testing.T) {
	a := newApp(t)
	expect(t, a.get("/stock"), http.StatusOK, "No items yet")
	lube := a.newItem(stock.ItemInput{Name: "Chain lube", Unit: stock.UnitPiece, Quantity: 1})
	if _, err := a.store.ArchiveItem(t.Context(), lube, cur(t, a.store, store.WhatItem, lube)); err != nil {
		t.Fatal(err)
	}
	rec := a.get("/stock")
	expect(t, rec, http.StatusOK, "No active items", `href="/stock?archived=1"`)
	expectNot(t, rec, "No items yet")
}
