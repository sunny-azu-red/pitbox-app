package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// spendingCard is a page's Spending table in words.
func spendingCard(rec *httptest.ResponseRecorder) string {
	return wordsOf(part(rec, `<table class="table spending">`, "</section>"))
}

// What a vehicle cost, on its page: before anything was paid for, through
// a delete, its Undo and a new tag.
func TestVehicleSpending(t *testing.T) {
	a := newAppAt(t, func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) })
	rec := a.post("/garage", url.Values{"name": {"Siskin"}, "kind": {"motorcycle"}, "color": {"#3a6d8f"}, "odometer": {"21000"},
		"purchased_on": {"2024-12-23"}, "odometer_at_purchase": {"9000"}, "first_registered_on": {"2022-03-01"}})
	expect(t, rec, http.StatusSeeOther)
	bike := rec.Header().Get("Location")
	id := itoa(mustID(t, bike))
	item := func(name, price, on string, tags ...string) string {
		t.Helper()
		rec := a.post("/items", url.Values{"name": {name}, "unit": {"piece"}, "quantity": {"2"}, "total_price": {price}, "bought_on": {on}, "vehicle": tags})
		expect(t, rec, http.StatusSeeOther)
		return itemPath(itemID(t, a.store, name))
	}
	log := func(on, odo, labour string) string {
		t.Helper()
		rec := a.post("/services", url.Values{"vehicle_id": {id}, "title": {"Oil"}, "performed_on": {on}, "odometer": {odo}, "labor_cost": {labour}})
		expect(t, rec, http.StatusSeeOther)
		return rec.Header().Get("Location")
	}
	card := func(want string) {
		t.Helper()
		if got := spendingCard(a.get(bike)); got != want {
			t.Errorf("spending:\n got %s\nwant %s", got, want)
		}
	}

	// Nothing of its own: neither shared things nor what a previous owner
	// paid. The card says so, as the dashboard's Spent opens it.
	nothing := func(want string) {
		t.Helper()
		rec := a.get(bike)
		expectNot(t, rec, `<table class="table spending">`)
		if got := wordsOf(part(rec, `<section class="card" id="spending"`, "</section>")); !strings.HasSuffix(got, want) {
			t.Errorf("nothing spent: %s, want it to end in %s", got, want)
		}
	}
	const yet = "Spending EUR Nothing spent yet What you buy for it alone and the labour of its services show up here, by year."
	item("Rags", "4", "2026-01-05")
	nothing(yet)
	log("2023-05-02", "4000", "95")
	nothing(yet + " Previous owners, not counted 95.00")
	if page := a.get(bike).Body.String(); strings.Count(page, `class="split"`) != 1 {
		t.Error("Spending doesn't stand beside History")
	}
	expect(t, a.postV(bike+"/archive", nil), http.StatusSeeOther)
	nothing("Spending EUR Nothing spent Previous owners, not counted 95.00")
	expect(t, a.postV(bike+"/restore", nil), http.StatusSeeOther)

	item("Chain", "1200.50", "2025-02-01", id)
	filter := item("Oil Filter", "9.13", "2026-02-01", id)
	oil := log("2026-06-01", "12000", "60")
	expect(t, a.get(bike), http.StatusOK, `class="split"`, `Spending</h2><span class="meta">EUR</span>`)
	const all = "Year Items Labour Total 2026 9.13 60.00 69.13 2025 1 200.50 — 1 200.50 Total 1 209.63 60.00 1 269.63 Previous owners, not counted 95.00"
	card(all)

	// Its service deleted, the labour goes, and Undo brings it back.
	gone := a.postV(oil+"/delete", nil)
	expect(t, gone, http.StatusSeeOther)
	card("Year Items Labour Total 2026 9.13 — 9.13 2025 1 200.50 — 1 200.50 Total 1 209.63 — 1 209.63 Previous owners, not counted 95.00")
	expect(t, a.post("/trash/"+itoa(flashOf(t, gone).Undo)+"/restore", nil), http.StatusSeeOther)
	card(all)

	// The filter fits every vehicle after all: it is no longer this one's cost.
	expect(t, a.postV(filter, url.Values{"name": {"Oil Filter"}, "unit": {"piece"}, "quantity": {"2"}, "quantity_was": {"2"}}), http.StatusSeeOther)
	card("Year Items Labour Total 2026 — 60.00 60.00 2025 1 200.50 — 1 200.50 Total 1 200.50 60.00 1 260.50 Previous owners, not counted 95.00")

	// Archived, its page still says what it cost.
	expect(t, a.postV(bike+"/archive", nil), http.StatusSeeOther)
	if got := spendingCard(a.get(bike)); !strings.HasPrefix(got, "Year Items Labour Total 2026 — 60.00") {
		t.Errorf("archived: %s", got)
	}
}

// The Garage adds up every vehicle, archived ones too, and what is shared,
// in all years or in the one picked.
func TestGarageSpending(t *testing.T) {
	a := newApp(t) // the app's day is 29 Oct 2026
	nothing := func() {
		t.Helper()
		for _, path := range []string{"/garage", "/garage?year=2026"} { // the dashboard's Spent opens the second
			rec := a.get(path)
			expect(t, rec, http.StatusOK, `id="spending"`, "Nothing spent yet")
			expectNot(t, rec, `name="year"`, `<table class="table spending">`)
		}
		expectNot(t, a.get("/garage?archived=1"), "Spending")
	}
	nothing()
	k390, k1290 := a.seed()
	nothing()
	buy := func(item, on, price string) {
		t.Helper()
		expect(t, a.post(itemPath(itemID(t, a.store, item))+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "total_price": {price}, "occurred_on": {on}}), http.StatusSeeOther)
	}
	buy("Rear Brake Pads", "2026-05-01", "30")
	buy("Rear Brake Pads", "2025-05-01", "28.50")
	buy("Oil Filter O-Ring", "2025-05-01", "3")
	expect(t, a.post("/services", url.Values{"vehicle_id": {itoa(k1290)}, "title": {"Valves"}, "performed_on": {"2025-06-01"}, "odometer": {"10000"}, "labor_cost": {"210"}}), http.StatusSeeOther)
	expect(t, a.postV(vehiclePath(k1290), url.Values{"name": {"KTM 1290"}, "kind": {"motorcycle"}, "color": {"#2563eb"}}), http.StatusSeeOther)
	expect(t, a.postV(vehiclePath(k1290)+"/archive", nil), http.StatusSeeOther)

	colour := func(id int64) string {
		t.Helper()
		v, err := a.store.GetVehicle(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		return v.Color
	}
	for path, want := range map[string]string{
		"/garage":            "Vehicle Items Labour Total KTM 390 58.50 — 58.50 KTM 1290 , archived — 210.00 210.00 Shared & General 3.00 — 3.00 Total 61.50 210.00 271.50",
		"/garage?year=2026":  "Vehicle Items Labour Total KTM 390 30.00 — 30.00 Total 30.00 — 30.00",
		"/garage?year=2025":  "Vehicle Items Labour Total KTM 390 28.50 — 28.50 KTM 1290 , archived — 210.00 210.00 Shared & General 3.00 — 3.00 Total 31.50 210.00 241.50",
		"/garage?year=never": "Vehicle Items Labour Total KTM 390 58.50 — 58.50 KTM 1290 , archived — 210.00 210.00 Shared & General 3.00 — 3.00 Total 61.50 210.00 271.50",
		"/garage?year=2024":  "",
		"/garage?archived=1": "",
	} {
		rec := a.get(path)
		if got := spendingCard(rec); got != want {
			t.Errorf("%s:\n got %s\nwant %s", path, got, want)
		}
	}
	expect(t, a.get("/garage?year=2025"), http.StatusOK, `<option value="2026">2026</option>`, `<option value="2025" selected>2025</option>`, `<a href="`+vehiclePath(k390)+`">KTM 390</a>`)
	// Each has its colour, also archived, and what is shared none; over them,
	// how much of the total each took. Alone it is all of it: no strip.
	page := a.get("/garage?year=2025")
	expect(t, page, http.StatusOK, `<span class="spender" style="--chip:`+colour(k390)+`"><span class="dot">`, `<span class="spender" style="--chip:`+colour(k1290)+`"><span class="dot">`,
		`<span class="spender"><span class="dot"></span><span>Shared &amp; General</span>`,
		`<div class="spending-strip" aria-hidden="true"><i style="--chip:`+colour(k390)+`;flex-grow:11.8"></i><i style="--chip:`+colour(k1290)+`;flex-grow:86.96"></i><i style="flex-grow:1.24"></i></div>`)
	expect(t, a.get("/garage?year=2026"), http.StatusOK, `class="spender"`)
	expectNot(t, a.get("/garage?year=2026"), "spending-strip")
	expectNot(t, a.get(vehiclePath(k390)), "spending-strip", `class="spender"`)
	// A year without any still says so, with its place in the picker.
	expect(t, a.get("/garage?year=2024"), http.StatusOK, "Nothing spent in 2024", `<option value="2024" selected>2024</option>`)
	expectNot(t, a.get("/garage?archived=1"), "Spending")
}
