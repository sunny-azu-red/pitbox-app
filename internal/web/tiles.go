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
	State                    string // "warn" or "danger": the whole tile in its colour
	Money                    bool   // the value is money, smaller, so it fits
}

// countTile is a tile that counts n rows; it takes state, if any, only while
// there are some.
func countTile(href, icon, label string, n int, state string) tile {
	if n == 0 {
		state = ""
	}
	return tile{Href: href, Icon: icon, Label: label, Value: strconv.Itoa(n), State: state}
}

// dashboardTiles are the dashboard's, about everything or its vehicle.
func (s *Server) dashboardTiles(p dashboardPage) []tile {
	link := func(path, extra string) string { return string(p.Link(path, extra)) }
	year := s.today().Year()
	return []tile{
		countTile(link("/stock", ""), "package", "Items", p.ItemCount, ""),
		countTile(link("/stock", "low=1"), "triangle-alert", "Low stock", len(p.LowItems), "warn"),
		countTile(link("/stock", "exp=1"), "hourglass", "Expiring", len(p.Expiring), "danger"),
		countTile(link("/shopping", ""), "shopping-cart", "Shopping list", p.ShoppingCount, ""),
		{Href: link("/stock", "instock=1"), Icon: "receipt-text", Label: "Stock value", Value: s.formatMoney(p.StockValue), Money: true},
		{Href: p.SpentLink(year), Icon: "calendar", Label: "Spent in " + strconv.Itoa(year), Value: s.formatMoney(p.Spent), Money: true},
	}
}

// vehicleTiles are the lists of a vehicle, on its page. kits are all of its
// kits, items its active ones, shopping its part of the list and changes its
// stock changes. Each counts what its page lists, so Kits leaves out the
// archived ones. An archived vehicle needs nothing, so it has no Low stock
// and no Shopping list.
func vehicleTiles(v stock.Vehicle, services int, kits []kitView, items []stock.Item, shopping, changes int) []tile {
	of := "?v=" + strconv.FormatInt(v.ID, 10)
	active, low := 0, 0
	for _, k := range kits {
		if !k.Kit.Archived() {
			active++
		}
	}
	for _, it := range items {
		if it.IsLow() {
			low++
		}
	}
	tiles := []tile{
		countTile("/services"+of, "wrench", "Services", services, ""),
		countTile("/services"+of+"#kits", "list-checks", "Kits", active, ""),
		countTile("/stock"+of, "package", "Items", len(items), ""),
	}
	if !v.Archived() {
		tiles = append(tiles,
			countTile("/stock?low=1&v="+strconv.FormatInt(v.ID, 10), "triangle-alert", "Low stock", low, "warn"),
			countTile("/shopping"+of, "shopping-cart", "Shopping list", shopping, ""))
	}
	return append(tiles, countTile("/activity"+of, "activity", "Activity", changes, ""))
}
