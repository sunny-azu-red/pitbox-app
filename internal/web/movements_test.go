package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

func TestMovementsAndAdjust(t *testing.T) {
	a := newApp(t)
	a.seed()
	oil := itemID(t, a.store, "Silkolene")
	path := "/items/" + itoa(oil)

	expect(t, a.post(path+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "amount_unit": {"l"}, "total_price": {"19,90"}, "supplier": {"Moto shop"}}), http.StatusSeeOther)
	expect(t, a.post(path+"/movements", url.Values{"kind": {"used"}, "amount": {"5"}, "amount_unit": {"l"}}), http.StatusUnprocessableEntity, "Only 1\u202f525 ml in stock")
	expect(t, a.post(path+"/movements", url.Values{"kind": {"used"}, "amount": {"25"}, "amount_unit": {"ml"}}), http.StatusSeeOther)
	expect(t, a.post(path+"/movements", url.Values{"kind": {"adjusted"}, "amount": {"1.2"}, "amount_unit": {"l"}}), http.StatusSeeOther)
	expect(t, a.get(path), http.StatusOK, "1.2 L", "Moto shop", "19.90 EUR")

	// Quick adjust via htmx returns the row and a toast.
	rec := a.post(path+"/adjust", url.Values{"dir": {"down"}}, "HX-Request", "true")
	expect(t, rec, http.StatusOK, `id="item-`+itoa(oil)+`"`, "1.1 L")
	if !strings.Contains(rec.Header().Get("HX-Trigger"), "toast") {
		t.Errorf("missing toast trigger: %v", rec.Header())
	}
	// Header values are read as Latin-1: anything else is escaped.
	pads := stock.ItemInput{Name: "Plăcuțe frână", Unit: stock.UnitPiece, Quantity: 1199}
	pads.Normalize()
	padsID, err := a.store.CreateItem(context.Background(), pads)
	if err != nil {
		t.Fatal(err)
	}
	trigger := a.post("/items/"+itoa(padsID)+"/adjust", url.Values{"dir": {"up"}}, "HX-Request", "true").Header().Get("HX-Trigger")
	for _, r := range trigger {
		if r >= utf8.RuneSelf {
			t.Errorf("HX-Trigger %q is not ASCII", trigger)
			break
		}
	}
	var decoded struct{ Toast struct{ Message string } }
	if err := json.Unmarshal([]byte(trigger), &decoded); err != nil || !strings.Contains(decoded.Toast.Message, "Plăcuțe frână") ||
		!strings.Contains(decoded.Toast.Message, "1\u202f200") {
		t.Errorf("toast = %q, %v", decoded.Toast.Message, err)
	}
	// Without htmx it redirects back.
	req := httptest.NewRequest(http.MethodPost, path+"/adjust", strings.NewReader("dir=up"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", "http://example.com/stock?low=1")
	rec = a.do(req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/stock?low=1" {
		t.Errorf("adjust redirect = %d %q", rec.Code, rec.Header().Get("Location"))
	}
	expect(t, a.get("/activity"), http.StatusOK, "<td class=\"muted small\">Quick −</td>", "<td class=\"muted small\">Quick &#43;</td>", "Bought")
}

func TestActivityExportCSV(t *testing.T) {
	a := newApp(t)
	a.seed()
	oil := itemID(t, a.store, "Silkolene")
	expect(t, a.post("/items/"+itoa(oil)+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "amount_unit": {"l"},
		"total_price": {"19.90"}, "supplier": {"Moto shop"}}), http.StatusSeeOther)
	expect(t, a.get("/activity?kind=bought"), http.StatusOK, `href="/activity/export.csv?kind=bought"`)

	rec := a.get("/activity/export.csv?kind=bought")
	if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, `filename="activity-`) {
		t.Errorf("the CSV's name: %s", got)
	}
	expect(t, rec, http.StatusOK, "date,item_id,item,kind,change", "Silkolene 15W50 PRO 4 XP,bought,1000,1 L,ml,19.90,19.90,L,Moto shop")
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Errorf("Content-Type = %q", ct)
	}
	if strings.Contains(rec.Body.String(), ",starting,") {
		t.Error("kind filter not applied")
	}
	expect(t, a.get("/activity/export.csv"), http.StatusOK, ",starting,")
}

func TestEditAndDeleteMovement(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	ctx := context.Background()
	oil := itemID(t, a.store, "Silkolene")
	item := "/items/" + itoa(oil)
	expect(t, a.post(item+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "amount_unit": {"l"},
		"total_price": {"199"}, "supplier": {"Moto shop"}, "occurred_on": {"2026-10-29"}}), http.StatusSeeOther)
	purchases, _ := a.store.ListMovements(ctx, store.MovementFilter{ItemID: oil, Kind: stock.MoveBought})
	edit := "/movements/" + itoa(purchases[0].ID)

	// Service parts have no edit link, other rows do.
	rec := a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Top up"}, "performed_on": {"2026-10-29"},
		"part_item": {itoa(oil)}, "part_qty": {"25"}})
	expect(t, rec, http.StatusSeeOther)
	services, _ := a.store.ListMovements(ctx, store.MovementFilter{ItemID: oil, Kind: stock.MoveService})
	page := a.get(item)
	svcLink := `href="/services/` + itoa(*services[0].ServiceRecordID) + `"`
	expect(t, page, http.StatusOK, `href="`+edit+`/edit"`, svcLink, "Used in this service", `">Open service</span>`, `Bought <span class="muted small">· Moto shop</span>`)
	expectNot(t, page, `href="/movements/`+itoa(services[0].ID)+`/edit"`)
	expect(t, a.get("/movements/"+itoa(services[0].ID)+"/edit"), http.StatusNotFound)
	expect(t, a.get("/activity"), http.StatusOK, `href="`+edit+`/edit"`, svcLink, "Used in this service", `">Open service</span>`, `Bought <span class="muted small">· Moto shop</span>`)

	expect(t, a.get(edit+"/edit"), http.StatusOK, "Edit purchase", `value="199.00"`, `value="Moto shop"`, `name="amount" value="1"`)
	expect(t, a.postV(edit, url.Values{"amount": {"1"}, "amount_unit": {"l"}, "total_price": {"19.90"}, "occurred_on": {"2027-01-01"}}),
		http.StatusUnprocessableEntity, "That is in the future", `value="19.90"`)
	rec = a.postV(edit, url.Values{"amount": {"2"}, "amount_unit": {"l"}, "total_price": {"39.80"}, "supplier": {"Moto shop"}, "occurred_on": {"2026-10-29"}})
	expect(t, rec, http.StatusSeeOther)
	if l := rec.Header().Get("Location"); l != item {
		t.Errorf("location = %q, want %q", l, item)
	}
	expect(t, a.get(item), http.StatusOK, "<dt>Last price</dt><dd>19.90 <span class=\"nowrap\">EUR / L</span></dd>", "2.5 L")

	// Opened from the activity page, the form returns there; a posted
	// "back" pointing off-site falls back to the item.
	req := httptest.NewRequest(http.MethodGet, edit+"/edit", nil)
	req.Header.Set("Referer", "http://example.com/activity?kind=bought")
	expect(t, a.do(req), http.StatusOK, `href="/activity?kind=bought">Cancel`, `name="back" value="/activity?kind=bought"`)
	for back, want := range map[string]string{"/activity?kind=bought": "/activity?kind=bought", "//evil.example/": item, "https://evil.example/": item} {
		rec = a.postV(edit, url.Values{"amount": {"2"}, "amount_unit": {"l"}, "total_price": {"39.80"}, "occurred_on": {"2026-10-29"}, "back": {back}})
		if l := rec.Header().Get("Location"); l != want {
			t.Errorf("back %q: location = %q, want %q", back, l, want)
		}
	}

	// Taking away more than is left is refused with a hint.
	expect(t, a.post(item+"/movements", url.Values{"kind": {"used"}, "amount": {"2.4"}, "amount_unit": {"l"}}), http.StatusSeeOther)
	rec = a.postV(edit+"/delete", nil)
	expect(t, rec, http.StatusUnprocessableEntity, "Only 100 ml left in stock")
	// The form shown with the refusal carries the change's version, so it
	// still saves.
	expect(t, a.post(edit, url.Values{"amount": {"2"}, "amount_unit": {"l"}, "total_price": {"39.80"},
		"occurred_on": {"2026-10-29"}, "version": {formVersion(t, rec.Body.String(), edit)}}), http.StatusSeeOther)

	uses, _ := a.store.ListMovements(ctx, store.MovementFilter{ItemID: oil, Kind: stock.MoveUsed})
	expect(t, a.postV("/movements/"+itoa(uses[0].ID)+"/delete", nil), http.StatusSeeOther)
	expect(t, a.postV(edit+"/delete", nil), http.StatusSeeOther)
	if it, _ := a.store.GetItem(ctx, oil); it.Quantity != 500 {
		t.Errorf("quantity = %v, want 500 (525 initial - 25 service)", it.Quantity)
	}
	expect(t, a.get(edit+"/edit"), http.StatusNotFound)
}

func TestStockChangesDefaultToTheAppDate(t *testing.T) {
	a := newApp(t)
	a.seed()
	pads := itemID(t, a.store, "Rear Brake")
	expect(t, a.post("/items/"+itoa(pads)+"/movements", url.Values{"kind": {"used"}, "amount": {"1"}}), http.StatusSeeOther)
	expect(t, a.post("/items/"+itoa(pads)+"/adjust", url.Values{"dir": {"up"}}), http.StatusSeeOther)
	moves, _ := a.store.ListMovements(context.Background(), store.MovementFilter{ItemID: pads})
	for _, m := range moves {
		if m.Kind != stock.MoveStarting && m.OccurredOn.Format("2006-01-02") != "2026-10-29" {
			t.Errorf("%s dated %s, want the app's 2026-10-29", m.Kind, m.OccurredOn.Format("2006-01-02"))
		}
	}
}

func TestEditAnAdjustment(t *testing.T) {
	a := newApp(t)
	a.seed()
	ctx := context.Background()
	oil := itemID(t, a.store, "Silkolene")
	// Quick + records an adjustment of +100 ml.
	expect(t, a.post("/items/"+itoa(oil)+"/adjust", url.Values{"dir": {"up"}}), http.StatusSeeOther)
	adjustments, _ := a.store.ListMovements(ctx, store.MovementFilter{ItemID: oil, Kind: stock.MoveAdjusted})
	edit := "/movements/" + itoa(adjustments[0].ID)
	expect(t, a.get(edit+"/edit"), http.StatusOK, "Edit adjustment", `name="direction" value="added" checked`, `name="amount" value="100"`)
	// It should have been a quick −: 100 ml taken away.
	expect(t, a.postV(edit, url.Values{"direction": {"removed"}, "amount": {"100"}, "amount_unit": {"ml"}, "occurred_on": {"2026-10-29"}, "note": {"Quick adjust"}}),
		http.StatusSeeOther)
	if it, _ := a.store.GetItem(ctx, oil); it.Quantity != 425 {
		t.Errorf("oil = %v, want 425", it.Quantity)
	}
}

// An item's activity is on its page, in pages of its own; Activity shows
// every item's, whatever its address asks.
func TestItemActivityPages(t *testing.T) {
	a := newApp(t)
	a.seed()
	useSettings(t, func(s *stock.Settings) { s.ItemPageSize, s.ActivityPageSize = 10, 20 })
	pads := itemID(t, a.store, "Rear Brake")
	for i := range 21 { // with the starting stock, 22
		on := time.Date(2026, 10, 1+i, 0, 0, 0, 0, time.UTC)
		if err := a.store.AddMovement(t.Context(), stock.MovementInput{ItemID: pads, Kind: stock.MoveBought, Delta: 1, OccurredOn: &on, Note: fmt.Sprintf("Buy %d.", i)}); err != nil {
			t.Fatal(err)
		}
	}
	item := itemPath(pads)
	link := func(query, to string) string { return `href="` + item + query + `#history">` + to }
	older := func(query string) string { return link(query, "Older <svg") }
	newer := func(query string) string { return `href="` + item + query + `#history"><svg` }
	for _, c := range []struct {
		query     string
		has, lack []string
		rows      int
	}{
		{"", []string{"<span>22 changes</span>", older("?page=2")}, []string{"> Newer</a>", "All activity", "Buy 9."}, 10},
		{"?page=2", []string{"<span>22 changes</span>", "Buy 9.", newer(""), older("?page=3")}, []string{"Buy 20."}, 10},
		{"?page=3", []string{newer("?page=2")}, []string{"Older <svg", "Buy 9."}, 2},
		// Past the end, as after deleting the only one on the last page.
		{"?page=9", []string{newer("?page=2")}, []string{"Older <svg"}, 2},
		{"?page=2&sort=change", []string{newer("?sort=change"), older("?page=3&amp;sort=change")}, nil, 10},
	} {
		rec := a.get(item + c.query)
		expect(t, rec, http.StatusOK, c.has...)
		expectNot(t, rec, c.lack...)
		_, history, _ := strings.Cut(rec.Body.String(), `id="history"`)
		if n := strings.Count(table(history), "<tr>") - 1; n != c.rows {
			t.Errorf("%q: %d rows, want %d", c.query, n, c.rows)
		}
	}
	// One page needs no pager.
	expectNot(t, a.get(itemPath(itemID(t, a.store, "Silkolene"))), `class="pager`)
	// A refused form shows the newest page again; its pager leads to the
	// item's own address, not the form's.
	rec := a.post(item+"/movements", url.Values{"kind": {"used"}, "amount": {"999"}})
	expect(t, rec, http.StatusUnprocessableEntity, older("?page=2"))
	expectNot(t, rec, "> Newer</a>")
	// Two full pages: no third.
	useSettings(t, func(s *stock.Settings) { s.ItemPageSize, s.ActivityPageSize = 11, 20 })
	rec = a.get(item + "?page=2")
	expect(t, rec, http.StatusOK, newer(""))
	expectNot(t, rec, "Older <svg")
	// Deleting the only change of the last page, from that page, goes back
	// to what is the last page now.
	useSettings(t, func(s *stock.Settings) { s.ItemPageSize, s.ActivityPageSize = 21, 20 })
	expect(t, a.get(item+"?page=2"), http.StatusOK, newer(""))
	moves, err := a.store.ListMovements(t.Context(), store.MovementFilter{ItemID: pads, Kind: stock.MoveBought})
	if err != nil || len(moves) != 21 {
		t.Fatal(len(moves), err)
	}
	last := moves[len(moves)-1]
	rec = a.post("/movements/"+itoa(last.ID)+"/delete", url.Values{"version": {fmt.Sprint(last.Version)}, "back": {item + "?page=2#history"}})
	expect(t, rec, http.StatusSeeOther)
	rec = a.get(strings.TrimSuffix(rec.Header().Get("Location"), "#history"))
	expect(t, rec, http.StatusOK, "<span>21 changes</span>", "Buy 20.")
	expectNot(t, rec, `class="pager`)
	useSettings(t, func(s *stock.Settings) { s.ActivityPageSize = 20 })

	rec = a.get("/activity?item=" + itoa(pads))
	expect(t, rec, http.StatusOK, "<title>Activity ·", "All vehicles", `href="/activity?page=2"`, `href="/activity/export.csv"`)
	expectNot(t, rec, "item=")
	if n := strings.Count(a.get("/activity/export.csv?item="+itoa(pads)).Body.String(), "Silkolene"); n != 1 {
		t.Errorf("the CSV has %d changes of another item, want 1", n)
	}
}

func TestActivityYearFilter(t *testing.T) {
	a := newApp(t) // the app's day is 29 Oct 2026
	k390, _ := a.seed()
	ctx := context.Background()
	oil := itemID(t, a.store, "Silkolene")
	for _, c := range []struct {
		on   time.Time
		note string
	}{{time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), "New Year's Eve"}, {time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), "New Year's Day"}} {
		if err := a.store.AddMovement(ctx, stock.MovementInput{ItemID: oil, Kind: stock.MoveBought, Delta: 1, TotalPrice: ptr(5.0), Note: c.note, OccurredOn: &c.on}); err != nil {
			t.Fatal(err)
		}
	}

	page := a.get("/activity?kind=bought&year=2026")
	expect(t, page, http.StatusOK, "New Year&#39;s Day", "<span>What you bought in 2026, newest first.</span>",
		// The year picker: its years, this one chosen, keeping the kind.
		`<select class="input" id="year" name="year" data-submit-on-change>`, `<option value="">All years</option>`,
		`<option value="2026" selected>2026</option>`, `<option value="2025">2025</option>`,
		`<input type="hidden" name="kind" value="bought">`,
		// The kind chips, the CSV and the column headers keep the year.
		`href="/activity?kind=used&amp;year=2026"`, `href="/activity?year=2026">All types</a>`,
		`href="/activity/export.csv?kind=bought&amp;year=2026"`, `&amp;year=2026" interestfor="hint-`,
		// Neither General nor a vehicle is on; a vehicle's year may have none.
		`href="/activity?general=1&amp;kind=bought"`)
	expectNot(t, page, "New Year&#39;s Eve", `name="year" value=`)
	// Taking the picked vehicle off keeps the year, as taking a type off does.
	expect(t, a.get("/activity?v="+itoa(k390)+"&kind=bought&year=2026"), http.StatusOK, `<a class="chip chip-toggle active" href="/activity?kind=bought&amp;year=2026" aria-current="page"`)
	// So do taking General off, and All vehicles.
	expect(t, a.get("/activity?general=1&kind=bought&year=2026"), http.StatusOK, `<a class="chip chip-toggle active" href="/activity?kind=bought&amp;year=2026" aria-current="page"`,
		`href="/activity?kind=bought&amp;year=2026">All vehicles</a>`)
	csv := a.get("/activity/export.csv?kind=bought&year=2026").Body.String()
	if !strings.Contains(csv, "New Year's Day") || strings.Contains(csv, "New Year's Eve") {
		t.Errorf("csv of 2026 = %q", csv)
	}

	// All years, as the picker sends it, or not a year: every year.
	for _, q := range []string{"year=", "year=nope"} {
		expect(t, a.get("/activity?kind=bought&"+q), http.StatusOK, "New Year&#39;s Eve", "New Year&#39;s Day", `<option value="2026">2026</option>`)
	}
	// A year with nothing yet is still offered; Clear filters drops both.
	expect(t, a.get("/activity?kind=bought&year=2027"), http.StatusOK, `<option value="2027" selected>2027</option>`, "Nothing matches<",
		`<a class="btn btn-primary" href="/activity">`)
	// CSV is off with nothing to export; past the end, it has the earlier pages.
	off := `<button class="btn" type="button" disabled>`
	expect(t, a.get("/activity?kind=bought&year=2027"), http.StatusOK, off)
	expect(t, a.get("/activity?kind=adjusted&year=2025"), http.StatusOK, off)
	expectNot(t, a.get("/activity?kind=bought&year=2026&page=9"), off)
	expect(t, a.get("/activity?kind=bought&year=2027&page=9"), http.StatusOK, off)
}

// An archived item's stock changes can't be edited, so nothing offers it.
func TestArchivedItemsChangesHaveNoPencil(t *testing.T) {
	a := newApp(t)
	a.seed()
	pads := itemID(t, a.store, "Rear Brake")
	for _, archived := range []bool{false, true} {
		if archived {
			if _, err := a.store.ArchiveItem(t.Context(), pads, cur(t, a.store, store.WhatItem, pads)); err != nil {
				t.Fatal(err)
			}
		}
		for _, page := range []string{itemPath(pads), "/activity"} {
			row := `aria-label="Edit the starting stock of `
			rec := a.get(page)
			want := map[bool]int{false: 1, true: 0}[archived]
			if page == "/activity" {
				want += 5 // the other items'
			}
			if n := strings.Count(rec.Body.String(), row); n != want {
				t.Errorf("%s (archived %v): %d pencils, want %d", page, archived, n, want)
			}
		}
	}
}

// The line under Activity's title says what the filters leave.
func TestActivityLine(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	v := "v=" + itoa(k390)
	const tagged, fits = "the items tagged with KTM 390 (shared ones too)", "the items that fit KTM 390 (General too)"
	const own = ", counting only its own services"
	for query, want := range map[string]string{
		"":                            "Every change to your stock",
		"kind=bought":                 "What you bought",
		"kind=used":                   "What you used outside services",
		"kind=service":                "What services took",
		"kind=adjusted&year=2026":     "Every adjustment to your stock in 2026",
		"kind=starting":               "The stock you started with",
		v:                             "Every change to " + tagged + own,
		v + "&kind=bought&year=2026":  "Every purchase of " + tagged + " in 2026",
		v + "&kind=service":           "What KTM 390&#39;s services took",
		v + "&general=1&kind=used":    "Every use outside services of " + fits,
		"general=1":                   "Every change to the stock that fits no vehicle",
		"general=1&kind=adjusted":     "Every adjustment to the stock that fits no vehicle",
		v + "&general=1&kind=service": "What KTM 390&#39;s services took",
	} {
		rec := a.get("/activity?" + query)
		if !strings.Contains(rec.Body.String(), "<span>"+want+", newest first.</span>") {
			t.Errorf("%q: the line isn't %q", query, want)
		}
	}
}

func TestSupplierSuggestions(t *testing.T) {
	a := newApp(t)

	// In a fresh app, suppliers datalist exists and is empty.
	expect(t, a.get("/items/new"), http.StatusOK, `<datalist id="suppliers"></datalist>`)

	// Create an item with a purchase from "Asfalt Uscat".
	rec := a.post("/items", url.Values{
		"name":        {"Brake Cleaner"},
		"unit":        {"piece"},
		"quantity":    {"2"},
		"supplier":    {"Asfalt Uscat"},
		"total_price": {"9.90"},
		"bought_on":   {"2026-10-29"},
	})
	expect(t, rec, http.StatusSeeOther)
	itemPath := rec.Header().Get("Location")

	// /items/new now suggests Asfalt Uscat.
	expect(t, a.get("/items/new"), http.StatusOK, `<datalist id="suppliers"><option value="Asfalt Uscat"></datalist>`)

	// Item page Bought tab (bought-fields) suggests Asfalt Uscat.
	expect(t, a.get(itemPath), http.StatusOK, `<datalist id="suppliers-bought"><option value="Asfalt Uscat"></datalist>`)

	// Movement edit form suggests Asfalt Uscat.
	moves, err := a.store.ListMovements(context.Background(), store.MovementFilter{Kind: stock.MoveBought})
	if err != nil || len(moves) == 0 {
		t.Fatalf("expected purchase movement: %v (err %v)", moves, err)
	}
	expect(t, a.get("/movements/"+itoa(moves[0].ID)+"/edit"), http.StatusOK,
		`<datalist id="suppliers"><option value="Asfalt Uscat"></datalist>`)

	// Shopping Bought form for an item in stock suggests Asfalt Uscat.
	items, err := a.store.ListItems(context.Background(), store.ItemFilter{})
	if err != nil || len(items) == 0 {
		t.Fatal(err)
	}
	entryID, err := a.store.AddShopping(context.Background(), stock.ShoppingInput{ItemID: &items[0].ID, Quantity: ptr(1.0)})
	if err != nil {
		t.Fatal(err)
	}
	expect(t, a.get("/shopping/"+itoa(entryID)+"/bought"), http.StatusOK,
		`<datalist id="suppliers"><option value="Asfalt Uscat"></datalist>`)
}

// The edit page of a stock change names its item as a badge (opening in a
// new tab, so what was typed stays) and shows the item's stock now, which
// saving changes by the difference.
func TestMovementEditHeader(t *testing.T) {
	a := newApp(t)
	a.seed()
	oil := itemID(t, a.store, "Silkolene")
	expect(t, a.post("/items/"+itoa(oil)+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "amount_unit": {"l"}}), http.StatusSeeOther)
	moves, err := a.store.ListMovements(context.Background(), store.MovementFilter{ItemID: oil, Kind: stock.MoveBought})
	if err != nil || len(moves) != 1 {
		t.Fatalf("purchases = %v, %v", moves, err)
	}
	page := a.get("/movements/" + itoa(moves[0].ID) + "/edit")
	// A plain label: on a form, nothing in the header is a link.
	const itemBadge = `<span class="badge badge-muted"><svg class="icon" aria-hidden="true"><use href="#i-package"></use></svg> Silkolene`
	expect(t, page, http.StatusOK, "<h1>Edit purchase</h1>",
		itemBadge,
		"<span class=\"badge badge-muted\" data-stock-level=\"ok\">1\u202f525 ml in stock</span>", "<span>Saving adjusts the stock by the difference.</span>")
	expectNot(t, page, `target="_blank"`)
	body := page.Body.String()
	if i, j := strings.Index(body, itemBadge), strings.Index(body, "in stock</span>"); i < 0 || j < i {
		t.Error("the item badge should come before the stock badge")
	}
}

// TestActivityCSVFaded: Activity's CSV is a link when there is something to
// export, on any page, and faded when the filters find nothing.
func TestActivityCSVFaded(t *testing.T) {
	a := newApp(t)
	off := `<button class="btn" type="button" disabled><svg class="icon" aria-hidden="true"><use href="#i-download"></use></svg> CSV</button>`
	faded := func(path string) {
		t.Helper()
		rec := a.get(path)
		expect(t, rec, http.StatusOK, off)
		expectNot(t, rec, "/activity/export.csv")
	}
	faded("/activity")
	a.seed()
	expect(t, a.get("/activity"), http.StatusOK, `href="/activity/export.csv"`)
	expectNot(t, a.get("/activity"), off)
	faded("/activity?kind=bought")
	faded("/activity?kind=bought&page=2")
	expect(t, a.get("/activity?page=99"), http.StatusOK, `href="/activity/export.csv"`) // the earlier ones
}

// TestMovementEditLayout: the edit form's fields on the form's four
// columns. A purchase or starting stock has five: Amount and Total price
// half a row each, then Shop, the day and a wide Note; a use's three give
// its Note two columns; an adjustment's four take one each.
func TestMovementEditLayout(t *testing.T) {
	a := newApp(t)
	a.seed()
	oil := itemID(t, a.store, "Silkolene")
	path := "/items/" + itoa(oil)
	for _, kind := range []string{"bought", "used", "adjusted"} {
		expect(t, a.post(path+"/movements", url.Values{"kind": {kind}, "amount": {"25"}, "amount_unit": {"ml"}}), http.StatusSeeOther)
	}
	moves, err := a.store.ListMovements(context.Background(), store.MovementFilter{ItemID: oil})
	if err != nil {
		t.Fatal(err)
	}
	// Each field's width class, by its input's id, in page order.
	widths := func(body string, ids ...string) string {
		var out []string
		for _, id := range ids {
			i := strings.Index(body, `id="`+id+`"`)
			j := strings.LastIndex(body[:max(i, 0)], `class="field`)
			if i < 0 || j < 0 {
				out = append(out, id+" missing")
				continue
			}
			class := body[j+len(`class="`):]
			class = class[:strings.Index(class, `"`)]
			w := "1"
			for _, span := range []string{"span-2", "span-all"} {
				if strings.Contains(class, span) {
					w = span
				}
			}
			out = append(out, id+" "+w)
		}
		return strings.Join(out, ", ")
	}
	want := map[stock.MovementKind]string{
		stock.MoveStarting: "amount span-2, total_price span-2, supplier 1, occurred_on 1, note span-2",
		stock.MoveBought:   "amount span-2, total_price span-2, supplier 1, occurred_on 1, note span-2",
		stock.MoveUsed:     "amount 1, occurred_on 1, note span-2",
		stock.MoveAdjusted: "amount 1, occurred_on 1, note 1",
	}
	seen := map[stock.MovementKind]bool{}
	for _, m := range moves {
		w, ok := want[m.Kind]
		if !ok || seen[m.Kind] {
			continue
		}
		seen[m.Kind] = true
		ids := []string{"amount", "total_price", "supplier", "occurred_on", "note"}
		if m.Kind == stock.MoveUsed || m.Kind == stock.MoveAdjusted {
			ids = []string{"amount", "occurred_on", "note"}
		}
		rec := a.get("/movements/" + itoa(m.ID) + "/edit")
		expect(t, rec, http.StatusOK)
		if got := widths(rec.Body.String(), ids...); got != w {
			t.Errorf("%s: %s, want %s", m.Kind, got, w)
		}
	}
	if len(seen) != len(want) {
		t.Errorf("kinds edited: %v", seen)
	}
}

// A part used in a service and bought for it the same day, the purchase
// logged after the service: on the item page and in Activity the purchase
// is the older of the two (newest first: under the service's part; oldest
// first: above it).
func TestSameDayBoughtBeforeUsed(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	pads := itemID(t, a.store, "Rear Brake")
	item := "/items/" + itoa(pads)
	expect(t, a.post("/services", url.Values{"odometer": {"10000"}, "vehicle_id": {itoa(k390)}, "title": {"Brake pads"},
		"performed_on": {"2026-10-29"}, "part_item": {itoa(pads)}, "part_qty": {"1"}}), http.StatusSeeOther)
	expect(t, a.post(item+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "amount_unit": {"pcs"},
		"total_price": {"30"}, "supplier": {"Moto24"}, "occurred_on": {"2026-10-29"}}), http.StatusSeeOther)

	const used, bought = "Used in this service", `Bought <span class="muted small">· Moto24</span>`
	order := func(path string, first, second string) {
		t.Helper()
		rec := a.get(path)
		expect(t, rec, http.StatusOK, first, second)
		body := rec.Body.String()
		if strings.Index(body, first) > strings.Index(body, second) {
			t.Errorf("%s: %q comes after %q", path, first, second)
		}
	}
	order(item, used, bought)
	order("/activity", used, bought)
	order("/activity?sort=date&dir=asc", bought, used)
}
