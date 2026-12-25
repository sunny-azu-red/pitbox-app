package web

import (
	"slices"
	"strconv"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// spendingTable is a Spending card's table: the "spending-table" partial.
type spendingTable struct {
	Head           string // what its rows are: Year or Vehicle
	Rows           []spendingRow
	stock.SpendRow         // the total
	Book           float64 // the previous owners', outside it
}

// spendingRow is a year, or a vehicle, which its name opens.
type spendingRow struct {
	Name, Href string
	Archived   bool
	stock.SpendRow
}

// yearSpending is the table of a vehicle's years, nil when nothing was
// spent on it.
func yearSpending(sp stock.Spending) *spendingTable {
	if len(sp.Rows) == 0 {
		return nil
	}
	t := spendingTable{Head: "Year", SpendRow: sp.SpendRow, Book: sp.Book}
	for _, r := range sp.Rows {
		t.Rows = append(t.Rows, spendingRow{Name: strconv.Itoa(r.Year), SpendRow: r})
	}
	return &t
}

// garageSpending is the Garage's Spending: what every vehicle cost, in one
// year or in all.
type garageSpending struct {
	Year  int   // 0 for every year
	Years []int // newest first, for the year picker
	Table spendingTable
}

// vehicleSpending is the Garage's Spending in the year (0 for all of
// them): the active vehicles, then the archived ones and what was shared.
// It is nil when nothing was spent in any year.
func vehicleSpending(spent []stock.Spend, year int, vehicles []stock.Vehicle) *garageSpending {
	g := garageSpending{Year: year, Years: stock.SpendingYears(spent)}
	if len(g.Years) == 0 {
		return nil
	}
	// A year with nothing in it yet (this year's first days) still shows,
	// as on Activity.
	if year != 0 && !slices.Contains(g.Years, year) {
		g.Years = append(g.Years, year)
		slices.SortFunc(g.Years, func(a, b int) int { return b - a })
	}
	var ids []int64
	byID := vehicleMap(vehicles)
	for _, archived := range []bool{false, true} {
		for _, v := range vehicles {
			if v.Archived() == archived {
				ids = append(ids, v.ID)
			}
		}
	}
	sp := stock.SpendingByVehicle(spent, year, ids)
	g.Table = spendingTable{Head: "Vehicle", SpendRow: sp.SpendRow, Book: sp.Book}
	for _, r := range sp.Rows {
		row := spendingRow{Name: "Shared & General", SpendRow: r}
		if v, ok := byID[r.VehicleID]; ok {
			row.Name, row.Href, row.Archived = v.Name, vehiclePath(v.ID), v.Archived()
		}
		g.Table.Rows = append(g.Table.Rows, row)
	}
	return &g
}
