package stock

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// Visit is the services of one vehicle on one day at one workshop: what a
// kit splits into several services (oil, coolant, a valve check) was one
// visit to the dealer. No workshop (your own work) is a workshop of its
// own, so your own work and a dealer's on the same day are two visits.
// The odometer isn't part of it: a mistyped reading doesn't split a visit.
type Visit struct {
	Services []ServiceRecord // in the order they were logged (by id)
}

// visitKey is what makes services one visit.
type visitKey struct {
	vehicle  int64
	day      time.Time
	workshop string
}

func keyOf(r ServiceRecord) visitKey {
	return visitKey{r.VehicleID, DateOnly(r.PerformedOn), r.Workshop}
}

// GroupVisits groups services into visits, in the order each visit first
// appears (the store lists them newest first), each visit's services in
// the order they were logged.
func GroupVisits(services []ServiceRecord) []Visit {
	var visits []Visit
	at := map[visitKey]int{}
	for _, r := range services {
		k := keyOf(r)
		i, ok := at[k]
		if !ok {
			i = len(visits)
			at[k] = i
			visits = append(visits, Visit{})
		}
		visits[i].Services = append(visits[i].Services, r)
	}
	for _, v := range visits {
		slices.SortFunc(v.Services, func(a, b ServiceRecord) int { return cmp.Compare(a.ID, b.ID) })
	}
	return visits
}

// First is the visit's first service, which has its vehicle, day and
// workshop.
func (v Visit) First() ServiceRecord { return v.Services[0] }

// Odometer is the visit's highest reading: they may differ.
func (v Visit) Odometer() int {
	odo := 0
	for _, r := range v.Services {
		odo = max(odo, r.Odometer)
	}
	return odo
}

// Labor is the labour of the visit's services in total, nil when none of
// them has any.
func (v Visit) Labor() *float64 {
	var total *float64
	for _, r := range v.Services {
		if r.LaborCost != nil {
			sum := *r.LaborCost
			if total != nil {
				sum += *total
			}
			total = &sum
		}
	}
	return total
}

// Titles names what was done: the services' titles, in order.
func (v Visit) Titles() string {
	titles := make([]string, len(v.Services))
	for i, r := range v.Services {
		titles[i] = r.Title
	}
	return strings.Join(titles, ", ")
}
