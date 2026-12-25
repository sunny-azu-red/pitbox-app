package stock

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// date is a calendar day.
func date(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

// historyOf is the graph of a kit with the services done, each day, reading
// and tier; the kit's schedule fields follow from them.
func historyOf(k Kit, odo int, today time.Time, done ...ServiceRecord) *History {
	for i := range done {
		done[i].ID, done[i].VehiclePurchasedOn = int64(i+1), k.VehiclePurchasedOn
		ref := &ServiceRef{ID: done[i].ID, PerformedOn: done[i].PerformedOn, Odometer: done[i].Odometer, Tier: done[i].KitTier}
		switch ref.Tier {
		case TierInspection:
			k.InspectionsSinceFull = append(k.InspectionsSinceFull, *ref)
			continue
		case TierFull:
			k.LastFullService, k.HalfwaySinceFull, k.InspectionsSinceFull = ref, false, nil
		case TierHalfway:
			k.HalfwaySinceFull = true
		case TierBreakIn:
			k.BreakIn = ref
		}
		if k.FirstService == nil {
			k.FirstService = ref
		}
		k.LastService = ref
	}
	return k.History(done, k.Due(odo, today), k.NextTier(odo, today), odo, today, nil)
}

func did(tier KitTier, on time.Time, odo int) ServiceRecord {
	return ServiceRecord{KitTier: tier, PerformedOn: on, Odometer: odo}
}

// text writes the marks one a line: name, day and reading, what is under it
// and its card.
func (h *History) text() string {
	var b strings.Builder
	for _, m := range h.Marks {
		fmt.Fprintf(&b, "%s @%.0f %d", m.Label, m.Day, m.Odometer)
		if m.Kind == MarkDue {
			fmt.Fprintf(&b, " [%s]", strings.Join(m.Under, ", "))
		}
		for _, l := range m.Lines {
			words := []string{l.Figure, "&", l.And, l.Rest}
			if l.And == "" {
				words[1] = ""
			}
			words = slices.DeleteFunc(words, func(w string) bool { return w == "" })
			fmt.Fprintf(&b, " | %s", strings.Join(words, " "))
		}
		b.WriteString("\n")
	}
	return strings.ReplaceAll(b.String(), "\u202f", "")
}

func TestHistory(t *testing.T) {
	today := date(2026, 12, 23)
	oil := Kit{IntervalDistance: ptr(15000), IntervalMonths: ptr(12), Halfway: true, BreakInAt: ptr(1000), VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2025, 5, 20)}
	three := []ServiceRecord{did(TierBreakIn, date(2025, 6, 2), 940), did(TierHalfway, date(2026, 1, 20), 8150), did(TierFull, date(2026, 5, 14), 12400)}
	filter := Kit{IntervalDistance: ptr(6000), VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2025, 12, 23), VehicleOdometerAtPurchase: 10000}
	for name, c := range map[string]struct {
		kit  Kit
		odo  int
		done []ServiceRecord
		want string
	}{
		// 5 500 km in 223 days, so 2 000 km more take 81: before the date.
		"on track": {oil, 17900, three, `
Bought @0 0 | 17900 km & 19 months ago
Break-in @13 940 | 940 km & 13 days after you bought it
Halfway @245 8150 | 7210 km & 8 months after the break-in
Full @359 12400 | 4250 km & 4 months after the halfway service
Now @582 17900 | 5500 km & 7 months since the full service
Halfway due @663 19900 [19900 km] | 2000 km to go | or by 14 May 2027, 5 months to go
`},
		// Ridden little: the date comes first, at the reading the pace gives.
		"the date first": {oil, 13400, three, `
Bought @0 0 | 13400 km & 19 months ago
Break-in @13 940 | 940 km & 13 days after you bought it
Halfway @245 8150 | 7210 km & 8 months after the break-in
Full @359 12400 | 4250 km & 4 months after the halfway service
Now @582 13400 | 1000 km & 7 months since the full service
Halfway due @724 14037 [14 May 2027] | 5 months to go | or at 19900 km, 6500 km to go
`},
		// 450 km left make it due soon: they are named, though at 2.7 km a
		// day the date comes three weeks before.
		"due soon by the limit less far along": {Kit{IntervalDistance: ptr(2000), IntervalMonths: ptr(24), VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2025, 5, 20), VehicleOdometerAtPurchase: 10000}, 11550,
			[]ServiceRecord{did(TierFull, date(2025, 5, 20), 10000)}, `
Bought @0 10000 | 1550 km & 19 months ago
Full @0 10000 | The day you bought it
Now @582 11550 | 1550 km & 19 months since the last service
Full due @730 12000 [12000 km] | 450 km to go | or by 20 May 2027, 5 months to go
`},
		// Passed by distance 7500/9375 of the way from the last service to now.
		"overdue by distance": {oil, 21775, three, `
Bought @0 0 | 21775 km & 19 months ago
Break-in @13 940 | 940 km & 13 days after you bought it
Halfway @245 8150 | 7210 km & 8 months after the break-in
Full @359 12400 | 4250 km & 4 months after the halfway service
Halfway overdue @537 19900 [19900 km] | 1875 km overdue | by date, not until 14 May 2027
Now @582 21775 | 9375 km & 7 months since the full service
`},
		// By date alone: its place is the day, at the reading on the line then.
		"overdue by date": {Kit{IntervalDistance: ptr(20000), IntervalMonths: ptr(12), VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2025, 5, 20)}, 9000,
			[]ServiceRecord{did(TierFull, date(2025, 9, 1), 3000)}, `
Bought @0 0 | 9000 km & 19 months ago
Full @104 3000 | 3000 km & 3 months after you bought it
Full overdue @469 7582 [1 Sep 2026] | 4 months overdue | by distance, not until 23000 km
Now @582 9000 | 6000 km & 16 months since the last service
`},
		// By date, with the distance reached to the kilometre.
		"overdue by date, the distance just reached": {Kit{IntervalDistance: ptr(6000), IntervalMonths: ptr(12), VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2025, 5, 20)}, 9000,
			[]ServiceRecord{did(TierFull, date(2025, 9, 1), 3000)}, `
Bought @0 0 | 9000 km & 19 months ago
Full @104 3000 | 3000 km & 3 months after you bought it
Full overdue @469 7582 [1 Sep 2026] | 4 months overdue | by distance, due now
Now @582 9000 | 6000 km & 16 months since the last service
`},
		// By both, the date passed first: there, with both named.
		"overdue by both, the date first": {Kit{IntervalDistance: ptr(5000), IntervalMonths: ptr(12), VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2025, 5, 20)}, 9000,
			[]ServiceRecord{did(TierFull, date(2025, 9, 1), 3000)}, `
Bought @0 0 | 9000 km & 19 months ago
Full @104 3000 | 3000 km & 3 months after you bought it
Full overdue @469 7582 [1 Sep 2026, 8000 km] | 4 months overdue | 1000 km overdue
Now @582 9000 | 6000 km & 16 months since the last service
`},
		// By both, the distance passed first.
		"overdue by both, the distance first": {Kit{IntervalDistance: ptr(2000), IntervalMonths: ptr(12), VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2025, 5, 20)}, 9000,
			[]ServiceRecord{did(TierFull, date(2025, 9, 1), 3000)}, `
Bought @0 0 | 9000 km & 19 months ago
Full @104 3000 | 3000 km & 3 months after you bought it
Full overdue @263 5000 [1 Sep 2026, 5000 km] | 4 months overdue | 4000 km overdue
Now @582 9000 | 6000 km & 16 months since the last service
`},
		// The full one was due at 60 000 km, before the last inspection.
		"passed before the last service": {Kit{IntervalDistance: ptr(60000), Inspections: 2, VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2022, 12, 23)}, 62000,
			[]ServiceRecord{did(TierInspection, date(2024, 1, 2), 20000), did(TierInspection, date(2026, 10, 23), 61000)}, `
Bought @0 0 | 62000 km & 4 years ago
Inspection @375 20000 | 20000 km & 1 year after you bought it
Full overdue @1375 60000 [60000 km] | 2000 km overdue
Inspection @1400 61000 | 41000 km & 2.8 years after the one before
Now @1461 62000 | 1000 km & 2 months since the inspection
`},
		// The odometer put back since: no distance below nothing.
		"odometer put back": {Kit{IntervalMonths: ptr(24), VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2025, 5, 20)}, 8500,
			[]ServiceRecord{did(TierFull, date(2026, 5, 14), 9000)}, `
Bought @0 0 | 8500 km & 19 months ago
Full @359 9000 | 9000 km & 1 year after you bought it
Now @582 8500 | 7 months since the last service
Full due @1090 15919 [14 May 2028] | 17 months to go
`},
		// Dated tomorrow (a day ahead is allowed): now stays today, drawn at it.
		"serviced tomorrow": {Kit{IntervalMonths: ptr(12), VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2025, 12, 23)}, 5000,
			[]ServiceRecord{did(TierFull, today.AddDate(0, 0, 1), 5000)}, `
Bought @0 0 | 5000 km & 1 year ago
Full @366 5000 | 5000 km & 1 year after you bought it
Now @366 5000 | Serviced today
Full due @732 10000 [24 Dec 2027] | 1 year to go
`},
		"in miles": {Kit{IntervalDistance: ptr(6000), VehicleDistanceUnit: UnitMi, VehiclePurchasedOn: date(2025, 12, 23)}, 3650, nil, `
Bought @0 0 | 3650 mi & 1 year ago
Now @365 3650 | 3650 mi & 1 year since you bought it
Full due @600 6000 [6000 mi] | 2350 mi to go
`},
		// Counted from its last step before the purchase, 6 000 km.
		"never done": {filter, 13000, nil, `
Bought @0 10000 | 3000 km & 1 year ago
Full overdue @243 12000 [12000 km] | 1000 km overdue
Now @365 13000 | 3000 km & 1 year since you bought it
`},
		"bought and serviced today": {Kit{IntervalMonths: ptr(12), VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: today}, 0, []ServiceRecord{did(TierFull, today, 0)}, `
Bought @0 0 | Today
Full @0 0 | The day you bought it
Now @0 0 | Serviced today
Full due @365 0 [23 Dec 2027] | 1 year to go
`},
		// The previous owner's come first, and an inspection is named.
		"previous owner": {Kit{IntervalDistance: ptr(30000), IntervalMonths: ptr(24), Inspections: 1, VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2026, 1, 1), VehicleOdometerAtPurchase: 40000}, 52000,
			[]ServiceRecord{did(TierFull, date(2025, 6, 1), 30000), did(TierInspection, date(2026, 6, 1), 45000), did(TierInspection, date(2026, 6, 1), 45000)}, `
Full @0 30000 | The first one logged
Bought @214 40000 | 12000 km & 1 year ago
Inspection @365 45000 | 15000 km & 1 year after the full service
Inspection @365 45000 | The same day as the one before
Now @570 52000 | 7000 km & 7 months since the inspection
Full due @730 57463 [1 Jun 2027] | 5 months to go | or at 60000 km, 8000 km to go
`},
		// Ridden 10 km a day: the date, nearly three years off, still comes
		// long before the distance.
		"a slow rider": {Kit{IntervalDistance: ptr(60000), IntervalMonths: ptr(36), VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2025, 12, 23)}, 3650,
			[]ServiceRecord{did(TierFull, date(2026, 11, 20), 3300)}, `
Bought @0 0 | 3650 km & 1 year ago
Full @332 3300 | 3300 km & 11 months after you bought it
Now @365 3650 | 350 km & 33 days since the last service
Full due @1428 14924 [20 Nov 2029] | 2.9 years to go | or at 63300 km, 59650 km to go
`},
		// Ridden on the day it was bought: a distance is no "ago".
		"bought today and ridden": {Kit{IntervalDistance: ptr(10000), VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2026, 12, 23)}, 300, nil, `
Bought @0 0 | Today
Now @0 300 | 300 km since you bought it
Full due @900 10000 [10000 km] | 9700 km to go
`},
		// By distance alone it would come in 15 years: drawn no further off
		// than 900 days, at its own reading.
		"further off than the line goes": {Kit{IntervalDistance: ptr(60000), VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2025, 12, 23)}, 3650,
			[]ServiceRecord{did(TierFull, date(2026, 11, 20), 3300)}, `
Bought @0 0 | 3650 km & 1 year ago
Full @332 3300 | 3300 km & 11 months after you bought it
Now @365 3650 | 350 km & 33 days since the last service
Full due @1265 63300 [63300 km] | 59650 km to go
`},
		// Ridden home yesterday: 400 km in a day is no pace to go by.
		"just bought": {Kit{IntervalMonths: ptr(48), VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2026, 12, 22), VehicleOdometerAtPurchase: 12000}, 12400, nil, `
Bought @0 12000 | 400 km & 1 day ago
Now @1 12400 | 400 km & 1 day since you bought it
Full due @1461 31867 [22 Dec 2030] | 4 years to go
`},
		"bought today": {Kit{IntervalMonths: ptr(12), VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: today}, 0, nil, `
Bought @0 0 | Today
Now @0 0 | Bought today
Full due @365 0 [23 Dec 2027] | 1 year to go
`},
	} {
		h := historyOf(c.kit, c.odo, today, c.done...)
		if h == nil {
			t.Errorf("%s: no graph", name)
			continue
		}
		if got := "\n" + h.text(); got != c.want {
			t.Errorf("%s:%s\nwant:%s", name, got, c.want)
		}
	}
	// Under each mark its day and its reading in the vehicle's unit, now's
	// own day too when it is drawn at a service dated tomorrow; and beside
	// the graph round readings, each at its height.
	h := historyOf(Kit{IntervalMonths: ptr(12), VehicleDistanceUnit: UnitMi, VehiclePurchasedOn: date(2025, 12, 20)}, 5000, date(2026, 12, 20), did(TierFull, date(2026, 12, 21), 4100))
	var under []string
	for _, m := range h.Marks[:3] {
		under = append(under, strings.Join(m.Under, " "))
	}
	if got, want := strings.ReplaceAll(strings.Join(under, ", "), "\u202f", ""), "20 Dec 2025 0 mi, 21 Dec 2026 4100 mi, 20 Dec 2026 5000 mi"; got != want {
		t.Errorf("under the marks %q, want %q", got, want)
	}
	h = historyOf(filter, 13000, today)
	if got, want := strings.ReplaceAll(fmt.Sprint(h.Ticks), "\u202f", ""), "[{10000 0} {11000 0.25} {12000 0.5} {13000 0.75} {14000 1}]"; got != want {
		t.Errorf("readings %s, want %s", got, want)
	}
	// An archived vehicle's ends the day it was archived, with none due.
	h = oil.History(three, Due{State: DueNone}, TierFull, 13000, today, ptr(date(2026, 8, 1)))
	if got, want := h.text(), `Bought @0 0 | 13000 km & 14 months before it was archived
Break-in @13 940 | 940 km & 13 days after you bought it
Halfway @245 8150 | 7210 km & 8 months after the break-in
Full @359 12400 | 4250 km & 4 months after the halfway service
Archived @438 13000 | 600 km & 3 months since the full service
`; got != want || h.State != DueNone {
		t.Errorf("archived vehicle:\n%s\nwant:\n%s", got, want)
	}
	if h := historyOf(Kit{VehiclePurchasedOn: today}, 100, today); h != nil {
		t.Error("a graph for a kit with no service and none due")
	}
}

// Whatever the schedule and the readings, the marks stay in order of day
// between their neighbours, inside the readings beside them, and the next
// service is after now exactly when it isn't overdue.
func TestHistoryOrder(t *testing.T) {
	today := date(2026, 12, 23)
	for _, dist := range []*int{nil, ptr(300), ptr(6000), ptr(50000)} {
		for _, months := range []*int{nil, ptr(2), ptr(24)} {
			for _, half := range []bool{false, true} {
				for _, bought := range []int{0, 4000, 240000} {
					for odo := bought; odo < bought+70000; odo += 5900 {
						for _, done := range [][]ServiceRecord{
							nil,
							{did(TierFull, date(2024, 1, 5), min(odo, bought+500))},
							{did(TierFull, date(2020, 1, 5), min(odo, bought+1000)), did(TierHalfway, date(2026, 12, 23), odo)},
							{did(TierFull, date(2025, 1, 5), odo), did(TierFull, date(2025, 1, 5), odo)},
							{did(TierFull, date(2025, 3, 5), odo+500)}, // the odometer was put back since
						} {
							k := Kit{IntervalDistance: dist, IntervalMonths: months, Halfway: half, VehicleDistanceUnit: UnitKm,
								VehiclePurchasedOn: date(2023, 2, 1), VehicleOdometerAtPurchase: bought}
							h := historyOf(k, odo, today, done...)
							if h == nil {
								continue
							}
							name := fmt.Sprintf("dist %v months %v half %v bought %d odo %d done %d:\n%s", dist, months, half, bought, odo, len(done), h.text())
							due, now := -1, -1
							for i, m := range h.Marks {
								if i > 0 && m.Day < h.Marks[i-1].Day {
									t.Fatalf("out of order: %s", name)
								}
								if m.Height < 0 || m.Height > 1 {
									t.Fatalf("%s at %v, off the graph: %s", m.Label, m.Height, name)
								}
								switch m.Kind {
								case MarkDue:
									due = i
								case MarkNow:
									now = i
								}
							}
							if due >= 0 && (due < now) != (h.State == DueOverdue) {
								t.Fatalf("%s and drawn at %d, now at %d: %s", h.State, due, now, name)
							}
							if h.Marks[0].Day != 0 || len(h.Ticks) < 2 || len(h.Ticks) > 8 {
								t.Fatalf("starts at %v, %d readings: %s", h.Marks[0].Day, len(h.Ticks), name)
							}
							if high := slices.MaxFunc(h.Marks, func(a, b HistoryMark) int { return cmp.Compare(a.Height, b.Height) }); high.Height < .5 && high.Odometer-h.Marks[0].Odometer > 1000 {
								t.Fatalf("the highest mark is at %v of the graph: %s", high.Height, name)
							}
						}
					}
				}
			}
		}
	}
}

// Services come in any order: a day's own go by their readings, then as they
// were logged. A date passed on the day of a service comes after it.
func TestHistorySameDay(t *testing.T) {
	today, day := date(2026, 12, 23), date(2026, 3, 1)
	k := Kit{IntervalMonths: ptr(12), VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2025, 1, 1)}
	ids := func(h *History) string {
		var out []string
		for _, m := range h.Marks {
			switch m.Kind {
			case MarkService:
				out = append(out, fmt.Sprint(m.ServiceID))
			case MarkDue:
				out = append(out, "due")
			}
		}
		return strings.Join(out, " ")
	}
	if got := ids(historyOf(k, 9000, today, did(TierInspection, day, 9000), did(TierInspection, day, 8000), did(TierFull, date(2025, 3, 1), 3000), did(TierInspection, day, 9000))); got != "3 2 1 4 due" {
		t.Errorf("a day's services and the date passed on it: %s", got)
	}
}

// A vehicle's own history: every service it had, a mark a day at the day's
// highest reading, from its first (a previous owner's too) to now or the day
// it was archived.
func TestVehicleHistory(t *testing.T) {
	today := date(2026, 12, 25)
	v := Vehicle{DistanceUnit: UnitKm, PurchasedOn: date(2024, 12, 25), OdometerAtPurchase: 11800, Odometer: 31200}
	job := func(id int64, title string, on time.Time, odo int) ServiceRecord {
		return ServiceRecord{ID: id, Title: title, PerformedOn: on, Odometer: odo, VehiclePurchasedOn: v.PurchasedOn}
	}
	if h := VehicleHistory(v, nil, today); h != nil {
		t.Errorf("without a service: %v, want none", h.text())
	}
	// Newest first, as the store lists them.
	services := []ServiceRecord{
		job(5, "Wash", date(2026, 12, 26), 31200), // tomorrow, as a form allows: now is drawn no earlier
		job(3, "Coolant", date(2025, 6, 1), 19750),
		job(2, "Oil Service", date(2025, 6, 1), 19800),
		job(4, "Dealer check", date(2024, 12, 1), 10900),
	}
	h := VehicleHistory(v, services, today)
	if got, want := h.text(), `Dealer check @0 10900
Bought @24 11800
2 services @182 19800
Wash @755 31200
Now @755 31200 | 19400 km & 2 years since you bought it
`; got != want {
		t.Errorf("got:\n%swant:\n%s", got, want)
	}
	if m := h.Marks[2]; m.ServiceID != 0 || m.Book || !slices.Equal(m.Jobs, []HistoryJob{{2, "Oil Service"}, {3, "Coolant"}}) {
		t.Errorf("a day of two services: %+v", m)
	}
	if m := h.Marks[0]; m.ServiceID != 4 || !m.Book {
		t.Errorf("a previous owner's: %+v", m)
	}
	if got := h.Yearly(); got != "9\u202f700 km" {
		t.Errorf("a year: %q", got)
	}
	if services[0].ID != 5 {
		t.Error("the caller's services were put in another order")
	}

	// Archived, it ends that day.
	archived := date(2025, 12, 25)
	v.ArchivedAt = &archived
	h = VehicleHistory(v, services[1:], today)
	if got := h.text(); !strings.HasSuffix(got, "Archived @389 31200 | 19400 km & 1 year after you bought it\n") {
		t.Errorf("archived:\n%s", got)
	}

	// Bought today, with its book typed in: now's card still says something.
	for odo, want := range map[int]string{11800: "Bought today", 11805: "5 km since you bought it"} {
		n := Vehicle{DistanceUnit: UnitKm, PurchasedOn: today, OdometerAtPurchase: 11800, Odometer: odo}
		if got := VehicleHistory(n, services[3:], today).text(); !strings.HasSuffix(got, " | "+want+"\n") {
			t.Errorf("bought today at %d:\n%swant %s", odo, got, want)
		}
	}

	// Bought this month, or not ridden: no pace yet.
	for _, n := range []Vehicle{
		{DistanceUnit: UnitKm, PurchasedOn: date(2026, 12, 10), Odometer: 900},
		{DistanceUnit: UnitKm, PurchasedOn: date(2024, 12, 10), Odometer: 5, OdometerAtPurchase: 5},
	} {
		if got := VehicleHistory(n, services[:1], today).Yearly(); got != "" {
			t.Errorf("a year: %q, want none", got)
		}
	}
	for ridden, want := range map[int]string{7: "7 mi", 640: "640 mi", 12340: "12\u202f000 mi"} {
		n := Vehicle{DistanceUnit: UnitMi, PurchasedOn: date(2025, 12, 25), Odometer: ridden}
		if got := VehicleHistory(n, services[:1], today).Yearly(); got != want {
			t.Errorf("%d mi in a year: %q, want %q", ridden, got, want)
		}
	}
}

// The readings beside a graph are few, however far a vehicle has gone.
func TestTicksOfAnyReading(t *testing.T) {
	bought := date(2024, 12, 25)
	for _, odo := range []int{1000, 40000, 999999, 2600000, 5100000, MaxOdometer} {
		v := Vehicle{DistanceUnit: UnitKm, PurchasedOn: bought, Odometer: odo}
		h := VehicleHistory(v, []ServiceRecord{{ID: 1, Title: "Oil", PerformedOn: date(2025, 6, 1), Odometer: odo / 2, VehiclePurchasedOn: bought}}, date(2026, 12, 25))
		if n := len(h.Ticks); n < 2 || n > 7 {
			t.Errorf("to %d: %d readings beside the graph", odo, n)
		}
	}
}
