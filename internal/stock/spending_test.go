package stock

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestSpending(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	const falcon, lark = 1, 2
	spent := []Spend{
		{VehicleID: falcon, Day: day(2023, 5, 1), Book: 95}, // before it was bought
		{VehicleID: falcon, Day: day(2024, 12, 31), Items: 10.10},
		{VehicleID: falcon, Day: day(2025, 1, 1), Items: 20.20, Labour: 100},
		{VehicleID: 0, Day: day(2025, 3, 1), Items: 5},
		{VehicleID: lark, Day: day(2025, 3, 1), Labour: 60},
		{VehicleID: falcon, Day: day(2025, 6, 1), Items: 30.10, Book: 7},
	}
	rows := func(s Spending) (out []string) {
		for _, r := range append(slices.Clone(s.Rows), s.SpendRow) {
			out = append(out, fmt.Sprintf("%d/%d %.2f+%.2f=%.2f", r.Year, r.VehicleID, r.Items, r.Labour, r.Total()))
		}
		return append(out, fmt.Sprintf("book %.2f", s.Book))
	}
	for _, c := range []struct {
		name string
		got  Spending
		want []string
	}{
		{"a vehicle by year, the newest first", SpendingByYear(spent, falcon),
			[]string{"2025/0 50.30+100.00=150.30", "2024/0 10.10+0.00=10.10", "0/0 60.40+100.00=160.40", "book 102.00"}},
		{"labour alone", SpendingByYear(spent, lark), []string{"2025/0 0.00+60.00=60.00", "0/0 0.00+60.00=60.00", "book 0.00"}},
		{"every year, in the vehicles' order, shared last", SpendingByVehicle(spent, 0, []int64{lark, falcon}),
			[]string{"0/2 0.00+60.00=60.00", "0/1 60.40+100.00=160.40", "0/0 5.00+0.00=5.00", "0/0 65.40+160.00=225.40", "book 102.00"}},
		{"one year", SpendingByVehicle(spent, 2024, []int64{falcon, lark}), []string{"0/1 10.10+0.00=10.10", "0/0 10.10+0.00=10.10", "book 0.00"}},
		{"a year only a previous owner paid in", SpendingByVehicle(spent, 2023, nil), []string{"0/0 0.00+0.00=0.00", "book 95.00"}},
	} {
		if got := rows(c.got); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	if got := SpendingYears(spent); !slices.Equal(got, []int{2025, 2024}) {
		t.Errorf("years = %v", got)
	}
	for _, c := range []struct {
		year    int
		vehicle int64
		want    float64
	}{{2025, 0, 215.30}, {2025, falcon, 150.30}, {2025, lark, 60}, {2024, 0, 10.10}, {2023, 0, 0}} {
		if got := SpentIn(spent, c.year, c.vehicle); got != c.want {
			t.Errorf("spent in %d on %d = %v, want %v", c.year, c.vehicle, got, c.want)
		}
	}
	// Cents add up as written, not as floats do.
	var many []Spend
	for range 1000 {
		many = append(many, Spend{VehicleID: falcon, Day: day(2025, 1, 1), Items: .1})
	}
	if got := SpendingByYear(many, falcon).Total(); got != 100 {
		t.Errorf("1000 times 0.10 = %v", got)
	}
}
