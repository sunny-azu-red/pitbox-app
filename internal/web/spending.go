package web

import (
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
