package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

// grease adds an item counted in grams, with qty in stock.
func (a *testApp) grease(qty float64) int64 {
	a.t.Helper()
	in := stock.ItemInput{Brand: "Motorex", Name: "Grease", Unit: stock.UnitGram, Quantity: qty}
	in.Normalize()
	id, err := a.store.CreateItem(context.Background(), in)
	if err != nil {
		a.t.Fatal(err)
	}
	return id
}

// Amounts are kept with at most two decimals of ml or g, and whole pieces.
// Every form refuses a finer amount with a reason (one typed in L or kg
// says what it comes to), keeps what was typed, and saves nothing; it is
// not rounded away.
func TestAmountsFinerThanTwoDecimalsAreRefused(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	pads := itemID(t, a.store, "Rear Brake")
	oil := itemID(t, a.store, "Silkolene")
	grease := a.grease(100)
	twoG := "Use at most two decimals of g"
	kg := "1.234567 kg is 1234.567 g: use at most two decimals of g"
	whole := "Pieces must be a whole number"
	newItem := func(unit, qty, sub string) url.Values {
		return url.Values{"name": {"Assembly paste"}, "unit": {unit}, "quantity": {qty}, "quantity_unit": {sub}}
	}
	kit := func(item int64, qty, unit string) url.Values {
		return url.Values{"vehicle_id": {itoa(k390)}, "name": {"Chain"}, "line_item": {itoa(item)}, "line_qty": {qty}, "line_unit": {unit}}
	}
	service := func(item int64, qty, unit string) url.Values {
		return url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Chain"}, "performed_on": {"2026-10-20"},
			"part_item": {itoa(item)}, "part_qty": {qty}, "part_unit": {unit}}
	}
	use := func(qty, unit string) url.Values {
		return url.Values{"kind": {"used"}, "amount": {qty}, "amount_unit": {unit}}
	}

	for _, tt := range []struct {
		name, path string
		form       url.Values
		want       string
	}{
		{"item: 0.234 g", "/items", newItem("g", "0.234", "g"), twoG},
		{"item: 1.234567 kg", "/items", newItem("g", "1.234567", "kg"), kg},
		{"item: 1.0004 pieces", "/items", newItem("piece", "1.0004", "pcs"), whole},
		{"item: minimum 0.001 ml", "/items", url.Values{"name": {"X"}, "unit": {"ml"}, "min_quantity": {"0.001"}, "min_unit": {"ml"}},
			"Use at most two decimals of ml"},
		{"item: pack size 0.000001 L", "/items", url.Values{"name": {"X"}, "unit": {"ml"}, "sku_code": {"SK-1"}, "sku_kind": {"oem"},
			"sku_pack": {"0.000001"}, "sku_pack_unit": {"l"}}, "0.000001 L is 0.001 ml"},
		{"use: 0.234 g", itemPath(grease) + "/movements", use("0.234", "g"), "Use at most two decimals of g"},
		{"use: 1.234567 kg", itemPath(grease) + "/movements", use("1.234567", "kg"), kg},
		{"use: 1.0004 pieces", itemPath(pads) + "/movements", use("1.0004", "pcs"), "Pieces must be a whole number"},
		{"kit: 0.234 g", "/kits", kit(grease, "0.234", "g"), twoG},
		{"kit: 1.234567 kg", "/kits", kit(grease, "1.234567", "kg"), kg},
		{"kit: 1.0004 pieces", "/kits", kit(pads, "1.0004", "pcs"), whole},
		{"service: 0.234 g", "/services", service(grease, "0.234", "g"), twoG},
		{"service: 1.234567 kg", "/services", service(grease, "1.234567", "kg"), kg},
		{"service: 1.0004 pieces", "/services", service(pads, "1.0004", "pcs"), whole},
		{"service: 0.001 L", "/services", service(oil, "0.000001", "l"), "0.000001 L is 0.001 ml"},
		{"shopping: 0.234 g", "/shopping", url.Values{"item": {"Paste"}, "quantity": {"0.234"}, "quantity_unit": {"g"}}, twoG},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := a.post(tt.path, tt.form)
			typed := tt.form.Get("quantity") + tt.form.Get("amount") + tt.form.Get("line_qty") + tt.form.Get("part_qty") +
				tt.form.Get("min_quantity") + tt.form.Get("sku_pack")
			expect(t, rec, http.StatusUnprocessableEntity, tt.want, `value="`+typed+`"`)
		})
	}
	// Nothing was saved, and no stock moved.
	var items, kits, services, shopping int
	if err := a.pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM items), (SELECT count(*) FROM service_kits),
		(SELECT count(*) FROM service_records), (SELECT count(*) FROM shopping_entries)`).Scan(&items, &kits, &services, &shopping); err != nil {
		t.Fatal(err)
	}
	if items != 7 || kits != 0 || services != 0 || shopping != 0 {
		t.Errorf("saved: %d items, %d kits, %d services, %d shopping list entries; want only the 7 items", items, kits, services, shopping)
	}
	if got := a.quantity(t, grease); got != 100 {
		t.Errorf("grease = %v, want 100", got)
	}
	a.ledger(t)

	// Two decimals of g are fine, also typed in kg: 1.2345 kg is 1234.5 g.
	rec := a.post("/items", newItem("g", "1.2345", "kg"))
	expect(t, rec, http.StatusSeeOther)
	if got := a.quantity(t, mustID(t, rec.Header().Get("Location"))); got != 1234.5 {
		t.Errorf("1.2345 kg stored as %v g, want 1234.5", got)
	}
	expect(t, a.post(itemPath(grease)+"/movements", use("0.25", "g")), http.StatusSeeOther)
	if got := a.quantity(t, grease); got != 99.75 {
		t.Errorf("grease = %v, want 99.75", got)
	}
	a.ledger(t)
}

// With amounts kept to two decimals, as the pages show them, "not enough
// stock" can't name the amount asked for: using 0.231 g of 0.23 g used to
// fail with "Only 0.23 g in stock" (and "have 0.23 g, need 0.23 g" where
// the whole error shows). Now the amount itself is refused.
func TestNotEnoughStockNeverReadsTheSameAmountTwice(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	grease := a.grease(0.23)
	rec := a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Chain"}, "performed_on": {"2026-10-20"},
		"part_item": {itoa(grease)}, "part_qty": {"0.231"}, "part_unit": {"g"}})
	expect(t, rec, http.StatusUnprocessableEntity, "Use at most two decimals of g")
	noShortRow(t, rec)
	rec = a.post(itemPath(grease)+"/movements", url.Values{"kind": {"used"}, "amount": {"0.231"}, "amount_unit": {"g"}})
	expect(t, rec, http.StatusUnprocessableEntity, "Use at most two decimals of g")
	expectNot(t, rec, "Only 0.23 g in stock")
	// One hundredth more than there is says so plainly.
	rec = a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Chain"}, "performed_on": {"2026-10-20"},
		"part_item": {itoa(grease)}, "part_qty": {"0.24"}, "part_unit": {"g"}})
	expect(t, rec, http.StatusUnprocessableEntity,
		`<span class="badge badge-danger" data-stock-level="short" data-hint="Need 0.24 g" aria-description="Need 0.24 g"><svg class="icon" aria-hidden="true"><use href="#i-triangle-alert"></use></svg> 0.23 g in stock</span>`)
	if got := a.quantity(t, grease); got != 0.23 {
		t.Errorf("grease = %v, want 0.23", got)
	}
	a.ledger(t)
}

// The suggestions' hidden amounts are checked like typed ones: a forged
// fractional piece or a third decimal of ml is not added (nor rounded).
func TestSuggestionAmountsAreChecked(t *testing.T) {
	a := newApp(t)
	a.seed()
	pads := itemID(t, a.store, "Rear Brake")
	oil := itemID(t, a.store, "Silkolene")
	ring := itemID(t, a.store, "O-Ring")
	rec := a.post("/shopping/suggestions", url.Values{"item_id": {itoa(pads), itoa(oil), itoa(ring)},
		"qty": {"1.5", "12.255", "2"}, "note": {"", "", ""}})
	expect(t, rec, http.StatusSeeOther)
	if f := flashOf(t, rec); f.Message != "Added OEM Oil Filter O-Ring to the shopping list" {
		t.Errorf("flash = %q", f.Message)
	}
	list, err := a.store.ListShopping(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ItemID == nil || *list[0].ItemID != ring {
		t.Errorf("listed: %+v; want only the O-rings", list)
	}
	expect(t, a.post("/shopping/suggestions", url.Values{"item_id": {itoa(oil)}, "qty": {"12.25"}}), http.StatusSeeOther)
	if q := shoppingQty(t, a, oil); q != 12.25 {
		t.Errorf("oil listed with %v, want 12.25", q)
	}
}

func shoppingQty(t *testing.T, a *testApp, item int64) float64 {
	t.Helper()
	list, err := a.store.ListShopping(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list {
		if e.ItemID != nil && *e.ItemID == item && e.Quantity != nil {
			return *e.Quantity
		}
	}
	return 0
}

// An item counted in US imperial units: In stock in qt makes it a volume
// in fl oz, stored as such (2 qt is 64 fl oz), shown in the largest unit
// that reads exactly, bought and used in its own system and never in the
// other's; Counted in shows Volume. A free-text shopping list entry in qt is in
// fl oz too.
func TestImperialItem(t *testing.T) {
	a := newApp(t)
	rec := a.post("/items", url.Values{"name": {"Motul 7100"}, "unit": {"ml"}, "quantity": {"2"}, "quantity_unit": {"qt"},
		"min_quantity": {"16"}, "min_unit": {"floz"}, "total_price": {"30"}, "bought_on": {"2026-10-29"}})
	expect(t, rec, http.StatusSeeOther)
	path := rec.Header().Get("Location")
	id := mustID(t, path)
	it, err := a.store.GetItem(context.Background(), id)
	if err != nil || it.Unit != stock.UnitFlOz || it.Quantity != 64 || it.MinQuantity == nil || *it.MinQuantity != 16 {
		t.Fatalf("item = %s %v min %v (%v), want 64 fl oz, min 16", it.Unit, it.Quantity, it.MinQuantity, err)
	}
	expect(t, a.get(path), http.StatusOK, "2 qt", "<dt>Last price</dt><dd>15.00 <span class=\"nowrap\">EUR / qt</span></dd>")
	expect(t, a.post(path+"/movements", url.Values{"kind": {"bought"}, "amount": {"12 fl oz"}}), http.StatusSeeOther)
	expect(t, a.get(path), http.StatusOK, "76 fl oz")
	expect(t, a.post(path+"/movements", url.Values{"kind": {"used"}, "amount": {"1"}, "amount_unit": {"l"}}),
		http.StatusUnprocessableEntity, "use L for an item counted in fl oz")
	it, _ = a.store.GetItem(context.Background(), id)
	if it.Quantity != 76 {
		t.Errorf("after using 1 L of an fl oz item: %v fl oz, want 76 (refused)", it.Quantity)
	}
	edit := a.get(path + "/edit")
	expect(t, edit, http.StatusOK, `name="unit" value="ml" checked`, `<option value="floz" data-base="fl_oz" data-kind="ml" data-imperial selected>fl oz</option>`, "<hr>")
	rec = a.post("/shopping", url.Values{"item": {"Coolant"}, "quantity": {"1 gal"}})
	expect(t, rec, http.StatusSeeOther)
	expect(t, a.get("/shopping"), http.StatusOK, "1 gal")
}

// TestUnitBoxesLock checks the unit beside an amount: locked (posted, but
// no chevron and nothing opens it) with one unit to offer or none yet, a
// dropdown otherwise (the "unit-select" partial; app.js keeps it so).
func TestUnitBoxesLock(t *testing.T) {
	a := newApp(t)
	rec := a.post("/items", url.Values{"name": {"Filter"}, "unit": {"piece"}, "quantity": {"3"}})
	expect(t, rec, http.StatusSeeOther)
	filter := rec.Header().Get("Location")
	rec = a.post("/items", url.Values{"name": {"Oil"}, "unit": {"ml"}, "quantity": {"2"}, "quantity_unit": {"l"}})
	expect(t, rec, http.StatusSeeOther)
	oil := rec.Header().Get("Location")
	const locked = `aria-disabled="true" tabindex="-1"`

	// The item page's Bought, Used and Adjusted: pcs alone is locked.
	expect(t, a.get(filter), http.StatusOK, `name="amount_unit" aria-label="Unit" `+locked+`>`)
	expect(t, a.get(oil), http.StatusOK, `name="amount_unit" aria-label="Unit">`)
	expectNot(t, a.get(oil), `name="amount_unit" aria-label="Unit" `+locked)
	// A part row before its item: the locked "unit".
	a.seed()
	expect(t, a.get("/services/new"), http.StatusOK, `name="part_unit" aria-label="Unit" autocomplete="off" data-part-unit `+locked+`>`,
		`<option value="" data-base="">unit</option>`)
	// Shopping's Item may be something new, counted in any unit: no "unit".
	shopping := a.get("/shopping")
	expect(t, shopping, http.StatusOK, `name="quantity_unit" aria-label="Unit" autocomplete="off" data-part-unit>`)
	expectNot(t, shopping, `<option value="" data-base="">unit</option>`)
	// A locked unit is posted like any other.
	expect(t, a.post(filter+"/movements", url.Values{"kind": {"used"}, "amount": {"1"}, "amount_unit": {"pcs"}}), http.StatusSeeOther)
	expect(t, a.get(filter), http.StatusOK, "2 pcs")
}

// TestNewItemTakesTheTypedUnit checks that a new item's system is the unit
// typed in In stock, as saving reads the amount, whatever the picker says:
// "5 qt" with ml picked is 5 qt, not refused as qt on an ml item.
func TestNewItemTakesTheTypedUnit(t *testing.T) {
	a := newApp(t)
	for _, tt := range []struct {
		kind, qty, sub string
		unit           stock.Unit
		want           float64
	}{
		{"ml", "5 qt", "ml", stock.UnitFlOz, 160},
		{"ml", "1 gallon", "ml", stock.UnitFlOz, 128},
		{"ml", "12 oz", "ml", stock.UnitFlOz, 12}, // a volume's oz is fl oz
		{"g", "3 LBS", "g", stock.UnitOz, 48},
		{"ml", "5 L", "ml", stock.UnitML, 5000},
	} {
		rec := a.post("/items", url.Values{"name": {"Item " + tt.qty}, "unit": {tt.kind}, "quantity": {tt.qty}, "quantity_unit": {tt.sub}})
		expect(t, rec, http.StatusSeeOther)
		it, err := a.store.GetItem(context.Background(), mustID(t, rec.Header().Get("Location")))
		if err != nil || it.Unit != tt.unit || it.Quantity != tt.want {
			t.Errorf("%s %q with %s picked: %v %s (%v), want %v %s", tt.kind, tt.qty, tt.sub, it.Quantity, it.Unit, err, tt.want, tt.unit)
		}
	}
	// Keep at least in the other system is refused at its own field.
	expect(t, a.post("/items", url.Values{"name": {"Mixed"}, "unit": {"ml"}, "quantity": {"4"}, "quantity_unit": {"l"},
		"min_quantity": {"1"}, "min_unit": {"qt"}}), http.StatusUnprocessableEntity, `id="min_quantity-err"`, "use qt for an item counted in ml")
}

// TestOuncesOnAFluidOunceItem checks that "oz" on an item counted in fl oz
// is its fluid ounce, as US labels write it, and stays a weight elsewhere.
func TestOuncesOnAFluidOunceItem(t *testing.T) {
	a := newApp(t)
	rec := a.post("/items", url.Values{"name": {"Brake fluid"}, "unit": {"ml"}, "quantity": {"32"}, "quantity_unit": {"floz"}})
	expect(t, rec, http.StatusSeeOther)
	fluid := rec.Header().Get("Location")
	expect(t, a.post(fluid+"/movements", url.Values{"kind": {"used"}, "amount": {"12 oz"}}), http.StatusSeeOther)
	expect(t, a.get(fluid), http.StatusOK, "20 fl oz")
	rec = a.post("/items", url.Values{"name": {"Fork oil"}, "unit": {"ml"}, "quantity": {"1"}, "quantity_unit": {"l"}})
	expect(t, rec, http.StatusSeeOther)
	expect(t, a.post(rec.Header().Get("Location")+"/movements", url.Values{"kind": {"used"}, "amount": {"12 oz"}}),
		http.StatusUnprocessableEntity, "use oz for an item counted in ml")
}

// TestCommaFollowsNumberFormat checks amounts and prices over HTTP: with
// the 1,500.50 number format "1,000 qt" is a thousand quarts and
// "1,250.50" a price, and "1,5" is refused; with the others a comma is the
// decimal mark.
func TestCommaFollowsNumberFormat(t *testing.T) {
	a := newApp(t)
	rec := a.post("/items", url.Values{"name": {"Motor oil"}, "unit": {"ml"}, "quantity": {"1"}, "quantity_unit": {"qt"}})
	expect(t, rec, http.StatusSeeOther)
	oil := rec.Header().Get("Location")
	id := mustID(t, oil)
	qty := func() float64 {
		it, err := a.store.GetItem(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		return it.Quantity
	}
	expect(t, a.post(oil+"/movements", url.Values{"kind": {"bought"}, "amount": {"1,5"}, "amount_unit": {"qt"}, "total_price": {"19,90"}}), http.StatusSeeOther)
	if q := qty(); q != 80 {
		t.Errorf("after 1,5 qt with a decimal comma: %v fl oz, want 80", q)
	}
	useSettings(t, func(s *stock.Settings) { s.NumberFormat = stock.NumberCommaDot })
	expect(t, a.post(oil+"/movements", url.Values{"kind": {"bought"}, "amount": {"1,000"}, "amount_unit": {"qt"}, "total_price": {"1,250.50"}}), http.StatusSeeOther)
	if q := qty(); q != 32080 {
		t.Errorf("after 1,000 qt in 1,500.50: %v fl oz, want 32080", q)
	}
	expect(t, a.get(oil), http.StatusOK, "<strong>1.25</strong> <span>EUR / qt</span>", "1,250.50")
	expect(t, a.post(oil+"/movements", url.Values{"kind": {"used"}, "amount": {"1,5"}, "amount_unit": {"qt"}}),
		http.StatusUnprocessableEntity, "commas group thousands in 1,500.50")
	expect(t, a.post(oil+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "amount_unit": {"qt"}, "total_price": {"19,90"}}),
		http.StatusUnprocessableEntity, "commas group thousands in 1,500.50")
}

// TestSystemChangeRefusedAtInStock checks that changing an item with
// history from ml to fl oz is refused at In stock, where its unit is
// picked, not at Counted in, which didn't change.
func TestSystemChangeRefusedAtInStock(t *testing.T) {
	a := newApp(t)
	a.seed()
	path := "/items/" + itoa(itemID(t, a.store, "Silkolene"))
	form := url.Values{"name": {"15W50 PRO 4 XP"}, "brand": {"Silkolene"}, "unit": {"ml"}, "quantity": {"16"},
		"quantity_unit": {"floz"}, "quantity_was": {"525"}}
	expect(t, a.postV(path, form), http.StatusUnprocessableEntity, `id="quantity-err"`,
		"This item is counted in ml, which can&#39;t be changed once the item has stock changes")
	form.Set("unit", "g")
	form.Set("quantity_unit", "g")
	expect(t, a.postV(path, form), http.StatusUnprocessableEntity, `id="unit-err"`, "Counted in can&#39;t be changed")
}

// TestItemsShownInTheirUnit checks that an item's amounts read in its
// Shown in on every page, and that only that field changes it: oil set up
// in qt reads 5 qt, not 1.25 gal, and brake fluid in fl oz reads 32 fl oz,
// not 1 qt; whatever unit In stock is edited in, the item keeps its own.
func TestItemsShownInTheirUnit(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	rec := a.post("/items", url.Values{"name": {"Motor oil"}, "unit": {"ml"}, "quantity": {"5 qt"}, "quantity_unit": {"ml"},
		"shown_in": {"qt"}, "vehicle": {itoa(k390)}, "total_price": {"23.99"}})
	expect(t, rec, http.StatusSeeOther)
	oil := rec.Header().Get("Location")
	rec = a.post("/items", url.Values{"name": {"Brake fluid"}, "unit": {"ml"}, "quantity": {"32"}, "quantity_unit": {"floz"}, "shown_in": {"floz"}})
	expect(t, rec, http.StatusSeeOther)
	fluid := rec.Header().Get("Location")

	expect(t, a.get(oil), http.StatusOK, `id="item-qty">5 qt<`, "<dt>Last price</dt><dd>4.80 <span class=\"nowrap\">EUR / qt</span></dd>")
	expect(t, a.get(fluid), http.StatusOK, `id="item-qty">32 fl oz<`)
	stockPage := a.get("/stock?view=list")
	expect(t, stockPage, http.StatusOK, ">5 qt<", ">32 fl oz<", `">Use 8 fl oz</span>`)
	expectNot(t, stockPage, "1.25 gal", ">1 qt<")
	expect(t, a.get("/stock/export.csv"), http.StatusOK, "5 qt", "32 fl oz")

	// A kit line and the shopping list read in the item's unit too; a
	// free-text entry typed in qt reads in qt.
	rec = a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Oil service"}, "interval_months": {"12"},
		"line_item": {itoa(mustID(t, oil))}, "line_qty": {"192"}, "line_unit": {"floz"}})
	expect(t, rec, http.StatusSeeOther)
	expect(t, a.get(rec.Header().Get("Location")), http.StatusOK, ">6 qt<", ">5 qt<", ">1 qt<")
	expect(t, a.post("/shopping", url.Values{"item": {"Gear oil"}, "quantity": {"5 qt"}}), http.StatusSeeOther)
	expect(t, a.get("/shopping"), http.StatusOK, ">5 qt<")

	// − leaves 152 fl oz, still in qt: 4.75 qt.
	expect(t, a.post(oil+"/adjust", url.Values{"dir": {"down"}}), http.StatusSeeOther)
	expect(t, a.get(oil), http.StatusOK, `id="item-qty">4.75 qt<`)

	// 150 fl oz doesn't fit qt in two decimals: it reads, and the edit box
	// opens, in fl oz; Shown in opens on qt, and saving keeps it.
	expect(t, a.post(oil+"/movements", url.Values{"kind": {"used"}, "amount": {"2 fl oz"}}), http.StatusSeeOther)
	expect(t, a.get(oil), http.StatusOK, `id="item-qty">150 fl oz<`)
	edit := a.get(oil + "/edit")
	expect(t, edit, http.StatusOK, `name="quantity" value="150"`)
	if got := shownSelected(t, edit.Body.String()); got != "qt" {
		t.Errorf("the edit form's Shown in: %q, want qt", got)
	}
	shown := func(want string) {
		t.Helper()
		if it, _ := a.store.GetItem(context.Background(), mustID(t, oil)); it.ShownIn != want {
			t.Errorf("shown in %q, want %q", it.ShownIn, want)
		}
	}
	form := url.Values{"name": {"Motor oil"}, "unit": {"ml"}, "quantity": {"150"}, "quantity_unit": {"floz"}, "quantity_was": {"150"},
		"shown_in": {"qt"}, "vehicle": {itoa(k390)}}
	expect(t, a.postV(oil, form), http.StatusSeeOther)
	shown("qt")
	// In stock typed in gal: Shown in stays as it is.
	form.Set("quantity", "1.17 gal") // 149.76 fl oz
	form.Set("quantity_unit", "qt")
	expect(t, a.postV(oil, form), http.StatusSeeOther)
	shown("qt")
	form.Set("quantity_was", "149.76")
	form.Set("shown_in", "floz")
	expect(t, a.postV(oil, form), http.StatusSeeOther)
	shown("floz")
	form.Set("shown_in", "")
	expect(t, a.postV(oil, form), http.StatusSeeOther)
	shown("")
	// A unit of the other system is refused at Shown in.
	form.Set("shown_in", "l")
	expect(t, a.postV(oil, form), http.StatusUnprocessableEntity, `id="shown_in-err"`, "Choose Auto or a unit of what the item is counted in")
}

// TestAutoReadsInTheLargestUnit checks Shown in's Auto, the default for
// pieces and metric: coolant reads 640 ml, and its edit box opens in ml;
// after a 1 L bottle it reads 1.64 L. A piece item's Shown in is Auto
// whatever is posted, and a free-text entry typed in L is on Auto too.
func TestAutoReadsInTheLargestUnit(t *testing.T) {
	a := newApp(t)
	rec := a.post("/items", url.Values{"name": {"Coolant M3.0"}, "unit": {"ml"}, "quantity": {"640"}, "quantity_unit": {"ml"}, "shown_in": {""}})
	expect(t, rec, http.StatusSeeOther)
	coolant := rec.Header().Get("Location")
	expect(t, a.get(coolant), http.StatusOK, `id="item-qty">640 ml<`)
	edit := a.get(coolant + "/edit")
	expect(t, edit, http.StatusOK, `name="quantity" value="640"`)
	if got := shownSelected(t, edit.Body.String()); got != "" {
		t.Errorf("the edit form's Shown in: %q, want Auto", got)
	}
	expect(t, a.post(coolant+"/movements", url.Values{"kind": {"bought"}, "amount": {"1 L"}}), http.StatusSeeOther)
	expect(t, a.get(coolant), http.StatusOK, `id="item-qty">1.64 L<`)
	expect(t, a.get(coolant+"/edit"), http.StatusOK, `name="quantity" value="1.64"`)

	rec = a.post("/items", url.Values{"name": {"Spark plug"}, "unit": {"piece"}, "quantity": {"2"}, "quantity_unit": {"pcs"}, "shown_in": {"pcs"}})
	expect(t, rec, http.StatusSeeOther)
	if it, _ := a.store.GetItem(context.Background(), mustID(t, rec.Header().Get("Location"))); it.ShownIn != "" {
		t.Errorf("a piece item: shown in %q, want Auto", it.ShownIn)
	}
	expect(t, a.post("/shopping", url.Values{"item": {"Fork oil"}, "quantity": {"1.5 L"}}), http.StatusSeeOther)
	expect(t, a.get("/shopping"), http.StatusOK, ">1.5 L<")
	list, err := a.store.ListShopping(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list {
		if e.FreeText == "Fork oil" && e.ItemShown != "" {
			t.Errorf("a free-text entry typed in L: shown in %q, want Auto", e.ItemShown)
		}
	}
}

// shownSelected is the value of the option the item form's Shown in opens
// on ("" for Auto).
func shownSelected(t *testing.T, body string) string {
	t.Helper()
	i := strings.Index(body, `id="shown_in"`)
	if i < 0 {
		t.Fatal("no Shown in")
	}
	sel := body[i:]
	sel = sel[:strings.Index(sel, "</select>")]
	m := regexp.MustCompile(`<option value="([^"]*)"[^>]* selected>`).FindStringSubmatch(sel)
	if m == nil {
		t.Fatal("Shown in has nothing selected")
	}
	return m[1]
}

// TestPacksReadAsTyped checks that a SKU's pack reads in the unit it was
// typed in, as its label does, whatever unit the item is shown in: a 1 L
// bottle of an oil set up in ml reads 1 L, not 1 000 ml, and a 32 fl oz
// bottle of an oil shown in qt reads 32 fl oz, not 1 qt. The edit form
// opens on it, the export says it, the trash keeps it, and a SKU saved
// before packs kept their unit reads in the largest unit that fits.
func TestPacksReadAsTyped(t *testing.T) {
	a := newApp(t)
	ctx := context.Background()
	rec := a.post("/items", url.Values{"name": {"Fork oil"}, "unit": {"ml"}, "quantity": {"500"}, "quantity_unit": {"ml"},
		"sku_code": {"SK-1L", "SK-4L", "SK-ML"}, "sku_kind": {"oem", "oem", "oem"},
		"sku_pack": {"1", "4 L", "250"}, "sku_pack_unit": {"l", "ml", "ml"}})
	expect(t, rec, http.StatusSeeOther)
	fork := rec.Header().Get("Location")
	page := a.get(fork)
	expect(t, page, http.StatusOK, `id="item-qty">500 ml<`, `<td class="num">1 L</td>`, `<td class="num">4 L</td>`, `<td class="num">250 ml</td>`)
	expectNot(t, page, "000 ml")
	expect(t, a.get("/stock/export.csv"), http.StatusOK, "pack 1 L", "pack 4 L", "pack 250 ml")
	l := `<option value="l" data-base="ml" data-kind="ml" selected>L</option>`
	expect(t, a.get(fork+"/edit"), http.StatusOK, `name="sku_pack" autocomplete="off" value="1"`, `name="sku_pack" autocomplete="off" value="4"`, `name="sku_pack" autocomplete="off" value="250"`, l)

	rec = a.post("/items", url.Values{"name": {"Motor oil"}, "unit": {"ml"}, "quantity": {"5"}, "quantity_unit": {"qt"}, "shown_in": {"qt"},
		"sku_code": {"MO-32"}, "sku_kind": {"oem"}, "sku_pack": {"32"}, "sku_pack_unit": {"floz"}})
	expect(t, rec, http.StatusSeeOther)
	motor := rec.Header().Get("Location")
	expect(t, a.get(motor), http.StatusOK, `id="item-qty">5 qt<`, `<td class="num">32 fl oz</td>`)

	// The trash keeps it.
	id := mustID(t, fork)
	it, err := a.store.GetItem(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	trashID, err := a.store.DeleteItem(ctx, id, it.Version)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.RestoreTrash(ctx, trashID); err != nil {
		t.Fatal(err)
	}
	expect(t, a.get(fork), http.StatusOK, `<td class="num">1 L</td>`, `<td class="num">4 L</td>`)

	// A SKU from before: the largest unit that fits.
	if _, err := a.pool.Exec(ctx, `INSERT INTO item_skus (item_id, code, pack_size) VALUES ($1, 'OLD-1L', 1000)`, id); err != nil {
		t.Fatal(err)
	}
	expect(t, a.get(fork), http.StatusOK, `<td class="num">1 L</td>`)
	expectNot(t, a.get(fork), "000 ml")
}

// A stock change refused for what is left says so in the unit the item is
// shown in, as its page does.
func TestRefusedChangeKeepsShownIn(t *testing.T) {
	a := newApp(t)
	oil := a.newItem(stock.ItemInput{Name: "Fork oil", Unit: stock.UnitFlOz, ShownIn: "qt"})
	page := itemPath(oil)
	expect(t, a.post(page+"/movements", url.Values{"kind": {"bought"}, "amount": {"8"}, "amount_unit": {"qt"}}), http.StatusSeeOther)
	expect(t, a.post(page+"/movements", url.Values{"kind": {"used"}, "amount": {"3"}, "amount_unit": {"qt"}}), http.StatusSeeOther)
	moves, err := a.store.ListMovements(context.Background(), store.MovementFilter{ItemID: oil})
	if err != nil || len(moves) != 2 {
		t.Fatalf("changes = %+v, %v", moves, err)
	}
	bought := "/movements/" + itoa(moves[1].ID)
	expect(t, a.postV(bought+"/delete", nil), http.StatusUnprocessableEntity, "Only 5 qt left in stock, so this change can&#39;t take away 8 qt.")
	expect(t, a.postV(bought, url.Values{"amount": {"1"}, "amount_unit": {"qt"}, "occurred_on": {"2026-10-20"}}),
		http.StatusUnprocessableEntity, "Only 5 qt left in stock, so this change can&#39;t take away 7 qt.")
}

// 0 gets one answer in every form of a stock change, with its box's name.
func TestZeroAmountIsRefusedOneWay(t *testing.T) {
	a := newApp(t)
	a.seed()
	pads := itemID(t, a.store, "Rear Brake")
	zero := url.Values{"amount": {"0"}, "amount_unit": {"pcs"}, "occurred_on": {"2026-10-20"}}
	kind := func(k string) url.Values {
		form := url.Values{"kind": {k}}
		for key, v := range zero {
			form[key] = v
		}
		return form
	}
	refused := func(rec *httptest.ResponseRecorder, label string) {
		t.Helper()
		expect(t, rec, http.StatusUnprocessableEntity, ">"+label+"</label>", label+" must be more than 0")
	}
	change := func(k stock.MovementKind) string {
		t.Helper()
		moves, err := a.store.ListMovements(context.Background(), store.MovementFilter{ItemID: pads})
		i := slices.IndexFunc(moves, func(m stock.Movement) bool { return m.Kind == k })
		if err != nil || i < 0 {
			t.Fatalf("no %s change: %+v, %v", k, moves, err)
		}
		return "/movements/" + itoa(moves[i].ID)
	}
	page := itemPath(pads)
	for k, label := range map[string]string{"bought": "Amount bought", "used": "Amount used"} {
		expect(t, a.post(page+"/movements", url.Values{"kind": {k}, "amount": {"1"}}), http.StatusSeeOther)
		refused(a.post(page+"/movements", kind(k)), label)
		refused(a.postV(change(stock.MovementKind(k)), zero), label)
	}
	expect(t, a.post(page+"/adjust", url.Values{"dir": {"up"}}), http.StatusSeeOther)
	refused(a.postV(change(stock.MoveAdjusted), zero), "Amount")
	entry, err := a.store.AddShopping(context.Background(), stock.ShoppingInput{ItemID: &pads})
	if err != nil {
		t.Fatal(err)
	}
	refused(a.postV("/shopping/"+itoa(entry)+"/bought", zero), "Amount bought")
}
