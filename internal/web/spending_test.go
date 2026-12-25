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

// What a vehicle cost, on its page: from the first thing paid for, through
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

	// Nothing of its own, no card: neither shared things nor what a
	// previous owner paid.
	item("Rags", "4", "2026-01-05")
	log("2023-05-02", "4000", "95")
	expectNot(t, a.get(bike), "Spending</h2>", `class="split"`)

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
