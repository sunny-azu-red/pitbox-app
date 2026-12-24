package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

func TestKitServiceAndShoppingFlow(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	pads := itemID(t, a.store, "Rear Brake")
	oil := itemID(t, a.store, "Silkolene")

	rec := a.post("/kits", url.Values{
		"vehicle_id": {itoa(k390)}, "name": {"Oil service"}, "interval_distance": {"7,500"}, "interval_months": {"12"},
		"line_item": {itoa(oil), itoa(pads), ""}, "line_qty": {"1.7 L", "1", ""},
	})
	expect(t, rec, http.StatusSeeOther)
	kitPath := rec.Header().Get("Location")
	// Never done, it counts from the purchase (2020): overdue by its months.
	expect(t, a.get(kitPath), http.StatusOK, "1 part missing", "1\u202f175 ml", "Overdue")
	expect(t, a.get("/"), http.StatusOK, "Oil service", "Upcoming service")
	expect(t, a.get("/shopping"), http.StatusOK, "Short for the Oil service kit")

	// Logging the service fails while oil is short.
	svc := url.Values{
		"vehicle_id": {itoa(k390)}, "kit_id": {kitPath[len("/kits/"):]}, "title": {"Oil service"},
		"performed_on": {"2026-10-20"}, "odometer": {"12000"},
		"part_item": {itoa(oil), itoa(pads)}, "part_qty": {"1.7 L", "1"},
	}
	expect(t, a.post("/services", svc), http.StatusUnprocessableEntity, shortBadge("525 ml", "1.7 L"))

	// Shortfall to the shopping list, then mark it bought.
	expect(t, a.post(kitPath+"/shortfall", nil), http.StatusSeeOther)
	list, _ := a.store.ListShopping(context.Background())
	if len(list) != 1 || *list[0].Quantity != 1175 {
		t.Fatalf("shopping = %+v", list)
	}
	entry := "/shopping/" + itoa(list[0].ID)
	expect(t, a.get(entry+"/bought"), http.StatusOK, `value="1175"`)
	expect(t, a.postV(entry+"/bought", url.Values{"amount": {"4"}, "amount_unit": {"l"}, "total_price": {"45"}}), http.StatusSeeOther)
	expect(t, a.get("/shopping/export.txt"), http.StatusOK, "Shopping list")

	rec = a.post("/services", svc)
	expect(t, rec, http.StatusSeeOther)
	svcPath := rec.Header().Get("Location")
	expect(t, a.get(svcPath), http.StatusOK, "1.7 L", "12\u202f000 km")
	expect(t, a.get(kitPath), http.StatusOK, "Last done", "19\u202f500 km")
	expect(t, a.get("/services"), http.StatusOK, "Oil service")

	v, _ := a.store.GetVehicle(context.Background(), k390)
	if v.Odometer != 12000 {
		t.Errorf("odometer = %d", v.Odometer)
	}
	expect(t, a.postV(svcPath+"/delete", nil), http.StatusSeeOther)
	if it, _ := a.store.GetItem(context.Background(), oil); it.Quantity != 4525 {
		t.Errorf("oil after deleting service = %v", it.Quantity)
	}

	// Free text entries and suggestions.
	expect(t, a.post("/shopping", url.Values{"item": {"Chain lube"}, "quantity": {"2"}}), http.StatusSeeOther)
	expect(t, a.post("/shopping", url.Values{}), http.StatusUnprocessableEntity, "Choose an item or type what to buy")
	expect(t, a.post("/shopping/suggestions", url.Values{"item_id": {itoa(pads)}, "qty": {"2"}}), http.StatusSeeOther)
	expect(t, a.get("/shopping"), http.StatusOK, "Chain lube", "OEM Rear Brake Pads")

	expect(t, a.postV(kitPath+"/delete", nil), http.StatusSeeOther)
}

func TestServiceDateIsChecked(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	expect(t, a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Chain clean"}, "performed_on": {"2026-12-01"}}),
		http.StatusUnprocessableEntity, "That is in the future")
	expect(t, a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Chain clean"}, "performed_on": {"2026-10-29"}}),
		http.StatusSeeOther)
}

// Every service has a reading, with a kit or without: a new one without
// is refused, and so is an edit that clears it.
func TestServiceNeedsAReading(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	fields := url.Values{"vehicle_id": {itoa(k390)}, "title": {"Chain clean"}, "performed_on": {"2026-10-29"}}
	expect(t, a.get("/services/new?vehicle="+itoa(k390)), http.StatusOK, `<label for="odometer">Odometer<span class="label-unit"></span></label><span class="req"`)
	expect(t, a.post("/services", fields), http.StatusUnprocessableEntity, "Odometer is required")
	fields.Set("odometer", "10200")
	rec := a.post("/services", fields)
	expect(t, rec, http.StatusSeeOther)
	svc := rec.Header().Get("Location")
	expect(t, a.get(svc), http.StatusOK, "<dd>10 200 km</dd>")
	fields.Set("odometer", "")
	expect(t, a.postV(svc, fields), http.StatusUnprocessableEntity, "Odometer is required")
}

func TestDeletingAServicePutsTheOdometerBack(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	rec := a.post("/services", url.Values{"vehicle_id": {itoa(k390)}, "title": {"Chain clean"}, "performed_on": {"2026-10-29"}, "odometer": {"120000"}})
	expect(t, rec, http.StatusSeeOther)
	expect(t, a.get("/vehicles/"+itoa(k390)), http.StatusOK, `name="odometer" value="120000"`)
	expect(t, a.postV(rec.Header().Get("Location")+"/delete", nil), http.StatusSeeOther)
	expect(t, a.get("/vehicles/"+itoa(k390)), http.StatusOK, `name="odometer" value="10000"`)
}

func TestEditService(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	ctx := context.Background()
	oil := itemID(t, a.store, "Silkolene")
	rec := a.post("/services", url.Values{"vehicle_id": {itoa(k390)}, "title": {"Oil top-up"}, "performed_on": {"2026-10-29"},
		"odometer": {"11000"}, "labor_cost": {"1000"}, "part_item": {itoa(oil)}, "part_qty": {"100"}})
	expect(t, rec, http.StatusSeeOther)
	svc := rec.Header().Get("Location")

	expect(t, a.get(svc), http.StatusOK, `href="`+svc+`/edit"`)
	expect(t, a.get(svc+"/edit"), http.StatusOK, "Edit service", `value="Oil top-up"`, `value="1000.00"`, `value="11000"`,
		`action="`+svc+`"`, "Save service", haveBadge("525 ml")) // 425 ml left + the 100 ml this service returns

	expect(t, a.postV(svc, url.Values{"vehicle_id": {"999"}, "title": {"Oil top-up"}, "performed_on": {"2026-10-29"},
		"odometer": {"11000"}, "labor_cost": {"100"}, "part_item": {itoa(oil)}, "part_qty": {"5 L"}}),
		http.StatusUnprocessableEntity, shortBadge("525 ml", "5 L"))
	rec = a.postV(svc, url.Values{"vehicle_id": {"999"}, "title": {"Oil top-up"}, "performed_on": {"2026-10-29"},
		"odometer": {"11000"}, "labor_cost": {"100"}, "part_item": {itoa(oil)}, "part_qty": {"200"}})
	expect(t, rec, http.StatusSeeOther)
	if l := rec.Header().Get("Location"); l != svc {
		t.Errorf("location = %q", l)
	}
	if it, _ := a.store.GetItem(ctx, oil); it.Quantity != 325 {
		t.Errorf("oil = %v, want 325", it.Quantity)
	}
	got, _ := a.store.GetService(ctx, mustID(t, svc))
	if got.VehicleID != k390 || *got.LaborCost != 100 {
		t.Errorf("service = %+v", got)
	}
}

func TestPartRowsHaveUnits(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	ctx := context.Background()
	oil := itemID(t, a.store, "Silkolene")
	pads := itemID(t, a.store, "Rear Brake")

	// A bare number with the L unit is litres; with no unit chosen it is the base unit.
	rec := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Oil service"},
		"line_item": {itoa(oil), itoa(pads)}, "line_qty": {"1.7", "1"}, "line_unit": {"l", ""}})
	expect(t, rec, http.StatusSeeOther)
	kit := rec.Header().Get("Location")
	k, _ := a.store.GetKit(ctx, mustID(t, kit))
	if len(k.Lines) != 2 || k.Lines[0].Need != 1700 || k.Lines[1].Need != 1 {
		t.Fatalf("kit lines = %+v", k.Lines)
	}
	// A unit that doesn't fit the item is explained on its row.
	expect(t, a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Brakes"},
		"line_item": {itoa(pads)}, "line_qty": {"1"}, "line_unit": {"l"}}), http.StatusUnprocessableEntity, "Can&#39;t use L for an item counted in pcs")

	// Prefilled rows come with their unit and what is in stock.
	edit := a.get(kit + "/edit")
	expect(t, edit, http.StatusOK, `name="line_qty" value="1.7"`, `<option value="l" data-base="ml" data-kind="ml" selected>L</option>`, haveBadge("525 ml"))
	noShortRow(t, edit) // a kit takes nothing from stock

	// Every short part is marked at once.
	form := url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Oil service"}, "performed_on": {"2026-10-29"},
		"part_item": {itoa(oil), itoa(pads)}, "part_qty": {"2", "3"}, "part_unit": {"l", ""}}
	expect(t, a.post("/services", form), http.StatusUnprocessableEntity, "2 parts are missing from stock",
		shortBadge("525 ml", "2 L"), shortBadge("1 pcs", "3 pcs"))
}

func TestServicesShowLabour(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	expect(t, a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Valves"}, "performed_on": {"2026-10-29"},
		"labor_cost": {"350"}}), http.StatusSeeOther)
	// Each service shows its own labour; the card's footer shows the total, not its header.
	total := `<div class="card-foot"><span class="total"><span>Labour in total</span><strong>350.00 EUR</strong></span>`
	services := a.get("/services")
	expect(t, services, http.StatusOK, "350.00 EUR labour", total)
	expectNot(t, services, "labour in total")
	vehicle := a.get("/vehicles/" + itoa(k390))
	expect(t, vehicle, http.StatusOK, "350.00 EUR labour",
		`<div class="card-foot"><span class="total"><span>Labour in total</span><strong>350.00 EUR</strong></span></div>`)
	expectNot(t, vehicle, "EUR labour</span><span>·")
}

func TestServicesNoLabourNoFooter(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	expect(t, a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Valves"}, "performed_on": {"2026-10-29"}}), http.StatusSeeOther)
	// Its kits card keeps a footer for Add kit, with no total.
	expectNot(t, a.get("/services"), `<span class="total">`, "Labour in total")
	// The vehicle page's Service kits keeps its footer for Add kit.
	expectNot(t, a.get("/vehicles/"+itoa(k390)), `<span class="total">`, "Labour in total")
}

func TestServicesPaging(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	for i := range 101 {
		in := stock.ServiceInput{Odometer: ptr(10000), VehicleID: k390, Title: fmt.Sprintf("Check %d", i), PerformedOn: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i)}
		in.Normalize()
		if _, err := a.store.CreateService(context.Background(), in); err != nil {
			t.Fatal(err)
		}
	}
	// No labour: the footer holds only the pager.
	page1 := a.get("/services")
	expect(t, page1, http.StatusOK, `<span class="meta">101 services</span>`, `href="/services?page=2"`, "Check 100",
		`<div class="card-foot">`+"\n"+`<div class="pager flex">`)
	expectNot(t, page1, "Labour in total")
	page2 := a.get("/services?page=2")
	expect(t, page2, http.StatusOK, "Check 0", "Newer")
	expectNot(t, page2, "Check 100")
	expect(t, a.get("/services?page=99999999999999999999"), http.StatusOK)
	expect(t, a.get("/activity?page=9223372036854775807"), http.StatusOK)
}

func TestArchiveKitFlow(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	rec := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Oil service"}, "interval_months": {"12"}})
	expect(t, rec, http.StatusSeeOther)
	kit := rec.Header().Get("Location")
	expect(t, a.get(kit), http.StatusOK, `action="`+kit+`/delete"`)
	expect(t, a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "kit_id": {kit[len("/kits/"):]}, "title": {"Oil service"},
		"performed_on": {"2026-10-29"}}), http.StatusSeeOther)
	page := a.get(kit)
	expect(t, page, http.StatusOK, `action="`+kit+`/archive"`, "1 logged service")
	expectNot(t, page, `action="`+kit+`/delete"`)

	expect(t, a.postV(kit+"/archive", nil), http.StatusSeeOther)
	page = a.get(kit)
	expect(t, page, http.StatusOK, "Archived", `action="`+kit+`/restore"`)
	expectNot(t, page, `href="/services/new?kit=`)
	expect(t, a.get("/vehicles/"+itoa(k390)), http.StatusOK, "Oil service", "badge badge-muted", `class="kit-row muted"`)
	expect(t, a.get("/services"), http.StatusOK, "1 archived kit <svg")
	expect(t, a.get("/services?archived=1"), http.StatusOK, "Oil service", `#i-chevron-left"></use></svg> Active kits`)
	// Archiving the vehicle hides its kits from the all-vehicles services page,
	// but keeps them visible when filtered to that vehicle.
	expect(t, a.postV("/vehicles/"+itoa(k390)+"/archive", nil), http.StatusSeeOther)
	expectNot(t, a.get("/services"), "archived kit <svg")
	expect(t, a.get("/services?v="+itoa(k390)), http.StatusOK, "1 archived kit <svg")
	expect(t, a.postV("/vehicles/"+itoa(k390)+"/restore", nil), http.StatusSeeOther)
	expect(t, a.get("/services"), http.StatusOK, "1 archived kit <svg")
	expect(t, a.postV(kit+"/restore", nil), http.StatusSeeOther)
	expectNot(t, a.get("/services"), "archived kit <svg")
}

// A service's parts go and come back with it over HTTP: deleted, undone,
// deleted again, and purged along with its vehicle, the ledger adds up.
func TestServicePartsGoWithTheirService(t *testing.T) {
	a := newApp(t)
	a.seed()
	// General, so it fits the new vehicle below.
	in := stock.ItemInput{Brand: "Castrol", Name: "Chain Oil", Unit: stock.UnitML, Quantity: 500}
	in.Normalize()
	oil, err := a.store.CreateItem(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	had := a.quantity(t, oil)
	rec := a.post("/vehicles", url.Values{"name": {"Spare bike"}, "kind": {"motorcycle"}})
	expect(t, rec, http.StatusSeeOther)
	v := rec.Header().Get("Location")
	rec = a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(mustID(t, v))}, "title": {"Top up"}, "performed_on": {"2026-10-29"},
		"part_item": {itoa(oil)}, "part_qty": {"25"}})
	expect(t, rec, http.StatusSeeOther)
	svc := rec.Header().Get("Location")
	if got := a.quantity(t, oil); got != had-25 {
		t.Fatalf("oil = %v, want %v", got, had-25)
	}

	// A vehicle with a service isn't deleted (its page has no Delete; a
	// post from a page opened before the service still is refused).
	version := strconv.Itoa(cur(t, a.store, store.WhatVehicle, mustID(t, v)))
	if f := flashOf(t, a.post(v+"/delete", url.Values{"version": {version}})); f.Kind != "error" || !strings.Contains(f.Message, "Archive it instead") {
		t.Errorf("vehicle delete flash = %+v", f)
	}
	f := flashOf(t, a.postV(svc+"/delete", nil))
	if f.Undo == 0 || a.quantity(t, oil) != had {
		t.Fatalf("service delete: flash %+v, oil %v", f, a.quantity(t, oil))
	}
	a.ledger(t)
	expect(t, a.post("/trash/"+itoa(f.Undo)+"/restore", nil), http.StatusSeeOther)
	if got := a.quantity(t, oil); got != had-25 {
		t.Errorf("oil after Undo = %v, want %v", got, had-25)
	}
	expect(t, a.get(svc), http.StatusOK, "Top up")
	a.ledger(t)

	expect(t, a.postV(svc+"/delete", nil), http.StatusSeeOther)
	f = flashOf(t, a.postV(v+"/delete", nil))
	if f.Undo == 0 {
		t.Fatalf("vehicle delete flash = %+v", f)
	}
	if msg := flashOf(t, a.post("/trash/"+itoa(f.Undo)+"/purge", nil)).Message; msg != "Permanently deleted Spare bike, and 1 more thing in the trash that needed it" {
		t.Errorf("purge flash = %q", msg)
	}
	if got := a.quantity(t, oil); got != had {
		t.Errorf("oil after the purge = %v, want %v", got, had)
	}
	a.ledger(t)
}

func TestKitAndServiceSuggestions(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()

	// New kit form contains default suggestions (including Clutch Fluid and Cabin Filter, without Chain & sprockets).
	kitNew := a.get("/kits/new")
	expect(t, kitNew, http.StatusOK,
		`<datalist id="kit-names">`,
		`<option value="Clutch Fluid">`,
		`<option value="Cabin Filter">`,
	)
	expectNot(t, kitNew, `<option value="Chain &amp; Sprockets">`, `<option value="Chain & Sprockets">`, `<option value="Chain &amp; sprockets">`, `<option value="Chain & sprockets">`)

	// Service form has matching service-titles suggestions.
	svcNew := a.get("/services/new")
	expect(t, svcNew, http.StatusOK,
		`<datalist id="service-titles">`,
		`<option value="Clutch Fluid">`,
		`<option value="Cabin Filter">`,
	)

	// Custom kit name dynamically appears in future kit and service forms.
	rec := a.post("/kits", url.Values{
		"vehicle_id": {itoa(k390)},
		"name":       {"Fork seals"},
	})
	expect(t, rec, http.StatusSeeOther)

	expect(t, a.get("/kits/new"), http.StatusOK, `<option value="Fork seals">`)
	expect(t, a.get("/services/new"), http.StatusOK, `<option value="Fork seals">`)
}

// What a kit's rows and page say of its parts: nothing in a list unless
// some are missing; its page always.
func TestKitPartsShown(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	oil := itemID(t, a.store, "Silkolene")

	// 1. Kit with no parts (e.g. Valve check).
	rec := a.post("/kits", url.Values{
		"vehicle_id": {itoa(k390)},
		"name":       {"Valve check"},
	})
	expect(t, rec, http.StatusSeeOther)
	valvesPath := rec.Header().Get("Location")

	row := func(kit, want string) {
		t.Helper()
		if got := kitRow(t, a.get("/services"), kit); got != want {
			t.Errorf("row %q, want %q", got, want)
		}
	}
	row(valvesPath, "[No interval] – Valve check KTM 390 Not done yet")
	kitSays(t, a.get(valvesPath), "No parts yet")

	// 2. Kit with short parts.
	rec = a.post("/kits", url.Values{
		"vehicle_id": {itoa(k390)},
		"name":       {"Brake kit"},
		"line_item":  {itoa(oil)},
		"line_qty":   {"9999 L"},
	})
	expect(t, rec, http.StatusSeeOther)
	shortPath := rec.Header().Get("Location")

	row(shortPath, "[No interval] – Brake kit KTM 390 Not done yet · 1 part missing")
	kitSays(t, a.get(shortPath), "1 part missing Add to shopping list")
	expect(t, a.get(shortPath), http.StatusOK, `<meter class="meter short"`, `<span class="delta-neg">`)
	expectNot(t, a.get(shortPath), "On shopping list", `<use href="#i-x"></use></svg> 1 part`)

	// 3. Kit with ready parts.
	rec = a.post("/kits", url.Values{
		"vehicle_id": {itoa(k390)},
		"name":       {"Oil service"},
		"line_item":  {itoa(oil)},
		"line_qty":   {"100 ml"},
	})
	expect(t, rec, http.StatusSeeOther)
	readyPath := rec.Header().Get("Location")

	row(readyPath, "[No interval] – Oil service KTM 390 Not done yet")
	kitSays(t, a.get(readyPath), "Parts ready")
	expect(t, a.get(readyPath), http.StatusOK,
		`<meter class="meter"`,
		`<h2><svg class="icon" aria-hidden="true"><use href="#i-package"></use></svg> Parts</h2>`,
	)

	// 4. Kit with archived part line in kit_show.html.
	// Archive the item used in the ready kit.
	expect(t, a.postV(fmt.Sprintf("/items/%d/archive", oil), nil), http.StatusSeeOther)
	expect(t, a.get(readyPath), http.StatusOK,
		`</svg> Archived</span>`, "Only archived parts",
	)

	// 5. Item detail page: "Service kits" shows archived badge inline.
	expect(t, a.post("/services", url.Values{"odometer": {"10000"},
		"vehicle_id":   {itoa(k390)},
		"kit_id":       {readyPath[len("/kits/"):]},
		"title":        {"Oil service"},
		"performed_on": {"2026-10-29"},
	}), http.StatusSeeOther)
	// 6. Service history: completed service appears in the service log.
	expect(t, a.get("/services"), http.StatusOK,
		`<a class="title" href="/services/`, "Oil service",
	)
	expect(t, a.postV(readyPath+"/archive", nil), http.StatusSeeOther)
	expect(t, a.get(fmt.Sprintf("/items/%d", oil)), http.StatusOK,
		`<a class="kit-row muted" href="`+readyPath+`">`,
		`<svg class="icon" aria-hidden="true"><use href="#i-archive"></use></svg> <span class="badge-word">Archived</span></span>`,
	)
}

func TestVehiclePurchaseBaselineEnforcedAcrossServicesAndOdometer(t *testing.T) {
	a := newApp(t)
	a.seed()
	k390 := a.vehicle(t, "KTM 390")
	vPath := vehiclePath(k390)

	// Set purchase baseline: 2026-06-01 at 1000 km, current odometer 5000 km
	// (on the vehicle's page: the edit form has no odometer).
	expect(t, a.postV(vPath, url.Values{
		"name":                 {"KTM 390"},
		"kind":                 {"motorcycle"},
		"purchased_on":         {"2026-06-01"},
		"odometer_at_purchase": {"1000"},
	}), http.StatusSeeOther)
	expect(t, a.post(vPath+"/odometer", url.Values{"odometer": {"5000"}}), http.StatusSeeOther)

	// SetOdometer below odometer_at_purchase is refused.
	rec := a.post(vPath+"/odometer", url.Values{"odometer": {"800"}})
	expect(t, rec, http.StatusSeeOther)
	if f := flashOf(t, rec); f.Kind != "error" || !strings.Contains(f.Message, "than at purchase") {
		t.Fatalf("SetOdometer below odometer_at_purchase: flash = %+v", f)
	}

	// A service before purchased_on is from the service book: never before
	// the first registration (here the purchase day). One after it, below
	// odometer_at_purchase, is refused.
	rec = a.post("/services", url.Values{
		"vehicle_id":   {itoa(k390)},
		"title":        {"Early service"},
		"performed_on": {"2026-05-01"},
		"odometer":     {"1500"},
	})
	expect(t, rec, http.StatusUnprocessableEntity, "Earlier than 1 Jun 2026, when the vehicle was first registered")

	rec = a.post("/services", url.Values{
		"vehicle_id":   {itoa(k390)},
		"title":        {"Low odometer service"},
		"performed_on": {"2026-07-01"},
		"odometer":     {"900"},
	})
	expect(t, rec, http.StatusUnprocessableEntity, "Lower than 1\u202f000 km, the vehicle&#39;s purchase odometer")

	// Raising odometer_at_purchase above the current odometer is refused.
	expect(t, a.postV(vPath, url.Values{
		"name":                 {"KTM 390"},
		"kind":                 {"motorcycle"},
		"purchased_on":         {"2026-06-01"},
		"odometer_at_purchase": {"6000"},
	}), http.StatusUnprocessableEntity, "Higher than the current odometer (5\u202f000 km)")

	// Deleting a service that moved the odometer from 5000 -> 12000 after
	// odometer_at_purchase was raised to 8000 clamps odometer to 8000 (not 5000).
	rec = a.post("/services", url.Values{
		"vehicle_id":   {itoa(k390)},
		"title":        {"Big trip service"},
		"performed_on": {"2026-08-01"},
		"odometer":     {"12000"},
	})
	expect(t, rec, http.StatusSeeOther)
	svcPath := rec.Header().Get("Location")
	expect(t, a.postV(vPath, url.Values{
		"name":                 {"KTM 390"},
		"kind":                 {"motorcycle"},
		"purchased_on":         {"2026-06-01"},
		"odometer_at_purchase": {"8000"},
	}), http.StatusSeeOther)
	expect(t, a.postV(svcPath+"/delete", nil), http.StatusSeeOther)
	expect(t, a.get(vPath), http.StatusOK, `name="odometer" value="8000"`)
}

func TestKitHalfwayShortfallAndItemSuggestion(t *testing.T) {
	a := newApp(t)
	a.seed()
	k390 := a.vehicle(t, "KTM 390")
	oil := itemID(t, a.store, "Silkolene") // 525 ml in stock

	// Create an item with 0 stock used only in the halfway tier.
	rec := a.post("/items", url.Values{
		"name": {"Halfway Crush Washer"},
		"unit": {"piece"},
	})
	expect(t, rec, http.StatusSeeOther)
	washerID := mustID(t, rec.Header().Get("Location"))

	// Create a kit where the Full tier is ready (needs 500 ml oil) and the
	// Halfway tier is short (needs 2 washers).
	rec = a.post("/kits", url.Values{
		"vehicle_id":        {itoa(k390)},
		"name":              {"Warranty service"},
		"interval_distance": {"15000"},
		"interval_months":   {"12"},
		"between":           {"halfway"},
		"line_item":         {itoa(oil)},
		"line_qty":          {"500 ml"},
		"halfway_line_item": {itoa(washerID)},
		"halfway_line_qty":  {"2"},
	})
	expect(t, rec, http.StatusSeeOther)
	kitURL := rec.Header().Get("Location")

	// The Halfway parts card offers Add to shopping list, as it is short.
	expect(t, a.get(kitURL), http.StatusOK, `action="`+kitURL+`/shortfall"`)

	// Clicking "Add to shopping list" on the washer's item page suggests the 2 pcs needed by the halfway tier.
	expect(t, a.post(itemPath(washerID)+"/shopping", nil), http.StatusSeeOther)
	expect(t, a.get("/shopping"), http.StatusOK, "Halfway Crush Washer", "2 pcs", "Short for the Warranty service kit")
}

func TestServiceShortPartsShoppingForm(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	oil := itemID(t, a.store, "Silkolene") // 525 ml in stock

	// Attempt to log a service needing 1.7 L of oil (short by 1175 ml)
	svc := url.Values{
		"vehicle_id":   {itoa(k390)},
		"title":        {"Oil service"},
		"performed_on": {"2026-10-20"},
		"odometer":     {"12000"},
		"part_item":    {itoa(oil)},
		"part_qty":     {"1.7 L"},
	}
	rec := a.post("/services", svc)
	expect(t, rec, http.StatusUnprocessableEntity,
		shortBadge("525 ml", "1.7 L"),
		`form="service-short-form"`,
		"Add to shopping list</button>",
		`id="service-short-form"`,
		`value="`+itoa(oil)+`"`,
		`value="1175"`,
		"Short for the Oil service",
	)

	// Post the shortfall to /shopping/suggestions as the form button does
	rec = a.post("/shopping/suggestions", url.Values{
		"item_id": {itoa(oil)},
		"qty":     {"1175"},
		"note":    {"Short for the Oil service"},
	})
	expect(t, rec, http.StatusSeeOther)
	expect(t, a.get("/shopping"), http.StatusOK, "Silkolene", "1\u202f175 ml", "Short for the Oil service")

	// The button posts with htmx, so the service form and what was typed
	// stay: no redirect, the message comes as a toast.
	expect(t, a.post("/services", svc), http.StatusUnprocessableEntity, `hx-post="/shopping/suggestions"`)
	rec = a.post("/shopping/suggestions", url.Values{
		"item_id": {itoa(oil)}, "qty": {"1500"}, "note": {"Short for the Oil service"},
	}, "HX-Request", "true")
	expect(t, rec, http.StatusNoContent)
	if loc := rec.Header().Get("HX-Redirect") + rec.Header().Get("Location"); loc != "" {
		t.Errorf("htmx short parts post redirected to %q", loc)
	}
	if trig := rec.Header().Get("HX-Trigger"); !strings.Contains(trig, "Raised Silkolene 15W50 PRO 4 XP to 1.5 L on the shopping list") {
		t.Errorf("HX-Trigger = %q", trig)
	}
	// Again: it is missing, not suggested, as the kit page's button says it.
	rec = a.post("/shopping/suggestions", url.Values{"item_id": {itoa(oil)}, "qty": {"1500"}}, "HX-Request", "true")
	if trig := rec.Header().Get("HX-Trigger"); !strings.Contains(trig, "Everything missing is already on the shopping list") || !strings.Contains(trig, `"info"`) {
		t.Errorf("listed already: HX-Trigger = %q", trig)
	}
	// Deleted in another tab since: not said to be on the list.
	spare := itoa(itemID(t, a.store, "O-Ring"))
	expect(t, a.postV("/items/"+spare+"/delete", nil), http.StatusSeeOther)
	gone := url.Values{"item_id": {spare}, "qty": {"1"}}
	rec = a.post("/shopping/suggestions", gone, "HX-Request", "true")
	if trig := rec.Header().Get("HX-Trigger"); !strings.Contains(trig, "Added nothing: an item was deleted or archived meanwhile") || !strings.Contains(trig, `"error"`) {
		t.Errorf("deleted meanwhile: HX-Trigger = %q", trig)
	}
	if f := flashOf(t, a.post("/shopping/suggestions", gone)); f.Kind != "error" || !strings.HasPrefix(f.Message, "Added nothing") {
		t.Errorf("deleted meanwhile: %+v", f)
	}
	list, err := a.store.ListShopping(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Quantity == nil || *list[0].Quantity != 1500 {
		t.Errorf("shopping list after the htmx post = %+v", list)
	}
}

// A kit error shows on the service form even when the vehicle is fixed
// (logged from a kit, or an edit), where the Vehicle field that used to
// hold it isn't shown: the halfway service removed in another tab.
func TestServiceFormShowsKitError(t *testing.T) {
	a := newApp(t)
	a.seed()
	k390 := a.vehicle(t, "KTM 390")
	oil := itemID(t, a.store, "Silkolene")
	kit := url.Values{
		"vehicle_id": {itoa(k390)}, "name": {"Oil Service"}, "interval_distance": {"4000"},
		"between":   {"halfway"},
		"line_item": {itoa(oil)}, "line_qty": {"100 ml"},
	}
	rec := a.post("/kits", kit)
	expect(t, rec, http.StatusSeeOther)
	kitURL := rec.Header().Get("Location")
	kitID := mustID(t, kitURL)

	// Another tab removes the halfway service.
	kit.Del("between")
	expect(t, a.postV(kitURL, kit), http.StatusSeeOther)

	rec = a.post("/services", url.Values{"odometer": {"10000"},
		"vehicle_id": {itoa(k390)}, "kit_id": {itoa(kitID)}, "kit_name": {"Oil Service"}, "kit_tier": {"halfway"},
		"title": {"Oil Service"}, "performed_on": {"2026-10-20"},
		"part_item": {itoa(oil)}, "part_qty": {"100 ml"},
	})
	expect(t, rec, http.StatusUnprocessableEntity, "This kit has no halfway service")
}

func TestKitPerTierShortfall(t *testing.T) {
	a := newApp(t)
	a.seed()
	k390 := a.vehicle(t, "KTM 390")
	oil := itemID(t, a.store, "Silkolene") // 525 ml in stock

	rec := a.post("/items", url.Values{
		"name": {"Spark Plug LMAR9AI-8"},
		"unit": {"piece"},
	})
	expect(t, rec, http.StatusSeeOther)
	plugID := mustID(t, rec.Header().Get("Location"))

	// Kit has Full tier needing 1.7 L oil (1175 ml short)
	// and Halfway tier needing 2 spark plugs (2 pcs short)
	rec = a.post("/kits", url.Values{
		"vehicle_id":        {itoa(k390)},
		"name":              {"Major & Minor"},
		"interval_distance": {"15000"},
		"interval_months":   {"12"},
		"between":           {"halfway"},
		"line_item":         {itoa(oil)},
		"line_qty":          {"1.7 L"},
		"halfway_line_item": {itoa(plugID)},
		"halfway_line_qty":  {"2"},
	})
	expect(t, rec, http.StatusSeeOther)
	kitURL := rec.Header().Get("Location")

	// 1. Request shortfall for halfway tier only (halfway=1)
	expect(t, a.post(kitURL+"/shortfall", url.Values{"halfway": {"1"}}), http.StatusSeeOther)
	list, err := a.store.ListShopping(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ItemID == nil || *list[0].ItemID != plugID {
		t.Fatalf("expected only plug in shopping list, got %+v", list)
	}

	// 2. Request shortfall for full tier only (halfway=0)
	expect(t, a.post(kitURL+"/shortfall", url.Values{"halfway": {"0"}}), http.StatusSeeOther)
	list, err = a.store.ListShopping(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("expected both plug and oil in shopping list, got %+v", list)
	}
}

// A kit's Add to shopping list is at the top, beside what its next service misses,
// and in the foot of each parts card. The button adds what isn't
// on the shopping list yet, and once all is, it is gone and the badge says so.
func TestKitAddMissingInPartsCard(t *testing.T) {
	a := newApp(t)
	a.seed()
	ctx := context.Background()
	k390 := a.vehicle(t, "KTM 390")
	oil := itemID(t, a.store, "Silkolene") // 525 ml in stock
	rec := a.post("/items", url.Values{"name": {"Brake Pads"}, "unit": {"piece"}})
	expect(t, rec, http.StatusSeeOther)
	pads := mustID(t, rec.Header().Get("Location"))
	rec = a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Oil change"},
		"line_item": {itoa(oil), itoa(pads)}, "line_qty": {"1.7 L", "2"}})
	expect(t, rec, http.StatusSeeOther)
	kitURL := rec.Header().Get("Location")
	shortfallForms := func(page *httptest.ResponseRecorder) int { return strings.Count(page.Body.String(), `/shortfall"`) }
	listedRows := func(page *httptest.ResponseRecorder) int {
		return strings.Count(part(page, `<tbody>`, "</tbody>"), "On shopping list</a>")
	}

	page := a.get(kitURL)
	expect(t, page, http.StatusOK, `<input type="hidden" name="halfway" value="0">`, "Add to shopping list</button>",
		"<span class=\"delta-neg\">1\u202f175 ml</span>", `<span class="delta-neg">2 pcs</span>`)
	kitSays(t, page, "2 parts missing Add to shopping list")
	if n := shortfallForms(page); n != 2 {
		t.Errorf("the kit page has %d Add to shopping list forms, want the top's and the Parts card's", n)
	}
	// The card's is under the parts, in its footer, not in its heading.
	if !strings.Contains(part(page, `<div class="card-foot card-actions">`, "</div>"), `/shortfall"`) {
		t.Errorf("Add to shopping list isn't in the card's footer")
	}

	// The oil is listed already: only the pads are left to add.
	if _, err := a.store.EnsureShopping(ctx, oil, 1175, ""); err != nil {
		t.Fatal(err)
	}
	page = a.get(kitURL)
	expect(t, page, http.StatusOK, "Add to shopping list</button>")
	if n := listedRows(page); n != 1 {
		t.Errorf("%d rows marked as listed, want the oil's", n)
	}
	if f := flashOf(t, a.post(kitURL+"/shortfall", url.Values{"halfway": {"0"}})); f.Message != "Added Brake Pads to the shopping list" {
		t.Errorf("Add to shopping list: flash = %+v", f)
	}

	// All listed: the card links to the list, and both rows say so.
	page = a.get(kitURL)
	kitSays(t, page, "2 parts missing On shopping list")
	expect(t, page, http.StatusOK, `<a class="badge badge-accent" href="/shopping"`, "On shopping list</a>")
	if n := shortfallForms(page); n != 0 {
		t.Errorf("Add to shopping list still offered with everything listed")
	}
	if n := listedRows(page); n != 2 {
		t.Errorf("%d rows marked as listed, want 2", n)
	}

	// A kit with two schedules: the top counts the next one's parts.
	rec = a.post("/kits", url.Values{
		"vehicle_id": {itoa(k390)}, "name": {"Major & Minor"}, "interval_distance": {"15000"},
		"between":   {"halfway"},
		"line_item": {itoa(oil)}, "line_qty": {"5 L"},
		"halfway_line_item": {itoa(pads)}, "halfway_line_qty": {"4"},
	})
	expect(t, rec, http.StatusSeeOther)
	page = a.get(rec.Header().Get("Location"))
	expect(t, page, http.StatusOK)
	// Never done, no warranty: the halfway one is next (by distance
	// only: the seed's vehicle was bought in 2020, so a year's months would
	// make the full one overdue, and it would take over).
	kitSays(t, page, "Halfway in 5 000 km", "1 part missing Add to shopping list")
	if top := part(page, `<section class="card kit-hero">`, "</section>"); !strings.Contains(top, `name="halfway" value="1"`) {
		t.Errorf("the top adds another schedule's parts:\n%s", top)
	}
}

// A kit page in each state Add to shopping list can meet: an entry without an
// amount or with less than the kit misses, while working on the vehicle,
// a kit with two schedules, an archived kit, a kit of an archived vehicle.
func TestKitMissingStates(t *testing.T) {
	a := newApp(t)
	k390, k1290 := a.seed()
	ctx := context.Background()
	oil := itemID(t, a.store, "Silkolene") // 525 ml in stock
	rec := a.post("/items", url.Values{"name": {"Brake Pads"}, "unit": {"piece"}, "vehicle": {itoa(k390)}})
	expect(t, rec, http.StatusSeeOther)
	pads := mustID(t, rec.Header().Get("Location"))
	kitOf := func(form url.Values) (string, int64) {
		t.Helper()
		rec := a.post("/kits", form)
		expect(t, rec, http.StatusSeeOther)
		return rec.Header().Get("Location"), mustID(t, rec.Header().Get("Location"))
	}
	count := func(page *httptest.ResponseRecorder, s string) int { return strings.Count(page.Body.String(), s) }

	kitURL, kitID := kitOf(url.Values{"vehicle_id": {itoa(k390)}, "name": {"Oil change"},
		"line_item": {itoa(oil), itoa(pads)}, "line_qty": {"1.7 L", "2"}})

	// The pads are listed without an amount, the oil with less than missing:
	// neither covers its line.
	if _, err := a.store.AddShopping(ctx, stock.ShoppingInput{ItemID: &pads, Unit: stock.UnitPiece}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.EnsureShopping(ctx, oil, 500, ""); err != nil {
		t.Fatal(err)
	}
	page := a.get(kitURL)
	expect(t, page, http.StatusOK, "Add to shopping list</button>")
	if n := count(page, "On shopping list</a>"); n != 0 {
		t.Errorf("%d rows listed, want none", n)
	}
	if f := flashOf(t, a.post(kitURL+"/shortfall", url.Values{"halfway": {"0"}})); f.Message != "Raised 2 missing parts on the shopping list" {
		t.Errorf("Add to shopping list: flash = %+v", f)
	}

	// Working on the vehicle: the badge's list is its part, with both.
	cookie := itoa(k390)
	page = a.getWorking(kitURL, cookie)
	expect(t, page, http.StatusOK, `<a class="badge badge-accent" href="/shopping"`)
	if n := count(page, "On shopping list</a>"); n != 3 {
		t.Errorf("%d On shopping list, want the top's and 2 rows'", n)
	}
	rec = a.getWorking("/shopping", cookie)
	expect(t, rec, http.StatusSeeOther)
	expect(t, a.getWorking(rec.Header().Get("Location"), cookie), http.StatusOK, "Brake Pads", "Silkolene")

	// Two schedules: the halfway one is next (no warranty: they take
	// turns) and misses 2 pads (the list asks for 2 of the 4): the top
	// counts only it.
	halfwayURL, _ := kitOf(url.Values{"vehicle_id": {itoa(k390)}, "name": {"Major & Minor"}, "interval_distance": {"15000"},
		"between":   {"halfway"},
		"line_item": {itoa(oil)}, "line_qty": {"100 ml"}, "halfway_line_item": {itoa(pads)}, "halfway_line_qty": {"4"}})
	page = a.get(halfwayURL)
	expect(t, page, http.StatusOK, "1 part · all in stock", "Add to shopping list</button>", `name="halfway" value="1"`)
	kitSays(t, page, "Halfway in ", "1 part missing Add to shopping list", "| Halfway (next)")

	// Archived: nothing to add, the count says what is missing, the rows
	// still what is listed.
	k, err := a.store.GetKit(ctx, kitID)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.store.ArchiveKit(ctx, kitID, k.Version); err != nil {
		t.Fatal(err)
	}
	page = a.get(kitURL)
	expect(t, page, http.StatusOK, "2 parts · 2 missing")
	expectNot(t, page, `/shortfall"`, `<section class="card kit-hero">`)
	if n := count(page, "On shopping list</a>"); n != 2 {
		t.Errorf("archived kit: %d rows listed, want 2", n)
	}

	// A kit of an archived vehicle: no new work; its chip still leads up to
	// the vehicle.
	// (Its parts fit it: the coolant both bikes use, 640 ml in stock.)
	coolant := itemID(t, a.store, "M3.0")
	otherURL, _ := kitOf(url.Values{"vehicle_id": {itoa(k1290)}, "name": {"Chain"},
		"line_item": {itoa(coolant)}, "line_qty": {"2 L"}})
	twoURL, _ := kitOf(url.Values{"vehicle_id": {itoa(k1290)}, "name": {"Major & Minor"}, "interval_distance": {"15000"},
		"between":   {"halfway"},
		"line_item": {itoa(coolant)}, "line_qty": {"5 L"}, "halfway_line_item": {itoa(coolant)}, "halfway_line_qty": {"100 ml"}})
	v, err := a.store.GetVehicle(ctx, k1290)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.store.ArchiveVehicle(ctx, k1290, v.Version); err != nil {
		t.Fatal(err)
	}
	page = a.get(otherURL)
	expect(t, page, http.StatusOK, "1 part · 1 missing", `<a class="chip" href="/vehicles/`+itoa(k1290)+`"`, "Restore KTM 1290 to log this service.")
	// From a page opened before: refused, as for an archived kit.
	if f := flashOf(t, a.post(otherURL+"/shortfall", url.Values{"halfway": {"0"}})); f.Kind != "error" || f.Message != "KTM 1290 is archived; restore it first." {
		t.Errorf("an archived vehicle's kit: flash = %+v", f)
	}
	expectNot(t, page, `/shortfall"`)
	// No reminders: its schedule is there, with nothing next or due.
	page = a.get(twoURL)
	expectNot(t, page, "kit-hero", "(next)")
	kitSays(t, page, "| Full 15 000 km Never done — | Halfway 7 500 km Never done —")
}

// A post without a schedule (from a kit page opened before each parts card
// had its button) adds the parts of the schedule due next. When those are
// missing but already on the list, it says so, rather than quietly adding
// the other schedule's parts.
func TestKitShortfallDoesNotFallBackWhenListed(t *testing.T) {
	a := newApp(t)
	a.seed()
	k390 := a.vehicle(t, "KTM 390")
	oil := itemID(t, a.store, "Silkolene") // 525 ml in stock
	rec := a.post("/items", url.Values{"name": {"Spark Plug LMAR9AI-8"}, "unit": {"piece"}})
	expect(t, rec, http.StatusSeeOther)
	plugID := mustID(t, rec.Header().Get("Location"))
	rec = a.post("/kits", url.Values{
		"vehicle_id": {itoa(k390)}, "name": {"Major & Minor"}, "interval_distance": {"15000"},
		"between":   {"halfway"},
		"line_item": {itoa(oil)}, "line_qty": {"1.7 L"},
		"halfway_line_item": {itoa(plugID)}, "halfway_line_qty": {"2"},
	})
	expect(t, rec, http.StatusSeeOther)
	kitURL := rec.Header().Get("Location")

	// Never done, no warranty: the first halfway service is next; its
	// plugs go on the list.
	if f := flashOf(t, a.post(kitURL+"/shortfall", nil)); f.Message != "Added Spark Plug LMAR9AI-8 to the shopping list" {
		t.Fatalf("first Add to shopping list: flash = %+v", f)
	}
	// Again: the plugs are listed already, and the oil stays off the list.
	if f := flashOf(t, a.post(kitURL+"/shortfall", nil)); f.Kind != "info" || f.Message != "Everything missing is already on the shopping list" {
		t.Errorf("second Add to shopping list: flash = %+v", f)
	}
	list, err := a.store.ListShopping(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ItemID == nil || *list[0].ItemID != plugID {
		t.Errorf("shopping list = %+v, want only the plugs", list)
	}
}

// The service form names the vehicle as a chip, before the kit badge and
// the sentence, only when it can't change on the form; the title names
// the action alone.
func TestServiceFormHeader(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	oil := itemID(t, a.store, "Silkolene")
	in := stock.KitInput{VehicleID: k390, Name: "Oil service", IntervalDistance: ptr(5000),
		Lines: []stock.KitLineInput{{ItemID: oil, Quantity: 500, Unit: stock.UnitML}}}
	in.Normalize()
	kit, err := a.store.CreateKit(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	page := a.get("/services/new?kit=" + itoa(kit))
	// Plain labels: on a form, nothing in the header is a link.
	const chipText, kitBadge = `<span class="dot"></span>KTM 390</span>`, `<span class="badge badge-muted"><svg class="icon" aria-hidden="true"><use href="#i-list-checks"></use></svg> Oil service</span>`
	expect(t, page, http.StatusOK, "<h1>Log service</h1>", chipText, kitBadge,
		"<span data-own-line>The parts below are taken from stock when you save.</span>")
	expectNot(t, page, `target="_blank"`)
	body := page.Body.String()
	chip, badge, text := strings.Index(body, chipText), strings.Index(body, kitBadge), strings.Index(body, "The parts below")
	if chip > badge || badge > text {
		t.Errorf("want chip, kit badge, sentence in that order: %d, %d, %d", chip, badge, text)
	}
	// From the vehicle, the form's Vehicle field still chooses it: no chip.
	page = a.get("/services/new?vehicle=" + itoa(k390))
	expect(t, page, http.StatusOK, "<h1>Log service</h1>", `<div class="sub"><span data-own-line>The parts below are taken from stock when you save.</span>`)
	expectNot(t, page, "<h1>Log service · ", "<title>Log service · KTM 390")
}

// A kit with halfway services, the same item in both parts lists,
// comes back whole from the trash: both lists and its halfway services.
func TestKitWithBothSchedulesRoundTripsTheTrash(t *testing.T) {
	a := newApp(t)
	a.seed()
	k390 := a.vehicle(t, "KTM 390")
	oil := itemID(t, a.store, "Silkolene")
	ring := itemID(t, a.store, "O-Ring")
	rec := a.post("/kits", url.Values{
		"vehicle_id": {itoa(k390)}, "name": {"Oil Service"}, "interval_distance": {"4000"}, "interval_months": {"12"},
		"between":   {"halfway"},
		"line_item": {itoa(oil), itoa(ring)}, "line_qty": {"1.7 L", "1"},
		"halfway_line_item": {itoa(oil)}, "halfway_line_qty": {"1 L"},
	})
	expect(t, rec, http.StatusSeeOther)
	kitURL := rec.Header().Get("Location")
	id := mustID(t, kitURL)
	check := func(when string) {
		t.Helper()
		k, err := a.store.GetKit(context.Background(), id)
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if len(k.Lines) != 2 || len(k.HalfwayLines) != 1 || k.HalfwayLines[0].ItemID != oil || k.HalfwayLines[0].Need != 1000 ||
			!k.Halfway {
			t.Errorf("%s: kit = lines %+v, halfway %+v, halfway service %v", when, k.Lines, k.HalfwayLines, k.Halfway)
		}
	}
	check("made")
	f := flashOf(t, a.postV(kitURL+"/delete", nil))
	if f.Undo == 0 {
		t.Fatalf("delete: %+v", f)
	}
	expect(t, a.get(kitURL), http.StatusNotFound)
	if f := flashOf(t, a.post("/trash/"+itoa(f.Undo)+"/restore", nil)); f.Kind == "error" {
		t.Fatalf("Undo: %+v", f)
	}
	check("restored")
}

// A deleted service dated before the vehicle's purchase date, set after the
// delete, can't come back: its reading must still fit, like one between
// services logged since. The restore says why and changes nothing.
func TestRestoreServiceBeforePurchaseDateIsRefused(t *testing.T) {
	a := newApp(t)
	a.seed()
	k390 := a.vehicle(t, "KTM 390")
	vPath := vehiclePath(k390)
	rec := a.post("/services", url.Values{"odometer": {"10000"},
		"vehicle_id": {itoa(k390)}, "title": {"Oil Service"}, "performed_on": {"2026-05-01"},
	})
	expect(t, rec, http.StatusSeeOther)
	svc := rec.Header().Get("Location")
	undo := flashOf(t, a.postV(svc+"/delete", nil)).Undo
	if undo == 0 {
		t.Fatal("deleting the service offered no Undo")
	}
	expect(t, a.postV(vPath, url.Values{"name": {"KTM 390"}, "kind": {"motorcycle"}, "purchased_on": {"2026-06-01"}}), http.StatusSeeOther)

	rec = a.post("/trash/"+itoa(undo)+"/restore", nil)
	if f := flashOf(t, rec); f.Kind != "error" || !strings.HasPrefix(f.Message, "Can't restore: earlier than 1 Jun 2026") {
		t.Errorf("restore: flash = %+v", f)
	}
	expect(t, a.get(svc), http.StatusNotFound)
	expect(t, a.get("/trash"), http.StatusOK, `action="/trash/`+itoa(undo)+`/restore"`)
}

// "Log service" from a kit, and the edit of such a service: the vehicle
// chip and the kit badge sit in the page header, and the vehicle and kit
// travel as hidden fields. A refused save (422) keeps all of it, the
// chosen schedule and the typed parts, and the badge names the kit as it
// is, not as the form posted it. The edit shows the same header and keeps
// the service's schedule.
// TestServiceWorkshop: a service's Workshop offers the purchases' shops,
// takes their spelling, comes back with a form sent back, and shows on the
// service page and in the list only when it is set.
func TestServiceWorkshop(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	ctx := context.Background()
	oil := itemID(t, a.store, "Silkolene")
	if err := a.store.AddMovement(ctx, stock.MovementInput{ItemID: oil, Kind: stock.MoveBought, Delta: 1, Supplier: "Moto24"}); err != nil {
		t.Fatal(err)
	}
	expect(t, a.get("/services/new"), http.StatusOK, `<label for="workshop">Workshop</label>`, `list="workshops"`,
		`<datalist id="workshops"><option value="Moto24"></datalist>`)

	fields := func(workshop, title string) url.Values {
		return url.Values{"vehicle_id": {itoa(k390)}, "workshop": {workshop}, "title": {title}, "performed_on": {"2026-10-29"}, "odometer": {"11000"}}
	}
	expect(t, a.post("/services", fields("moto24", "")), http.StatusUnprocessableEntity, `value="moto24"`)
	expect(t, a.post("/services", fields(strings.Repeat("x", 201), "Chain clean")), http.StatusUnprocessableEntity,
		"Workshop is too long (max 200 characters)")
	rec := a.post("/services", fields("moto24", "Chain clean"))
	expect(t, rec, http.StatusSeeOther)
	svc := rec.Header().Get("Location")
	expect(t, a.get(svc), http.StatusOK, `<dt>Workshop</dt><dd>Moto24</dd>`)
	expect(t, a.get("/services"), http.StatusOK, ` · Moto24`)
	expect(t, a.get(svc+"/edit"), http.StatusOK, `name="workshop" value="Moto24"`)

	// A kit's form keeps the workshop typed before picking it.
	rec = a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Fork seals"}})
	expect(t, rec, http.StatusSeeOther)
	kit := itoa(mustID(t, rec.Header().Get("Location")))
	expect(t, a.get("/services/new?kit="+kit+"&workshop=Moto24"), http.StatusOK,
		`name="workshop" value="Moto24"`)

	// The focus starts in Workshop, the first field, on every new form
	// that has its vehicle: a kit's too, whose title is filled in.
	focused := regexp.MustCompile(`<input[^>]*\sautofocus[\s>]`)
	for _, page := range []string{"/services/new?vehicle=" + itoa(k390), "/services/new?kit=" + kit, "/services/new?kit=" + kit + "&workshop=Moto24"} {
		inputs := focused.FindAllString(a.get(page).Body.String(), -1)
		if len(inputs) != 1 || !strings.Contains(inputs[0], `name="workshop"`) {
			t.Errorf("%s: focused inputs %q, want Workshop", page, inputs)
		}
	}
	if inputs := focused.FindAllString(a.get(svc+"/edit").Body.String(), -1); inputs != nil {
		t.Errorf("the edit form focuses %q", inputs)
	}

	// Emptied (your own work): nothing shows.
	expect(t, a.postV(svc, fields("", "Chain clean")), http.StatusSeeOther)
	expectNot(t, a.get(svc), `<dt>Workshop</dt>`)
	expectNot(t, a.get("/services"), ` · Moto24`)
}

func TestServiceFormFromAKit(t *testing.T) {
	a := newApp(t)
	a.seed()
	k1290 := a.vehicle(t, "KTM 1290")
	oil := itemID(t, a.store, "10W50")
	filter := itemID(t, a.store, "Hiflofiltro")
	rec := a.post("/kits", url.Values{
		"vehicle_id": {itoa(k1290)}, "name": {"Oil Service"}, "interval_distance": {"15000"}, "interval_months": {"12"},
		"between":   {"halfway"},
		"line_item": {itoa(oil)}, "line_qty": {"1 L"},
		"halfway_line_item": {itoa(filter)}, "halfway_line_qty": {"1"},
	})
	expect(t, rec, http.StatusSeeOther)
	kitID := mustID(t, rec.Header().Get("Location"))
	chip := `<span class="dot"></span>KTM 1290</span>`
	badge := `<use href="#i-list-checks"></use></svg> Oil Service</span>`
	header := func(t *testing.T, body string) string {
		t.Helper()
		i, j := strings.Index(body, `class="page-head"`), strings.Index(body, `<form class="card page-form"`)
		if i < 0 || j < i {
			t.Fatal("no page header before the form")
		}
		return body[i:j]
	}

	page := a.get("/services/new?kit=" + itoa(kitID)).Body.String()
	if h := header(t, page); !strings.Contains(h, chip) || !strings.Contains(h, badge) || !strings.Contains(h, "Log service") {
		t.Errorf("header of Log service from a kit: %s", h)
	}
	if strings.Contains(page, `id="vehicle_id"`) {
		t.Error("the Vehicle field shows though the kit fixes the vehicle")
	}

	// Refused: no title. The kit name posted is stale.
	rec = a.post("/services", url.Values{
		"vehicle_id": {itoa(k1290)}, "kit_id": {itoa(kitID)}, "kit_name": {"Old Name"}, "kit_tier": {"halfway"},
		"title": {""}, "performed_on": {"2026-10-20"}, "odometer": {"10600"},
		"part_item": {itoa(filter), itoa(oil)}, "part_qty": {"1", "750 ml"},
	})
	expect(t, rec, http.StatusUnprocessableEntity,
		`<input type="hidden" name="vehicle_id" value="`+itoa(k1290)+`" data-name="KTM 1290" data-unit="km">`,
		`<input type="hidden" name="kit_id" value="`+itoa(kitID)+`">`,
		`value="halfway" autocomplete="off" data-kit-tier="halfway" data-kit-title="Oil Service (Halfway)" checked`,
		`id="kit-full-parts"`, `id="kit-halfway-parts"`, `value="750 ml"`, "Work performed is required")
	body := rec.Body.String()
	if h := header(t, body); !strings.Contains(h, chip) || !strings.Contains(h, badge) {
		t.Errorf("header of the refused form: %s", h)
	}
	if strings.Contains(body, "Old Name") {
		t.Error("the badge shows the posted kit name, not the kit's")
	}

	// Saved as Halfway; the edit shows the same header and the tier.
	rec = a.post("/services", url.Values{
		"vehicle_id": {itoa(k1290)}, "kit_id": {itoa(kitID)}, "kit_name": {"Oil Service"}, "kit_tier": {"halfway"},
		"title": {"Oil Service (Halfway)"}, "performed_on": {"2026-10-20"}, "odometer": {"10600"},
		"part_item": {itoa(filter)}, "part_qty": {"1"},
	})
	expect(t, rec, http.StatusSeeOther)
	svc := rec.Header().Get("Location")
	kitSays(t, a.get(kitPath(kitID)), "| Halfway 1 year 7 500 km 20 Oct 2026 10 600 km —")
	edit := a.get(svc + "/edit")
	expect(t, edit, http.StatusOK, `value="halfway" autocomplete="off" data-kit-tier="halfway" data-kit-title="Oil Service (Halfway)" checked`,
		`<input type="hidden" name="kit_id" value="`+itoa(kitID)+`">`)
	if h := header(t, edit.Body.String()); !strings.Contains(h, chip) || !strings.Contains(h, badge) || !strings.Contains(h, "Edit service") {
		t.Errorf("header of the edit: %s", h)
	}
}

// A kit deleted while "Log service" was open for it: the refused save says
// so and comes back without the kit (its Vehicle field again), so the next
// save logs the service instead of failing on the kit every time.
func TestServiceFormWhenItsKitIsDeleted(t *testing.T) {
	a := newApp(t)
	a.seed()
	k1290 := a.vehicle(t, "KTM 1290")
	rec := a.post("/kits", url.Values{"vehicle_id": {itoa(k1290)}, "name": {"Chain Kit"}})
	expect(t, rec, http.StatusSeeOther)
	kitURL := rec.Header().Get("Location")
	kitID := mustID(t, kitURL)
	expect(t, a.get("/services/new?kit="+itoa(kitID)), http.StatusOK)
	expect(t, a.postV(kitURL+"/delete", nil), http.StatusSeeOther)

	svc := url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k1290)}, "kit_id": {itoa(kitID)}, "kit_name": {"Chain Kit"},
		"title": {"Chain Kit"}, "performed_on": {"2026-10-20"}}
	rec = a.post("/services", svc)
	expect(t, rec, http.StatusUnprocessableEntity, "Its kit Chain Kit was deleted meanwhile", `id="vehicle_id"`)
	expectNot(t, rec, `name="kit_id"`, `href="`+kitURL+`"`)

	svc.Del("kit_id")
	svc.Del("kit_name")
	expect(t, a.post("/services", svc), http.StatusSeeOther)
}

// Smaller holes: the kit form drops the halfway service's parts when
// Halfway isn't picked, even if they still come; "Add to shopping list" from
// a tab opened before the kit was archived does nothing; a vehicle bought
// before 1990 can say so, but not one bought in the future.
func TestKitAndVehicleFormEdges(t *testing.T) {
	a := newApp(t)
	a.seed()
	k1290 := a.vehicle(t, "KTM 1290")
	oil := itemID(t, a.store, "10W50")
	rec := a.post("/kits", url.Values{
		"vehicle_id": {itoa(k1290)}, "name": {"Oil Service"}, "interval_distance": {"15000"},
		"halfway_line_item": {itoa(oil)}, "halfway_line_qty": {"1 L"},
		"line_item": {itoa(oil)}, "line_qty": {"4 L"},
	})
	expect(t, rec, http.StatusSeeOther)
	kitURL := rec.Header().Get("Location")
	k, err := a.store.GetKit(context.Background(), mustID(t, kitURL))
	if err != nil {
		t.Fatal(err)
	}
	if k.Halfway || len(k.HalfwayLines) != 0 {
		t.Errorf("without Halfway, the halfway service was saved: %v, lines %+v", k.Halfway, k.HalfwayLines)
	}

	expect(t, a.post("/services", url.Values{"vehicle_id": {itoa(k1290)}, "kit_id": {itoa(k.ID)}, "title": {"Oil Service"},
		"performed_on": {"2026-10-20"}, "odometer": {"10000"}}), http.StatusSeeOther)
	expect(t, a.postV(kitURL+"/archive", nil), http.StatusSeeOther)
	if f := flashOf(t, a.post(kitURL+"/shortfall", nil)); f.Kind != "error" || !strings.Contains(f.Message, "archived") {
		t.Errorf("Add to shopping list on an archived kit: flash = %+v", f)
	}
	if list, err := a.store.ListShopping(context.Background()); err != nil || len(list) != 0 {
		t.Errorf("Add to shopping list on an archived kit listed %+v (%v)", list, err)
	}

	expect(t, a.post("/vehicles", url.Values{"name": {"Old Car"}, "kind": {"car"}, "purchased_on": {"1987-05-01"}}), http.StatusSeeOther)
	expect(t, a.post("/vehicles", url.Values{"name": {"New Car"}, "kind": {"car"}, "purchased_on": {"2026-12-01"}}),
		http.StatusUnprocessableEntity, "That is in the future")
}

// A service's buttons are plain (Save service, Delete); what happens to its
// parts is said in the message after logging and in Delete's tooltip, and
// only when it has parts.
func TestServiceButtonsSayWhatHappensToParts(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	oil := itemID(t, a.store, "Silkolene")
	expect(t, a.get("/services/new"), http.StatusOK, `aria-keyshortcuts="Control+Enter"><svg`, `</svg> Save service</button>`)

	rec := a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Oil top-up"}, "performed_on": {"2026-10-29"},
		"part_item": {itoa(oil)}, "part_qty": {"100"}})
	expect(t, rec, http.StatusSeeOther)
	if f := flashOf(t, rec); f.Message != "Logged Oil top-up and took its parts from stock" {
		t.Errorf("flash = %+v", f)
	}
	expect(t, a.get(rec.Header().Get("Location")), http.StatusOK,
		`">Its parts go back in stock, and you can undo it</span>`, `"><svg class="icon" aria-hidden="true"><use href="#i-trash-2"></use></svg> Delete</button>`)

	rec = a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Chain check"}, "performed_on": {"2026-10-29"},
		"part_item": {""}, "part_qty": {""}})
	expect(t, rec, http.StatusSeeOther)
	if f := flashOf(t, rec); f.Message != "Logged Chain check" {
		t.Errorf("flash = %+v", f)
	}
	expect(t, a.get(rec.Header().Get("Location")), http.StatusOK, `">You can undo it</span>`)
}

func TestZeroLabourIsNoLabour(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	rec := a.post("/services", url.Values{"odometer": {"10000"},
		"vehicle_id": {itoa(k390)}, "title": {"Chain clean"}, "performed_on": {"2026-10-20"}, "labor_cost": {"0"},
	})
	expect(t, rec, http.StatusSeeOther)
	svc := rec.Header().Get("Location")
	got, err := a.store.GetService(context.Background(), mustID(t, svc))
	if err != nil {
		t.Fatal(err)
	}
	if got.LaborCost != nil {
		t.Fatalf("labour 0 stored as %v, want none", *got.LaborCost)
	}
	expectNot(t, a.get("/services"), "labour")
	expect(t, a.get(svc), http.StatusOK, "<dt>Labour cost</dt><dd>—</dd>")
	expect(t, a.get(svc+"/edit"), http.StatusOK, `name="labor_cost" value=""`)
	// Saving the edit keeps none; a real amount shows.
	expect(t, a.postV(svc, url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Chain clean"}, "performed_on": {"2026-10-20"}, "labor_cost": {""}}), http.StatusSeeOther)
	if got, _ = a.store.GetService(context.Background(), got.ID); got.LaborCost != nil {
		t.Errorf("after editing: labour = %v, want none", *got.LaborCost)
	}
	expect(t, a.postV(svc, url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Chain clean"}, "performed_on": {"2026-10-20"}, "labor_cost": {"80"}}), http.StatusSeeOther)
	expect(t, a.get("/services"), http.StatusOK, "80.00 EUR labour")
}

// TestKitDuplicate: Duplicate on a kit's page starts a new kit's form from
// it (name, schedule, parts, notes), for the vehicle chosen on the form
// (the one worked on, if any), leaving out parts whose item is archived,
// and, once its vehicle is known, the parts that don't fit it.
func TestKitDuplicate(t *testing.T) {
	a := newApp(t)
	k390, k1290 := a.seed()
	oil, pads := itemID(t, a.store, "15W50"), itemID(t, a.store, "Rear Brake Pads") // KTM 390's
	ring := itemID(t, a.store, "O-Ring")                                            // both bikes'
	rec := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Oil service"}, "interval_distance": {"5000"},
		"line_item": {itoa(oil), itoa(pads), itoa(ring)}, "line_qty": {"2", "1", "1"}, "line_unit": {"l", "", ""}, "notes": {"Warm the engine first"}})
	expect(t, rec, http.StatusSeeOther)
	src := mustID(t, rec.Header().Get("Location"))
	dup := "/kits/new?from=" + itoa(src)
	expect(t, a.get(kitPath(src)), http.StatusOK, `href="`+dup+`"`, "Duplicate")
	if _, err := a.store.ArchiveItem(context.Background(), pads, cur(t, a.store, store.WhatItem, pads)); err != nil {
		t.Fatal(err)
	}
	form := a.get(dup)
	expect(t, form, http.StatusOK, "<h1>Add kit</h1>", `value="Oil service"`, `value="5000"`, "Warm the engine first",
		`name="line_item" value="`+itoa(oil)+`"`, `name="line_item" value="`+itoa(ring)+`"`)
	expectNot(t, form, `name="line_item" value="`+itoa(pads)+`"`, `name="version"`)
	// It says what it leaves out, also when it comes back with an error; the
	// oil is in its row then, with the refusal.
	const archived = "OEM Rear Brake Pads is archived, so it isn&#39;t in this copy."
	expect(t, form, http.StatusOK, `<div class="flash flash-info" role="status">`, archived+"</span>", `name="copy_of" value="`+itoa(src)+`"`)
	back := url.Values{"copy_of": {itoa(src)}, "vehicle_id": {itoa(k1290)}, "name": {"Oil service"},
		"line_item": {itoa(oil)}, "line_item_text": {"Silkolene 15W50 PRO 4 XP"}, "line_qty": {"2"}, "line_unit": {"l"}}
	expect(t, a.post("/kits", back), http.StatusUnprocessableEntity, archived+"</span>")
	// A part archived while the form was open is in it still.
	back.Set("line_item", itoa(pads))
	back.Set("line_item_text", "OEM Rear Brake Pads")
	back.Set("line_unit", "")
	back.Set("vehicle_id", itoa(k390))
	back.Set("name", "")
	came := a.post("/kits", back)
	expect(t, came, http.StatusUnprocessableEntity, `name="line_item" value="`+itoa(pads)+`"`)
	expectNot(t, came, "in this copy")
	// The oil put aside (app.js sends no such row) is named, too.
	back.Set("vehicle_id", itoa(k1290))
	back.Set("line_item", itoa(ring))
	back.Set("line_item_text", "")
	expect(t, a.post("/kits", back), http.StatusUnprocessableEntity, archived+" Silkolene 15W50 PRO 4 XP isn&#39;t for KTM 1290, so it isn&#39;t in this copy.</span>")
	if vehicleChecked(form.Body.String(), k390) {
		t.Error("the copy starts with the source's vehicle picked")
	}
	// Saved for the other vehicle: a second kit, the first one unchanged.
	// Its parts must fit it: KTM 390's oil doesn't.
	other := url.Values{"vehicle_id": {itoa(k1290)}, "name": {"Oil service"}, "interval_distance": {"5000"},
		"line_item": {itoa(oil)}, "line_qty": {"2"}, "line_unit": {"l"}}
	expect(t, a.post("/kits", other), http.StatusUnprocessableEntity, "“Silkolene 15W50 PRO 4 XP” isn&#39;t for KTM 1290")
	other.Set("line_item", itoa(ring))
	other.Set("line_unit", "")
	rec = a.post("/kits", other)
	expect(t, rec, http.StatusSeeOther)
	if id := mustID(t, rec.Header().Get("Location")); id == src {
		t.Fatalf("saved over the kit it was duplicated from")
	}
	expect(t, a.get("/vehicles/"+itoa(k1290)), http.StatusOK, "Oil service")
	expect(t, a.get(kitPath(src)), http.StatusOK, "Rear Brake Pads")
	// A vehicle asked for is chosen, and the copy keeps the parts that fit it.
	form = a.get(dup + "&vehicle=" + itoa(k1290))
	if !vehicleChecked(form.Body.String(), k1290) {
		t.Error("the vehicle asked for isn't picked")
	}
	expect(t, form, http.StatusOK, `name="line_item" value="`+itoa(ring)+`"`)
	expectNot(t, form, `name="line_item" value="`+itoa(oil)+`"`)
	expect(t, form, http.StatusOK, archived+" Silkolene 15W50 PRO 4 XP isn&#39;t for KTM 1290, so it isn&#39;t in this copy.</span>")
	// Log service with the kit says it too, and the count over its parts
	// has every row.
	const notFilled = "OEM Rear Brake Pads is archived, so it isn&#39;t filled in from the kit.</span>"
	const forFull = `role="status" data-for-parts="full">`
	expect(t, a.get("/services/new?kit="+itoa(src)), http.StatusOK, notFilled, forFull)
	expect(t, a.post("/services", url.Values{"kit_id": {itoa(src)}, "vehicle_id": {itoa(k390)}}), http.StatusUnprocessableEntity, notFilled)
	expect(t, a.get(kitPath(src)), http.StatusOK, "<span>3 parts · 1 archived · 1 missing</span>")
	// Each of its lists has its own note, which shows with it (CSS).
	both := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Chain"}, "interval_distance": {"5000"}, "between": {"halfway"},
		"line_item": {itoa(oil)}, "line_qty": {"1"}, "line_unit": {"ml"}, "halfway_line_item": {itoa(ring)}, "halfway_line_qty": {"1"}, "halfway_line_unit": {""}})
	expect(t, both, http.StatusSeeOther)
	if _, err := a.store.ArchiveItem(context.Background(), ring, cur(t, a.store, store.WhatItem, ring)); err != nil {
		t.Fatal(err)
	}
	bothPath := both.Header().Get("Location")
	log := a.get("/services/new?kit=" + itoa(mustID(t, bothPath)))
	expect(t, log, http.StatusOK, `data-for-parts="halfway">`)
	expectNot(t, log, forFull)
	// Nothing missing beside an archived one isn't "all in stock".
	expect(t, a.get(bothPath), http.StatusOK, "<span>1 part · 1 archived</span>")
	// While a vehicle is worked on, the copy is for it, and another
	// vehicle's kit is out of view, as its page is.
	expect(t, a.getWorking(dup, itoa(k390)), http.StatusOK, `name="vehicle_id" value="`+itoa(k390)+`"`)
	expectRedirect(t, a.getWorking(dup, itoa(k1290)), "/vehicles/"+itoa(k1290))
}

// TestServicesAddKitInCard: the Service kits card has its own Add kit, in its
// foot or, without kits, under its empty text (the header keeps one too), but
// not for an archived vehicle or on the archived kits.
func TestServicesAddKitInCard(t *testing.T) {
	a := newApp(t)
	k390, k1290 := a.seed()
	foot := `<div class="card-foot card-actions"><a class="btn btn-sm" href="/kits/new`
	none := a.get("/services")
	expect(t, none, http.StatusOK, `<div class="empty-actions"><a class="btn btn-primary" href="/kits/new">`)
	expectNot(t, none, foot)
	expect(t, a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Chain"}}), http.StatusSeeOther)
	expect(t, a.get("/services?v="+itoa(k390)), http.StatusOK, foot+`?vehicle=`+itoa(k390)+`">`, "Chain")
	expectNot(t, a.get("/services?archived=1"), foot)
	if err := a.store.ArchiveVehicle(context.Background(), k1290, cur(t, a.store, store.WhatVehicle, k1290)); err != nil {
		t.Fatal(err)
	}
	expectNot(t, a.get("/services?v="+itoa(k1290)), foot, `href="/kits/new?vehicle=`+itoa(k1290))
}

// Duplicate for a vehicle that has its own item of a part's name takes that
// one, as picking the vehicle on the form does; with several it can't tell.
func TestKitDuplicateTakesTheVehiclesOwn(t *testing.T) {
	a := newApp(t)
	k390, k1290 := a.seed()
	item := func(brand, name string, unit stock.Unit, vehicle int64) int64 {
		t.Helper()
		id, err := a.store.CreateItem(context.Background(), stock.ItemInput{Brand: brand, Name: name, Unit: unit, Quantity: 3, VehicleIDs: []int64{vehicle}})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	plug, ownPlug := item("KTM", "Spark Plug", stock.UnitPiece, k390), item("KTM", "spark plug", stock.UnitPiece, k1290)
	clip := item("", "Clip", stock.UnitPiece, k390)
	general, err := a.store.CreateItem(context.Background(), stock.ItemInput{Name: "Clip", Unit: stock.UnitPiece, Quantity: 3})
	if err != nil {
		t.Fatal(err)
	}
	item("", "Clip", stock.UnitPiece, k1290)
	fluid, ownFluid := item("", "Fork Fluid", stock.UnitPiece, k390), item("", "Fork Fluid", stock.UnitML, k1290)
	rec := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Tune-up"}, "interval_distance": {"5000"}, "between": {"halfway"},
		"line_item": {itoa(plug), itoa(clip), itoa(general), itoa(fluid)}, "line_qty": {"2", "1", "1", "7"}, "line_unit": {"", "", "", ""},
		"halfway_line_item": {itoa(plug)}, "halfway_line_qty": {"1"}, "halfway_line_unit": {""}})
	expect(t, rec, http.StatusSeeOther)
	src := itoa(mustID(t, rec.Header().Get("Location")))
	const note = "<span>Clip isn&#39;t for KTM 1290, so it isn&#39;t in this copy.</span>"
	for _, form := range []*httptest.ResponseRecorder{a.get("/kits/new?from=" + src + "&vehicle=" + itoa(k1290)),
		// Sent back, with the rows the page had.
		a.post("/kits", url.Values{"copy_of": {src}, "vehicle_id": {itoa(k1290)}, "name": {""}, "interval_distance": {"5000"}, "between": {"halfway"},
			"line_item": {itoa(ownPlug), itoa(general), itoa(ownFluid)}, "line_item_text": {"KTM Spark Plug", "Clip", "Fork Fluid"}, "line_qty": {"2", "1", "7"}, "line_unit": {"", "", "pcs"},
			"halfway_line_item": {itoa(ownPlug)}, "halfway_line_item_text": {"KTM Spark Plug"}, "halfway_line_qty": {"1"}, "halfway_line_unit": {""}})} {
		body := form.Body.String()
		if !strings.Contains(body, note) {
			t.Errorf("%d: the note isn't %s", form.Code, note)
		}
		for _, row := range []string{`name="line_item" value="` + itoa(ownPlug) + `"`, `name="halfway_line_item" value="` + itoa(ownPlug) + `"`, `name="line_item" value="` + itoa(ownFluid) + `"`} {
			if !strings.Contains(body, row) {
				t.Errorf("%d: no row %s", form.Code, row)
			}
		}
		// Its amount keeps its unit, seven pieces, which ml can't be read
		// from: saving says so.
		if !strings.Contains(body, `name="line_qty" value="7"`) || strings.Contains(body, "use pcs") != (form.Code != http.StatusOK) {
			t.Errorf("%d: the row with another unit isn't kept, or isn't refused on saving", form.Code)
		}
	}
}

// The copy's note is about what the vehicle lacks: not its own item, whose
// row was removed, nor one of two picked by hand.
func TestKitCopyNoteNamesWhatTheVehicleLacks(t *testing.T) {
	a := newApp(t)
	k390, k1290 := a.seed()
	ids := map[string]int64{}
	for name, v := range map[string]int64{"Plug": k390, "Plug ": k1290, "Clip": k390, "Clip ": k1290, "Clip  ": k1290} {
		id, err := a.store.CreateItem(context.Background(), stock.ItemInput{Name: strings.TrimSpace(name), Unit: stock.UnitPiece, Quantity: 3, VehicleIDs: []int64{v}})
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = id
	}
	rec := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Tune-up"},
		"line_item": {itoa(ids["Plug"]), itoa(ids["Clip"])}, "line_qty": {"2", "1"}, "line_unit": {"", ""}})
	expect(t, rec, http.StatusSeeOther)
	src := itoa(mustID(t, rec.Header().Get("Location")))
	form := url.Values{"copy_of": {src}, "vehicle_id": {itoa(k1290)}, "name": {""},
		"line_item": {itoa(ids["Clip "])}, "line_item_text": {"Clip"}, "line_qty": {"1"}, "line_unit": {""}}
	rec = a.post("/kits", form)
	expect(t, rec, http.StatusUnprocessableEntity, "Clip")
	expectNot(t, rec, "in this copy")
	form.Del("line_item")
	expect(t, a.post("/kits", form), http.StatusUnprocessableEntity, "<span>Clip isn&#39;t for KTM 1290, so it isn&#39;t in this copy.</span>")
}

// A vehicle whose kits are all archived has no active kits, not "no kits
// yet", and its card counts what is active.
func TestOnlyArchivedKits(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	card := func(kits string) string { return `<strong>` + kits + `</strong> ` }
	expect(t, a.get("/services?v="+itoa(k390)), http.StatusOK, "<h3>No kits yet</h3><p>A kit lists")
	rec := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Chain"}})
	expect(t, rec, http.StatusSeeOther)
	kit := rec.Header().Get("Location")
	expect(t, a.get("/vehicles"), http.StatusOK, card("1")+"kit<")
	id, err := strconv.ParseInt(strings.TrimPrefix(kit, "/kits/"), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	k, err := a.store.GetKit(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.store.ArchiveKit(context.Background(), id, k.Version); err != nil {
		t.Fatal(err)
	}
	rec = a.get("/services?v=" + itoa(k390))
	expect(t, rec, http.StatusOK, "<h3>No active kits</h3>", "1 archived kit", "<span>Service kits with their reminders, and everything you have done.</span>")
	// An archived kit reminds of nothing.
	expect(t, a.get("/services?archived=1"), http.StatusOK, "<span>Your archived kits, and everything you have done.</span>")
	expectNot(t, rec, "No kits yet")
	rec = a.get("/")
	expect(t, rec, http.StatusOK, "No active kits<")
	expectNot(t, rec, "No kits yet")
	expectNot(t, a.get("/vehicles"), card("1")+"kit<")
	// An archived vehicle's are all counted.
	expect(t, a.postV(vehiclePath(k390)+"/archive", nil), http.StatusSeeOther)
	expect(t, a.get("/vehicles?archived=1"), http.StatusOK, card("1")+"kit<")
	expect(t, a.get("/services?v="+itoa(k390)), http.StatusOK, "<span>Service kits, and everything you have done.</span>")
	// An archived kit's Log service, from an old address, goes to its page.
	rec = a.get("/services/new?kit=" + strings.TrimPrefix(kit, "/kits/"))
	expect(t, rec, http.StatusSeeOther)
	if to, f := rec.Header().Get("Location"), flashOf(t, rec); to != kit || f.Message != "Chain is archived; restore it first." {
		t.Errorf("to %s, %+v", to, f)
	}
}

// A copy of a kit keeps its numbers: for a vehicle in the other unit a note
// says to check them (app.js shows it as one is picked on the form).
func TestKitCopyNoteNamesTheUnit(t *testing.T) {
	a := newApp(t)
	k390, k1290 := a.seed()
	rec := a.post("/vehicles", url.Values{"name": {"Miles"}, "distance_unit": {"mi"}})
	expect(t, rec, http.StatusSeeOther)
	miles := mustID(t, rec.Header().Get("Location"))
	kit := func(form url.Values) string {
		t.Helper()
		form.Set("vehicle_id", itoa(k390))
		rec := a.post("/kits", form)
		expect(t, rec, http.StatusSeeOther)
		return itoa(mustID(t, rec.Header().Get("Location")))
	}
	oil := kit(url.Values{"name": {"Oil"}, "interval_distance": {"10000"}, "interval_months": {"12"}})
	timed := kit(url.Values{"name": {"Brake fluid"}, "interval_months": {"24"}})
	const says = "<span>The distances were in km. Check them for this vehicle.</span>"
	for _, c := range []struct {
		kit     string
		vehicle int64
		hidden  bool
	}{{oil, miles, false}, {oil, k1290, true}, {oil, 0, true}} {
		form := url.Values{"copy_of": {c.kit}, "name": {""}, "interval_distance": {"10000"}}
		if c.vehicle != 0 {
			form.Set("vehicle_id", itoa(c.vehicle))
		}
		rec := a.post("/kits", form)
		expect(t, rec, http.StatusUnprocessableEntity, says)
		if got := strings.Contains(rec.Body.String(), `data-copied-unit="km" hidden>`); got != c.hidden {
			t.Errorf("for vehicle %d: hidden %v, want %v", c.vehicle, got, c.hidden)
		}
	}
	expectNot(t, a.get("/kits/new?from="+timed), says)
	expect(t, a.get("/kits/new?from="+oil), http.StatusOK, `data-copied-unit="km" hidden>`)
	expectNot(t, a.get("/kits/"+oil+"/edit"), says)
	expectNot(t, a.get("/kits/new"), says)
}
