package web

import (
	"math"
	"slices"
	"strconv"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// spendingTable is a Spending card's table: the "spending-table" partial.
type spendingTable struct {
	Head           string // what its rows are: Year or Vehicle
	ByVehicle      bool   // they are vehicles, each in its colour
	Rows           []spendingRow
	stock.SpendRow         // the total
	Book           float64 // the previous owners', outside it
}

// spendingRow is a year, or a vehicle, which its name opens.
type spendingRow struct {
	Name, Href string
	Color      string // the vehicle's, "" for Shared & General
	Archived   bool
	stock.SpendRow
}

// Share is how much of the total the row is, in percent: its part of the
// strip over the table.
func (t spendingTable) Share(r spendingRow) float64 {
	return math.Round(r.Total()/t.Total()*10000) / 100
}

// yearSpending is the table of a vehicle's years, without rows when nothing
// was spent on it.
func yearSpending(sp stock.Spending) spendingTable {
	t := spendingTable{Head: "Year", SpendRow: sp.SpendRow, Book: sp.Book}
	for _, r := range sp.Rows {
		t.Rows = append(t.Rows, spendingRow{Name: strconv.Itoa(r.Year), SpendRow: r})
	}
	return t
}

// garageSpending is the Garage's Spending: what every vehicle cost, in one
// year or in all.
type garageSpending struct {
	Year  int   // 0 for every year
	Years []int // newest first, for the year picker; none before anything was spent
	Table spendingTable
}

// vehicleSpending is the Garage's Spending in the year (0 for all of
// them): the active vehicles, then the archived ones and what was shared.
func vehicleSpending(spent []stock.Spend, year int, vehicles []stock.Vehicle) *garageSpending {
	g := garageSpending{Year: year, Years: stock.SpendingYears(spent)}
	if len(g.Years) == 0 {
		g.Year = 0
	}
	// A year with nothing in it yet (this year's first days) still shows,
	// as on Activity.
	if g.Year != 0 && !slices.Contains(g.Years, year) {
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
	sp := stock.SpendingByVehicle(spent, g.Year, ids)
	g.Table = spendingTable{Head: "Vehicle", ByVehicle: true, SpendRow: sp.SpendRow, Book: sp.Book}
	for _, r := range sp.Rows {
		row := spendingRow{Name: "Shared & General", SpendRow: r}
		if v, ok := byID[r.VehicleID]; ok {
			row.Name, row.Href, row.Color, row.Archived = v.Name, vehiclePath(v.ID), v.Color, v.Archived()
		}
		g.Table.Rows = append(g.Table.Rows, row)
	}
	return &g
}
