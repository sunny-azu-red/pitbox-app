package stock

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestGroupVisits(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	labour := func(f float64) *float64 { return &f }
	// id, vehicle, day, workshop, as the store lists them: newest first.
	svc := func(id, vehicle int64, d int, workshop string) ServiceRecord {
		return ServiceRecord{ID: id, VehicleID: vehicle, PerformedOn: day(d), Workshop: workshop, Title: fmt.Sprint("s", id)}
	}
	// Each visit written as its services' ids.
	ids := func(vs []Visit) string {
		var out []string
		for _, v := range vs {
			var one []string
			for _, r := range v.Services {
				one = append(one, fmt.Sprint(r.ID))
			}
			out = append(out, strings.Join(one, "+"))
		}
		return strings.Join(out, " ")
	}
	tests := []struct {
		name string
		in   []ServiceRecord
		want string
	}{
		{"none", nil, ""},
		{"one", []ServiceRecord{svc(1, 1, 11, "Moto24")}, "1"},
		{"a dealer visit, in the order logged",
			[]ServiceRecord{svc(3, 1, 11, "Moto24"), svc(2, 1, 11, "Moto24"), svc(1, 1, 11, "Moto24")}, "1+2+3"},
		{"your own work is a visit of its own",
			[]ServiceRecord{svc(4, 1, 11, ""), svc(3, 1, 11, "Moto24"), svc(2, 1, 11, ""), svc(1, 1, 11, "Moto24")}, "2+4 1+3"},
		{"two workshops on one day", []ServiceRecord{svc(2, 1, 11, "Moto24"), svc(1, 1, 11, "KTM Pro")}, "2 1"},
		{"two vehicles on one day", []ServiceRecord{svc(2, 2, 11, "Moto24"), svc(1, 1, 11, "Moto24")}, "2 1"},
		{"two days", []ServiceRecord{svc(2, 1, 12, ""), svc(1, 1, 11, "")}, "2 1"},
		{"the workshop's case counts (spell keeps one spelling)",
			[]ServiceRecord{svc(2, 1, 11, "moto24"), svc(1, 1, 11, "Moto24")}, "2 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ids(GroupVisits(tt.in)); got != tt.want {
				t.Errorf("GroupVisits = %q, want %q", got, tt.want)
			}
		})
	}

	t.Run("a time of day doesn't split a visit", func(t *testing.T) {
		a, b := svc(1, 1, 11, ""), svc(2, 1, 11, "")
		b.PerformedOn = b.PerformedOn.Add(13 * time.Hour)
		if got := ids(GroupVisits([]ServiceRecord{b, a})); got != "1+2" {
			t.Errorf("GroupVisits = %q, want 1+2", got)
		}
	})

	t.Run("its figures", func(t *testing.T) {
		a, b, c := svc(1, 1, 11, "Moto24"), svc(2, 1, 11, "Moto24"), svc(3, 1, 11, "Moto24")
		a.Title, b.Title, c.Title = "Oil and filter change", "Coolant change", "Valve clearance check"
		a.Odometer, b.Odometer, c.Odometer = 15300, 15310, 15300
		a.LaborCost, c.LaborCost = labour(80), labour(60.5)
		v := GroupVisits([]ServiceRecord{c, b, a})[0]
		if v.First().ID != 1 {
			t.Errorf("First = %d, want 1", v.First().ID)
		}
		if v.Odometer() != 15310 {
			t.Errorf("Odometer = %d, want the highest, 15310", v.Odometer())
		}
		if l := v.Labor(); l == nil || *l != 140.5 {
			t.Errorf("Labor = %v, want 140.5", l)
		}
		if got, want := v.Titles(), "Oil and filter change, Coolant change, Valve clearance check"; got != want {
			t.Errorf("Titles = %q, want %q", got, want)
		}
		if l := GroupVisits([]ServiceRecord{b})[0].Labor(); l != nil {
			t.Errorf("Labor without any = %v, want nil", *l)
		}
	})
}
