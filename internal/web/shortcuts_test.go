package web

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// TestSumsInForms posts sums to the forms with a price or an amount, as a
// browser does when its script didn't write them out.
func TestSumsInForms(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	ctx := context.Background()
	pads := itemPath(itemID(t, a.store, "Rear Brake Pads"))

	// A receipt's line: two of 17.3554, plus 21% TVA. 21.00 a piece.
	buy := url.Values{"kind": {"bought"}, "amount": {"2"}, "amount_unit": {"pcs"}, "total_price": {"2*17.3554+21%"}}
	expect(t, a.post(pads+"/movements", buy), http.StatusSeeOther)
	expect(t, a.get(pads), http.StatusOK, "42.00 EUR", "<dt>Last price</dt><dd>21.00 <span class=\"nowrap\">EUR / piece</span></dd>")
	// Saved to the cent, so the history adds up.
	buy.Set("total_price", "10/3")
	expect(t, a.post(pads+"/movements", buy), http.StatusSeeOther)
	expect(t, a.get(pads), http.StatusOK, "3.33 EUR")
	// One that can't be read comes back as it was typed.
	buy.Set("total_price", "2*17.3554+")
	expect(t, a.post(pads+"/movements", buy), http.StatusUnprocessableEntity, `value="2*17.3554&#43;"`, "is not a valid amount")

	rec := a.post("/items", url.Values{"name": {"Gear oil"}, "unit": {"ml"}, "quantity": {"4*1.5 L"}, "quantity_unit": {"ml"},
		"min_quantity": {"1/2"}, "min_unit": {"l"}, "total_price": {"4 x 12.50"}})
	expect(t, rec, http.StatusSeeOther)
	oil := rec.Header().Get("Location")
	if it, err := a.store.GetItem(ctx, mustID(t, oil)); err != nil || it.Quantity != 6000 || it.MinQuantity == nil || *it.MinQuantity != 500 {
		t.Errorf("the item: %+v, %v; want 6000 ml, at least 500", it, err)
	}
	expect(t, a.get(oil), http.StatusOK, "50.00 EUR")
	expect(t, a.post(oil+"/movements", url.Values{"kind": {"used"}, "amount": {"1/3"}, "amount_unit": {"l"}}),
		http.StatusUnprocessableEntity, `value="1/3"`, "use at most two decimals of ml")
	expect(t, a.post("/shopping", url.Values{"item": {"Coolant"}, "quantity": {"2*1.5 L"}, "quantity_unit": {"pcs"}}), http.StatusSeeOther)
	expect(t, a.get("/shopping"), http.StatusOK, "3 L")

	rec = a.post("/services", url.Values{"vehicle_id": {itoa(k390)}, "title": {"Fork seals"}, "performed_on": {"2026-10-20"},
		"odometer": {"10000+350"}, "labor_cost": {"100+21%"}})
	expect(t, rec, http.StatusSeeOther)
	if s, err := a.store.GetService(ctx, mustID(t, rec.Header().Get("Location"))); err != nil || s.Odometer != 10350 || s.LaborCost == nil || *s.LaborCost != 121 {
		t.Errorf("the service: %+v, %v; want 10350 and 121", s, err)
	}
}

// TestDistancesAndMonthsInForms types a distance's unit and a time in
// years where they go, and the wrong unit, which is refused as typed.
func TestDistancesAndMonthsInForms(t *testing.T) {
	keepSettings(t)
	a := newApp(t)
	k390, _ := a.seed()
	ctx := context.Background()
	vID := itoa(k390)

	kit := url.Values{"vehicle_id": {vID}, "name": {"Coolant"}, "interval_distance": {"20k km"}, "interval_months": {"2y"},
		"break_in_at": {"1000 km"}, "break_in_months": {"0.5y"}}
	rec := a.post("/kits", kit)
	expect(t, rec, http.StatusSeeOther)
	k, err := a.store.GetKit(ctx, mustID(t, rec.Header().Get("Location")))
	if err != nil || *k.IntervalDistance != 20000 || *k.IntervalMonths != 24 || *k.BreakInAt != 1000 || *k.BreakInMonths != 6 {
		t.Errorf("the kit: %+v, %v", k, err)
	}
	kit.Set("interval_distance", "2000 mi")
	expect(t, a.post("/kits", kit), http.StatusUnprocessableEntity, `value="2000 mi"`, "This vehicle is in km")
	// Without a vehicle the unit isn't wrong yet; the vehicle is missing.
	kit.Del("vehicle_id")
	expectNot(t, a.post("/kits", kit), "This vehicle is in")
	kit.Set("vehicle_id", vID)
	kit.Set("interval_distance", "2000")
	kit.Set("interval_months", "1.3y")
	expect(t, a.post("/kits", kit), http.StatusUnprocessableEntity, `value="1.3y"`, "is not a whole number of months")

	// A vehicle in mi, as its own form says.
	rec = a.post("/vehicles", url.Values{"name": {"Chopper"}, "kind": {"motorcycle"}, "distance_unit": {"mi"}, "bought": {"used"},
		"odometer": {"7.8k mi"}, "odometer_at_purchase": {"1000 mi"}, "purchased_on": {"2024-05-01"}, "first_registered_on": {"2020-05-01"}})
	expect(t, rec, http.StatusSeeOther)
	chopper := mustID(t, rec.Header().Get("Location"))
	if v, err := a.store.GetVehicle(ctx, chopper); err != nil || v.Odometer != 7800 {
		t.Errorf("odometer %d, %v; want 7800", v.Odometer, err)
	}
	service := url.Values{"vehicle_id": {itoa(chopper)}, "title": {"Chain clean"}, "performed_on": {"2026-10-20"}, "odometer": {"8000 km"}}
	expect(t, a.post("/services", service), http.StatusUnprocessableEntity, `value="8000 km"`, "This vehicle is in mi")

	version := settingsVersion(t, a)
	form := settingsForm(stock.DefaultSettings())
	form.Set("warranty_soon_km", "2000 km")
	expect(t, submit(a, "/settings", itoa(int64(version)), form), http.StatusSeeOther)
	if got := stock.Current().WarrantySoonKm; got != 2000 {
		t.Errorf("warranty_soon_km %d, want 2000", got)
	}
	form.Set("warranty_soon_km", "2000 mi")
	expect(t, submit(a, "/settings", itoa(int64(settingsVersion(t, a))), form), http.StatusUnprocessableEntity, `value="2000 mi"`, "Enter a whole number")
}

// TestTripsAreThePages: "+350" counts from the last reading on the page
// only; saving refuses it, or one sent twice would add the trip twice.
func TestTripsAreThePages(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	vID := itoa(k390)
	for _, trip := range []string{"+350", "-50"} {
		rec := a.post("/services", url.Values{"vehicle_id": {vID}, "title": {"Chain clean"}, "performed_on": {"2026-10-20"}, "odometer": {trip}})
		expect(t, rec, http.StatusUnprocessableEntity, "Type the whole reading instead of")
		expect(t, a.post("/vehicles/"+vID+"/odometer", url.Values{"odometer": {trip}}), http.StatusUnprocessableEntity, "Enter the odometer reading in km")
	}
	if v, err := a.store.GetVehicle(context.Background(), k390); err != nil || v.Odometer != 10000 {
		t.Errorf("odometer %d, %v; want it unchanged", v.Odometer, err)
	}
	// What the page counts from: the vehicle picked, worked on or open, and
	// for an edited service its own reading.
	expect(t, a.get("/services/new"), http.StatusOK, `data-last="10000" data-unit="km"`)
	expect(t, a.get("/vehicles/"+vID), http.StatusOK, `data-distance="km" data-last="10000"`)
	rec := a.post("/services", url.Values{"vehicle_id": {vID}, "title": {"Chain clean"}, "performed_on": {"2026-10-20"}, "odometer": {"12000"}})
	expect(t, rec, http.StatusSeeOther)
	expect(t, a.post("/vehicles/"+vID+"/odometer", url.Values{"odometer": {"13000"}}), http.StatusSeeOther)
	expect(t, a.get(rec.Header().Get("Location")+"/edit"), http.StatusOK, `data-distance data-last="12000"`)
}
