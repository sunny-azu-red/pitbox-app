package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

// buy records a purchase on the item's page, as its form does.
func buy(t *testing.T, a *testApp, item, day, amount, total, shop string) {
	t.Helper()
	form := url.Values{"kind": {"bought"}, "amount": {amount}, "occurred_on": {day}, "supplier": {shop}}
	if total != "" {
		form.Set("total_price", total)
	}
	expect(t, a.post(item+"/movements", form), http.StatusSeeOther)
}

var (
	priceTags  = regexp.MustCompile(`<svg class="icon".*?</svg>|<[^>]*>`)
	priceSpace = regexp.MustCompile(`\s+`)
	priceDots  = regexp.MustCompile(`(?s)class="graph-mark price-dot([^"]*)"[^>]*data-cents="(\d+)"`)
)

// prices is what an item's Prices card says, "" without one: its text up to
// the graph, and the dots of the timeline and of each shop ("1650", the last
// one "1780*").
func prices(t *testing.T, rec *httptest.ResponseRecorder) (says, view, line string, shops []string) {
	t.Helper()
	expect(t, rec, http.StatusOK)
	_, card, ok := strings.Cut(rec.Body.String(), `<section class="prices" data-view="`)
	if !ok {
		return "", "", "", nil
	}
	view, card, _ = strings.Cut(card, `">`)
	card, _, _ = strings.Cut(card, "</section>")
	head, graph, _ := strings.Cut(card, `<div class="graph">`)
	says = strings.TrimSpace(priceSpace.ReplaceAllString(priceTags.ReplaceAllString(head, " "), " "))
	dots := func(s string) string {
		var out []string
		for _, m := range priceDots.FindAllStringSubmatch(s, -1) {
			if strings.Contains(m[1], "last") {
				m[2] += "*"
			}
			out = append(out, m[2])
		}
		return strings.Join(out, " ")
	}
	graph, rows, _ := strings.Cut(graph, `<ul class="price-shops">`)
	for _, row := range strings.Split(rows, `<div class="price-shop"><strong>`)[1:] {
		name, _, _ := strings.Cut(row, "<")
		shops = append(shops, name+": "+dots(row))
	}
	return says, view, dots(graph), shops
}

// lastPrice is the facts' Last price, "" without one.
func lastPrice(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	expect(t, rec, http.StatusOK)
	_, fact, _ := strings.Cut(rec.Body.String(), "<dt>Last price</dt>")
	fact, _, _ = strings.Cut(fact, "</dd>")
	return strings.TrimSpace(priceSpace.ReplaceAllString(priceTags.ReplaceAllString(fact, " "), " "))
}

// From the first purchase, a fact, to the card with the second and its switch
// with a second shop, and through fixing a price, deleting a purchase and Undo.
func TestItemPrices(t *testing.T) {
	a := newApp(t)
	made := a.post("/items", url.Values{"name": {"Motor oil"}, "unit": {"ml"}, "quantity": {"4"}, "quantity_unit": {"l"},
		"total_price": {"62"}, "supplier": {"Moto24"}, "bought_on": {"2025-03-14"}})
	expect(t, made, http.StatusSeeOther)
	item := made.Header().Get("Location")
	is := func(what, wantSays, wantLine string, wantShops ...string) {
		t.Helper()
		page := a.get(item)
		if got := lastPrice(t, page); got != "" {
			t.Errorf("%s: the facts say %q beside the card", what, got)
		}
		says, view, line, shops := prices(t, page)
		if says != wantSays || line != wantLine || view != "timeline" || strings.Join(shops, "\n") != strings.Join(wantShops, "\n") {
			t.Errorf("%s:\n%q, %s\n%q\n%q\nwant\n%q\n%q\n%q", what, says, view, line, shops, wantSays, wantLine, wantShops)
		}
	}
	// Bought once there is nothing to compare: no card, the price in the facts.
	once := func(what, want string) {
		t.Helper()
		page := a.get(item)
		if says, _, _, _ := prices(t, page); says != "" {
			t.Errorf("%s: a card, %q", what, says)
		}
		if got := lastPrice(t, page); got != want {
			t.Errorf("%s: the facts say %q, want %q", what, got, want)
		}
	}
	once("bought once", "15.50 EUR / L")
	// A gift is no second price.
	buy(t, a, item, "2025-03-15", "1000", "0", "Dealer")
	once("bought once, and one free", "15.50 EUR / L")

	// Twice at one shop, whatever the case: a line, and no switch.
	buy(t, a, item, "2025-10-02", "2000", "33", "moto24")
	is("bought twice", "Prices · 2 purchases Last 16.50 EUR / L"+
		" Lowest 15.50 EUR / L Average 15.83 EUR / L", "1550 1650*")

	// Free or without a price: not on the card, still in Activity.
	buy(t, a, item, "2025-10-03", "1000", "0", "Dealer")
	buy(t, a, item, "2025-10-04", "1000", "", "Louis")
	is("one free and one without a price", "Prices · 2 purchases Last 16.50 EUR / L"+
		" Lowest 15.50 EUR / L Average 15.83 EUR / L", "1550 1650*")
	expect(t, a.get(item), http.StatusOK, "Dealer", "Louis")

	// A second shop brings the switch and its rows, the lowest last price first.
	buy(t, a, item, "2026-02-20", "4000", "59.60", "FC-Moto")
	withShops := "Prices · 3 purchases Timeline Shops Last 14.90 EUR / L" +
		" Lowest 14.90 EUR / L Average 15.46 EUR / L"
	is("a second shop", withShops, "1550 1650 1490*", "FC-Moto: 1490*", "Moto24: 1550 1650*")

	// Fixing its price moves the dot; back as it was.
	moves, err := a.store.ListMovements(context.Background(), store.MovementFilter{ItemID: mustID(t, item)})
	if err != nil {
		t.Fatal(err)
	}
	var fc string
	for _, m := range moves {
		if m.Supplier == "FC-Moto" {
			fc = "/movements/" + itoa(m.ID)
		}
	}
	fix := func(total string) {
		t.Helper()
		expect(t, a.postV(fc, url.Values{"amount": {"4000"}, "amount_unit": {"ml"}, "total_price": {total}, "supplier": {"FC-Moto"}, "occurred_on": {"2026-02-20"}}), http.StatusSeeOther)
	}
	fix("71.20")
	is("a fixed price", "Prices · 3 purchases Timeline Shops Last 17.80 EUR / L"+
		" Lowest 15.50 EUR / L Average 16.62 EUR / L", "1550 1650 1780*", "Moto24: 1550 1650*", "FC-Moto: 1780*")
	// To 0, it leaves the card.
	fix("0")
	is("a price fixed to 0", "Prices · 2 purchases Last 16.50 EUR / L"+
		" Lowest 15.50 EUR / L Average 15.83 EUR / L", "1550 1650*")
	fix("59.60")
	is("the price put back", withShops, "1550 1650 1490*", "FC-Moto: 1490*", "Moto24: 1550 1650*")

	// Deleted, it goes, and the switch with it; Undo brings both back.
	gone := a.postV(fc+"/delete", nil)
	expect(t, gone, http.StatusSeeOther)
	is("a deleted purchase", "Prices · 2 purchases Last 16.50 EUR / L"+
		" Lowest 15.50 EUR / L Average 15.83 EUR / L", "1550 1650*")
	expect(t, a.post("/trash/"+itoa(flashOf(t, gone).Undo)+"/restore", nil), http.StatusSeeOther)
	is("Undo", withShops, "1550 1650 1490*", "FC-Moto: 1490*", "Moto24: 1550 1650*")

	// Down to one, the fact is back; Undo brings the card back.
	expect(t, a.postV(fc+"/delete", nil), http.StatusSeeOther)
	for _, m := range moves {
		if m.Delta == 2000 {
			gone = a.postV("/movements/"+itoa(m.ID)+"/delete", nil)
			expect(t, gone, http.StatusSeeOther)
		}
	}
	once("one left", "15.50 EUR / L")
	expect(t, a.postV(item+"/archive", nil), http.StatusSeeOther)
	once("one left, archived", "15.50 EUR / L")
	expect(t, a.postV(item+"/restore", nil), http.StatusSeeOther)
	expect(t, a.post("/trash/"+itoa(flashOf(t, gone).Undo)+"/restore", nil), http.StatusSeeOther)
	is("Undo to two", "Prices · 2 purchases Last 16.50 EUR / L"+
		" Lowest 15.50 EUR / L Average 15.83 EUR / L", "1550 1650*")
	buy(t, a, item, "2026-02-20", "4000", "59.60", "FC-Moto")

	// Archived, the item keeps what it cost.
	expect(t, a.postV(item+"/archive", nil), http.StatusSeeOther)
	is("archived", withShops, "1550 1650 1490*", "FC-Moto: 1490*", "Moto24: 1550 1650*")
}

// Each dot says its price, day, amount, shop and total, for whoever can't
// see where it is; the lowest and the last are told apart from the rest.
func TestItemPricesDots(t *testing.T) {
	a := newApp(t)
	item := "/items/" + itoa(a.newItem(stock.ItemInput{Name: "Brake Pads", Unit: stock.UnitPiece}))
	buy(t, a, item, "2025-12-30", "2", "50", "")
	buy(t, a, item, "2026-01-02", "1", "1240", "Müller & Söhne")
	body := a.get(item).Body.String()
	for _, want := range []string{
		`<span class="sr-only">25.00 EUR / piece, 30 Dec 2025</span>`, `-text">2 pcs for 50.00 EUR</span>`,
		"\u202f240.00 EUR / piece, 2 Jan 2026</span>", `-text">1 pcs from Müller &amp; Söhne for 1` + "\u202f240.00 EUR</span>",
		`price-dot keep" type="button" data-day="0"`, `price-dot last keep" type="button" data-day="3"`, `data-year="2025"`, `data-year="2026"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q", want)
		}
	}
	// One shop and a purchase without: nothing to compare, no switch.
	if _, _, _, shops := prices(t, a.get(item)); shops != nil {
		t.Errorf("shops %q", shops)
	}
	buy(t, a, item, "2026-01-05", "1", "30", "Louis")
	if _, _, _, shops := prices(t, a.get(item)); len(shops) != 3 || shops[0] != "No shop: 2500*" {
		t.Errorf("shops %q, want three, No shop first", shops)
	}
}

// The switch is this device's choice, kept in a cookie as History's is, and
// an item bought at one shop is on the timeline whatever it says.
func TestPricesView(t *testing.T) {
	a := newApp(t)
	rec := a.post("/prices-view", url.Values{"view": {"shops"}}, "HX-Request", "true")
	expect(t, rec, http.StatusNoContent)
	if c := rec.Result().Cookies(); len(c) != 1 || c[0].Name != "prices_view" || c[0].Value != "shops" || c[0].MaxAge < 300*24*60*60 {
		t.Fatalf("cookies %+v", c)
	}
	expect(t, a.post("/prices-view", url.Values{"view": {"shops"}}), http.StatusSeeOther)
	for _, v := range []string{"timeline", "distance"} {
		if c := a.post("/prices-view", url.Values{"view": {v}}).Result().Cookies(); len(c) != 1 || c[0].MaxAge >= 0 {
			t.Errorf("%s: cookies %+v, want it forgotten", v, c)
		}
	}
	item := "/items/" + itoa(a.newItem(stock.ItemInput{Name: "Brake Pads", Unit: stock.UnitPiece}))
	on := func(cookie string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, item, nil)
		req.AddCookie(&http.Cookie{Name: "prices_view", Value: cookie})
		_, view, _, _ := prices(t, a.do(req))
		return view
	}
	buy(t, a, item, "2026-01-02", "1", "25", "Moto24")
	buy(t, a, item, "2026-02-02", "1", "26", "Moto24")
	if got := on("shops"); got != "timeline" {
		t.Errorf("one shop: %s", got)
	}
	buy(t, a, item, "2026-03-02", "1", "27", "Louis")
	for cookie, want := range map[string]string{"shops": "shops", "": "timeline", "distance": "timeline"} {
		if got := on(cookie); got != want {
			t.Errorf("cookie %q: %s, want %s", cookie, got, want)
		}
	}
}

// The price is per the unit the item is shown in, and "worth about" counts
// it as the CSV does: 6 for 10.35 leaves one worth 1.73, not 1.72.
func TestItemPricesUnitAndWorth(t *testing.T) {
	a := newApp(t)
	oil := "/items/" + itoa(a.newItem(stock.ItemInput{Name: "Gear Oil", Unit: stock.UnitFlOz, ShownIn: "gal"}))
	expect(t, a.post(oil+"/movements", url.Values{"kind": {"bought"}, "amount": {"64"}, "amount_unit": {"floz"}, "total_price": {"30"}, "occurred_on": {"2026-10-01"}}), http.StatusSeeOther)
	if got := lastPrice(t, a.get(oil)); got != "60.00 EUR / gal" {
		t.Errorf("shown in gal: %q", got)
	}
	bolt := "/items/" + itoa(a.newItem(stock.ItemInput{Name: "Bolt", Unit: stock.UnitPiece}))
	buy(t, a, bolt, "2026-10-01", "6", "10.35", "")
	expect(t, a.post(bolt+"/movements", url.Values{"kind": {"used"}, "amount": {"5"}, "occurred_on": {"2026-10-02"}}), http.StatusSeeOther)
	expect(t, a.get(bolt), http.StatusOK, "worth about 1.73 EUR")
	expect(t, a.get("/stock/export.csv"), http.StatusOK, ",piece,1.73,2026-10-01")
}

// Zip ties at a cent or less are priced per 100 pieces in the facts, on the card, its dots
// and both CSVs, and per piece again once one costs 0.10.
func TestPricesPer100Pieces(t *testing.T) {
	useSettings(t, func(*stock.Settings) {})
	a := newApp(t)
	rec := a.post("/items", url.Values{"name": {"Cable Tie"}, "unit": {"piece"}, "quantity": {"0"}})
	expect(t, rec, http.StatusSeeOther)
	item := rec.Header().Get("Location")
	buy(t, a, item, "2026-10-01", "1000", "7", "Moto24")
	if got := lastPrice(t, a.get(item)); got != "0.70 EUR / 100 pcs" {
		t.Errorf("bought once the facts say %q", got)
	}
	buy(t, a, item, "2026-10-11", "1000", "12", "Louis")
	buy(t, a, item, "2026-10-20", "500", "7", "Moto24")
	page := a.get(item)
	if says, _, line, _ := prices(t, page); !strings.Contains(says, "1.40 EUR / 100 pcs") || !strings.Contains(says, "0.70 EUR / 100 pcs") || line != "70 120 140*" {
		t.Errorf("the card says %q, its dots %q", says, line)
	}
	expect(t, a.get("/stock/export.csv"), http.StatusOK, ",1.40,100 pcs,35.00,2026-10-20,Moto24")
	expect(t, a.get("/activity/export.csv"), http.StatusOK, ",7.00,0.70,100 pcs,Moto24,", ",12.00,1.20,100 pcs,Louis,")

	buy(t, a, item, "2026-10-21", "10", "1", "Louis")
	if says, _, line, _ := prices(t, a.get(item)); !strings.Contains(says, "0.10 EUR / piece") || strings.Contains(says, "100 pcs") || line != "1 1 1 10*" {
		t.Errorf("at 0.10 each the card says %q, its dots %q", says, line)
	}
}
