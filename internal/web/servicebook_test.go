package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Services from before the purchase (the service book), over HTTP: Log
// service switches by its date (no parts or labour, Break-in offered for a
// kit on a vehicle bought past it), the services save and edit, refuse
// labour, go to the trash and come back with Undo, and list under a
// "Previous owners" line on the vehicle's page, the kit's and the services
// page for that vehicle, while the services page for every vehicle leaves
// them out.
func TestServiceBookOverHTTP(t *testing.T) {
	a := warrantyApp(t) // 23 Nov 2026
	rec := a.post("/vehicles", url.Values{"name": {"LittleJoy"}, "kind": {"motorcycle"}, "color": {"#e8a33d"}, "odometer": {"2600"},
		"purchased_on": {"2024-07-04"}, "odometer_at_purchase": {"2148"}, "first_registered_on": {"2021-11-11"}})
	expect(t, rec, http.StatusSeeOther)
	vPath := rec.Header().Get("Location")
	id := itoa(mustID(t, vPath))
	rec = a.post("/kits", url.Values{"vehicle_id": {id}, "name": {"Oil Service"}, "interval_distance": {"10000"}, "interval_months": {"12"},
		"intermediate": {"1"}, "break_in_at": {"1000"}})
	expect(t, rec, http.StatusSeeOther)
	kitPath := rec.Header().Get("Location")
	kitID := itoa(mustID(t, kitPath))
	svc := func(tier, on, odo string) url.Values {
		return url.Values{"vehicle_id": {id}, "kit_id": {kitID}, "kit_tier": {tier}, "title": {"Oil Service"}, "performed_on": {on}, "odometer": {odo}}
	}

	// Today: the user's own service. Break-in is there for the book only,
	// hidden; parts and labour show.
	form := a.get("/services/new?kit=" + kitID)
	expect(t, form, http.StatusOK, `data-bought="2024-07-04"`, `<div class="form-grid" data-kit-tiers>`,
		`<label title="Break-in" data-book-tier hidden>`, `<span data-book-line hidden>`)
	expectNot(t, form, `data-own-only hidden`)
	// Dated before the purchase: the book. Parts and labour hide, Work
	// performed takes Labour cost's room, Break-in shows.
	form = a.get("/services/new?kit=" + kitID + "&performed_on=2022-03-02")
	expect(t, form, http.StatusOK, `<div class="form-grid" data-kit-tiers>`, `<label title="Break-in" data-book-tier>`,
		`<span data-own-line hidden>`, `data-own-only hidden>`, `<div class="field span-2">`)

	// A kit without Intermediate: only Full outside the book, so no choice.
	rec = a.post("/kits", url.Values{"vehicle_id": {id}, "name": {"Valve Check"}, "interval_distance": {"15000"}, "break_in_at": {"1000"}})
	expect(t, rec, http.StatusSeeOther)
	valve := itoa(mustID(t, rec.Header().Get("Location")))
	expect(t, a.get("/services/new?kit="+valve), http.StatusOK, `<div class="form-grid" data-kit-tiers hidden>`)
	expect(t, a.get("/services/new?kit="+valve+"&performed_on=2022-03-02"), http.StatusOK, `<div class="form-grid" data-kit-tiers>`)

	// Labour is refused there (the form doesn't send it).
	withLabour := svc("full", "2022-11-08", "1650")
	withLabour.Set("labor_cost", "80")
	expect(t, a.post("/services", withLabour), http.StatusUnprocessableEntity, "A service from before you bought it has no labour cost")
	// The book: a break-in at 980, a Full each November; and an own service.
	expect(t, a.post("/services", svc("break_in", "2022-03-02", "980")), http.StatusSeeOther)
	expect(t, a.post("/services", svc("full", "2022-11-08", "1650")), http.StatusSeeOther)
	rec = a.post("/services", svc("full", "2023-11-06", "2010"))
	expect(t, rec, http.StatusSeeOther)
	last := rec.Header().Get("Location")
	expect(t, a.post("/services", url.Values{"vehicle_id": {id}, "title": {"Chain clean"}, "performed_on": {"2024-08-01"}, "odometer": {"2600"},
		"labor_cost": {"20"}}), http.StatusSeeOther)
	// The odometer stays: 2 600.
	expect(t, a.get(vPath), http.StatusOK, "2 600 km")

	// Below the line, newest first, on the vehicle's page, the kit's and the
	// services page for the vehicle; not on the one for every vehicle.
	rule := `<li class="owners-rule"><span class="owners-pill">Previous owners</span></li>`
	for _, page := range []string{vPath, kitPath, "/services?v=" + id} {
		body := a.get(page).Body.String()
		own, line, book := strings.Index(body, "Chain clean"), strings.Index(body, rule), strings.Index(body, "2 Mar 2022")
		if page == kitPath {
			own = line - 1 // the kit has no own service
		}
		if own < 0 || own >= line || line >= book || strings.Count(body, rule) != 1 {
			t.Errorf("%s: own service at %d, the line at %d (%d of them), the book at %d; want them in that order, one line",
				page, own, line, strings.Count(body, rule), book)
		}
	}
	all := a.get("/services")
	expect(t, all, http.StatusOK, "Chain clean")
	expectNot(t, all, "Previous owners", "2 Mar 2022")

	// Edited, deleted and back with Undo.
	expect(t, a.postV(last, svc("full", "2023-11-06", "2020")), http.StatusSeeOther)
	expect(t, a.get(last), http.StatusOK, "2 020 km")
	f := flashOf(t, a.postV(last+"/delete", nil))
	if f.Undo == 0 {
		t.Fatalf("deleting a book service: flash %+v, want an Undo", f)
	}
	expect(t, a.get(last), http.StatusNotFound)
	expect(t, a.post("/trash/"+itoa(f.Undo)+"/restore", nil), http.StatusSeeOther)
	expect(t, a.get(last), http.StatusOK, "2 020 km")
}

// The book is judged for the warranty like the user's own services (the
// matrix's H10 and H11): a Full in it 1 600 km past the interval loses the
// warranty, and logging the Full missing in between gives it back.
func TestServiceBookWarranty(t *testing.T) {
	a := warrantyApp(t) // 23 Nov 2026
	rec := a.post("/vehicles", url.Values{"name": {"Duke"}, "kind": {"motorcycle"}, "color": {"#d65151"}, "odometer": {"30500"},
		"purchased_on": {"2025-06-01"}, "odometer_at_purchase": {"25000"}, "first_registered_on": {"2023-01-15"},
		"has_warranty": {"1"}, "warranty_ends_on": {"2027-01-14"}})
	expect(t, rec, http.StatusSeeOther)
	vPath := rec.Header().Get("Location")
	id := itoa(mustID(t, vPath))
	rec = a.post("/kits", url.Values{"vehicle_id": {id}, "name": {"Oil Service"}, "interval_distance": {"10000"}, "interval_months": {"12"},
		"warranty_required": {"1"}})
	expect(t, rec, http.StatusSeeOther)
	kitID := itoa(mustID(t, rec.Header().Get("Location")))
	full := func(on, odo string) url.Values {
		return url.Values{"vehicle_id": {id}, "kit_id": {kitID}, "title": {"Oil Service"}, "performed_on": {on}, "odometer": {odo}}
	}
	// The book, then the user's own services, on time.
	for _, s := range [][2]string{{"2023-08-01", "9200"}, {"2024-05-20", "20800"}, {"2025-06-10", "25100"}, {"2026-06-05", "30000"}} {
		expect(t, a.post("/services", full(s[0], s[1])), http.StatusSeeOther)
	}
	expect(t, a.get(vPath), http.StatusOK, "Warranty lost", "Was due by", "19 200 km")
	expect(t, a.post("/services", full("2024-03-01", "18400")), http.StatusSeeOther)
	page := a.get(vPath)
	expect(t, page, http.StatusOK, "Under warranty")
	expectNot(t, page, "Warranty lost")
}
