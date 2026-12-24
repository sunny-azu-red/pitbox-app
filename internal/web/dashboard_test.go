package web

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

func TestDashboardSpentThisYear(t *testing.T) {
	a := newApp(t) // the app's day is 29 Oct 2026
	ctx := context.Background()
	k390, _ := a.seed()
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

	// This year's purchase, not last year's, nor the labour (that is on
	// the Services page); the tile opens this year's purchases.
	rec := a.get("/")
	expect(t, rec, http.StatusOK, `<a class="card tile" href="/activity?kind=bought&amp;year=2026">`, "Spent in 2026", "20.00 EUR")
	expectNot(t, rec, "50.00 EUR", "27.00 EUR", "12 months")
	purchases := a.get("/activity?kind=bought&year=2026")
	expect(t, purchases, http.StatusOK, "1 Jan 2026")
	expectNot(t, purchases, "31 Dec 2025")

	// The stock value opens what is in stock.
	expect(t, rec, http.StatusOK, `<a class="card tile" href="/stock?instock=1">`)
}

// Recent activity says where a change came from: the shop, or the service
// that took the part, which has no price of its own.
func TestDashboardRecentActivity(t *testing.T) {
	a := newApp(t)
	k390, _ := a.seed()
	oil := itemID(t, a.store, "Silkolene")
	expect(t, a.post(itemPath(oil)+"/movements", url.Values{"kind": {"bought"}, "amount": {"1"}, "amount_unit": {"l"}, "total_price": {"24.90"}, "supplier": {"Moto24"}, "occurred_on": {"2026-10-28"}}), http.StatusSeeOther)
	expect(t, a.post("/services", url.Values{"vehicle_id": {itoa(k390)}, "title": {"Oil change"}, "performed_on": {"2026-10-28"}, "odometer": {"10000"},
		"part_item": {itoa(oil)}, "part_qty": {"100"}, "part_unit": {"ml"}}), http.StatusSeeOther)
	expect(t, a.get("/"), http.StatusOK, `<span class="meta">Bought · Moto24 · 24.90 EUR · yesterday</span>`, `<span class="meta">Used in service · Oil change · yesterday</span>`)
}

// Upcoming service shows every kit that is overdue or due soon, however
// many, then what comes next up to six.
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
