package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// Services from before the purchase (the service book), over HTTP: Log
// service switches by its date (its line, Break-in offered for a kit on a
// vehicle bought past it), the services save and edit, take parts bought on
// the invoice's day and labour, go to the trash and come back with Undo
// (their parts and labour too), and list in a
// Previous owners card under Service history on the vehicle's page, the
// kit's and the services page for that vehicle, each card with its own
// labour, while the services page for every vehicle leaves them out.
func TestServiceBookOverHTTP(t *testing.T) {
	a := warrantyApp(t) // 23 Nov 2026
	rec := a.post("/vehicles", url.Values{"name": {"LittleJoy"}, "kind": {"motorcycle"}, "color": {"#e8a33d"}, "odometer": {"2600"},
		"purchased_on": {"2024-07-04"}, "odometer_at_purchase": {"2148"}, "first_registered_on": {"2021-11-11"}})
	expect(t, rec, http.StatusSeeOther)
	vPath := rec.Header().Get("Location")
	id := itoa(mustID(t, vPath))
	rec = a.post("/kits", url.Values{"vehicle_id": {id}, "name": {"Oil Service"}, "interval_distance": {"10000"}, "interval_months": {"12"},
		"between": {"halfway"}, "break_in_at": {"1000"}})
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
		`<label title="Break-in" data-book-tier hidden>`, `<span data-book-line hidden>`, `name="labor_cost"`, "Parts used",
		`<span data-own-line>Who did the work, such as the dealer. Leave it empty for work you did yourself.</span><span data-book-line hidden>Who did the work, such as the dealer. Leave it empty if you don&#39;t know.</span>`)
	// Dated before the purchase: the book. Its line says so and to buy the
	// parts first; Break-in shows; parts and labour as on the user's own.
	form = a.get("/services/new?kit=" + kitID + "&performed_on=2022-03-02")
	expect(t, form, http.StatusOK, `<div class="form-grid" data-kit-tiers>`, `<label title="Break-in" data-book-tier>`,
		`<span data-own-line hidden>`, "Its parts are taken from stock too, so add them as Bought on the invoice's day first.",
		`name="labor_cost"`, "Parts used",
		// An empty Workshop isn't your own work there: unknown.
		`<span data-own-line hidden>Who did the work, such as the dealer. Leave it empty for work you did yourself.</span><span data-book-line>Who did the work, such as the dealer. Leave it empty if you don&#39;t know.</span>`)
	expectNot(t, form, "data-own-only")
	// The same fields as the user's own, none widened for a hidden one:
	// Workshop and Work performed half a row each, Labour cost wide.
	if got := strings.Count(form.Body.String(), `<div class="field span-2"`); got != 3 {
		t.Errorf("wide fields = %d, want 3 (Workshop, Work performed, Labour cost; Schedule is a fieldset)", got)
	}

	// A kit without Halfway: only Full outside the book, so no choice.
	rec = a.post("/kits", url.Values{"vehicle_id": {id}, "name": {"Valve Check"}, "interval_distance": {"15000"}, "break_in_at": {"1000"}})
	expect(t, rec, http.StatusSeeOther)
	valve := itoa(mustID(t, rec.Header().Get("Location")))
	expect(t, a.get("/services/new?kit="+valve), http.StatusOK, `<div class="form-grid" data-kit-tiers hidden>`)
	expect(t, a.get("/services/new?kit="+valve+"&performed_on=2022-03-02"), http.StatusOK, `<div class="form-grid" data-kit-tiers>`)

	// The invoice's oil filter, bought on its day (none on the shelf), then
	// the service with it and its labour.
	rec = a.post("/items", url.Values{"name": {"Oil filter"}, "unit": {"piece"}, "quantity": {"0"}})
	expect(t, rec, http.StatusSeeOther)
	filter := rec.Header().Get("Location")
	expect(t, a.post(filter+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "total_price": {"12.50"},
		"supplier": {"KTM dealer"}, "occurred_on": {"2022-11-08"}}), http.StatusSeeOther)
	inStock := func(want float64, when string) {
		t.Helper()
		if it, err := a.store.GetItem(context.Background(), mustID(t, filter)); err != nil || it.Quantity != want {
			t.Errorf("the filter %s: %v in stock, %v; want %v", when, it.Quantity, err, want)
		}
	}
	inStock(1, "bought")
	// The book: a break-in at 980, the invoiced Full and one the next
	// November; and an own service.
	expect(t, a.post("/services", svc("break_in", "2022-03-02", "980")), http.StatusSeeOther)
	invoice := svc("full", "2022-11-08", "1650")
	invoice.Set("labor_cost", "80")
	invoice.Set("part_item", itoa(mustID(t, filter)))
	invoice.Set("part_qty", "1")
	rec = a.post("/services", invoice)
	expect(t, rec, http.StatusSeeOther)
	invoiced := rec.Header().Get("Location")
	expect(t, a.get(invoiced), http.StatusOK, "Oil filter", "80.00 EUR")
	inStock(0, "used by the service")
	rec = a.post("/services", svc("full", "2023-11-06", "2010"))
	expect(t, rec, http.StatusSeeOther)
	last := rec.Header().Get("Location")
	expect(t, a.post("/services", url.Values{"vehicle_id": {id}, "title": {"Chain clean"}, "performed_on": {"2024-08-01"}, "odometer": {"2600"},
		"labor_cost": {"20"}}), http.StatusSeeOther)
	// The odometer stays: 2 600.
	expect(t, a.get(vPath), http.StatusOK, "2 600 km")

	// In their own card under Service history, newest first, on the
	// vehicle's page, the kit's and the services page for the vehicle; not
	// on the one for every vehicle. Service history's labour is the user's.
	book := `<h2><svg class="icon" aria-hidden="true"><use href="#i-book-open"></use></svg> Previous owners</h2>`
	for _, page := range []string{vPath, kitPath, "/services?v=" + id} {
		body := a.get(page).Body.String()
		history, own, card := strings.Index(body, "Service history</h2>"), strings.Index(body, "Chain clean"), strings.Index(body, book)
		// The dates show in the facts too: the card's, after its heading.
		newest, oldest := -1, -1
		if card >= 0 {
			newest, oldest = strings.Index(body[card:], "6 Nov 2023"), strings.Index(body[card:], "2 Mar 2022")
		}
		if page == kitPath {
			own = history + 1 // the kit has no own service
			if !strings.Contains(body, "No services logged with this kit since you bought the vehicle.") {
				t.Errorf("%s: its own card doesn't say it has none since the purchase", page)
			}
		}
		if history < 0 || own <= history || card <= own || newest < 0 || oldest <= newest || strings.Count(body, "Previous owners") != 1 {
			t.Errorf("%s: Service history at %d, own service at %d, the book's card at %d (%d of them), its services at %d and %d; want them in that order, one card",
				page, history, own, card, strings.Count(body, "Previous owners"), newest, oldest)
		}
		// Each card's labour total, its own: the user's 20, the book's 80.
		if page != kitPath {
			if mine, theirs := strings.Index(body, "Labour in total</span><strong>20.00 EUR"), strings.Index(body, "Labour in total</span><strong>80.00 EUR"); mine < 0 || mine > card || theirs < card {
				t.Errorf("%s: labour totals at %d and %d (the book's card at %d); want the user's 20.00 EUR before it, the book's 80.00 EUR in it", page, mine, theirs, card)
			}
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
	// The invoiced one too: its filter goes back in stock, and out again.
	f = flashOf(t, a.postV(invoiced+"/delete", nil))
	inStock(1, "after deleting its service")
	expect(t, a.post("/trash/"+itoa(f.Undo)+"/restore", nil), http.StatusSeeOther)
	expect(t, a.get(invoiced), http.StatusOK, "Oil filter", "80.00 EUR")
	inStock(0, "after Undo")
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

// The edit form of a break-in always shows Break-in, checked, even once the
// kit's Break-in at or the vehicle's purchase reading has moved past it
// since: hidden as a book-only choice, app.js would check Full instead and
// the save would turn it into one. The break-in stays the kit's break-in,
// judged by the numbers as they are now.
func TestBreakInEditKeepsItsKind(t *testing.T) {
	a := warrantyApp(t) // 23 Nov 2026
	rec := a.post("/vehicles", url.Values{"name": {"Duke"}, "kind": {"motorcycle"}, "color": {"#d65151"}, "odometer": {"3000"},
		"purchased_on": {"2026-01-10"}, "odometer_at_purchase": {"500"}, "first_registered_on": {"2025-12-01"},
		"has_warranty": {"1"}, "warranty_ends_on": {"2028-01-09"}})
	expect(t, rec, http.StatusSeeOther)
	vPath := rec.Header().Get("Location")
	id := itoa(mustID(t, vPath))
	kit := url.Values{"vehicle_id": {id}, "name": {"Oil Service"}, "interval_distance": {"10000"}, "interval_months": {"12"},
		"between": {"halfway"}, "break_in_at": {"1000"}, "warranty_required": {"1"}}
	rec = a.post("/kits", kit)
	expect(t, rec, http.StatusSeeOther)
	kitPath := rec.Header().Get("Location")
	rec = a.post("/services", url.Values{"vehicle_id": {id}, "kit_id": {itoa(mustID(t, kitPath))}, "kit_tier": {"break_in"},
		"title": {"Oil Service (Break-in)"}, "performed_on": {"2026-02-20"}, "odometer": {"1050"}})
	expect(t, rec, http.StatusSeeOther)
	svc := rec.Header().Get("Location")
	shown := `<label title="Break-in"><input type="radio" name="kit_tier" value="break_in" autocomplete="off" data-kit-tier="full" data-kit-title="Oil Service (Break-in)" checked>`

	// The purchase reading raised past Break-in at: still the break-in.
	edit := url.Values{"name": {"Duke"}, "kind": {"motorcycle"}, "color": {"#d65151"}, "purchased_on": {"2026-01-10"},
		"odometer_at_purchase": {"1020"}, "first_registered_on": {"2025-12-01"}, "has_warranty": {"1"}, "warranty_ends_on": {"2028-01-09"}}
	expect(t, a.postV(vPath, edit), http.StatusSeeOther)
	form := a.get(svc + "/edit")
	expect(t, form, http.StatusOK, shown)
	expectNot(t, form, "data-book-tier", "data-kit-tiers hidden")
	expect(t, a.get(vPath), http.StatusOK, "Under warranty")

	// Break-in at lowered past it: judged by it, as on a vehicle bought new
	// (the warranty asks for it by 900 km now).
	kit.Set("break_in_at", "800")
	expect(t, a.postV(kitPath, kit), http.StatusSeeOther)
	expect(t, a.get(svc+"/edit"), http.StatusOK, shown)
	expect(t, a.get(vPath), http.StatusOK, "Warranty lost", "800 km")

	// Break-in at cleared: no break-in to judge, and its edit still keeps it
	// and saves it unchanged.
	kit.Del("break_in_at")
	expect(t, a.postV(kitPath, kit), http.StatusSeeOther)
	form = a.get(svc + "/edit")
	expect(t, form, http.StatusOK, shown)
	expectNot(t, form, "data-book-tier")
	expect(t, a.get(vPath), http.StatusOK, "Under warranty")
	expect(t, a.postV(svc, url.Values{"vehicle_id": {id}, "kit_id": {itoa(mustID(t, kitPath))}, "kit_tier": {"break_in"},
		"title": {"Oil Service (Break-in)"}, "performed_on": {"2026-02-20"}, "odometer": {"1050"}, "notes": {"At the dealer"}}), http.StatusSeeOther)
	expect(t, a.get(svc+"/edit"), http.StatusOK, shown)
}

// A Full left the kit's first service inside the break-in window by a delete
// (the break-in's) counts as the break-in, as one saved before the window
// did (the matrix's B7): the warranty holds, it saves unchanged, and a
// change of its day or reading meets the window. Undo brings the break-in
// back.
func TestBreakInWindowLeftByDelete(t *testing.T) {
	a := warrantyApp(t) // 23 Nov 2026
	rec := a.post("/vehicles", url.Values{"name": {"Duke"}, "kind": {"motorcycle"}, "color": {"#d65151"}, "odometer": {"3000"},
		"purchased_on": {"2026-01-10"}, "odometer_at_purchase": {"500"}, "first_registered_on": {"2025-12-01"},
		"has_warranty": {"1"}, "warranty_ends_on": {"2028-01-09"}})
	expect(t, rec, http.StatusSeeOther)
	vPath := rec.Header().Get("Location")
	id := itoa(mustID(t, vPath))
	rec = a.post("/kits", url.Values{"vehicle_id": {id}, "name": {"Oil Service"}, "interval_distance": {"10000"}, "interval_months": {"12"},
		"between": {"halfway"}, "break_in_at": {"1000"}, "warranty_required": {"1"}})
	expect(t, rec, http.StatusSeeOther)
	kitID := itoa(mustID(t, rec.Header().Get("Location")))
	svc := func(tier, on, odo, notes string) url.Values {
		return url.Values{"vehicle_id": {id}, "kit_id": {kitID}, "kit_tier": {tier}, "title": {"Oil Service"},
			"performed_on": {on}, "odometer": {odo}, "notes": {notes}}
	}
	rec = a.post("/services", svc("break_in", "2026-02-20", "900", ""))
	expect(t, rec, http.StatusSeeOther)
	breakIn := rec.Header().Get("Location")
	rec = a.post("/services", svc("full", "2026-03-10", "1050", ""))
	expect(t, rec, http.StatusSeeOther)
	full := rec.Header().Get("Location")

	undo := flashOf(t, a.postV(breakIn+"/delete", nil)).Undo
	expect(t, a.get(vPath), http.StatusOK, "Under warranty")
	expect(t, a.postV(full, svc("full", "2026-03-10", "1050", "Dealer")), http.StatusSeeOther)
	expect(t, a.postV(full, svc("full", "2026-03-10", "1060", "Dealer")), http.StatusUnprocessableEntity,
		"This close to 1 000 km, the kit&#39;s first service is its break-in: log it as Break-in")
	expect(t, a.postV(full, svc("full", "2026-03-11", "1050", "Dealer")), http.StatusUnprocessableEntity, "This close to 1 000 km")
	expect(t, a.post("/trash/"+itoa(undo)+"/restore", nil), http.StatusSeeOther)
	expect(t, a.get(breakIn), http.StatusOK)
	expect(t, a.postV(full, svc("full", "2026-03-11", "1060", "Dealer")), http.StatusSeeOther)
}

// A service whose day moves is checked where it lands, as a new one there
// would be: a halfway service or a Full moved to be a kit's first service
// inside the break-in window, and a break-in moved out of the service book
// on a vehicle bought past Break-in at, are refused.
func TestServiceBookMovedByItsDay(t *testing.T) {
	a := warrantyApp(t) // 23 Nov 2026
	rec := a.post("/vehicles", url.Values{"name": {"LittleJoy"}, "kind": {"motorcycle"}, "color": {"#e8a33d"}, "odometer": {"2600"},
		"purchased_on": {"2024-07-04"}, "odometer_at_purchase": {"2148"}, "first_registered_on": {"2021-11-11"},
		"has_warranty": {"1"}, "warranty_ends_on": {"2032-11-11"}})
	expect(t, rec, http.StatusSeeOther)
	vPath := rec.Header().Get("Location")
	id := itoa(mustID(t, vPath))
	rec = a.post("/kits", url.Values{"vehicle_id": {id}, "name": {"Oil Service"}, "interval_distance": {"10000"}, "interval_months": {"12"},
		"between": {"halfway"}, "break_in_at": {"1000"}, "warranty_required": {"1"}})
	expect(t, rec, http.StatusSeeOther)
	kitID := itoa(mustID(t, rec.Header().Get("Location")))
	svc := func(tier, on, odo string) url.Values {
		return url.Values{"vehicle_id": {id}, "kit_id": {kitID}, "kit_tier": {tier}, "title": {"Oil Service"}, "performed_on": {on}, "odometer": {odo}}
	}
	// A book from its second entry (the break-in isn't in it).
	expect(t, a.post("/services", svc("full", "2022-11-08", "1500")), http.StatusSeeOther)
	rec = a.post("/services", svc("halfway", "2023-05-01", "2000"))
	expect(t, rec, http.StatusSeeOther)
	halfway := rec.Header().Get("Location")
	expect(t, a.post("/services", svc("full", "2023-11-06", "2010")), http.StatusSeeOther)
	expect(t, a.post("/services", svc("full", "2024-11-08", "2550")), http.StatusSeeOther)
	expect(t, a.post("/services", svc("full", "2025-11-07", "2600")), http.StatusSeeOther)
	expect(t, a.get(vPath), http.StatusOK, "Under warranty")

	// The halfway service moved to be the first, inside the window: refused, as
	// a new one there is (it would lose the warranty by a break-in missed).
	expect(t, a.post("/services", svc("halfway", "2022-03-01", "1000")), http.StatusUnprocessableEntity, "first service is its break-in")
	expect(t, a.postV(halfway, svc("halfway", "2022-03-02", "1000")), http.StatusUnprocessableEntity, "first service is its break-in")
	expect(t, a.get(vPath), http.StatusOK, "Under warranty")

	// A Full of the user's own, on the purchase day at its reading, moved a
	// day back into the book: the first inside the window on a vehicle
	// bought at 1 050, refused as a new one there is.
	rec = a.post("/vehicles", url.Values{"name": {"Demo"}, "kind": {"motorcycle"}, "color": {"#3d8be8"}, "odometer": {"1200"},
		"purchased_on": {"2024-07-04"}, "odometer_at_purchase": {"1050"}, "first_registered_on": {"2024-01-15"}})
	expect(t, rec, http.StatusSeeOther)
	demo := itoa(mustID(t, rec.Header().Get("Location")))
	rec = a.post("/kits", url.Values{"vehicle_id": {demo}, "name": {"Oil Service"}, "interval_distance": {"10000"}, "break_in_at": {"1000"}})
	expect(t, rec, http.StatusSeeOther)
	demoKit := itoa(mustID(t, rec.Header().Get("Location")))
	dsvc := func(tier, on, odo string) url.Values {
		return url.Values{"vehicle_id": {demo}, "kit_id": {demoKit}, "kit_tier": {tier}, "title": {"Oil Service"}, "performed_on": {on}, "odometer": {odo}}
	}
	rec = a.post("/services", dsvc("full", "2024-07-04", "1050"))
	expect(t, rec, http.StatusSeeOther)
	full := rec.Header().Get("Location")
	expect(t, a.postV(full, dsvc("full", "2024-07-03", "1050")), http.StatusUnprocessableEntity,
		"This close to 1 000 km, the kit&#39;s first service is its break-in: log it as Break-in")
	// Logged as the break-in from the book, then moved after the purchase:
	// refused, the vehicle was bought past it.
	expect(t, a.postV(full, dsvc("break_in", "2024-07-03", "1050")), http.StatusSeeOther)
	expect(t, a.postV(full, dsvc("break_in", "2024-07-10", "1100")), http.StatusUnprocessableEntity, "This kit has no break-in on this vehicle")
}

// A service from the book read past the purchase reading is refused for
// that first: the kit's refusals depend on its side of the purchase.
func TestServiceBookFloorFirst(t *testing.T) {
	a := warrantyApp(t) // 23 Nov 2026
	rec := a.post("/vehicles", url.Values{"name": {"LittleJoy"}, "kind": {"motorcycle"}, "color": {"#e8a33d"}, "odometer": {"2600"},
		"purchased_on": {"2024-07-04"}, "odometer_at_purchase": {"2148"}, "first_registered_on": {"2021-11-11"}})
	expect(t, rec, http.StatusSeeOther)
	id := itoa(mustID(t, rec.Header().Get("Location")))
	rec = a.post("/kits", url.Values{"vehicle_id": {id}, "name": {"Oil Service"}, "interval_distance": {"10000"}, "break_in_at": {"1000"}})
	expect(t, rec, http.StatusSeeOther)
	kitID := itoa(mustID(t, rec.Header().Get("Location")))
	body := a.post("/services", url.Values{"vehicle_id": {id}, "kit_id": {kitID}, "kit_tier": {"break_in"}, "title": {"Oil Service"},
		"performed_on": {"2022-03-02"}, "odometer": {"2200"}})
	expect(t, body, http.StatusUnprocessableEntity, "Higher than 2 148 km, the vehicle&#39;s purchase odometer")
	expectNot(t, body, "overdue")
}

// An own service with labour moved before the purchase becomes a previous
// owner's and keeps its labour: it moves from Service history's total to
// the Previous owners card's.
func TestServiceBookEditKeepsLabour(t *testing.T) {
	a := warrantyApp(t) // 23 Nov 2026
	rec := a.post("/vehicles", url.Values{"name": {"LittleJoy"}, "kind": {"motorcycle"}, "color": {"#e8a33d"}, "odometer": {"2600"},
		"purchased_on": {"2024-07-04"}, "odometer_at_purchase": {"2148"}, "first_registered_on": {"2021-11-11"}})
	expect(t, rec, http.StatusSeeOther)
	vPath := rec.Header().Get("Location")
	id := itoa(mustID(t, vPath))
	own := url.Values{"vehicle_id": {id}, "title": {"Chain clean"}, "performed_on": {"2024-08-01"}, "odometer": {"2600"}, "labor_cost": {"20"}}
	rec = a.post("/services", own)
	expect(t, rec, http.StatusSeeOther)
	svc := rec.Header().Get("Location")
	page := a.get(vPath)
	expect(t, page, http.StatusOK, "Labour in total</span><strong>20.00 EUR")
	expectNot(t, page, "Previous owners")
	own.Set("performed_on", "2023-08-01")
	own.Set("odometer", "2000")
	expect(t, a.postV(svc, own), http.StatusSeeOther)
	expect(t, a.get(svc+"/edit"), http.StatusOK, `name="labor_cost" value="20.00"`)
	body := a.get(vPath).Body.String()
	if card, total := strings.Index(body, "Previous owners"), strings.Index(body, "Labour in total</span><strong>20.00 EUR"); card < 0 || total < card || strings.Count(body, "Labour in total") != 1 {
		t.Errorf("vehicle page: the book's card at %d, the labour total at %d (%d of them); want one total, in the book's card", card, total, strings.Count(body, "Labour in total"))
	}
}

// A new previous owner's service with a kit starts without the kit's
// parts: they are bought on the invoice's day first, so none is taken from
// the user's stock by accident. The kit's rows stay in the form's templates
// for when the date moves after the purchase (app.js), on a kit with one
// tier too, and a shortage offers no Add missing.
func TestServiceBookStartsEmpty(t *testing.T) {
	a := warrantyApp(t) // 23 Nov 2026
	rec := a.post("/vehicles", url.Values{"name": {"LittleJoy"}, "kind": {"motorcycle"}, "color": {"#e8a33d"}, "odometer": {"2600"},
		"purchased_on": {"2024-07-04"}, "odometer_at_purchase": {"2148"}, "first_registered_on": {"2021-11-11"}})
	expect(t, rec, http.StatusSeeOther)
	id := itoa(mustID(t, rec.Header().Get("Location")))
	rec = a.post("/items", url.Values{"name": {"Oil filter"}, "unit": {"piece"}, "quantity": {"0"}})
	expect(t, rec, http.StatusSeeOther)
	filter := itoa(mustID(t, rec.Header().Get("Location")))
	row := `name="part_item" value="` + filter + `"`
	rows := func(rec *httptest.ResponseRecorder) string {
		t.Helper()
		body := rec.Body.String()
		start := strings.Index(body, `id="part-lines"`)
		end := strings.Index(body[start:], "<template")
		if start < 0 || end < 0 {
			t.Fatalf("no part rows in %s", body)
		}
		return body[start : start+end]
	}
	for _, kit := range []struct {
		name string
		form url.Values
	}{
		{"Oil Service", url.Values{"between": {"halfway"}, "halfway_line_item": {filter}, "halfway_line_qty": {"1"}}},
		{"Valve Check", url.Values{}}, // Full only: no choice of tier
	} {
		kit.form.Set("vehicle_id", id)
		kit.form.Set("name", kit.name)
		kit.form.Set("interval_distance", "10000")
		kit.form.Set("line_item", filter)
		kit.form.Set("line_qty", "1")
		rec = a.post("/kits", kit.form)
		expect(t, rec, http.StatusSeeOther)
		kitID := itoa(mustID(t, rec.Header().Get("Location")))

		// The user's own: the kit's rows.
		form := a.get("/services/new?kit=" + kitID)
		expect(t, form, http.StatusOK, `<template id="kit-full-parts">`)
		if !strings.Contains(rows(form), row) {
			t.Errorf("%s: an own service's rows lack the kit's filter", kit.name)
		}
		// Dated before the purchase: an empty row, the kit's in its template.
		form = a.get("/services/new?kit=" + kitID + "&performed_on=2022-03-02")
		expect(t, form, http.StatusOK, `data-kit-parts="book"`, `<template id="kit-full-parts">`, row)
		if strings.Contains(rows(form), row) {
			t.Errorf("%s: a previous owner's service starts with the kit's filter", kit.name)
		}
	}

	// Short of the filter: a previous owner's service keeps its row, says
	// so, and offers no Add missing; the user's own offers it.
	svc := url.Values{"vehicle_id": {id}, "title": {"Oil change"}, "performed_on": {"2022-03-02"}, "odometer": {"980"},
		"part_item": {filter}, "part_qty": {"1"}}
	form := a.post("/services", svc)
	expect(t, form, http.StatusUnprocessableEntity, `<span data-own-line hidden>`)
	expectNot(t, form, "Add missing", "service-short-form")
	if !strings.Contains(rows(form), row) {
		t.Error("the previous owner's service lost its row on the error")
	}
	svc.Set("performed_on", "2024-08-01")
	svc.Set("odometer", "2300")
	expect(t, a.post("/services", svc), http.StatusUnprocessableEntity, "Add missing</button>", `id="service-short-form"`)
}

// The previous owners' card on the services page has pages of its own
// (book_page), each pager keeping the other's page; the vehicle page shows
// the newest of the book and links to all of it when there are more.
func TestServiceBookPaging(t *testing.T) {
	a := warrantyApp(t) // 23 Nov 2026
	rec := a.post("/vehicles", url.Values{"name": {"Car"}, "kind": {"car"}, "color": {"#e8a33d"}, "odometer": {"112300"},
		"purchased_on": {"2025-03-01"}, "odometer_at_purchase": {"112250"}, "first_registered_on": {"2012-05-10"}})
	expect(t, rec, http.StatusSeeOther)
	vPath := rec.Header().Get("Location")
	car := mustID(t, vPath)
	for i := range 101 {
		in := stock.ServiceInput{VehicleID: car, Title: fmt.Sprintf("Stamp %d", i), Odometer: ptr(1000 * (i + 1)),
			PerformedOn: time.Date(2013, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, 7*i)}
		in.Normalize()
		if _, err := a.store.CreateService(context.Background(), in); err != nil {
			t.Fatal(err)
		}
	}
	own := stock.ServiceInput{VehicleID: car, Title: "Own service", Odometer: ptr(112300), PerformedOn: time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)}
	own.Normalize()
	if _, err := a.store.CreateService(context.Background(), own); err != nil {
		t.Fatal(err)
	}
	q := "/services?v=" + itoa(car)
	page := a.get(q)
	expect(t, page, http.StatusOK, `<span class="meta">1 service</span>`, `<span class="meta">101 services</span>`, "Own service", "Stamp 100",
		`href="/services?book_page=2&amp;v=`+itoa(car)+`"`)
	expectNot(t, page, ">Stamp 0<", "?page=")
	page = a.get(q + "&book_page=2")
	expect(t, page, http.StatusOK, "Own service", ">Stamp 0<", `href="`+q+`"`)
	expectNot(t, page, "Stamp 100")
	// Past the last page: the book's card says so, and Service history stays.
	expect(t, a.get(q+"&book_page=3"), http.StatusOK, "Own service", "Nothing on this page", `href="`+q+`"`)

	vehicle := a.get(vPath)
	expect(t, vehicle, http.StatusOK, "Stamp 100", "Stamp 91")
	expectNot(t, vehicle, "Stamp 90<")
	if n := strings.Count(vehicle.Body.String(), `href="`+q+`">All services →</a>`); n != 2 {
		t.Errorf("vehicle page: %d links to all services, want 2 (each card)", n)
	}
}

// An archived vehicle whose services are all the previous owners': its
// Service history says none since it was bought, over the Previous owners
// card, not that it has none.
func TestServiceBookOnlyArchived(t *testing.T) {
	a := warrantyApp(t) // 23 Nov 2026
	rec := a.post("/vehicles", url.Values{"name": {"Car"}, "kind": {"car"}, "color": {"#e8a33d"}, "odometer": {"112300"},
		"purchased_on": {"2025-03-01"}, "odometer_at_purchase": {"112250"}, "first_registered_on": {"2012-05-10"}})
	expect(t, rec, http.StatusSeeOther)
	vPath := rec.Header().Get("Location")
	id := itoa(mustID(t, vPath))
	expect(t, a.post("/services", url.Values{"vehicle_id": {id}, "title": {"Service book stamp"}, "performed_on": {"2024-03-20"}, "odometer": {"105500"}}), http.StatusSeeOther)
	expect(t, a.postV(vPath+"/archive", nil), http.StatusSeeOther)
	page := a.get("/services?v=" + id)
	expect(t, page, http.StatusOK, "No services since you bought it", "It is archived; restore it to log services.", "Previous owners", "Service book stamp")
	expectNot(t, page, "No services for this vehicle")
}
