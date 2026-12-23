package stock

import (
	"slices"
	"time"
)

// ScheduleRow is one of a kit's kinds of service on its page: how often it
// comes, when it was last done and when it is due.
type ScheduleRow struct {
	Tier     KitTier
	Between  int // how many come between two full ones: an inspection's
	Distance *int
	Months   *int
	Last     *ServiceRef // nil: never
	Missed   bool        // a break-in not done, and no longer waited for
	Due      Due         // DueNone while its turn isn't known
	Next     bool        // the one to do next, among several
	Past     bool        // done, but the kit no longer has it
}

// Schedule lists the kinds of service the kit has, the full one first, from
// its services on the vehicle, in any order. Archived says its vehicle is:
// then, as on an archived kit, nothing is next or due.
func (k Kit) Schedule(services []ServiceRecord, currentOdo int, today time.Time, archived bool) []ScheduleRow {
	archived = archived || k.Archived()
	last := map[KitTier]*ServiceRef{}
	var firstFull *ServiceRef
	for _, s := range services {
		ref := ServiceRef{ID: s.ID, PerformedOn: s.PerformedOn, Odometer: s.Odometer, Tier: s.KitTier}
		if l := last[ref.Tier]; l == nil || l.earlier(ref) || !ref.earlier(*l) && l.ID < ref.ID {
			last[ref.Tier] = &ref
		}
		if ref.Tier == TierFull && (firstFull == nil || ref.earlier(*firstFull)) {
			firstFull = &ref
		}
	}
	rows := []ScheduleRow{{Tier: TierFull, Distance: k.IntervalDistance, Months: k.FullMonths(currentOdo, today), Due: k.FullDue(currentOdo, today)}}
	if k.Halfway {
		rows = append(rows, ScheduleRow{Tier: TierHalfway, Distance: k.HalfwayStep(), Months: k.HalfwayMonths()})
	}
	if k.Inspections > 0 {
		rows = append(rows, ScheduleRow{Tier: TierInspection, Between: k.Inspections, Distance: k.InspectionStep(), Months: k.InspectionMonths()})
	}
	if k.HasBreakIn() {
		// A full service done in its time is the break-in, as the warranty
		// takes it (WarrantyKit.misses): one logged before the kit had one.
		if last[TierBreakIn] == nil && firstFull != nil && k.InBreakInWindow(*firstFull) {
			last[TierBreakIn] = firstFull
		}
		due := k.BreakInDue(currentOdo, today)
		inTime := k.InBreakInWindow(ServiceRef{PerformedOn: today, Odometer: currentOdo}) // it can still be done
		rows = append(rows, ScheduleRow{Tier: TierBreakIn, Distance: k.BreakInAt, Months: k.BreakInTime(), Due: due,
			Missed: last[TierBreakIn] == nil && !inTime && (k.LastService != nil || !archived && due.State == DueNone)})
	}
	if l := k.LastDone(); l != nil && !slices.ContainsFunc(rows, func(r ScheduleRow) bool { return r.Tier == l.Tier }) {
		// The latest service is of a kind the kit had before it was edited.
		rows = append(rows, ScheduleRow{Tier: l.Tier, Past: true})
	}
	due, next := k.Due(currentOdo, today), k.NextTier(currentOdo, today)
	for i := range rows {
		r := &rows[i]
		r.Last = last[r.Tier]
		isNext := r.Tier == next && due.State != DueNone && !archived
		r.Next = isNext && len(rows) > 1
		if isNext {
			r.Due = due
		} else if archived || r.Due.State == "" {
			r.Due = Due{State: DueNone}
		}
	}
	return rows
}
