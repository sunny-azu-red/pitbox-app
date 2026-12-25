package web

import (
	"cmp"
	"context"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

func TestDashboardSpentThisYear(t *testing.T) {
	a := newApp(t) // the app's day is 29 Oct 2026
	ctx := context.Background()
	k390, k1290 := a.seed()
	oil := itemID(t, a.store, "Silkolene")
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		on    time.Time
		price float64
	}{{day(2025, 12, 31), 7}, {day(2026, 1, 1), 20}} {
		if err := a.store.AddMovement(ctx, stock.MovementInput{ItemID: oil, Kind: stock.MoveBought, Delta: 1, TotalPrice: ptr(c.price), OccurredOn: &c.on}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.store.CreateService(ctx, stock.ServiceInput{Odometer: ptr(10000), VehicleID: k390, Title: "Chain", PerformedOn: day(2026, 3, 1), LaborCost: ptr(30.0)}); err != nil {
		t.Fatal(err)
	}

	oring := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	if err := a.store.AddMovement(ctx, stock.MovementInput{ItemID: itemID(t, a.store, "Oil Filter O-Ring"), Kind: stock.MoveBought, Delta: 1, TotalPrice: ptr(3.0), OccurredOn: &oring}); err != nil {
		t.Fatal(err)
	}

	// This year's purchases and labour, not last year's; the tile opens the
	// Garage's Spending of the year, whose total it is.
	spent := func(rec *httptest.ResponseRecorder) (href, amount string) {
		m := regexp.MustCompile(`<a class="card tile" href="([^"]*)"><span class="label">[^\n]*?</svg> Spent in 2026</span><span class="value money" style="--n: \d+; --c: 3">([^<]*) <span class="tile-notes"><span>EUR</span> </span></span>`).FindStringSubmatch(rec.Body.String())
		if m == nil {
			t.Fatal("no Spent in 2026 tile")
		}
		return html.UnescapeString(m[1]), m[2]
	}
	opens := func(href string) string {
		path, _, _ := strings.Cut(href, "#") // a browser keeps that part to itself
		return spendingCard(a.get(path))
	}
	rec := a.get("/")
	if href, amount := spent(rec); href != "/garage?year=2026#spending" || amount != "53.00" {
		t.Errorf("tile: %s, %s", href, amount)
	} else if got := opens(href); !strings.HasSuffix(got, "Total 23.00 30.00 53.00") {
		t.Errorf("it opens: %s", got)
	}
	// A vehicle's: its own cost, without what is shared, on its page.
	for _, get := range []func() *httptest.ResponseRecorder{
		func() *httptest.ResponseRecorder { return a.get("/?v=" + itoa(k390)) },
		func() *httptest.ResponseRecorder { return a.getWorking("/?v="+itoa(k390), itoa(k390)) },
	} {
		if href, amount := spent(get()); href != vehiclePath(k390)+"#spending" || amount != "50.00" {
			t.Errorf("KTM 390's tile: %s, %s", href, amount)
		} else if got := opens(href); !strings.Contains(got, "2026 20.00 30.00 50.00") {
			t.Errorf("it opens: %s", got)
		}
	}
	if href, amount := spent(a.get("/?v=" + itoa(k1290))); href != vehiclePath(k1290)+"#spending" || amount != "0.00" {
		t.Errorf("KTM 1290's tile: %s, %s", href, amount)
	}
	expect(t, a.get(vehiclePath(k1290)), http.StatusOK, `id="spending"`, "Nothing spent yet")

	// The stock value opens what is in stock.
	expect(t, rec, http.StatusOK, `<a class="card tile" href="/stock?instock=1">`)
}

// Recent activity says where a change came from: the shop, or the service
// that took the part, which has no price of its own.
func TestDashboardRecentActivity(t *testing.T) {
	useSettings(t, func(s *stock.Settings) { s.DashboardRows = 10 })
	a := newApp(t)
	k390, _ := a.seed()
	oil := itemID(t, a.store, "Silkolene")
	expect(t, a.post(itemPath(oil)+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "amount_unit": {"l"}, "total_price": {"24.90"}, "supplier": {"Moto24"}, "occurred_on": {"2026-10-28"}}), http.StatusSeeOther)
	expect(t, a.post("/services", url.Values{"vehicle_id": {itoa(k390)}, "title": {"Oil change"}, "performed_on": {"2026-10-28"}, "odometer": {"10000"},
		"part_item": {itoa(oil)}, "part_qty": {"100"}, "part_unit": {"ml"}}), http.StatusSeeOther)
	expect(t, a.get("/"), http.StatusOK, `<span class="meta">Bought · Moto24 · 24.90 EUR · yesterday</span>`, `<span class="meta">Used in service · Oil change · yesterday</span>`)
}

// Upcoming service shows every kit that is overdue or due soon, however
// many, then what comes next up to the number of rows.
func TestUpcomingShown(t *testing.T) {
	kits := func(overdue, soon, ok int) (out []kitView) {
		for state, n := range map[stock.DueState]int{stock.DueOverdue: overdue, stock.DueSoon: soon, stock.DueOK: ok} {
			for range n {
				out = append(out, kitView{Due: stock.Due{State: state}})
			}
		}
		slices.SortStableFunc(out, func(a, b kitView) int { return cmp.Compare(a.Due.State.Rank(), b.Due.State.Rank()) })
		return out
	}
	for _, c := range []struct{ overdue, soon, ok, want int }{{0, 0, 0, 0}, {1, 0, 2, 3}, {2, 1, 9, 6}, {4, 2, 3, 6}, {5, 3, 4, 8}, {9, 0, 0, 9}} {
		if got := len(upcomingShown(kits(c.overdue, c.soon, c.ok))); got != c.want {
			t.Errorf("%d overdue, %d soon, %d on track: shows %d, want %d", c.overdue, c.soon, c.ok, got, c.want)
		}
	}

	a := newApp(t)
	k390, _ := a.seed()
	for i := range 8 {
		expect(t, a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Job " + itoa(int64(i))}, "interval_distance": {"1000"}}), http.StatusSeeOther)
	}
	expect(t, a.post(vehiclePath(k390)+"/odometer", url.Values{"odometer": {"50000"}}), http.StatusSeeOther)
	if n := strings.Count(a.get("/").Body.String(), `class="kit-row`); n != 8 {
		t.Errorf("the dashboard lists %d overdue kits, want all 8", n)
	}
}

// Settings' Dashboard cards is how many rows each card shows; only Upcoming
// service has more, while more is overdue or due soon.
func TestDashboardRows(t *testing.T) {
	rows := func(n int) { useSettings(t, func(s *stock.Settings) { s.DashboardRows = n }) }
	a := newApp(t)
	k390, _ := a.seed()
	for i := range 9 {
		expect(t, a.post("/items", url.Values{"name": {"Part " + itoa(int64(i))}, "unit": {"piece"}, "quantity": {"1"}, "min_quantity": {"2"}, "expires_on": {"2026-11-05"}}), http.StatusSeeOther)
		expect(t, a.post("/kits", url.Values{"vehicle_id": {itoa(k390)}, "name": {"Job " + itoa(int64(i))}, "interval_distance": {"1000"}}), http.StatusSeeOther)
	}
	shown := func(heading, row string) int {
		t.Helper()
		_, card, ok := strings.Cut(a.get("/").Body.String(), "</svg> "+heading+"</h2>")
		if !ok {
			t.Fatalf("no %s card", heading)
		}
		card, _, _ = strings.Cut(card, "</section>")
		return strings.Count(card, row)
	}
	for _, want := range []int{8, 3} { // more and fewer than the default
		rows(want)
		for heading, row := range map[string]string{"Low stock": "<li>", "Expiring": "<li>", "Recent activity": "<li>", "Upcoming service": `class="kit-row`} {
			if n := shown(heading, row); n != want {
				t.Errorf("%s shows %d rows, want %d", heading, n, want)
			}
		}
		expect(t, a.get("/"), http.StatusOK, "All 9 expiring")
	}
	expect(t, a.post(vehiclePath(k390)+"/odometer", url.Values{"odometer": {"50000"}}), http.StatusSeeOther)
	if n := shown("Upcoming service", `class="kit-row`); n != 9 {
		t.Errorf("%d of 9 overdue kits show", n)
	}
}

// The Expiring card starts with the first to expire.
func TestDashboardExpiringOrder(t *testing.T) {
	a := newApp(t)
	for _, it := range []struct {
		name string
		days int
	}{{"Aaa sealant", 9}, {"Zzz fluid", 2}, {"Mmm glue", 5}} {
		on := time.Date(2026, 11, it.days, 0, 0, 0, 0, time.UTC)
		in := stock.ItemInput{Name: it.name, Unit: stock.UnitPiece, Quantity: 1, ExpiresOn: &on}
		in.Normalize()
		if _, err := a.store.CreateItem(context.Background(), in); err != nil {
			t.Fatal(err)
		}
	}
	body := a.get("/").Body.String()
	_, card, ok := strings.Cut(body, "Expiring</h2>")
	z, m, first := strings.Index(card, "Zzz fluid"), strings.Index(card, "Mmm glue"), strings.Index(card, "Aaa sealant")
	if !ok || z < 0 || z > m || m > first {
		t.Errorf("Zzz at %d, Mmm at %d, Aaa at %d", z, m, first)
	}
}

// The Low stock and Expiring cards show six by default, those with none left and those
// that expire first; the link and the tile count all of them, the tile also
// how many are out or expired already.
func TestDashboardCardsShowSix(t *testing.T) {
	a := newApp(t) // the app's day is 29 Oct 2026
	card := func(title string) string {
		body := a.get("/").Body.String()
		_, rest, _ := strings.Cut(body, "</svg> "+title+"</h2>")
		rest, _, _ = strings.Cut(rest, "</section>")
		return rest
	}
	add := func(name, qty, atLeast, expires string) {
		t.Helper()
		expect(t, a.post("/items", url.Values{"name": {name}, "unit": {"piece"}, "quantity": {qty}, "min_quantity": {atLeast}, "expires_on": {expires}}), http.StatusSeeOther)
	}
	for i := range 6 {
		add(fmt.Sprintf("Bolt %d", i), "1", "2", fmt.Sprintf("2026-11-%02d", 20-i))
	}
	if low, exp := card("Low stock"), card("Expiring"); strings.Count(low, "<li>") != 6 || !strings.Contains(low, ">All low stock <") || strings.Count(exp, "<li>") != 6 || !strings.Contains(exp, ">All expiring <") {
		t.Errorf("six of each: %s\n%s", low, exp)
	}
	add("Washer", "0", "1", "")
	add("Sealant", "3", "", "2026-10-01")
	low, exp := card("Low stock"), card("Expiring")
	if strings.Count(low, "<li>") != 6 || !strings.Contains(low, ">All 7 low <") {
		t.Errorf("seven low: %s", low)
	}
	inOrder(t, low, "Washer", "Bolt 0", "Bolt 4")
	if strings.Count(exp, "<li>") != 6 || !strings.Contains(exp, ">All 7 expiring <") || strings.Contains(exp, "Bolt 0") {
		t.Errorf("seven expiring: %s", exp)
	}
	inOrder(t, exp, "Sealant", "Bolt 5", "Bolt 1")
	if got, want := tilesOf(t, a.get("/"))[1:3], []string{"Low stock 7 warn (1 out danger) /stock?low=1", "Expiring 7 danger (1 past danger) /stock?exp=1"}; !slices.Equal(got, want) {
		t.Errorf("tiles %q, want %q", got, want)
	}
}
