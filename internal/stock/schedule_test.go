package stock

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// scheduleText writes the rows one a line: kind, how often, last done, due.
func scheduleText(rows []ScheduleRow) string {
	var b strings.Builder
	num := func(n *int) string {
		if n == nil {
			return "-"
		}
		return fmt.Sprint(*n)
	}
	for _, r := range rows {
		last := "never"
		if r.Missed {
			last = "missed"
		}
		if r.Last != nil {
			last = fmt.Sprintf("#%d", r.Last.ID)
		}
		due := "-"
		if r.Due.State != DueNone {
			due = r.Due.Targets()
		}
		fmt.Fprintf(&b, "%s %s/%s %s, %s", r.Tier.Label(), num(r.Distance), num(r.Months), last, due)
		if r.Between > 0 {
			fmt.Fprintf(&b, " %d between", r.Between)
		}
		if r.Next {
			b.WriteString(" next")
		}
		if r.Past {
			b.WriteString(" past")
		}
		b.WriteString("\n")
	}
	return strings.ReplaceAll(b.String(), "\u202f", "")
}

func TestSchedule(t *testing.T) {
	today := date(2026, 12, 23)
	oil := Kit{IntervalDistance: ptr(15000), IntervalMonths: ptr(12), Halfway: true, VehicleDistanceUnit: UnitKm, VehiclePurchasedOn: date(2025, 5, 20)}
	with := func(k Kit, change func(*Kit)) Kit { change(&k); return k }
	ref := func(id int64, tier KitTier, on time.Time, odo int) *ServiceRef {
		return &ServiceRef{ID: id, Tier: tier, PerformedOn: on, Odometer: odo}
	}
	rec := func(r *ServiceRef) ServiceRecord {
		return ServiceRecord{ID: r.ID, KitTier: r.Tier, PerformedOn: r.PerformedOn, Odometer: r.Odometer}
	}
	first, half, full := ref(1, TierFull, date(2025, 9, 1), 5000), ref(2, TierHalfway, date(2026, 1, 20), 8150), ref(3, TierFull, date(2026, 5, 14), 12400)
	done := []ServiceRecord{rec(full), rec(first), rec(half)}
	serviced := func(k *Kit) { k.FirstService, k.LastService, k.LastFullService = first, full, full }
	for name, c := range map[string]struct {
		kit      Kit
		odo      int
		services []ServiceRecord
		archived bool
		want     string
	}{
		"each kind's latest": {with(oil, serviced), 12400, done, false, `
Full 15000/24 #3, 14 May 2028 or 27400 km
Halfway 7500/12 #2, 14 May 2027 or 19900 km next
`},
		// Under warranty the full service keeps its own year; once that is
		// over, services take turns.
		"under warranty": {with(oil, func(k *Kit) { serviced(k); k.VehicleWarrantyEndsOn = ptr(date(2027, 5, 20)) }), 12400, done, false, `
Full 15000/12 #3, 14 May 2027 or 27400 km
Halfway 7500/12 #2, 14 May 2027 or 19900 km next
`},
		"the warranty over": {with(oil, func(k *Kit) { serviced(k); k.VehicleWarrantyEndsOn = ptr(date(2026, 12, 1)) }), 12400, done, false, `
Full 15000/24 #3, 14 May 2028 or 27400 km
Halfway 7500/12 #2, 14 May 2027 or 19900 km next
`},
		// Its halfway service is at half the time already.
		"a time only": {with(oil, func(k *Kit) { serviced(k); k.IntervalDistance, k.IntervalMonths = nil, ptr(48) }), 12400, done, false, `
Full -/48 #3, 14 May 2030
Halfway -/24 #2, 14 May 2028 next
`},
		"a distance only": {with(oil, func(k *Kit) { serviced(k); k.IntervalMonths = nil }), 12400, done, false, `
Full 15000/- #3, 27400 km
Halfway 7500/- #2, 19900 km next
`},
		// By reading, then by the order they were logged.
		"two on one day": {with(oil, func(k *Kit) { k.Halfway = false; k.FirstService, k.LastService, k.LastFullService = first, full, full }), 12400,
			[]ServiceRecord{rec(ref(8, TierFull, full.PerformedOn, 12400)), rec(ref(9, TierFull, full.PerformedOn, 12400)), rec(ref(10, TierFull, full.PerformedOn, 12300))}, false, `
Full 15000/12 #9, 14 May 2027 or 27400 km
`},
		"its vehicle archived": {with(oil, serviced), 12400, done, true, `
Full 15000/24 #3, -
Halfway 7500/12 #2, -
`},
		"archived": {with(oil, func(k *Kit) { serviced(k); k.ArchivedAt = &today }), 12400, done, false, `
Full 15000/24 #3, -
Halfway 7500/12 #2, -
`},
		"archived while the break-in was waited for": {with(oil, func(k *Kit) { k.BreakInAt, k.VehiclePurchasedOn, k.ArchivedAt = ptr(1000), date(2026, 12, 1), &today }), 300, nil, false, `
Full 15000/12 never, -
Halfway 7500/12 never, -
Break-in 1000/12 never, -
`},
		"no interval": {Kit{VehiclePurchasedOn: date(2025, 5, 20)}, 12400, nil, false, `
Full -/- never, -
`},
		"the break-in waited for": {with(oil, func(k *Kit) { k.BreakInAt = ptr(1000); k.VehiclePurchasedOn = date(2026, 12, 1) }), 300, nil, false, `
Full 15000/12 never, 1 Dec 2027 or 15000 km
Halfway 7500/12 never, -
Break-in 1000/12 never, 1000 km or 1 Dec 2027 next
`},
		"the break-in missed": {with(oil, func(k *Kit) { k.BreakInAt = ptr(1000); k.VehiclePurchasedOn = date(2026, 12, 1) }), 3000, nil, false, `
Full 15000/12 never, was due at 1000 km next
Halfway 7500/12 never, -
Break-in 1000/12 missed, -
`},
		"the break-in missed, a full service done": {with(oil, func(k *Kit) { serviced(k); k.BreakInAt = ptr(1000) }), 12400, done, false, `
Full 15000/24 #3, 14 May 2028 or 27400 km
Halfway 7500/12 #2, 14 May 2027 or 19900 km next
Break-in 1000/12 missed, -
`},
		// Logged before the kit had a break-in, and on time.
		"a full service as the break-in": {with(oil, func(k *Kit) {
			k.BreakInAt = ptr(1000)
			k.FirstService = ref(4, TierFull, date(2025, 6, 20), 950)
			k.LastService, k.LastFullService = full, full
		}), 12400, append([]ServiceRecord{rec(ref(4, TierFull, date(2025, 6, 20), 950))}, done...), false, `
Full 15000/24 #3, 14 May 2028 or 27400 km
Halfway 7500/12 #2, 14 May 2027 or 19900 km next
Break-in 1000/12 #4, -
`},
		// Its time isn't over, though a halfway service came first.
		"the break-in still to be done": {with(oil, func(k *Kit) {
			k.BreakInAt, k.VehiclePurchasedOn = ptr(1000), date(2026, 10, 20)
			h := ref(5, TierHalfway, date(2026, 11, 10), 400)
			k.FirstService, k.LastService, k.HalfwaySinceFull = h, h, true
		}), 500, []ServiceRecord{rec(ref(5, TierHalfway, date(2026, 11, 10), 400))}, false, `
Full 15000/24 never, 10 Nov 2027 or 7900 km next
Halfway 7500/12 #5, -
Break-in 1000/12 never, -
`},
		// An archived vehicle's days go on, its break-in isn't missed by them.
		"the break-in, its vehicle archived": {with(oil, func(k *Kit) { k.BreakInAt = ptr(1000) }), 300, nil, true, `
Full 15000/12 never, -
Halfway 7500/12 never, -
Break-in 1000/12 never, -
`},
		"inspections": {with(oil, func(k *Kit) { serviced(k); k.Halfway, k.Inspections = false, 2 }), 12400, []ServiceRecord{rec(full)}, false, `
Full 15000/12 #3, 14 May 2027 or 27400 km
Inspection 5000/4 never, was due 14 Sep 2026 2 between next
`},
		// The latest service is a halfway one, which the kit no longer has:
		// the full one was never done, so it counts from new.
		"halfway no longer": {with(oil, func(k *Kit) { k.Halfway = false; k.FirstService, k.LastService, k.HalfwaySinceFull = half, half, true }), 12400, []ServiceRecord{rec(half)}, false, `
Full 15000/12 never, was due 20 May 2026 next
Halfway -/- #2, - past
`},
	} {
		if got := "\n" + scheduleText(c.kit.Schedule(c.services, c.odo, today, c.archived)); got != c.want {
			t.Errorf("%s:%s\nwant:%s", name, got, c.want)
		}
	}
}
