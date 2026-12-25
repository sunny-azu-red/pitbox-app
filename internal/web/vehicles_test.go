package web

import (
	"context"
	"fmt"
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

func TestVehicleFlow(t *testing.T) {
	a := newApp(t)
	expect(t, a.post("/garage", url.Values{"name": {""}, "color": {"nope"}}), http.StatusUnprocessableEntity, "Name is required")
	rec := a.post("/garage", url.Values{"name": {"Golf"}, "kind": {"car"}, "color": {"#2563eb"}, "year": {"2015"}, "odometer": {"150 000"}})
	expect(t, rec, http.StatusSeeOther)
	path := rec.Header().Get("Location")
	expect(t, a.get(path), http.StatusOK, "Golf", "2015", `value="150000"`)
	expect(t, a.post("/garage", url.Values{"name": {"golf"}}), http.StatusUnprocessableEntity, "already exists")
	expect(t, a.post(path+"/odometer", url.Values{"odometer": {"151000"}}), http.StatusSeeOther)
	expect(t, a.postV(path, url.Values{"name": {"VW Golf"}, "kind": {"car"}, "color": {"#2563eb"}}), http.StatusSeeOther)
	expect(t, a.get("/garage"), http.StatusOK, "VW Golf")
	expect(t, a.postV(path+"/delete", nil), http.StatusSeeOther)
	expect(t, a.get(path), http.StatusNotFound)
}

// The Garage is the place the vehicles are in: the menu, the page and the
// dashboard's card say so; what is in it is still called vehicles.
func TestGarage(t *testing.T) {
	a := newApp(t)
	empty := a.get("/garage")
	expect(t, empty, http.StatusOK, "<h1>Garage</h1>", "No vehicles yet")
	expectNot(t, empty, "the next service each one needs")
	k390, _ := a.seed()
	link := `<a class="card vehicle-card" href="/garage/` + itoa(k390) + `"`
	expect(t, a.get("/garage"), http.StatusOK, "<title>Garage ·", "<h1>Garage</h1>",
		"<span>Your vehicles and the next service each one needs.</span>", link,
		`<a href="/garage" aria-current="page">`, `#i-warehouse"></use></svg>Garage</a>`, `href="/garage/new"`)
	expect(t, a.get("/garage?archived=1"), http.StatusOK, "<title>Archived vehicles ·", "<h1>Archived vehicles</h1>", `aria-current="page"`)
	expect(t, a.get("/"), http.StatusOK, `#i-warehouse"></use></svg> Garage</h2><a class="more" href="/garage">All vehicles <svg`)
}

func TestArchiveVehicleFlow(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	path := "/garage/" + itoa(k390)
	expect(t, a.get(path), http.StatusOK, `action="`+path+`/delete"`)
	expect(t, a.post("/services", url.Values{"vehicle_id": {itoa(k390)}, "title": {"Chain"}, "performed_on": {"2026-10-29"},
		"odometer": {"12000"}}), http.StatusSeeOther)
	page := a.get(path)
	expect(t, page, http.StatusOK, `action="`+path+`/archive"`)
	expectNot(t, page, `action="`+path+`/delete"`)

	expect(t, a.postV(path+"/archive", nil), http.StatusSeeOther)
	page = a.get(path)
	expect(t, page, http.StatusOK, "Archived", `action="`+path+`/restore"`, "To update its odometer, log services, or add items and kits")
	// Nothing new for it: no service, kit or item buttons, and its reading only a picture.
	expectNot(t, page, `href="/services/new?vehicle=`, `href="/kits/new?vehicle=`, `href="/items/new?vehicle=`, `action="`+path+`/odometer"`, "dial-open")
	expectNot(t, a.get("/garage"), `href="`+path+`"`)
	expect(t, a.get("/garage"), http.StatusOK, "1 archived vehicle")
	expect(t, a.get("/garage?archived=1"), http.StatusOK, `href="`+path+`"`, "Active vehicles", `<span class="badge badge-muted" data-hint="Archived `, `<svg class="icon" aria-hidden="true"><use href="#i-archive"></use></svg> <span class="badge-word">Archived</span></span>`)
	// Pickers leave it out; items tagged with it keep the tag when saved.
	form := a.get("/services/new")
	expect(t, form, http.StatusOK, `<span class="dot"></span>KTM 1290</label>`)
	expectNot(t, form, `<span class="dot"></span>KTM 390</label>`)
	pads := itemID(t, a.store, "Rear Brake")
	expect(t, a.get("/items/"+itoa(pads)+"/edit"), http.StatusOK, `name="vehicle" value="`+itoa(k390)+`" checked`)

	// Its odometer stays, from a page open since before too.
	stays := func() {
		t.Helper()
		if v, err := a.store.GetVehicle(t.Context(), k390); err != nil || v.Odometer != 12000 {
			t.Errorf("odometer = %d, %v; want 12000", v.Odometer, err)
		}
	}
	rec := a.post(path+"/odometer", url.Values{"odometer": {"13000"}})
	expect(t, rec, http.StatusSeeOther)
	if f := flashOf(t, rec); f.Kind != "error" || !strings.Contains(f.Message, "KTM 390 is archived; restore it first.") {
		t.Errorf("flash = %+v", f)
	}
	stays()
	expect(t, a.postV(path+"/restore", nil), http.StatusSeeOther)
	expect(t, a.get("/garage"), http.StatusOK, `href="`+path+`"`)
	// The odometer can't go below the service's reading.
	expect(t, a.post(path+"/odometer", url.Values{"odometer": {"11000"}}), http.StatusUnprocessableEntity,
		`class="flash flash-error"`, "12\u202f000 km", `name="odometer" value="11000"`)
	stays()
}

// A reading sent from the page of a vehicle deleted meanwhile says so, as
// its other buttons do: it was a page not found.
func TestOdometerOfADeletedVehicle(t *testing.T) {
	a := newApp(t)
	_, k1290 := a.seed()
	path := vehiclePath(k1290)
	expect(t, a.postV(path+"/delete", nil), http.StatusSeeOther)
	rec := a.post(path+"/odometer", url.Values{"odometer": {"11000"}})
	expect(t, rec, http.StatusSeeOther)
	if f := flashOf(t, rec); f.Kind != "error" || !strings.Contains(f.Message, "trash") || rec.Header().Get("Location") != "/trash" {
		t.Errorf("flash = %+v, to %q", f, rec.Header().Get("Location"))
	}
}

// With every vehicle archived, no page says there never was one.
func TestOnlyArchivedVehicles(t *testing.T) {
	a := newApp(t)
	expect(t, a.get("/kits/new"), http.StatusOK, "Add a vehicle first")
	expect(t, a.get("/services/new"), http.StatusOK, "Add a vehicle first")
	k390, k1290 := a.seed()
	expect(t, a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Chain"}}), http.StatusSeeOther)
	for _, id := range []int64{k390, k1290} {
		if err := a.store.ArchiveVehicle(t.Context(), id, cur(t, a.store, store.WhatVehicle, id)); err != nil {
			t.Fatal(err)
		}
	}
	home := a.get("/")
	expect(t, home, http.StatusOK, "<h3>No active vehicles</h3><p>All of yours are archived.</p>", "No active kits")
	expectNot(t, home, "Welcome to Pitbox", "to start tagging items", "No kits yet")
	garage := a.get("/garage")
	expect(t, garage, http.StatusOK, "No active vehicles", "2 archived vehicles")
	expectNot(t, garage, "the next service each one needs")
	expect(t, a.get("/items/new"), http.StatusOK, "No active vehicles.")
	services := a.get("/services")
	expect(t, services, http.StatusOK, "<h3>No active kits</h3>")
	expectNot(t, services, "No kits yet")
	// Its empty cards don't lead to forms without a vehicle to pick.
	_, cards, _ := strings.Cut(services.Body.String(), `<div class="stack">`)
	if cards == "" || strings.Contains(cards, `href="/services/new`) || strings.Contains(cards, `href="/kits/new`) {
		t.Error("Services' empty cards lead to a form without vehicles")
	}
	// The forms themselves say why, and lead to the archived ones.
	for _, page := range []string{"/services/new", "/kits/new"} {
		form := a.get(page)
		expect(t, form, http.StatusOK, "No active vehicles", `href="/garage?archived=1"`)
		expectNot(t, form, "Add a vehicle first", "The parts below")
	}
}

// The edit form has no odometer (Add vehicle has, then the vehicle's page
// and logged services change it): a new reading, and a service that moves
// it on, while the form is open, neither makes the form stale nor is
// undone by its save, and a posted odometer changes nothing.
func TestVehicleEditFormHasNoOdometer(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	path := "/garage/" + itoa(k390)
	edit := a.get(path + "/edit")
	expect(t, edit, http.StatusOK, "<h2>Purchase</h2>", `name="purchased_on"`, `name="odometer_at_purchase"`)
	expectNot(t, edit, `name="odometer"`, `odometer_was`)
	version := formVersion(t, edit.Body.String(), path)
	expect(t, a.post(path+"/odometer", url.Values{"odometer": {"12000"}}), http.StatusSeeOther)
	expect(t, a.post("/services", url.Values{"vehicle_id": {itoa(k390)}, "title": {"Chain"}, "performed_on": {"2026-10-29"},
		"odometer": {"12500"}}), http.StatusSeeOther)
	expect(t, a.post(path, url.Values{"name": {"KTM 390"}, "kind": {"motorcycle"}, "color": {"#f26b0f"},
		"odometer": {"10000"}, "plate": {"B-123"}, "version": {version}}), http.StatusSeeOther)
	if v, _ := a.store.GetVehicle(context.Background(), k390); v.Odometer != 12500 || v.Plate != "B-123" {
		t.Errorf("vehicle = %+v", v)
	}
	// Back with an error, or stale, it still has none.
	rec := a.postV(path, url.Values{"name": {"KTM 390"}, "kind": {"motorcycle"}, "purchased_on": {""}})
	expect(t, rec, http.StatusUnprocessableEntity, "Purchased on is required", "<h2>Purchase</h2>")
	expectNot(t, rec, `name="odometer"`)
	rec = a.post(path, url.Values{"name": {"KTM 390"}, "kind": {"motorcycle"}, "version": {version}})
	expect(t, rec, http.StatusUnprocessableEntity, "changed since you opened it", "<h2>Purchase</h2>")
	expectNot(t, rec, `name="odometer"`)
	// Archived vehicles still show their kits.
	expect(t, a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Oil service"}}), http.StatusSeeOther)
	expect(t, a.postV(path+"/archive", nil), http.StatusSeeOther)
	expect(t, a.get("/garage?archived=1"), http.StatusOK, "<strong>1</strong> kit")
}

// Add vehicle opens with Motorcycle picked. A type is still required:
// a form sent without one is refused, never saved as a motorcycle, and
// says so under Type, keeping what was typed.
func TestVehicleTypeIsChosen(t *testing.T) {
	a := newApp(t)
	form := a.get("/garage/new")
	expect(t, form, http.StatusOK, `name="kind" value="motorcycle" checked`, `placeholder="e.g. Happiness"`)
	expectNot(t, form, `name="kind" value="car" checked`, `name="kind" value="other" checked`)
	rec := a.post("/garage", url.Values{"name": {"Kestrel"}, "kind": {""}})
	expect(t, rec, http.StatusUnprocessableEntity, `value="Kestrel"`, `id="kind-err"`, "Choose Motorcycle, Car or Other")
	expect(t, a.post("/garage", url.Values{"name": {"Kestrel"}, "kind": {"car"}}), http.StatusSeeOther)
}

// A VIN entered is a real one and no other vehicle's: the form comes back
// with the error under VIN, keeping what was typed.
func TestVehicleVIN(t *testing.T) {
	a := newApp(t)
	expect(t, a.post("/garage", url.Values{"name": {"Falcon"}, "vin": {"smpt est0123 456789"}}), http.StatusSeeOther)
	expect(t, a.post("/garage", url.Values{"name": {"Lark"}, "vin": {"SMP1"}}), http.StatusUnprocessableEntity,
		`id="vin-err"`, "A VIN is 17 letters and digits, without I, O or Q", `value="SMP1"`)
	expect(t, a.post("/garage", url.Values{"name": {"Lark"}, "vin": {"SMPTEST0123456789"}}), http.StatusUnprocessableEntity,
		`id="vin-err"`, "Falcon has this VIN already", `value="SMPTEST0123456789"`)
	expect(t, a.post("/garage", url.Values{"name": {"Lark"}, "vin": {""}}), http.StatusSeeOther)
	expect(t, a.get("/garage"), http.StatusOK, "Falcon", "Lark")
}

// What is only shown (make, model, year, VIN, plate) is optional: a
// vehicle saves without, and its page names none of them. What the
// schedules count from is required.
func TestVehicleDisplayFieldsAreOptional(t *testing.T) {
	a := newApp(t)
	form := a.get("/garage/new")
	expect(t, form, http.StatusOK, `<label for="make">Make</label>`, `<label for="vin">VIN</label>`,
		`<label for="odometer">Odometer<span class="label-unit"></span></label><span class="req"`, `<label for="purchased_on">Purchased on</label><span class="req"`)
	expect(t, a.post("/garage", url.Values{"name": {"Pedal bike"}, "kind": {"other"}, "odometer": {""}, "purchased_on": {""}, "bought": {""}}),
		http.StatusUnprocessableEntity, "Odometer is required", "Purchased on is required", "Choose New or Used or demo")
	// Bought used, what it was at and when it was first registered too.
	expect(t, a.post("/garage", url.Values{"name": {"Pedal bike"}, "kind": {"other"}, "bought": {"used"},
		"odometer_at_purchase": {""}, "first_registered_on": {""}}),
		http.StatusUnprocessableEntity, "Odometer at purchase is required", "First registered on is required")
	rec := a.post("/garage", url.Values{"name": {"Pedal bike"}, "kind": {"other"}})
	expect(t, rec, http.StatusSeeOther)
	page := a.get(rec.Header().Get("Location"))
	expect(t, page, http.StatusOK, "<dt>Purchased</dt>")
	expectNot(t, page, "<dt>VIN</dt>", "<dt>Plate</dt>", "<dd>—</dd>", "Warranty")
}

// A vehicle at 0 km (a pedal bike, or one bought new) shows its reading
// as 0 km wherever a reading shows, never as nothing.
func TestZeroKilometres(t *testing.T) {
	a := newApp(t)
	rec := a.post("/garage", url.Values{"name": {"Pedal bike"}, "kind": {"other"}, "odometer": {"0"}})
	expect(t, rec, http.StatusSeeOther)
	id := itoa(mustID(t, rec.Header().Get("Location")))
	expect(t, a.get("/garage"), http.StatusOK, "<strong>0</strong><span>km</span>")
	expect(t, a.get("/"), http.StatusOK, "0 items · 0 km")
	expect(t, a.get("/services/new?vehicle="+id), http.StatusOK, `placeholder="Last reading 0 km"`, `data-odometer="0 km"`)
	rec = a.post("/services", url.Values{"vehicle_id": {id}, "title": {"Chain clean"}, "performed_on": {"2026-10-29"}, "odometer": {"0"}})
	expect(t, rec, http.StatusSeeOther)
	expect(t, a.get(rec.Header().Get("Location")), http.StatusOK, "<dt>Odometer</dt><dd>0 km</dd>")
	expect(t, a.get("/services"), http.StatusOK, "<span>29 Oct 2026</span> · <span>0 km</span>")
}

func TestVehicleMakeModelSuggestions(t *testing.T) {
	a := newApp(t)
	// Fresh app has empty makes and models datalists.
	newForm := a.get("/garage/new")
	expect(t, newForm, http.StatusOK, `<datalist id="makes"></datalist>`, `<datalist id="models"></datalist>`)

	// Creating a vehicle adds its make and model to suggestions.
	rec := a.post("/garage", url.Values{
		"name":  {"Lark"},
		"kind":  {"motorcycle"},
		"make":  {"KTM"},
		"model": {"390 Adventure"},
		"color": {"#f26b0f"},
	})
	expect(t, rec, http.StatusSeeOther)

	after := a.get("/garage/new")
	expect(t, after, http.StatusOK,
		`<datalist id="makes"><option value="KTM"></datalist>`,
		`<datalist id="models"><option value="390 Adventure"></datalist>`,
	)
}

// Each vehicle has its own distance unit, km on a new one: it labels its
// distances on every page and in its messages, and the forms' labels follow
// the vehicle (CSS). Changing it converts nothing.
func TestDistanceUnit(t *testing.T) {
	a := newApp(t)
	form := a.get("/garage/new")
	expect(t, form, http.StatusOK, `name="distance_unit" value="km" checked`, `name="distance_unit" value="mi">`,
		`<label for="odometer">Odometer<span class="label-unit"></span></label>`,
		`Odometer at purchase<span class="label-unit"></span>`, "<h2>Odometer</h2>")
	expect(t, a.post("/garage", url.Values{"name": {"NoUnit"}, "distance_unit": {""}}), http.StatusUnprocessableEntity,
		`id="distance_unit-err"`, "Choose km or mi")
	expect(t, a.post("/garage", url.Values{"name": {"Lark"}, "odometer": {"8000"}}), http.StatusSeeOther)
	rec := a.post("/garage", url.Values{
		"name": {"Falcon"}, "kind": {"motorcycle"}, "color": {"#2563eb"}, "odometer": {"12000"}, "distance_unit": {"mi"},
	})
	expect(t, rec, http.StatusSeeOther)
	vPath := rec.Header().Get("Location")
	vID := itoa(mustID(t, vPath))
	expect(t, a.get(vPath), http.StatusOK, `aria-label="Odometer in mi"`, "<strong>12\u202f000</strong> <span class=\"dial-unit\">mi<svg", `data-distance="mi" data-last="12000"`)
	// Its edit form's examples are in mi too, with km's for a switch.
	expect(t, a.get(vPath+"/edit"), http.StatusOK, `placeholder="e.g. 1460" data-example-km="e.g. 2350" data-example-mi="e.g. 1460"`)
	list := a.get("/garage")
	// A card shows the figure, then its unit under it: each vehicle its own.
	expect(t, list, http.StatusOK, "12\u202f000</strong><span>mi</span>", "8\u202f000</strong><span>km</span>")
	// The kit and service forms carry the vehicle's unit for their labels.
	expect(t, a.get("/kits/new?vehicle="+vID), http.StatusOK, `data-unit="mi"`, `Distance<span class="label-unit"></span>`,
		`placeholder="e.g. 4500"`, `placeholder="e.g. 600"`)
	expect(t, a.get("/services/new"), http.StatusOK, "data-odometer=\"12\u202f000 mi\" data-last=\"12000\" data-unit=\"mi\"", "data-odometer=\"8\u202f000 km\" data-last=\"8000\" data-unit=\"km\"")
	// Its kit's interval and due are in mi, and so is a message about it.
	rec = a.post("/kits", url.Values{"vehicle_id": {vID}, "name": {"Oil service"}, "interval_distance": {"10000"}})
	expect(t, rec, http.StatusSeeOther)
	kitSays(t, a.get(rec.Header().Get("Location")), "Due", "10 000 mi")
	expect(t, a.post("/kits", url.Values{"vehicle_id": {vID}, "name": {"Long"}, "interval_distance": {"9999999"}}),
		http.StatusUnprocessableEntity, "That is more than 1 000 000 mi")
	rec = a.post(vPath+"/odometer", url.Values{"odometer": {"12500"}})
	if f := flashOf(t, rec); f.Message != "Set Falcon's odometer to 12\u202f500 mi" {
		t.Errorf("flash = %q", f.Message)
	}
	// Changed to km, the numbers stay as they were.
	expect(t, a.postV(vPath, url.Values{"name": {"Falcon"}, "kind": {"motorcycle"}, "color": {"#2563eb"}, "distance_unit": {"km"}}), http.StatusSeeOther)
	expect(t, a.get(vPath), http.StatusOK, `aria-label="Odometer in km"`, `value="12500"`)
	expect(t, a.get("/garage"), http.StatusOK, "12\u202f500</strong><span>km</span>")
}

func TestVehiclePurchaseBaselineFlow(t *testing.T) {
	a := newApp(t)
	// Create vehicle with purchase baseline
	rec := a.post("/garage", url.Values{
		"name":                 {"Falcon"},
		"kind":                 {"motorcycle"},
		"color":                {"#2563eb"},
		"odometer":             {"500"},
		"purchased_on":         {"2026-03-01"},
		"odometer_at_purchase": {"0"},
	})
	expect(t, rec, http.StatusSeeOther)
	vPath := rec.Header().Get("Location")

	// Vehicle show page renders purchase details
	show := a.get(vPath)
	expect(t, show, http.StatusOK, "Falcon", "<dt>Purchased</dt><dd>1 Mar 2026 · new</dd>")
	expectNot(t, show, "<dt>First registered</dt>")

	// Edit form retains purchase values
	edit := a.get(vPath + "/edit")
	expect(t, edit, http.StatusOK, `name="purchased_on" value="2026-03-01"`, `id="bought-new" name="bought" value="new" checked`)

	// Create a kit with interval
	vID := mustID(t, vPath)
	rec = a.post("/kits", url.Values{
		"vehicle_id":        {itoa(vID)},
		"name":              {"Valve check"},
		"interval_distance": {"15000"},
	})
	expect(t, rec, http.StatusSeeOther)
	kitPath := rec.Header().Get("Location")

	// Services and the dashboard count it from the purchase.
	for _, list := range []string{"/services", "/"} {
		if got, want := kitRow(t, a.get(list), kitPath), "[3% of the interval used] 3% Valve check Due in 14 500 km 15 000 km"; got != want {
			t.Errorf("%s: row %q, want %q", list, got, want)
		}
	}

	// Its page: never done, and due from the purchase.
	kitSays(t, a.get(kitPath), "Due in 14 500 km", "| Full 15 000 km Not done yet 15 000 km")
}

// A vehicle in mi reads in mi everywhere its distances show: the
// dashboard's reminders, the services list and a service's page, its
// warranty (Ends soon by the mi distance, 600), and the store's messages.
func TestDistanceUnitEverywhere(t *testing.T) {
	a := newApp(t)
	rec := a.post("/garage", url.Values{"name": {"Falcon"}, "distance_unit": {"mi"}, "odometer": {"12000"},
		"has_warranty": {"1"}, "warranty_ends_on": {"2029-12-31"}, "warranty_ends_at": {"12800"}})
	expect(t, rec, http.StatusSeeOther)
	vPath := rec.Header().Get("Location")
	vID := itoa(mustID(t, vPath))
	// 800 mi left: Ends soon is within 600 mi (it would be soon in km).
	page := a.get(vPath)
	expect(t, page, http.StatusOK, "Under warranty", "12 800 mi")
	expectNot(t, page, "Warranty ends soon")
	expect(t, a.post("/kits", url.Values{"vehicle_id": {vID}, "name": {"Oil service"}, "interval_distance": {"10000"}}), http.StatusSeeOther)
	expect(t, a.get("/"), http.StatusOK, "Overdue by 2 000 mi")
	rec = a.post("/services", url.Values{"vehicle_id": {vID}, "title": {"Chain"}, "performed_on": {"2026-10-20"}, "odometer": {"12100"}})
	expect(t, rec, http.StatusSeeOther)
	expect(t, a.get(rec.Header().Get("Location")), http.StatusOK, "12 100 mi")
	expect(t, a.get("/services"), http.StatusOK, "12 100 mi")
	expect(t, a.post("/services", url.Values{"vehicle_id": {vID}, "title": {"Wash"}, "performed_on": {"2026-10-25"}, "odometer": {"12050"}}),
		http.StatusUnprocessableEntity, "Lower than the 12 100 mi logged on")
}

// Archive and Delete name only what the vehicle has.
func TestVehicleNamesWhatItKeeps(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	page := vehiclePath(k390)
	expect(t, a.get(page), http.StatusOK, "stay in stock; you can undo it")
	made := a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Chain"}})
	expect(t, made, http.StatusSeeOther)
	kit := made.Header().Get("Location")
	expect(t, a.get(page), http.StatusOK, "It has 1 kit, so it is archived, not deleted: it leaves the vehicle lists and reminders, keeps its kit, and you can restore it")
	if f := flashOf(t, a.postV(page+"/archive", nil)); f.Message != "Archived KTM 390. Its kit stays; restore it any time." {
		t.Errorf("message = %q", f.Message)
	}
	expect(t, a.get("/garage?archived=1"), http.StatusOK, "<title>Archived vehicles ·", "<h1>Archived vehicles</h1>", "<span>Open one to restore it.</span>")
	expect(t, a.get(kit), http.StatusOK, "Never done")
	expectNot(t, a.get(kit), "Not done yet")
	// Nothing more will come, so nothing is "yet".
	expect(t, a.get("/services?v="+itoa(k390)), http.StatusOK, "<h3>No services logged for KTM 390</h3>")
	expect(t, a.get(kit), http.StatusOK, "<h3>No services logged with this kit</h3></div>", "<h3>No parts</h3></div>")
	expect(t, a.get("/activity?v="+itoa(k390)+"&kind=used"), http.StatusOK, "Nothing matches")

	expect(t, a.postV(page+"/restore", nil), http.StatusSeeOther)
	expectNot(t, a.get("/garage?archived=1"), "Open one to restore it")
	expect(t, a.post("/services", url.Values{"vehicle_id": {itoa(k390)}, "title": {"Chain clean"}, "performed_on": {"2026-10-20"}, "odometer": {"10000"}}), http.StatusSeeOther)
	expect(t, a.get(page), http.StatusOK, "It has 1 service and 1 kit, so", "keeps its service and kit,")
	if f := flashOf(t, a.postV(page+"/archive", nil)); f.Message != "Archived KTM 390. Its service and kit stay; restore it any time." {
		t.Errorf("message = %q", f.Message)
	}

	// Its last records deleted in another tab leave nothing to name.
	made = a.post("/garage", url.Values{"name": {"Heron"}})
	expect(t, made, http.StatusSeeOther)
	heron := made.Header().Get("Location")
	if f := flashOf(t, a.post(heron+"/archive", url.Values{"version": {"1"}})); f.Message != "Archived Heron. Restore it any time." {
		t.Errorf("message = %q", f.Message)
	}

	// One without items, kits or services.
	made = a.post("/garage", url.Values{"name": {"Plover"}})
	expect(t, made, http.StatusSeeOther)
	empty := made.Header().Get("Location")
	rec := a.get(empty)
	expect(t, rec, http.StatusOK, "You can undo it")
	expectNot(t, rec, "stay in stock")
	if f := flashOf(t, a.postV(empty+"/delete", nil)); f.Message != "Deleted Plover" {
		t.Errorf("message = %q", f.Message)
	}
}

// A vehicle whose items were paid for is archived, not deleted, though it has
// no services or kits: without its tag, what they cost would count for
// another vehicle or for Shared & General. What was free, or never bought,
// keeps none.
func TestVehicleWithPaidItemsIsArchived(t *testing.T) {
	a := newApp(t)
	made := a.post("/garage", url.Values{"name": {"Lark"}})
	expect(t, made, http.StatusSeeOther)
	lark, id := made.Header().Get("Location"), itoa(mustID(t, made.Header().Get("Location")))
	expect(t, a.post("/items", url.Values{"name": {"Rear Tyre"}, "unit": {"piece"}, "quantity": {"1"}, "vehicle": {id}}), http.StatusSeeOther)
	tyre := itemPath(itemID(t, a.store, "Rear Tyre"))
	buy := func(price string) {
		t.Helper()
		expect(t, a.post(tyre+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "total_price": {price}, "occurred_on": {"2026-10-20"}}), http.StatusSeeOther)
	}
	buy("0")
	rec := a.get(lark)
	expect(t, rec, http.StatusOK, `action="`+lark+`/delete"`, "Its item stays in stock; you can undo it")
	expectNot(t, rec, `action="`+lark+`/archive"`)

	buy("164")
	rec = a.get(lark)
	expect(t, rec, http.StatusOK, `action="`+lark+`/archive"`,
		"It has 1 item you paid for, so it is archived, not deleted: it leaves the vehicle lists and reminders, keeps its spending, and you can restore it")
	expectNot(t, rec, `action="`+lark+`/delete"`)
	// Deleted from a page opened before the purchase.
	open := url.Values{"version": {itoa(int64(cur(t, a.store, store.WhatVehicle, mustID(t, lark))))}}
	if f := flashOf(t, a.post(lark+"/delete", open)); f.Kind != "error" || f.Message != "Lark has items you paid for. Archive it instead." {
		t.Errorf("delete: flash %+v", f)
	}
	const spent = "Vehicle Items Labour Total Lark%s 164.00 — 164.00 Total 164.00 — 164.00"
	if got, want := spendingCard(a.get("/garage")), strings.Replace(spent, "%s", "", 1); got != want {
		t.Errorf("spending: %s, want %s", got, want)
	}
	if f := flashOf(t, a.postV(lark+"/archive", nil)); f.Message != "Archived Lark. Its spending stays; restore it any time." {
		t.Errorf("message = %q", f.Message)
	}
	if got, want := spendingCard(a.get("/garage")), strings.Replace(spent, "%s", " , archived", 1); got != want {
		t.Errorf("spending once archived: %s, want %s", got, want)
	}
	expect(t, a.postV(lark+"/restore", nil), http.StatusSeeOther)

	// Shared with another vehicle and archived, it still keeps both: what it
	// cost would move to the one left.
	made = a.post("/garage", url.Values{"name": {"Kite"}})
	expect(t, made, http.StatusSeeOther)
	kite := made.Header().Get("Location")
	edit := func(vehicles ...string) {
		t.Helper()
		v := itoa(int64(cur(t, a.store, store.WhatItem, mustID(t, tyre))))
		expect(t, a.post(tyre, url.Values{"version": {v}, "name": {"Rear Tyre"}, "unit": {"piece"}, "quantity": {"3"}, "quantity_was": {"3"}, "vehicle": vehicles}), http.StatusSeeOther)
	}
	edit(id, itoa(mustID(t, kite)))
	expect(t, a.postV(tyre+"/archive", nil), http.StatusSeeOther)
	for _, v := range []string{lark, kite} {
		expect(t, a.get(v), http.StatusOK, `action="`+v+`/archive"`, "It has 1 item you paid for")
	}

	// Untagged, it is only a name again.
	edit()
	if f := flashOf(t, a.postV(lark+"/delete", nil)); f.Message != "Deleted Lark" {
		t.Errorf("message = %q", f.Message)
	}
}

// tilesOf reads the tiles of a page (the "tiles" partial), each as its
// label, its figure, its state (warn or danger) and its notes, if any, and
// its address.
func tilesOf(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	var out []string
	note := regexp.MustCompile(`<span(?: class="(\w+)")?>([^<]*)</span>`)
	for _, m := range regexp.MustCompile(`<a class="card tile( \w+)?" href="([^"]*)"><span class="label">[^\n]*?</svg> ([^<]*)</span><span class="value[^>]*>([^<]*?)(?: <span class="tile-notes">(.*?) </span>)?</span></a>`).FindAllStringSubmatch(rec.Body.String(), -1) {
		var notes []string
		for _, n := range note.FindAllStringSubmatch(m[5], -1) {
			notes = append(notes, strings.TrimSpace(n[2]+" "+n[1]))
		}
		says := ""
		if notes != nil {
			says = " (" + strings.Join(notes, ", ") + ")"
		}
		out = append(out, m[3]+" "+m[4]+m[1]+says+" "+html.UnescapeString(m[2]))
	}
	if len(out) == 0 {
		t.Fatalf("no tiles\n%s", truncate(rec.Body.String()))
	}
	return out
}

// moneyTileOf is the markup of a money tile: its label, the amount and,
// beside it, the currency.
func moneyTileOf(label, amount string) string {
	return fmt.Sprintf(`%s</span><span class="value money" style="--n: %d; --c: 3">%s <span class="tile-notes"><span>EUR</span> </span></span>`, label, len(amount), amount)
}

// A vehicle's page doesn't repeat its lists, which each have a page of their
// own: a tile counts each one's rows and opens it. An archived one needs
// nothing, so it has no Low stock and no Shopping list.
func TestVehicleLinksToItsLists(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	page, id := vehiclePath(k390), itoa(k390)
	// Each tile's figure and state, in the order of the tiles, and its
	// address, whose page lists as many.
	row := map[string]string{"Services": `<li class="service`, "Kits": `class="kit-row`, "Items": `class="item-row`, "Low stock": `class="item-row`, "Shopping list": `/delete"`, "Activity": "<tr>"}
	check := func(what string, figures ...string) {
		t.Helper()
		tiles := [][2]string{{"Services", "/services?v=" + id}, {"Kits", "/services?v=" + id + "#kits"}, {"Items", "/stock?v=" + id},
			{"Low stock", "/stock?low=1&v=" + id}, {"Shopping list", "/shopping?v=" + id}, {"Activity", "/activity?v=" + id}}
		if len(figures) == 4 { // archived: it needs nothing
			tiles = slices.Delete(tiles, 3, 5)
		}
		var want []string
		for i, tile := range tiles {
			want = append(want, tile[0]+" "+figures[i]+" "+tile[1])
			path, _, _ := strings.Cut(tile[1], "#") // a browser doesn't send it
			listed := strings.Count(a.get(path).Body.String(), row[tile[0]])
			if tile[0] == "Activity" && listed > 0 {
				listed-- // the table's heading
			}
			if n, _, _ := strings.Cut(figures[i], " "); strconv.Itoa(listed) != n {
				t.Errorf("%s: %s says %s, its page lists %d", what, tile[0], n, listed)
			}
		}
		if got := tilesOf(t, a.get(page)); !slices.Equal(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", what, got, want)
		}
	}
	check("new", "0", "0", "4", "0", "0", "4")
	expectNot(t, a.get(page), "Silkolene", "Service history", "Copy as text")
	// Without a kit there is no next service, and the way to one is here.
	expect(t, a.get(page), http.StatusOK, `<a href="/kits/new?vehicle=`+id+`">Add a kit with an interval</a>`)

	kit := func(name, distance string) string {
		t.Helper()
		rec := a.post("/kits", url.Values{"vehicle_id": {id}, "name": {name}, "interval_distance": {distance}})
		expect(t, rec, http.StatusSeeOther)
		return rec.Header().Get("Location")
	}
	late := kit("Valve Check", "9000")
	kit("Chain Kit", "20000")
	kit("Oil Service", "30000")
	expect(t, a.post("/services", url.Values{"vehicle_id": {id}, "title": {"Wash"}, "performed_on": {"2026-10-29"}, "odometer": {"10000"}}), http.StatusSeeOther)
	expect(t, a.post(page+"/odometer", url.Values{"odometer": {"19500"}}), http.StatusSeeOther)
	expect(t, a.post("/shopping", url.Values{"item": {"Shop rags"}}), http.StatusSeeOther)
	expect(t, a.post("/items", url.Values{"name": {"Chain Lube"}, "unit": {"piece"}, "quantity": {"1"}, "min_quantity": {"2"}, "vehicle": {id}}), http.StatusSeeOther)
	check("in use", "1", "3 danger (1 overdue danger, 1 due soon warn)", "5", "1 warn", "1", "5")

	expect(t, a.get("/stock?v="+id), http.StatusOK, "· 5 items</span>")
	expect(t, a.get("/services?v="+id), http.StatusOK, `<span class="meta">1 service</span>`, `id="kits"`, `<span class="meta">3 kits</span>`)

	// Worked on, its stock and activity come with what is General: two more, one low.
	for name, atLeast := range map[string]string{"Brake Cleaner": "3", "Copper Grease": ""} {
		expect(t, a.post("/items", url.Values{"name": {name}, "unit": {"piece"}, "quantity": {"1"}, "min_quantity": {atLeast}}), http.StatusSeeOther)
	}
	got := tilesOf(t, a.getWorking(page, id))
	if want := []string{"Items 7 /stock?v=" + id, "Low stock 2 warn /stock?low=1&v=" + id, "Shopping list 1 /shopping?v=" + id, "Activity 7 /activity?v=" + id}; !slices.Equal(got[2:], want) {
		t.Errorf("worked on: %q, want %q", got[2:], want)
	}
	expect(t, a.getWorking("/stock?general=1&v="+id, id), http.StatusOK, "· 7 items</span>")

	valves := mustID(t, late)
	k, err := a.store.GetKit(t.Context(), valves)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.store.ArchiveKit(t.Context(), valves, k.Version); err != nil {
		t.Fatal(err)
	}
	check("a kit archived", "1", "2 warn (1 due soon warn)", "5", "1 warn", "1", "5")
	expect(t, a.postV(page+"/archive", nil), http.StatusSeeOther)
	check("archived", "1", "2", "5", "5")
	expect(t, a.postV(page+"/restore", nil), http.StatusSeeOther)
	check("restored", "1", "2 warn (1 due soon warn)", "5", "1 warn", "1", "5")
}

// A vehicle's page draws its odometer over time, from the first service: a
// dot a day, whose card opens the service, or lists them when the day had
// several.
func TestVehicleHistoryGraph(t *testing.T) {
	a := newAppAt(t, func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) })
	rec := a.post("/garage", url.Values{"name": {"Siskin"}, "kind": {"motorcycle"}, "color": {"#3a6d8f"}, "odometer": {"21000"},
		"purchased_on": {"2024-12-23"}, "odometer_at_purchase": {"9000"}, "first_registered_on": {"2022-03-01"}})
	expect(t, rec, http.StatusSeeOther)
	bike := rec.Header().Get("Location")
	expectNot(t, a.get(bike), "History</h2>", "graph-plot")
	log := func(title, on, odo string) string {
		t.Helper()
		rec := a.post("/services", url.Values{"vehicle_id": {itoa(mustID(t, bike))}, "title": {title}, "performed_on": {on}, "odometer": {odo}})
		expect(t, rec, http.StatusSeeOther)
		return rec.Header().Get("Location")
	}
	book, oil, wash := log("Book stamp", "2023-05-02", "4000"), log("Oil", "2025-06-01", "12000"), log("Coolant", "2025-06-01", "12000")
	page := a.get(bike)
	expect(t, page, http.StatusOK, "<span class=\"meta\">about 6\u202f000 km a year</span>", `class="graph-mark service service-dot book" href="`+book+`"`,
		`<a class="graph-open" href="`+oil+`">Oil <svg`, `<a class="graph-open" href="`+wash+`">Coolant <svg`)
	const want = "Book stamp 2 May 2023 4 000 km By a previous owner Open service Bought 23 Dec 2024 9 000 km 2 services 1 Jun 2025 12 000 km Oil Coolant " +
		"Now 23 Dec 2026 21 000 km Now 21 000 km 12 000 km and 2 years since you bought it"
	if got := vehicleGraph(page); got != want {
		t.Errorf("graph:\n got %s\nwant %s", got, want)
	}

	// Deleted and back with Undo, its dot goes and comes.
	gone := a.postV(book+"/delete", nil)
	expect(t, gone, http.StatusSeeOther)
	if got := vehicleGraph(a.get(bike)); strings.Contains(got, "Book stamp") || !strings.HasPrefix(got, "Bought 23 Dec 2024") {
		t.Errorf("without the book's service: %s", got)
	}
	expect(t, a.post("/trash/"+itoa(flashOf(t, gone).Undo)+"/restore", nil), http.StatusSeeOther)
	if got := vehicleGraph(a.get(bike)); got != want {
		t.Errorf("after Undo: %s", got)
	}
}

// vehicleGraph is a vehicle's History graph in words, each mark's name once.
func vehicleGraph(rec *httptest.ResponseRecorder) string {
	marks := part(rec, `<div class="graph-plot"`, "</section>")
	return wordsOf(regexp.MustCompile(`<b class="beside[^<]*</b><span class="beside[^<]*</span>`).ReplaceAllString(marks, ""))
}

// A deleted kit or service leads back to the vehicle's list it was on.
func TestDeletedLeadsToItsList(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	for path, form := range map[string]url.Values{
		"/kits":     {"name": {"Chain"}},
		"/services": {"title": {"Wash"}, "performed_on": {"2026-10-20"}, "odometer": {"10000"}},
	} {
		form.Set("vehicle_id", itoa(k390))
		made := a.post(path, form)
		expect(t, made, http.StatusSeeOther)
		gone := a.postV(made.Header().Get("Location")+"/delete", nil)
		expectRedirect(t, gone, "/services?v="+itoa(k390))
		expect(t, a.post("/trash/"+itoa(flashOf(t, gone).Undo)+"/restore", nil), http.StatusSeeOther)
	}
}

// heroWords is what the vehicle page's top card says (but the box the
// reading is changed in, put away until then), a mark's label in
// brackets.
func heroWords(rec *httptest.ResponseRecorder) string {
	card := part(rec, `<section class="card vehicle-top"`, "</section>")
	if before, form, ok := strings.Cut(card, `<form class="dial-form"`); ok {
		_, after, _ := strings.Cut(form, "</form>")
		card = before + after
	}
	return wordsOf(card)
}

// heroSays checks what the top card says.
func heroSays(t *testing.T, rec *httptest.ResponseRecorder, want ...string) {
	t.Helper()
	says := heroWords(rec)
	for _, w := range want {
		if w = wordsOf(w); !strings.Contains(says, w) {
			t.Errorf("top card lacks %q: %s", w, says)
		}
	}
}

// The top card says the reading, what is next and the warranty, the notes
// and what is looked up, from no kits to one overdue, archived and restored
// (warranty_test.go has the warranty's states); and the reading is changed in
// the dial, which keeps what was typed when it is refused.
func TestVehicleTopCard(t *testing.T) {
	a := warrantyApp(t) // 23 Nov 2026
	rec := a.post("/garage", url.Values{"name": {"Falcon"}, "kind": {"motorcycle"}, "make": {"KTM"}, "model": {"390 Adventure"}, "color": {"#2563eb"},
		"odometer": {"5000"}, "purchased_on": {"2026-06-01"}, "odometer_at_purchase": {"0"}, "vin": {"VBKTEST0000012345"}, "plate": {"XX 12 ABC"},
		"notes": {"Rear axle: 98 Nm"}})
	expect(t, rec, http.StatusSeeOther)
	path := rec.Header().Get("Location")
	id := itoa(mustID(t, path))

	// No kits and no warranty: a grey dial, no percentage, no warranty line.
	page := a.get(path)
	heroSays(t, page, "Odometer 5 000 km No service planned Add a kit with an interval Rear axle: 98 Nm VIN VBKTEST0000012345 Plate XX 12 ABC Purchased 1 Jun 2026 · new")
	// The reading is changed in the dial, its box put away until then.
	expect(t, page, http.StatusOK, `<button class="dial-open" type="button" aria-description="Change the reading"><span`,
		`action="`+path+`/odometer" autocomplete="off" hidden>`, `name="odometer" value="5000"`)
	expectNot(t, page, "dial-used", "ring-fill", "<dt>Make</dt>", "<dt>Distance unit</dt>", "Odometer</h2>")
	// A kit without an interval plans nothing either.
	expect(t, a.post("/kits", url.Values{"vehicle_id": {id}, "name": {"Winter storage"}}), http.StatusSeeOther)
	heroSays(t, a.get(path), "No service planned")

	// The most urgent kit, linked, with its share in the dial.
	expect(t, a.post("/kits", url.Values{"vehicle_id": {id}, "name": {"Air Filter"}, "interval_distance": {"20000"}}), http.StatusSeeOther)
	rec = a.post("/kits", url.Values{"vehicle_id": {id}, "name": {"Oil Service"}, "interval_distance": {"10000"}})
	expect(t, rec, http.StatusSeeOther)
	oil := rec.Header().Get("Location")
	page = a.get(path)
	heroSays(t, page, "Odometer 5 000 km [50% of the interval used] 50% Oil Service Due in 5 000 km Rear axle")
	expect(t, page, http.StatusOK, `<strong><a href="`+oil+`">Oil Service</a></strong><span class="hero-state ok">`,
		`role="img" aria-label="50% of the interval used">50%</b>`, `stroke-dasharray="37.5 200"`)

	// Saved, the reading moves the dial; a refused one changes nothing, and
	// the page comes back with its box as typed.
	expect(t, a.post(path+"/odometer", url.Values{"odometer": {"9.8k"}}), http.StatusSeeOther)
	page = a.get(path)
	heroSays(t, page, "Odometer 9 800 km [98% of the interval used] 98% Oil Service Due in 200 km")
	expect(t, page, http.StatusOK, `class="ring-fill soon"`, `<b class="dial-used soon"`, `class="hero-state soon"`)
	for _, typed := range []string{"lots", ""} {
		page = a.post(path+"/odometer", url.Values{"odometer": {typed}})
		expect(t, page, http.StatusUnprocessableEntity, `class="flash flash-error"`, "Enter the odometer reading in km",
			`aria-description="Change the reading" hidden>`, `action="`+path+`/odometer" autocomplete="off">`,
			`name="odometer" value="`+typed+`"`, `data-last="9800"`, `aria-invalid="true"`)
		heroSays(t, page, "Odometer 9 800 km")
	}
	heroSays(t, a.get(path), "Odometer 9 800 km")
	expect(t, a.post(path+"/odometer", url.Values{"odometer": {"10310"}}), http.StatusSeeOther)
	page = a.get(path)
	heroSays(t, page, "Odometer 10 310 km [Overdue] Oil Service Overdue by 310 km")
	expect(t, page, http.StatusOK, `class="ring-over"`, `role="img" aria-label="Overdue"`, `class="hero-state overdue"`)

	// Archived: nothing is due, so the dial is grey; restored, it is back.
	expect(t, a.postV(path+"/archive", nil), http.StatusSeeOther)
	page = a.get(path)
	heroSays(t, page, "Odometer 10 310 km Rear axle: 98 Nm VIN")
	expectNot(t, page, "dial-used", "No service planned", `class="ring-over"`, "hero-facts")
	expect(t, a.postV(path+"/restore", nil), http.StatusSeeOther)
	heroSays(t, a.get(path), "Oil Service Overdue by 310 km")
}

// Notes that take more lines than the dial is tall are set in two columns,
// counting a long line as the lines it wraps to.
func TestLongNotes(t *testing.T) {
	for _, tt := range []struct {
		notes string
		want  bool
	}{
		{"", false},
		{"Rear axle: 98 Nm", false},
		{strings.Repeat("Rear axle: 98 Nm\n", 8), false},
		{strings.Repeat("Rear axle: 98 Nm\n", 9), true},
		{strings.Repeat("Rear axle: 98 Nm\r\n", 8), false},
		{strings.Repeat(strings.Repeat("ș", 70)+"\r\n", 8), false}, // the line's end isn't a letter
		{strings.Repeat("ș", 560), false},
		{strings.Repeat("ș", 561), true},
	} {
		if got := (vehiclePage{Vehicle: stock.Vehicle{Notes: tt.notes}}).LongNotes(); got != tt.want {
			t.Errorf("LongNotes of %d bytes = %v, want %v", len(tt.notes), got, tt.want)
		}
	}
}
