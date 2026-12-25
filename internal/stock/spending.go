package stock

import (
	"cmp"
	"slices"
	"time"
)

// Spend is what was paid on one day for one vehicle: items (purchases with
// a price) and labour (on its services). An item tagged with that vehicle
// alone is its cost; one tagged with several or none is Shared & General,
// VehicleID 0, and never split: any split would be a guess.
type Spend struct {
	VehicleID int64
	Day       time.Time
	Items     float64
	Labour    float64
	// Book is what the previous owners paid: labour before the vehicle was
	// bought, and the parts bought on the day of a service from the book
	// that used them. It is in no total.
	Book float64
}

// SpendRow is a line of a Spending: a year, or a vehicle (0: Shared &
// General).
type SpendRow struct {
	Year          int
	VehicleID     int64
	Items, Labour float64
}

// Total is what the line comes to.
func (r SpendRow) Total() float64 { return roundCents(r.Items + r.Labour) }

// Spending is what was spent, by year or by vehicle, and in total. Parts a
// service took aren't in it: they were paid for when bought.
type Spending struct {
	Rows []SpendRow // each with something spent
	SpendRow
	Book float64 // the previous owners', outside the total
}

// add counts sp in the line year and vehicle.
func (s *Spending) add(sp Spend, year int, vehicleID int64) {
	s.Book = roundCents(s.Book + sp.Book)
	if sp.Items == 0 && sp.Labour == 0 {
		return
	}
	i := slices.IndexFunc(s.Rows, func(r SpendRow) bool { return r.Year == year && r.VehicleID == vehicleID })
	if i < 0 {
		i = len(s.Rows)
		s.Rows = append(s.Rows, SpendRow{Year: year, VehicleID: vehicleID})
	}
	for _, r := range []*SpendRow{&s.Rows[i], &s.SpendRow} {
		r.Items, r.Labour = roundCents(r.Items+sp.Items), roundCents(r.Labour+sp.Labour)
	}
}

// SpendingByYear is what the vehicle cost each year, the newest first.
func SpendingByYear(spent []Spend, vehicleID int64) Spending {
	var s Spending
	for _, sp := range spent {
		if sp.VehicleID == vehicleID {
			s.add(sp, sp.Day.Year(), 0)
		}
	}
	slices.SortFunc(s.Rows, func(a, b SpendRow) int { return cmp.Compare(b.Year, a.Year) })
	return s
}

// SpendingByVehicle is what each vehicle cost in the year (0: all of
// them), in the order of ids, and what was Shared & General last. The rows
// of every year add up to those of SpendingByYear.
func SpendingByVehicle(spent []Spend, year int, ids []int64) Spending {
	var s Spending
	for _, sp := range spent {
		if year == 0 || sp.Day.Year() == year {
			s.add(sp, 0, sp.VehicleID)
		}
	}
	place := func(id int64) int {
		if i := slices.Index(ids, id); i >= 0 {
			return i
		}
		return len(ids)
	}
	slices.SortFunc(s.Rows, func(a, b SpendRow) int { return cmp.Compare(place(a.VehicleID), place(b.VehicleID)) })
	return s
}

// SpendingYears are the years something was spent in, the newest first; a
// year only previous owners paid in isn't one.
func SpendingYears(spent []Spend) []int {
	var years []int
	for _, sp := range spent {
		if y := sp.Day.Year(); (sp.Items != 0 || sp.Labour != 0) && !slices.Contains(years, y) {
			years = append(years, y)
		}
	}
	slices.Sort(years)
	slices.Reverse(years)
	return years
}

// SpentIn is what was spent in the year on the vehicle, or on all of them
// and what they share (vehicleID 0): the total its Spending says.
func SpentIn(spent []Spend, year int, vehicleID int64) float64 {
	var s Spending
	for _, sp := range spent {
		if sp.Day.Year() == year && (vehicleID == 0 || sp.VehicleID == vehicleID) {
			s.add(sp, 0, 0)
		}
	}
	return s.Total()
}
