package web

import (
	"strconv"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// tile is a figure that opens the list it counts, one of a row of them
// (the "tiles" partial): how a page points at a list that has a page of its
// own instead of repeating it (docs/architecture.md, What each page shows).
type tile struct {
	Href, Icon, Label, Value string
	State                    string     // "warn" or "danger": the whole tile in its colour
	Money                    bool       // the value is money, smaller, so it fits
	Notes                    []tileNote // what the figure alone doesn't say, at its end, a line each (two at most)
}

// tileNote is a few words beside a tile's figure: how many of what it counts
// need doing ("2 overdue"), or its currency.
type tileNote struct {
	Text  string
	State string // "warn" or "danger", in its colour; "" quiet
}

// countTile is a tile that counts n rows; it takes state, if any, only while
// there are some.
func countTile(href, icon, label string, n int, state string) tile {
	if n == 0 {
		state = ""
	}
	return tile{Href: href, Icon: icon, Label: label, Value: strconv.Itoa(n), State: state}
}

// noting returns t with a note of how many (n) are what ("overdue"), when
// some are.
func (t tile) noting(n int, what, state string) tile {
	if n > 0 {
		t.Notes = append(t.Notes, tileNote{Text: strconv.Itoa(n) + " " + what, State: state})
	}
	return t
}

// moneyTile is a tile of an amount, its currency beside it.
func moneyTile(href, icon, label string, v float64) tile {
	return tile{Href: href, Icon: icon, Label: label, Value: stock.FormatDecimal(v), Money: true, Notes: []tileNote{{Text: stock.Current().Currency}}}
}

// dashboardTiles are the dashboard's, about everything or its vehicle.
func (s *Server) dashboardTiles(p dashboardPage) []tile {
	link := func(path, extra string) string { return string(p.Link(path, extra)) }
	year := s.today().Year()
	out, expired := 0, 0
	for _, it := range p.LowItems {
		if it.IsOut() {
			out++
		}
	}
	for _, it := range p.Expiring {
		if it.ExpiryState(s.now(), stock.Current().ExpiringDays) == "expired" {
			expired++
		}
	}
	return []tile{
		countTile(link("/stock", ""), "package", "Items", p.ItemCount, ""),
		countTile(link("/stock", "low=1"), "triangle-alert", "Low stock", len(p.LowItems), "warn").noting(out, "out", "danger"),
		countTile(link("/stock", "exp=1"), "hourglass", "Expiring", len(p.Expiring), "danger").noting(expired, "expired", "danger"),
		countTile(link("/shopping", ""), "shopping-cart", "Shopping list", p.ShoppingCount, ""),
		moneyTile(link("/stock", "instock=1"), "receipt-text", "Stock value", p.StockValue),
		moneyTile(p.SpentLink(year), "calendar", "Spent in "+strconv.Itoa(year), p.Spent),
	}
}

// vehicleTiles are the lists of a vehicle, on its page. kits are all of its
// kits, items its active ones, shopping its part of the list and changes its
// stock changes. Each counts what its page lists, so Kits leaves out the
// archived ones; it takes the colour of the most pressing one, and says how
// many are overdue and due soon. An archived vehicle needs nothing, so it
// has no Low stock and no Shopping list.
func vehicleTiles(v stock.Vehicle, services int, kits []kitView, items []stock.Item, shopping, changes int) []tile {
	of := "?v=" + strconv.FormatInt(v.ID, 10)
	active, overdue, soon := 0, 0, 0
	for _, k := range kits {
		if k.Kit.Archived() {
			continue
		}
		active++
		switch {
		case !k.Reminds(): // an archived vehicle's
		case k.Due.State == stock.DueOverdue:
			overdue++
		case k.Due.State == stock.DueSoon:
			soon++
		}
	}
	due := "" // the more pressing of the two
	if overdue > 0 {
		due = "danger"
	} else if soon > 0 {
		due = "warn"
	}
	low, out := 0, 0
	for _, it := range items {
		if it.IsLow() {
			low++
			if it.IsOut() {
				out++
			}
		}
	}
	tiles := []tile{
		countTile("/services"+of, "wrench", "Services", services, ""),
		countTile("/services"+of+"#kits", "list-checks", "Kits", active, due).noting(overdue, "overdue", "danger").noting(soon, "due soon", "warn"),
		countTile("/stock"+of, "package", "Items", len(items), ""),
	}
	if !v.Archived() {
		tiles = append(tiles,
			countTile("/stock?low=1&v="+strconv.FormatInt(v.ID, 10), "triangle-alert", "Low stock", low, "warn").noting(out, "out", "danger"),
			countTile("/shopping"+of, "shopping-cart", "Shopping list", shopping, ""))
	}
	return append(tiles, countTile("/activity"+of, "activity", "Activity", changes, ""))
}
