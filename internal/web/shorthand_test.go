package web

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// TestThousandsInForms posts "20k" to the forms with a number box, as a
// browser does when its script didn't write the number out: each reads it
// as the number, and one that can't comes back as it was typed.
func TestThousandsInForms(t *testing.T) {
	keepSettings(t)
	a := newApp(t)
	k390, _ := a.seed()
	ctx := context.Background()
	vID := itoa(k390)

	// A kit, added and edited.
	kit := url.Values{"vehicle_id": {vID}, "name": {"Coolant"}, "interval_distance": {"20k"}, "interval_months": {"24"}, "break_in_at": {"1k"}}
	rec := a.post("/kits", kit)
	expect(t, rec, http.StatusSeeOther)
	path := rec.Header().Get("Location")
	interval := func(want int) {
		t.Helper()
		k, err := a.store.GetKit(ctx, mustID(t, path))
		if err != nil || k.IntervalDistance == nil || *k.IntervalDistance != want || k.BreakInAt == nil || *k.BreakInAt != 1000 {
			t.Errorf("the kit: %+v, %v; want every %d, break-in at 1000", k, err, want)
		}
	}
	interval(20000)
	kit.Set("interval_distance", "7,5 K")
	expect(t, a.postV(path, kit), http.StatusSeeOther)
	interval(7500)
	kit.Set("interval_distance", "1.2345k")
	expect(t, a.postV(path, kit), http.StatusUnprocessableEntity, `value="1.2345k"`, `id="interval_distance-err"`, "is not a whole number")
	interval(7500)
	// Sent back for another reason, the steps still follow what was typed.
	kit.Set("interval_distance", "20k")
	kit.Set("name", "")
	expect(t, a.postV(path, kit), http.StatusUnprocessableEntity, `value="20k"`, "10 000 km")

	// The odometer: the vehicle's page, then a service with a labour cost.
	odometer := func(want int) {
		t.Helper()
		if v, err := a.store.GetVehicle(ctx, k390); err != nil || v.Odometer != want {
			t.Errorf("odometer %d, %v; want %d", v.Odometer, err, want)
		}
	}
	expect(t, a.post("/vehicles/"+vID+"/odometer", url.Values{"odometer": {"12.5k"}}), http.StatusSeeOther)
	odometer(12500)
	pads := itemID(t, a.store, "Rear Brake Pads")
	rec = a.post("/services", url.Values{"vehicle_id": {vID}, "title": {"Chain clean"}, "performed_on": {"2026-10-20"},
		"odometer": {"13k"}, "labor_cost": {"1.2k"}})
	expect(t, rec, http.StatusSeeOther)
	odometer(13000)
	if s, err := a.store.GetService(ctx, mustID(t, rec.Header().Get("Location"))); err != nil || s.LaborCost == nil || *s.LaborCost != 1200 {
		t.Errorf("the service: %+v, %v; want labour 1200", s, err)
	}

	// Amounts and prices.
	expect(t, a.post(itemPath(pads)+"/movements", url.Values{"kind": {"bought"}, "amount": {"2k"}, "amount_unit": {"pcs"}, "total_price": {"1.5k"}}), http.StatusSeeOther)
	expect(t, a.get(itemPath(pads)), http.StatusOK, "2 001 pcs", "0.75 EUR")
	rec = a.post("/items", url.Values{"name": {"Screen wash"}, "unit": {"ml"}, "quantity": {"2k ml"}, "quantity_unit": {"l"}, "min_quantity": {"1k"}, "min_unit": {"ml"}})
	expect(t, rec, http.StatusSeeOther)
	if it, err := a.store.GetItem(ctx, mustID(t, rec.Header().Get("Location"))); err != nil || it.Quantity != 2000 || it.MinQuantity == nil || *it.MinQuantity != 1000 {
		t.Errorf("the item: %+v, %v; want 2000 ml, at least 1000", it, err)
	}
	expect(t, a.post("/shopping", url.Values{"item": {"Cable ties"}, "quantity": {"1k"}, "quantity_unit": {"pcs"}}), http.StatusSeeOther)
	expect(t, a.get("/shopping"), http.StatusOK, "1 000 pcs")
	parts := url.Values{"vehicle_id": {vID}, "name": {"Ties"}, "line_item": {itoa(pads)}, "line_qty": {"1k"}, "line_unit": {"pcs"}}
	rec = a.post("/kits", parts)
	expect(t, rec, http.StatusSeeOther)
	expect(t, a.get(rec.Header().Get("Location")), http.StatusOK, "1 000 pcs")

	// A number setting reads numbers as the other boxes do.
	version := settingsVersion(t, a)
	form := settingsForm(stock.DefaultSettings())
	form.Set("warranty_soon_km", "2k")
	form.Set("due_soon_min_km", "1 000")
	expect(t, submit(a, "/settings", itoa(int64(version)), form), http.StatusSeeOther)
	if set := stock.Current(); set.WarrantySoonKm != 2000 || set.DueSoonMinKm != 1000 {
		t.Errorf("the settings: %d and %d, want 2000 and 1000", set.WarrantySoonKm, set.DueSoonMinKm)
	}
}

// TestThousandsStayInText checks that a k is only a thousand in a number
// box: a name, a note and a part number keep it.
func TestThousandsStayInText(t *testing.T) {
	a := newApp(t)
	rec := a.post("/items", url.Values{"name": {"20k"}, "unit": {"piece"}, "quantity": {"1"}, "notes": {"15k"},
		"sku_code": {"10K"}, "sku_kind": {"oem"}, "sku_brand": {""}, "sku_pack": {""}, "sku_pack_unit": {"pcs"}})
	expect(t, rec, http.StatusSeeOther)
	expect(t, a.get(rec.Header().Get("Location")), http.StatusOK, ">20k</h1>", ">15k<", ">10K<")
}

// TestNumberBoxesKnowTheFormat checks that every page with a number box has
// the number format app.js reads "20k" and "7,5k" with (stockConfig).
func TestNumberBoxesKnowTheFormat(t *testing.T) {
	pages, err := filepath.Glob("templates/pages/*.html")
	if err != nil || len(pages) == 0 {
		t.Fatal(pages, err)
	}
	box := regexp.MustCompile(`inputmode="(numeric|decimal)"|"(price-field|bought-fields)"`)
	for _, p := range pages {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if s := string(b); box.MatchString(s) && !strings.Contains(s, `{{template "unit-config"}}`) && !strings.Contains(s, `{{template "stock-badge-templates"}}`) {
			t.Errorf(`%s has a number box: add {{template "unit-config"}}`, p)
		}
	}
}
