package stock

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Readiness summarises whether stock covers a kit.
type Readiness struct {
	Lines      int
	ShortLines int
	Archived   int // lines for archived items, which count in neither
}

// All is how many lines the kit has, the archived ones too.
func (r Readiness) All() int { return r.Lines + r.Archived }

// Ready reports whether every line is covered (and the kit is not empty).
func (r Readiness) Ready() bool { return r.Lines > 0 && r.ShortLines == 0 }

// ReadinessOf checks a slice of kit lines against the current stock. Lines
// for archived items don't count: they are no longer kept, and the kit
// should be edited.
func ReadinessOf(lines []KitLine) Readiness {
	var r Readiness
	for _, l := range lines {
		if l.Archived {
			r.Archived++
			continue
		}
		r.Lines++
		if l.Short() > 0 {
			r.ShortLines++
		}
	}
	return r
}

// Listed reports whether what the line is missing is on the shopping list:
// listed holds the amount each item's entry asks for (base units; an entry
// without an amount isn't in it). Lines that miss nothing, and archived
// ones, which nothing is added for, are never listed.
func (l KitLine) Listed(listed map[int64]float64) bool {
	short := l.Short()
	if short <= 0 || l.Archived {
		return false
	}
	q, ok := listed[l.ItemID]
	return ok && q >= short
}

// ToList counts the lines that miss something not yet on the shopping list
// (see Listed): what the kit's Add to shopping list would add.
func ToList(lines []KitLine, listed map[int64]float64) int {
	n := 0
	for _, l := range lines {
		if l.Short() > 0 && !l.Archived && !l.Listed(listed) {
			n++
		}
	}
	return n
}

// ActiveLines returns the lines of the service due next: the halfway service
// one's, or the full ones (a break-in's too).
func (k Kit) ActiveLines(currentOdo int, today time.Time) []KitLine {
	if k.NextIsInspection(currentOdo, today) {
		return nil // an inspection takes no parts
	}
	if k.NextIsHalfway(currentOdo, today) {
		return k.HalfwayLines
	}
	return k.Lines
}

// ReadinessAt checks the lines of the kit's next due schedule against the
// current stock.
func (k Kit) ReadinessAt(currentOdo int, today time.Time) Readiness {
	return ReadinessOf(k.ActiveLines(currentOdo, today))
}

// DueState is the reminder state of a kit with an interval.
type DueState string

const (
	DueNone    DueState = "none" // no interval configured
	DueOK      DueState = "ok"
	DueSoon    DueState = "soon"
	DueOverdue DueState = "overdue"
)

// Rank orders states from most to least urgent.
func (s DueState) Rank() int {
	switch s {
	case DueOverdue:
		return 0
	case DueSoon:
		return 1
	case DueOK:
		return 2
	}
	return 3
}

// Label is a short badge text.
func (s DueState) Label() string {
	switch s {
	case DueOverdue:
		return "Overdue"
	case DueSoon:
		return "Due soon"
	case DueOK:
		return "On track"
	}
	return "No interval"
}

// Due is the computed reminder of a kit.
type Due struct {
	State        DueState
	DueDate      *time.Time
	DueOdometer  *int
	DistanceLeft *int
	DaysLeft     *int
	Unit         DistanceUnit // what DueOdometer and DistanceLeft are in
	// IntervalDistance and IntervalDays are how long the two limits are, from
	// what they count from to when they are due: what Used divides by.
	IntervalDistance int
	IntervalDays     int
	// DistanceState and TimeState are each limit's own state, DueNone
	// without it. State is the more urgent of the two.
	DistanceState DueState
	TimeState     DueState
}

// dueSoonDistance returns the distance within which a distance interval
// counts as "due soon": the settings' share of the interval
// (Settings.DueSoonPercent, 10%), at least their minimum in the vehicle's
// unit (Settings.DueSoonMin: 500 km, 300 mi), but never more than half of
// it (or a short interval is "soon" right away).
func dueSoonDistance(intervalDistance int, u DistanceUnit) int {
	set := cur()
	return min(max(set.DueSoonMin(u), intervalDistance*set.DueSoonPercent/100), intervalDistance/2)
}

// Start is where a vehicle's schedules count from before its first
// service with a kit: the manual's milestones, from 0 and the day it was
// first registered (Vehicle.FirstRegisteredOn; the purchase day for a
// vehicle bought new, Vehicle.BoughtNew), as if the first owner had kept to
// them. Only the user's own
// services are logged, so the first one due is the next milestone after the
// purchase (Purchased, at the reading Odo): Lark, bought at 2 350 km,
// owes its 15 000 km service at 15 000, not 17 350.
type Start struct {
	Registered time.Time
	Purchased  time.Time
	Odo        int
	// Unit is what the vehicle's distances are in: its Due soon threshold
	// and the words of a Due (Due.Summary).
	Unit DistanceUnit
}

// base is an interval's last milestone at or before the purchase: the last
// multiple of distance from 0 at or below the purchase reading, and the last
// step of months from Registered not after the purchase day (each counted
// from Registered, so month ends don't drift). Without a distance, the
// purchase reading; without months, the purchase day.
func (s Start) base(distance, months *int) (time.Time, int) {
	date, odo := DateOnly(s.Purchased), s.Odo
	if distance != nil && *distance > 0 {
		odo = s.Odo / *distance * *distance
	}
	if months != nil && *months > 0 {
		date, _ = s.dates(*months)
	}
	return date, odo
}

// dates are the last step of months from Registered at or before the
// purchase day, and the next one: the first due after it. Both count from
// Registered (31 May + 12 months is 31 May, though + 6 is 30 Nov).
func (s Start) dates(months int) (last, next time.Time) {
	bought, reg := DateOnly(s.Purchased), DateOnly(s.Registered)
	if !reg.Before(bought) {
		return bought, addMonths(bought, months)
	}
	y1, m1, _ := reg.Date()
	y2, m2, _ := bought.Date()
	n := ((y2-y1)*12 + int(m2-m1)) / months
	for n > 0 && addMonths(reg, n*months).After(bought) {
		n--
	}
	for !addMonths(reg, (n+1)*months).After(bought) {
		n++
	}
	return addMonths(reg, n*months), addMonths(reg, (n+1)*months)
}

// day is the day of the month its milestones fall on: the registration's,
// or the purchase's when registered then or later (dates).
func (s Start) day() int {
	if reg := DateOnly(s.Registered); reg.Before(DateOnly(s.Purchased)) {
		return reg.Day()
	}
	return DateOnly(s.Purchased).Day()
}

// startOf is the Start of a vehicle first registered on registered, bought
// on purchased at the reading odo. A vehicle bought new (registered nil,
// Vehicle.BoughtNew) was registered when bought, at 0.
func startOf(registered *time.Time, purchased time.Time, odo int, unit DistanceUnit) Start {
	s := Start{Registered: purchased, Purchased: purchased, Odo: odo, Unit: unit}
	if registered != nil {
		s.Registered = *registered
	}
	return s
}

// start is the vehicle's Start.
func (v Vehicle) start() Start {
	return startOf(v.FirstRegisteredOn, v.PurchasedOn, v.OdometerAtPurchase, v.DistanceUnit)
}

// bought is the kit's vehicle's Start, the purchase's.
func (k Kit) bought() Start {
	return startOf(k.VehicleFirstRegisteredOn, k.VehiclePurchasedOn, k.VehicleOdometerAtPurchase, k.VehicleDistanceUnit)
}

// start is the kit's Start: its vehicle's, moved to the kit's first
// service when that is before the purchase (Start.from).
func (k Kit) start() Start {
	return k.bought().from(k.FirstService)
}

// from is the Start of a kit whose first service is first: when that was
// before the purchase (a previous owner's, from the service book), it takes
// the purchase's place, so the kit counts from the last milestone at or
// before it, and nothing before it is judged (the first service logged is
// never overdue). Otherwise s.
func (s Start) from(first *ServiceRef) Start {
	if first != nil && first.before(s) {
		s.Purchased, s.Odo = first.PerformedOn, first.Odometer
	}
	return s
}

// before reports whether the service was before the purchase: dated before
// the day the vehicle was bought.
func (r ServiceRef) before(s Start) bool {
	return DateOnly(r.PerformedOn).Before(DateOnly(s.Purchased))
}

// breakInOn reports whether a kit with the reading at and the time months
// (breakInTime, nil for none) for its break-in has one on its vehicle
// (bought at the reading s.Odo on s.Purchased): bought below it and before
// its day (breakInDate), or its first service (first) was before the
// purchase, inside the break-in window (breakInWindow: that service is the
// break-in), or is a break-in logged. A break-in logged stays one when the
// kit's Break-in at or Break-in by, or the purchase, changes past it since:
// it is judged by the numbers as they are now (WarrantyKit.misses), as on a
// vehicle bought new, and its edit form keeps it. A service being saved
// isn't one yet (store.checkKitTier passes it with no tier).
func breakInOn(at, months *int, s Start, first *ServiceRef) bool {
	if at == nil {
		return false
	}
	day := breakInDate(months, s)
	if s.Odo < *at && (day == nil || DateOnly(s.Purchased).Before(*day)) {
		return true
	}
	return first != nil && (first.Tier == TierBreakIn || first.before(s) && breakInWindow(*at, months, s, *first))
}

// breakInTime is a break-in's time: Break-in by (by), or the kit's months
// without it; nil when the kit has neither.
func breakInTime(by, months *int) *int {
	if by != nil {
		return by
	}
	return months
}

// breakInDate is the day a break-in with the time months is due by: months
// from the vehicle's first registration (its purchase day, bought new), as
// a manual counts from new. Nil without months.
func breakInDate(months *int, s Start) *time.Time {
	if months == nil {
		return nil
	}
	day := addMonths(DateOnly(s.Registered), *months)
	return &day
}

// breakInWindow reports whether a service (r) is inside the break-in window
// of a kit with the reading at and the time months (breakInTime) on the
// vehicle bought as s: read by at and its grace (WarrantyGrace), and done
// by the break-in's day (breakInDate) and its grace (WarrantyGraceDays).
// The kit's first service there is its break-in; past either, a full one
// in the missed break-in's place (store.checkKitTier).
func breakInWindow(at int, months *int, s Start, r ServiceRef) bool {
	if r.Odometer > at+WarrantyGrace(at) {
		return false
	}
	day := breakInDate(months, s)
	return day == nil || !DateOnly(r.PerformedOn).After(day.AddDate(0, 0, WarrantyGraceDays(*day, *months)))
}

// dueFrom works out when a service is due: intervalDistance and
// intervalMonths after ref, the service it counts from, or after the
// interval's last milestone before the purchase without one (Start.base).
func dueFrom(ref *ServiceRef, start Start, intervalDistance, intervalMonths *int, currentOdo int, today time.Time) Due {
	return dueFromBy(addMonths, ref, start, intervalDistance, intervalMonths, currentOdo, today)
}

// dueFromBy is dueFrom with add for the months after ref: addMonths, or
// addStep for an inspection.
func dueFromBy(add func(time.Time, int) time.Time, ref *ServiceRef, start Start, intervalDistance, intervalMonths *int, currentOdo int, today time.Time) Due {
	if intervalDistance == nil && intervalMonths == nil {
		return Due{State: DueNone}
	}
	fromDate, fromOdo := start.base(intervalDistance, intervalMonths)
	if ref != nil {
		fromDate, fromOdo = ref.PerformedOn, ref.Odometer
	}
	d := Due{Unit: start.Unit, DistanceState: DueNone, TimeState: DueNone}
	if intervalDistance != nil {
		dueOdo := fromOdo + *intervalDistance
		left := dueOdo - currentOdo
		d.DueOdometer, d.DistanceLeft, d.IntervalDistance = &dueOdo, &left, *intervalDistance
		d.DistanceState = dueState(left, dueSoonDistance(*intervalDistance, start.Unit))
	}
	if intervalMonths != nil {
		dueDate := add(DateOnly(fromDate), *intervalMonths)
		if ref == nil {
			_, dueDate = start.dates(*intervalMonths)
		}
		days := int(dueDate.Sub(DateOnly(today)).Hours() / 24)
		d.DueDate, d.DaysLeft = &dueDate, &days
		// Settings.DueSoonDays, but never more than half the interval, or a
		// monthly service would be "soon" right after it was done.
		intervalDays := int(dueDate.Sub(DateOnly(fromDate)).Hours() / 24)
		d.IntervalDays = intervalDays
		d.TimeState = dueState(days, min(cur().DueSoonDays, intervalDays/2))
	}
	d.State = d.DistanceState
	if d.TimeState.Rank() < d.State.Rank() {
		d.State = d.TimeState
	}
	return d
}

// dueState is the state of one limit with left to go, due soon from soon
// on.
func dueState(left, soon int) DueState {
	switch {
	case left < 0:
		return DueOverdue
	case left <= soon:
		return DueSoon
	}
	return DueOK
}

// HalfwayDue computes when the kit's halfway service is due: a step
// (HalfwayStep and HalfwayMonths: half the distance at the full time, or half
// the time on a kit with a time only) after the latest service of either
// kind, or after the step's last milestone before the purchase (Start)
// before the first.
func (k Kit) HalfwayDue(currentOdo int, today time.Time) Due {
	if !k.Halfway || k.Archived() {
		return Due{State: DueNone}
	}
	return dueFrom(k.counted(), k.start(), k.HalfwayStep(), k.HalfwayMonths(), currentOdo, today)
}

// counted is the service the schedules count from: the latest one, unless
// that is the break-in, which no schedule counts from (the manual's
// intervals run from new): then the milestones (Start), or, for a break-in
// that is also the first full service, its date (breakInFull). A halfway
// service of a kit no longer on Halfway counts for nothing, so the last full
// one does, as if they were never logged.
func (k Kit) counted() *ServiceRef {
	if !k.Halfway && k.LastService != nil && k.LastService.Tier == TierHalfway {
		return k.lastFull()
	}
	if k.LastService != nil && k.LastService.Tier == TierBreakIn {
		return k.breakInFull()
	}
	return k.LastService
}

// lastFull is the full service the warranty's schedule counts from: the
// last one, or, before the first, a break-in that is also the first full
// service (breakInFull).
func (k Kit) lastFull() *ServiceRef {
	if k.LastFullService != nil {
		return k.LastFullService
	}
	return k.breakInFull()
}

// breakInFull is the kit's break-in when it is also the first full service
// (BreakInIsFull: a light rider's, done once the first full service's time
// was close): the schedules then count the time from it, and the distance
// from 0 still (Start: a vehicle with a break-in was bought below its first
// milestone), as a manual counts it (a break-in at 1 000 km never moves the
// first full service past 10 000). Nil otherwise.
func (k Kit) breakInFull() *ServiceRef {
	if k.BreakIn == nil || !BreakInIsFull(*k.BreakIn, breakInStart(k.bought(), k.start(), *k.BreakIn), k.IntervalMonths) {
		return nil
	}
	_, odo := k.start().base(k.IntervalDistance, nil)
	return &ServiceRef{ID: k.BreakIn.ID, PerformedOn: k.BreakIn.PerformedOn, Odometer: odo, Tier: TierBreakIn}
}

// breakInStart is the Start a break-in is weighed from as the kit's first
// full service (BreakInIsFull), from the purchase's Start bought and the
// kit's (start): the kit's, or, for a break-in from before the purchase (the
// service book: it is the kit's first service, and took the purchase's
// place), the vehicle as bought new on its registration day, as the book's
// milestones before it count. A previous owner's break-in then counts as
// the first full service as it would on a bike bought new: one done just
// past the year counts as that year's, rather than restart nothing.
func breakInStart(bought, start Start, breakIn ServiceRef) Start {
	if breakIn.before(bought) {
		return Start{Registered: bought.Registered, Purchased: bought.Registered, Unit: bought.Unit}
	}
	return start
}

// BreakInIsFull reports whether a break-in also counts as the kit's first
// full service: it was done in the last quarter of the first full service's
// time (FullTakesOver; about 3 months on a 12-month kit, counted from start),
// or past it. A light rider reaches Break-in at near the end of the year, so
// that break-in is the yearly service too; a normal rider's, in the first
// months, restarts nothing. By time only: a kit without months has none.
// Never by due soon: that is a setting for reminders, and this moves the
// next full service and the warranty.
func BreakInIsFull(breakIn ServiceRef, start Start, months *int) bool {
	if months == nil {
		return false
	}
	full := dueFrom(nil, start, nil, months, 0, breakIn.PerformedOn)
	from, _ := start.base(nil, months)
	days := int(full.DueDate.Sub(from).Hours() / 24)
	return *full.DaysLeft <= days/FullTakesOver
}

// FullDue computes when the kit's full service is next due. No schedule
// counts from a break-in, unless it is also the first full service (by its
// time only: counted, lastFull).
//   - A break-in missed (breakInMissed) is due as the full service, at
//     the break-in's reading (breakInDue).
//   - While the break-in is waited for (breakInPending), its own interval
//     from new (Start), with a warranty or without: the first service is
//     the break-in or the full one, so nothing takes turns yet.
//   - While the vehicle is under warranty (UnderWarranty), it counts its
//     own interval from the last full service, or from its last milestone
//     before the purchase (Start) before the first: halfway services
//     never move it, as a warranty asks.
//
// Before the first service, every case counts from its own interval's last
// milestone before the purchase (Start.base).
//   - Without a warranty and without a halfway service, from the
//     last service (never a halfway one, logged while the kit had them).
//   - Otherwise (no warranty, or it has ended) services take turns, each a
//     step (HalfwayStep and HalfwayMonths) after the one before: after an
//     halfway service the full one is a step on, after anything else
//     two (the halfway one comes first).
func (k Kit) FullDue(currentOdo int, today time.Time) Due {
	if (k.IntervalDistance == nil && k.IntervalMonths == nil) || k.Archived() {
		return Due{State: DueNone}
	}
	if k.breakInMissed(currentOdo, today) {
		// A break-in this overdue is a full service: due since the
		// break-in's reading, or the break-in's year.
		return k.breakInDue(currentOdo, today)
	}
	if k.breakInPending(currentOdo) {
		// Waiting for the break-in, the first service is the break-in or the
		// full one (never a halfway service), so nothing takes turns yet: the
		// kit's own interval from new, with a warranty or without.
		return dueFrom(nil, k.start(), k.IntervalDistance, k.IntervalMonths, currentOdo, today)
	}
	if k.UnderWarranty(currentOdo, today) {
		return dueFrom(k.lastFull(), k.start(), k.IntervalDistance, k.IntervalMonths, currentOdo, today)
	}
	last := k.counted()
	if !k.Halfway {
		return dueFrom(last, k.start(), k.IntervalDistance, k.IntervalMonths, currentOdo, today)
	}
	steps := 2
	if k.HalfwaySinceFull {
		steps = 1
	}
	var distance, months *int
	if step := k.HalfwayStep(); step != nil {
		distance = ptrTo(steps * *step)
	}
	if m := k.HalfwayMonths(); m != nil {
		months = ptrTo(steps * *m)
	}
	return dueFrom(last, k.start(), distance, months, currentOdo, today)
}

// FullMonths is the longest time from one full service to the next, as the
// Schedule shows it: the kit's months where FullDue counts its own interval
// (under warranty, waiting for the break-in, without a halfway service), two
// steps where services take turns, the halfway one between them. Its distance
// is the kit's either way, as a halfway step is half of it.
func (k Kit) FullMonths(currentOdo int, today time.Time) *int {
	k.ArchivedAt = nil // archiving it changes nothing about its interval
	step := k.HalfwayMonths()
	if !k.Halfway || step == nil || k.breakInPending(currentOdo) || k.UnderWarranty(currentOdo, today) {
		return k.IntervalMonths
	}
	return ptrTo(2 * *step)
}

func ptrTo(n int) *int { return &n }

// NextIsBreakIn reports whether the kit's next service is a new vehicle's
// break-in: it has a reading for one (BreakInAt), nothing has been logged
// with it yet, the vehicle was bought below that reading and hasn't gone
// past its first full distance since (breakInPending: a kit added long after
// the break-in doesn't ask for one). The break-in takes the full parts
// (ActiveLines); its first service read by Break-in at + the grace
// (WarrantyGrace) must be it (store.checkKitTier), and no schedule counts from it unless it is also
// the first full service (breakInFull).
//
// Past Break-in at and its grace (WarrantyGrace) the break-in is missed
// (breakInMissed): it can no longer be logged at the reading, so the full
// service is next, due since the break-in's reading (FullDue).
//
// An inspection that comes first goes before it (NextIsInspection).
func (k Kit) NextIsBreakIn(currentOdo int, today time.Time) bool {
	return k.breakInPending(currentOdo) && !k.breakInMissed(currentOdo, today) && !k.NextIsInspection(currentOdo, today)
}

// breakInPending reports whether the kit still waits for the vehicle's
// break-in: it has one, nothing has been logged with it, and the vehicle
// hasn't gone past its first full distance (from 0: a vehicle with a
// break-in was bought below its first milestone), or is still inside the
// break-in's window, where the store refuses a Full (Break-in at 950 on a
// kit of 1 000).
func (k Kit) breakInPending(currentOdo int) bool {
	if !k.HasBreakIn() || k.LastService != nil || k.Archived() {
		return false
	}
	_, from := k.start().base(k.IntervalDistance, nil)
	return k.IntervalDistance == nil || currentOdo < from+*k.IntervalDistance ||
		currentOdo <= *k.BreakInAt+WarrantyGrace(*k.BreakInAt)
}

// BreakInMissed reports whether the break-in is still waited for but the
// vehicle is past its window, the reading or the day (breakInWindow): it
// can no longer be logged then, so the full service is next in its place,
// due since the break-in's reading or day (FullDue), and the pages say the
// break-in was missed.
func (k Kit) BreakInMissed(currentOdo int, today time.Time) bool {
	return k.breakInMissed(currentOdo, today)
}

func (k Kit) breakInMissed(currentOdo int, today time.Time) bool {
	return k.breakInPending(currentOdo) && !breakInWindow(*k.BreakInAt, k.BreakInTime(), k.bought(), ServiceRef{PerformedOn: today, Odometer: currentOdo})
}

// InBreakInWindow reports whether a service (r) is inside the kit's
// break-in window on its vehicle (breakInWindow): read by Break-in at and
// its grace, and done by the break-in's day and its grace. False for a kit
// without Break-in at.
func (k Kit) InBreakInWindow(r ServiceRef) bool {
	return k.BreakInAt != nil && breakInWindow(*k.BreakInAt, k.BreakInTime(), k.bought(), r)
}

// BreakInTime is the kit's break-in's time (breakInTime): Break-in by, or
// its own months.
func (k Kit) BreakInTime() *int { return breakInTime(k.BreakInMonths, k.IntervalMonths) }

// BreakInDate is the day the kit's break-in was due by (breakInDate), nil
// without a time: what the pages name when it was missed.
func (k Kit) BreakInDate() *time.Time { return breakInDate(k.BreakInTime(), k.bought()) }

// HasBreakIn reports whether the kit has a break-in on its vehicle: it says
// at what reading (BreakInAt), and the vehicle was bought below it and
// before its day (new), or the kit's first service is from before the
// purchase and inside the break-in window, or is the break-in logged
// (breakInOn). Only then can a service with it be one (store.checkKitTier).
func (k Kit) HasBreakIn() bool {
	return breakInOn(k.BreakInAt, k.BreakInTime(), k.bought(), k.FirstService)
}

// BreakInDue computes when the break-in is due (NextIsBreakIn): at the
// reading BreakInAt, or its time (Break-in by, or the kit's months) from
// new (Start), whichever comes first. A light rider reaches the year before Break-in at: then the
// break-in is the yearly service too (BreakInIsFull), and its date must
// not pass unseen. While it is waited for, also when an inspection that
// comes first is next (NextIsInspection).
func (k Kit) BreakInDue(currentOdo int, today time.Time) Due {
	if !k.breakInPending(currentOdo) || k.breakInMissed(currentOdo, today) {
		return Due{State: DueNone}
	}
	return k.breakInDue(currentOdo, today)
}

// breakInDue is when the break-in's reading or time comes: BreakInAt, or its
// time (breakInTime) from its last milestone before the purchase
// (Start.base: the registration, as the vehicle has a break-in).
// The reading counts from the purchase reading, so it is "due soon" within
// half of what is left to ride from there (as on a vehicle bought at 0),
// not of the whole Break-in at.
func (k Kit) breakInDue(currentOdo int, today time.Time) Due {
	from := &ServiceRef{Odometer: k.VehicleOdometerAtPurchase}
	byReading := dueFrom(from, k.start(), ptrTo(*k.BreakInAt-from.Odometer), nil, currentOdo, today)
	months := k.BreakInTime()
	if months == nil {
		return byReading
	}
	return byReading.or(dueFrom(nil, k.start(), nil, months, currentOdo, today))
}

// or puts together a Due by a reading only (d) and one by a date only (o),
// whichever comes first, as dueFrom does for an interval with both.
func (d Due) or(o Due) Due {
	d.DueDate, d.DaysLeft, d.IntervalDays, d.TimeState = o.DueDate, o.DaysLeft, o.IntervalDays, o.TimeState
	if o.State.Rank() < d.State.Rank() {
		d.State = o.State
	}
	return d
}

// UnderWarranty reports whether the kit's vehicle is under warranty
// (Warranty): its full service then keeps its own deadline (FullDue).
func (k Kit) UnderWarranty(currentOdo int, today time.Time) bool {
	return k.Warranty(currentOdo, today).Runs()
}

// NextIsHalfway reports whether the halfway service is next.
//   - Once it has been done since the last full service, the full one is.
//   - The full one takes over once it is close (fullClose), with a warranty
//     or without: a halfway service skipped, or never reached by a
//     light rider, doesn't stay next until the full one is overdue.
//   - Without a warranty running, they take turns.
//   - Under warranty the full service keeps its own deadline: it also comes
//     first when the halfway one wouldn't fall due before it
//     (dueBefore).
func (k Kit) NextIsHalfway(currentOdo int, today time.Time) bool {
	if !k.Halfway || k.Archived() || k.HalfwaySinceFull || k.breakInPending(currentOdo) {
		return false
	}
	full := k.FullDue(currentOdo, today)
	if k.fullClose(full) {
		return false
	}
	if !k.UnderWarranty(currentOdo, today) {
		return true
	}
	return dueBefore(k.HalfwayDue(currentOdo, today), full)
}

// FullTakesOver is the share of the kit's interval (its distance, and its
// months in days) left before the full service, within which the full
// service is next rather than the halfway one: the last quarter.
const FullTakesOver = 4

// fullClose reports whether the full service (full, FullDue) is close
// enough to come before a halfway one: overdue, due soon, or within
// the last quarter of the kit's interval (FullTakesOver: 2 500 km or about 3
// months on a 10 000 km / 12 month kit), by distance or by date.
func (k Kit) fullClose(full Due) bool {
	if full.State == DueSoon || full.State == DueOverdue {
		return true
	}
	if full.DistanceLeft != nil && k.IntervalDistance != nil && *full.DistanceLeft <= *k.IntervalDistance/FullTakesOver {
		return true
	}
	if full.DaysLeft != nil && k.IntervalMonths != nil {
		days := int(full.DueDate.Sub(addMonths(*full.DueDate, -*k.IntervalMonths)).Hours() / 24)
		if *full.DaysLeft <= days/FullTakesOver {
			return true
		}
	}
	return false
}

// dueBefore reports whether a may fall due strictly before b. Each falls
// due at whichever of its odometer target and date comes first, and a
// distance doesn't turn into days, so a comes first when it is earlier in
// either: in an odometer target or date both have, or in one b has none of
// (a full service with no day to count its months from must not hide an
// halfway one's date). A tie in one goes by the other; a tie in all
// goes to b.
func dueBefore(a, b Due) bool {
	if a.DueOdometer != nil && (b.DueOdometer == nil || *a.DueOdometer < *b.DueOdometer) {
		return true
	}
	return a.DueDate != nil && (b.DueDate == nil || a.DueDate.Before(*b.DueDate))
}

// fullFrom is the service the full one counts from (FullDue), nil before
// the first (the Start's milestones): on a kit without a halfway service
// service, the last full one or, without a warranty, the last service; a
// break-in only when it is also the first full service (counted,
// lastFull).
func (k Kit) fullFrom(currentOdo int, today time.Time) *ServiceRef {
	if k.UnderWarranty(currentOdo, today) {
		return k.lastFull()
	}
	return k.counted()
}

// InspectionDue computes when the kit's next inspection is due: a step
// (InspectionStep, InspectionMonths) after the later of the last inspection
// and the service the full one counts from (fullFrom), or after the step's
// last milestone before the purchase (Start) before either, like a dash
// reset; a step keeps the day of the month of what the full service counts
// from (addStep). No other schedule reads an inspection.
func (k Kit) InspectionDue(currentOdo int, today time.Time) Due {
	if k.Inspections == 0 || k.Archived() {
		return Due{State: DueNone}
	}
	from := k.fullFrom(currentOdo, today)
	day := k.start().day()
	if from != nil {
		day = DateOnly(from.PerformedOn).Day()
	}
	if since := k.inspectionsSince(from); len(since) > 0 {
		from = &since[len(since)-1]
	}
	step := func(t time.Time, n int) time.Time { return addStep(t, n, day) }
	return dueFromBy(step, from, k.start(), k.InspectionStep(), k.InspectionMonths(), currentOdo, today)
}

// inspectionsSince are the inspections after from, the service the full
// one counts from. When nil (before the first), it counts from the Start's
// last milestone (Start.base): a previous owner's inspection (the service
// book) before it, by the reading or the date the kit has, belongs to a
// cycle the full service doesn't count either; one at or after it is this
// cycle's, as on the vehicle bought new.
func (k Kit) inspectionsSince(from *ServiceRef) []ServiceRef {
	since := k.InspectionsSinceFull
	if from == nil {
		date, odo := k.start().base(k.IntervalDistance, k.IntervalMonths)
		before := func(r ServiceRef) bool {
			return k.IntervalDistance != nil && r.Odometer < odo || k.IntervalMonths != nil && DateOnly(r.PerformedOn).Before(date)
		}
		for len(since) > 0 && before(since[0]) {
			since = since[1:]
		}
	}
	for from != nil && len(since) > 0 && !from.earlier(since[0]) {
		since = since[1:]
	}
	return since
}

// earlier reports whether r was done before o: by day, then reading.
func (r ServiceRef) earlier(o ServiceRef) bool {
	a, b := DateOnly(r.PerformedOn), DateOnly(o.PerformedOn)
	if !a.Equal(b) {
		return a.Before(b)
	}
	return r.Odometer < o.Odometer
}

// NextIsInspection reports whether an inspection is next: not once the kit
// has had its Inspections since the service the full one counts from (like
// a service indicator counting visits: one done early by distance and the
// next by time would otherwise fit one more in), nor when the full service
// is overdue; otherwise when it falls due strictly before the full service,
// by reading or by date, and the full service isn't close
// (inspectionFirst). While the break-in is waited for, also only when it
// comes before the break-in (inspectionBeforeBreakIn): a light rider's
// checks come by time, as they would after it.
func (k Kit) NextIsInspection(currentOdo int, today time.Time) bool {
	if k.Inspections == 0 || k.Archived() {
		return false
	}
	today = DateOnly(today) // the same answer at any hour of the day
	if len(k.inspectionsSince(k.fullFrom(currentOdo, today))) >= k.Inspections {
		return false
	}
	full := k.FullDue(currentOdo, today)
	if full.State == DueOverdue {
		return false
	}
	insp := k.InspectionDue(currentOdo, today)
	if k.breakInPending(currentOdo) && (k.breakInMissed(currentOdo, today) || !k.inspectionBeforeBreakIn(insp, currentOdo, today)) {
		return false
	}
	return k.inspectionFirst(insp, full, currentOdo, today)
}

// inspectionBeforeBreakIn reports whether the inspection (insp) comes before
// the break-in it waits beside (breakInDue): by its reading and its date, or,
// once the vehicle's pace is known, in days at that pace (a vehicle kept
// PaceDays and not ridden counts by the dates alone). The form keeps the
// break-in before the first step's distance, so it is the date that brings
// an inspection first: a light rider's, or a vehicle left standing. One
// overdue gives way to the break-in within half a step's days of it: the
// warranty reads the break-in, never an inspection.
func (k Kit) inspectionBeforeBreakIn(insp Due, currentOdo int, today time.Time) bool {
	bi := k.breakInDue(currentOdo, today)
	byReading := insp.DueOdometer != nil && (bi.DueOdometer == nil || *insp.DueOdometer < *bi.DueOdometer)
	byDate := insp.DueDate != nil && (bi.DueDate == nil || insp.DueDate.Before(*bi.DueDate))
	perDay, known := k.pace(currentOdo, today)
	if !known && DateOnly(today).Sub(DateOnly(k.VehiclePurchasedOn)).Hours()/24 >= PaceDays {
		perDay, known = 0, true
	}
	if !known {
		return byReading && byDate
	}
	left := daysLeft(bi, perDay)
	if daysLeft(insp, perDay) >= left {
		return false
	}
	return insp.State != DueOverdue || left > k.halfStepDays(today, perDay)
}

// daysLeft is how many days until d comes at perDay a day: the sooner of
// its date and its reading (none at a pace of 0).
func daysLeft(d Due, perDay float64) float64 {
	left := math.Inf(1)
	if d.DaysLeft != nil {
		left = float64(*d.DaysLeft)
	}
	if d.DistanceLeft != nil && perDay > 0 {
		left = math.Min(left, float64(*d.DistanceLeft)/perDay)
	}
	return left
}

// halfStepDays is half an inspection's step in days: its months from today,
// or, on a kit with a distance only, its distance at perDay a day.
func (k Kit) halfStepDays(today time.Time, perDay float64) float64 {
	if m := k.InspectionMonths(); m != nil {
		return addMonths(today, *m).Sub(today).Hours() / 24 / 2
	}
	if step := k.InspectionStep(); step != nil && perDay > 0 {
		return float64(*step) / perDay / 2
	}
	return 0
}

// inspectionFirst reports whether the inspection (insp) comes before the
// full service (full), which then isn't within half a step. Coming first
// by both reading and date (a vehicle bought new, every cycle after the
// first full service), or on a kit with one of them, the full service
// within half a step by either takes over (inspectionClose). Coming first
// by only one, on a used vehicle whose reading and months are at different
// steps (bought at 45 000 km on a 60 000 km / 36 month kit, registered that
// day: the next step's 60 000 km is the full service's, its months a year
// away), which comes first depends on how fast the vehicle is ridden: the
// readings are turned into days at its pace since the purchase (pace), and
// the full service takes over within half a step's days. Before the pace
// is known, as the first case.
func (k Kit) inspectionFirst(insp, full Due, currentOdo int, today time.Time) bool {
	byReading := insp.DueOdometer != nil && (full.DueOdometer == nil || *insp.DueOdometer < *full.DueOdometer)
	byDate := insp.DueDate != nil && (full.DueDate == nil || insp.DueDate.Before(*full.DueDate))
	if !byReading && !byDate {
		return false
	}
	perDay, known := k.pace(currentOdo, today)
	if byReading == byDate || k.IntervalDistance == nil || k.IntervalMonths == nil || !known {
		closeByReading, closeByDate := k.inspectionClose(full)
		return !closeByReading && !closeByDate
	}
	half := float64(addMonths(today, *k.InspectionMonths()).Sub(today).Hours()/24) / 2
	return daysLeft(insp, perDay) < daysLeft(full, perDay) && daysLeft(full, perDay) > half
}

// pace is how far the kit's vehicle is ridden a day, from the purchase to
// today's reading: known once it has been kept PaceDays and ridden.
func (k Kit) pace(currentOdo int, today time.Time) (float64, bool) {
	days := DateOnly(today).Sub(DateOnly(k.VehiclePurchasedOn)).Hours() / 24
	ridden := currentOdo - k.VehicleOdometerAtPurchase
	if days < PaceDays || ridden <= 0 {
		return 0, false
	}
	return float64(ridden) / days, true
}

// PaceDays is how long a vehicle is kept before its pace (Kit.pace) decides
// which of a kit's services comes first: the model's shape, not a setting.
const PaceDays = 30

// inspectionClose reports whether the full service (full, FullDue) is
// within half an inspection's step, by distance and by date: a quarter of
// the interval with one inspection (as the last quarter, FullTakesOver), a
// sixth with two, an eighth with three. The last inspection on time is a
// whole step before the full one, so it is never left out; one overdue or
// skipped doesn't come right before the full service.
func (k Kit) inspectionClose(full Due) (byReading, byDate bool) {
	if step := k.InspectionStep(); step != nil && full.DistanceLeft != nil && *full.DistanceLeft <= *step/2 {
		byReading = true
	}
	if m := k.InspectionMonths(); m != nil && full.DaysLeft != nil {
		days := int(full.DueDate.Sub(addMonths(*full.DueDate, -*m)).Hours() / 24)
		byDate = *full.DaysLeft <= days/2
	}
	return byReading, byDate
}

// Due computes when the kit's next service (break-in, inspection,
// halfway or full) is due, given the vehicle's current odometer
// reading and today's date.
func (k Kit) Due(currentOdo int, today time.Time) Due {
	if k.NextIsBreakIn(currentOdo, today) {
		return k.BreakInDue(currentOdo, today)
	}
	if k.NextIsInspection(currentOdo, today) {
		return k.InspectionDue(currentOdo, today)
	}
	if k.NextIsHalfway(currentOdo, today) {
		return k.HalfwayDue(currentOdo, today)
	}
	return k.FullDue(currentOdo, today)
}

// addMonths adds n months, clamping to the end of the month: 31 Jan + 1
// month is 28 (or 29) Feb, not 3 Mar as time.AddDate gives.
// It works the month out by arithmetic, not by time.Date's normalising,
// as a kit's schedule adds months many times over (the scans).
func addMonths(t time.Time, n int) time.Time {
	y, m, d := t.Date()
	ms := int(m) - 1 + n
	y += ms / 12
	if ms %= 12; ms < 0 {
		y, ms = y-1, ms+12
	}
	m = time.Month(ms + 1)
	return time.Date(y, m, min(d, daysIn(m, y)), 0, 0, 0, 0, t.Location())
}

// daysIn is the number of days in month m of year y.
func daysIn(m time.Month, y int) int {
	switch m {
	case time.February:
		if y%4 == 0 && (y%100 != 0 || y%400 == 0) {
			return 29
		}
		return 28
	case time.April, time.June, time.September, time.November:
		return 30
	}
	return 31
}

// addStep is addMonths for an inspection's step, keeping day, the day of
// the month of what the full service counts from: when the last
// inspection fell on a month's last day short of it (a short month cut
// it), the step lands on that day again (clamped). From a full service on
// 31 Aug, every 3 months: 30 Nov, 28 Feb, 31 May, the full on 31 Aug, a
// step after (counting from 28 Feb left 28 May, 95 days before it); from
// one on 29 Aug: 29 Nov, 28 Feb, 29 May. A step from any other day keeps
// its own day, as addMonths.
func addStep(t time.Time, n, day int) time.Time {
	on := addMonths(t, n)
	if t.AddDate(0, 0, 1).Day() != 1 || day <= t.Day() {
		return on
	}
	last := time.Date(on.Year(), on.Month()+1, 0, 0, 0, 0, 0, on.Location()).Day()
	return time.Date(on.Year(), on.Month(), min(day, last), 0, 0, 0, 0, on.Location())
}

// Summary describes the due date in words, e.g. "in 1 200 km · in 45 days"
// (a time as everywhere else, FormatSpan).
func (d Due) Summary() string {
	var parts []string
	if d.DistanceLeft != nil {
		switch {
		case *d.DistanceLeft < 0:
			parts = append(parts, FormatDistance(-*d.DistanceLeft, d.Unit)+" overdue")
		case *d.DistanceLeft == 0:
			parts = append(parts, "due now")
		default:
			parts = append(parts, "in "+FormatDistance(*d.DistanceLeft, d.Unit))
		}
	}
	if d.DaysLeft != nil {
		switch n := *d.DaysLeft; {
		case n < 0:
			parts = append(parts, FormatSpan(-n)+" overdue")
		case n == 0:
			parts = append(parts, "due today")
		default:
			parts = append(parts, "in "+FormatSpan(n))
		}
	}
	return strings.Join(parts, " · ")
}

// FormatDistance renders a distance with thousands separators and its
// unit: "12 345 km". Without a unit (a form's vehicle not picked yet) it
// is the number alone, as the form's labels are then.
func FormatDistance(n int, u DistanceUnit) string {
	if !u.Valid() {
		return FormatInt(n)
	}
	return FormatInt(n) + " " + string(u)
}

// FormatInt renders an integer with the thousands separator in use
// (Settings.NumberFormat).
func FormatInt(n int) string { return grouped(strconv.Itoa(n), Current().NumberFormat) }

// FormatDays renders a number of days: "1 day", "40 days".
func FormatDays(n int) string { return plural(n, "day") }

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// Sort keys of a kit's parts table.
const (
	KitSortItem    = "item"
	KitSortNeed    = "need"
	KitSortHave    = "have"
	KitSortMissing = "missing"
)

// SortKitLines returns a kit's lines sorted by key (one of the KitSort*
// keys), descending if desc; an unknown key keeps the kit's own order.
// The amount columns put pieces, then volumes, then weights, and compare
// amounts by how much there really is across metric and US units
// (SortKey), as the stock page does. By missing, the lines that are short
// come before the covered ones when descending (after them when
// ascending); an archived item's line counts as covered, as the page shows
// it, and the covered lines go by name. Ties go by name, then item id, so
// the order is stable.
func SortKitLines(lines []KitLine, key string, desc bool) []KitLine {
	missing := func(l KitLine) float64 {
		if l.Archived {
			return 0
		}
		return l.Short()
	}
	var amount func(KitLine) float64
	switch key {
	case KitSortItem:
	case KitSortNeed:
		amount = func(l KitLine) float64 { return l.Need }
	case KitSortHave:
		amount = func(l KitLine) float64 { return l.Have }
	case KitSortMissing:
		amount = missing
	default:
		return lines
	}
	flip := func(c int) int {
		if desc {
			return -c
		}
		return c
	}
	byName := func(a, b KitLine) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.ItemName), strings.ToLower(b.ItemName)), cmp.Compare(a.ItemID, b.ItemID))
	}
	out := slices.Clone(lines)
	slices.SortStableFunc(out, func(a, b KitLine) int {
		if amount == nil {
			return flip(byName(a, b))
		}
		if key == KitSortMissing {
			sa, sb := missing(a) > 0, missing(b) > 0
			if sa != sb {
				return flip(cmp.Compare(btoi(sa), btoi(sb)))
			}
			if !sa {
				return byName(a, b) // covered: nothing to compare but the name
			}
		}
		ka, qa := SortKey(amount(a), a.Unit)
		kb, qb := SortKey(amount(b), b.Unit)
		return cmp.Or(cmp.Compare(ka, kb), flip(cmp.Compare(qa, qb)), byName(a, b))
	})
	return out
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
