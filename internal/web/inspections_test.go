package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Inspections over HTTP, as the pages show them: the kit form picks
// Inspections and how many (or Halfway, or None: one or the other), the
// kit page names the next one and when, Log service picks it with no parts
// and its own note, and a kit without inspections refuses one.
func TestInspectionsWebFlow(t *testing.T) {
	a := newApp(t) // today 29 Oct 2026
	a.seed()
	k390 := a.vehicle(t, "KTM 390") // bought new on 1 Jan 2020, at 10 000 km
	oil := itemID(t, a.store, "Silkolene")
	kit := url.Values{"vehicle_id": {itoa(k390)}, "name": {"Air Filter"}, "interval_distance": {"60000"}, "interval_months": {"36"},
		"between": {"inspections"}, "inspections": {"2"}, "line_item": {itoa(oil)}, "line_qty": {"100 ml"},
		// Halfway's parts, typed before Inspections was picked: dropped.
		"halfway_line_item": {itoa(oil)}, "halfway_line_qty": {"50 ml"}}

	// Steps that don't divide evenly are refused, with Inspections kept:
	// Inspection every offers the steps 50 000 / 36 divides into (1 or 3),
	// none of them picked.
	uneven := url.Values{}
	for k, v := range kit {
		uneven[k] = v
	}
	uneven.Set("interval_distance", "50000")
	expect(t, a.post("/kits", uneven), http.StatusUnprocessableEntity,
		"Enter a distance that divides into 3 equal steps: an inspection comes at each",
		`name="between" value="inspections" autocomplete="off" checked`,
		`<input type="radio" name="inspections" value="1" autocomplete="off"><span>25`+"\u202f"+`000 km</span><span class="step-time">18 months</span>`,
		`<input type="radio" name="inspections" value="3" autocomplete="off"><span>12`+"\u202f"+`500 km</span><span class="step-time">9 months</span>`)
	expectNot(t, a.post("/kits", uneven), `name="inspections" value="2"`)

	rec := a.post("/kits", kit)
	expect(t, rec, http.StatusSeeOther)
	kitURL := rec.Header().Get("Location")
	kitID := mustID(t, kitURL)
	page := a.get(kitURL + "/edit")
	expect(t, page, http.StatusOK, `name="between" value="inspections" autocomplete="off" checked`,
		`name="inspections" value="2" autocomplete="off" checked`, "Between full services", "Inspection every<span class=\"muted\" data-step-count> · 2 between full services</span>")
	if strings.Contains(page.Body.String(), `name="halfway_line_qty" value="50`) {
		t.Error("Halfway's parts were kept on a kit with inspections")
	}

	// A full service now: the first inspection is next, a step after it.
	expect(t, a.post("/services", url.Values{"vehicle_id": {itoa(k390)}, "kit_id": {itoa(kitID)}, "kit_tier": {"full"},
		"title": {"Air Filter"}, "performed_on": {"2026-10-01"}, "odometer": {"10000"}}), http.StatusSeeOther)
	page = a.get(kitURL)
	kitSays(t, page, "Inspection in 11 months", "No parts needed", "| Full 3 years 60 000 km 1 Oct 2026 10 000 km 1 Oct 2029 70 000 km",
		"| Inspection (next) 2 between fulls 1 year 20 000 km Not done yet 1 Oct 2027 30 000 km")
	kitSaysNot(t, page, "Halfway")

	// Log service picks Inspection, with no parts and the inspection's note.
	page = a.get("/services/new?kit=" + itoa(kitID))
	expect(t, page, http.StatusOK,
		`value="inspection" autocomplete="off" data-kit-tier="none" data-kit-title="Air Filter (Inspection)" checked`,
		`value="Air Filter (Inspection)"`, `data-kit-parts="none"`, "An inspection takes no parts from the kit. Add any you used, like a top-up.",
		`<template id="kit-none-parts">`)
	body := page.Body.String()
	rows := body[strings.Index(body, `id="part-lines"`):strings.Index(body, `<template id="kit-full-parts">`)]
	if strings.Contains(rows, `name="part_item" value="`+itoa(oil)+`"`) {
		t.Error("an inspection's rows start with the kit's parts")
	}
	rec = a.post("/services", url.Values{"vehicle_id": {itoa(k390)}, "kit_id": {itoa(kitID)}, "kit_tier": {"inspection"},
		"title": {"Air Filter (Inspection)"}, "performed_on": {"2026-10-20"}, "odometer": {"10100"}})
	expect(t, rec, http.StatusSeeOther)
	svcURL := rec.Header().Get("Location")
	expect(t, a.get(svcURL), http.StatusOK, "Air Filter · Inspection")
	kitNext(t, a.get(kitURL), "Inspection (next) 2 between fulls 1 year 20 000 km 20 Oct 2026 10 100 km", "20 Oct 2027 30 100 km")
	// Its row on the vehicle page judges only the inspection, which takes
	// no parts, also once the full service's are missing (the kit page's
	// Parts card has them).
	expect(t, a.post(itemPath(oil)+"/movements", url.Values{"kind": {"used"}, "amount": {"500"}, "amount_unit": {"ml"}}), http.StatusSeeOther)
	expect(t, a.get(kitURL), http.StatusOK, "1 missing")
	if row := kitRow(t, a.get("/vehicles/"+itoa(k390)), kitURL); !strings.Contains(row, "Inspection in 1 year") || strings.Contains(row, "missing") {
		t.Errorf("the kit's row while an inspection is next: %s", row)
	}

	// Halfway picked instead: the inspections are dropped, and a new one
	// is refused.
	kit.Set("between", "halfway")
	kit.Set("interval_distance", "60000")
	expect(t, a.postV(kitURL, kit), http.StatusSeeOther)
	expect(t, a.get(kitURL+"/edit"), http.StatusOK, `name="between" value="halfway" autocomplete="off" checked`)
	expect(t, a.post("/services", url.Values{"vehicle_id": {itoa(k390)}, "kit_id": {itoa(kitID)}, "kit_name": {"Air Filter"},
		"kit_tier": {"inspection"}, "title": {"Air Filter (Inspection)"}, "performed_on": {"2026-10-25"}, "odometer": {"10200"}}),
		http.StatusUnprocessableEntity, "This kit has no inspections")

	// None, with How many left on 3: nothing between full services.
	kit.Set("between", "")
	kit.Set("inspections", "3")
	expect(t, a.postV(kitURL, kit), http.StatusSeeOther)
	page = a.get(kitURL)
	expect(t, page, http.StatusOK, "Every")
	// The inspection done before keeps its row, as the kit's latest service.
	kitSays(t, page, "| Full (next) 3 years", "| Inspection — ")
	kitSaysNot(t, page, "Halfway")
}

// Inspection every over HTTP: a coolant replaced every 20 years and
// checked every 2 (9 inspections). The form offers the steps 240 months
// divide into, each a chip; the kit page says it in years; an inspection
// logged moves the next one 2 years on.
func TestInspectionStepsOverHTTP(t *testing.T) {
	a := newApp(t) // today 29 Oct 2026
	a.seed()
	k390 := itoa(a.vehicle(t, "KTM 390"))
	expect(t, a.get("/kits/new?vehicle="+k390), http.StatusOK, "Inspection every", `data-max="19" data-min-km="1000" data-min-mi="600" data-min-months="6"`)
	kit := url.Values{"vehicle_id": {k390}, "name": {"Coolant"}, "interval_months": {"240"}, "between": {"inspections"}}
	// Nothing picked: refused, the steps offered, the year among them.
	expect(t, a.post("/kits", kit), http.StatusUnprocessableEntity, "Choose how often",
		`<input type="radio" name="inspections" value="9" autocomplete="off"><span>2 years</span></label>`,
		`<input type="radio" name="inspections" value="19" autocomplete="off"><span>1 year</span></label>`,
		`<input type="radio" name="inspections" value="5" autocomplete="off"><span>40 months</span></label>`)
	kit.Set("inspections", "9")
	rec := a.post("/kits", kit)
	expect(t, rec, http.StatusSeeOther)
	kitURL := rec.Header().Get("Location")
	expect(t, a.get(kitURL+"/edit"), http.StatusOK, `value="9" autocomplete="off" checked><span>2 years</span>`, " · 9 between full services")
	kitSays(t, a.get(kitURL), "| Full 20 years", "| Inspection (next) 9 between fulls 2 years Not done yet")
	expect(t, a.post("/services", url.Values{"vehicle_id": {k390}, "kit_id": {itoa(mustID(t, kitURL))}, "kit_tier": {"inspection"},
		"title": {"Coolant (Inspection)"}, "performed_on": {"2026-10-20"}, "odometer": {"10100"}}), http.StatusSeeOther)
	kitNext(t, a.get(kitURL), "Inspection (next) 9 between fulls 2 years 20 Oct 2026 10 100 km", "20 Oct 2028")
}
