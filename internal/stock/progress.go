package stock

import (
	"math"
	"strconv"
	"time"
)

// Limit is one of a kit's two limits, its distance or its time, as the
// pages show it: how much of it is used and what is left. Display only:
// what is next and due is worked out in kits.go.
type Limit struct {
	State DueState
	// Used is the share of the interval used, in percent: 0 right after the
	// service, 100 when it is due, over 100 once overdue. Rounded down until
	// it is due and up after, so 100 never shows early and overdue never
	// reads 100.
	Used int
	// Left is what is left of it, in the vehicle's unit or in days,
	// negative once overdue.
	Left int
	// ByDistance says which it is: DueOdometer then, else DueDate.
	ByDistance  bool
	DueOdometer int
	DueDate     time.Time
	Unit        DistanceUnit
}

// Distance is the due's distance limit, nil without one.
func (d Due) Distance() *Limit {
	if d.DueOdometer == nil || d.DistanceLeft == nil {
		return nil
	}
	return &Limit{State: d.DistanceState, Used: used(*d.DistanceLeft, d.IntervalDistance), Left: *d.DistanceLeft,
		ByDistance: true, DueOdometer: *d.DueOdometer, Unit: d.Unit}
}

// Time is the due's time limit, nil without one.
func (d Due) Time() *Limit {
	if d.DueDate == nil || d.DaysLeft == nil {
		return nil
	}
	return &Limit{State: d.TimeState, Used: used(*d.DaysLeft, d.IntervalDays), Left: *d.DaysLeft, DueDate: *d.DueDate}
}

// Lead is the limit the pages speak of, its share in the circle and what is
// left of it in the sentence: the one that makes the kit overdue or due soon
// (450 km left, gone in a day or two, not the 36 days that are a little
// further along), else the one further along, the distance when they are
// level. Nil without an interval.
func (d Due) Lead() *Limit {
	dist, t := d.Distance(), d.Time()
	if dist == nil || t != nil && t.before(*dist) {
		return t
	}
	return dist
}

func (l Limit) before(o Limit) bool {
	if a, b := l.State.Rank(), o.State.Rank(); a != b {
		return a < b
	}
	return l.Used > o.Used
}

// Other is the limit Lead isn't, nil without two.
func (d Due) Other() *Limit {
	dist, t := d.Distance(), d.Time()
	switch {
	case dist == nil || t == nil:
		return nil
	case t.before(*dist):
		return dist
	}
	return t
}

// Used is the share used of the Lead, so the circle and the sentence are
// about the same limit; -1 without an interval.
func (d Due) Used() int {
	if l := d.Lead(); l != nil {
		return l.Used
	}
	return -1
}

// used is the share of an interval used with left to go (Limit.Used).
func used(left, interval int) int {
	if interval <= 0 { // no such interval, but never a division by it
		interval = 1
	}
	gone := interval - left
	switch {
	case gone <= 0:
		return 0
	case left < 0:
		return (gone*100 + interval - 1) / interval
	}
	return gone * 100 / interval
}

// amount is how much is left or over, without its sign: "300 km", "5 months".
func (l Limit) amount() string {
	n := l.Left
	if n < 0 {
		n = -n
	}
	if l.ByDistance {
		return FormatDistance(n, l.Unit)
	}
	return FormatSpan(n)
}

// At is when it falls due: "19 900 km" or "14 May 2027".
func (l Limit) At() string {
	if l.ByDistance {
		return FormatDistance(l.DueOdometer, l.Unit)
	}
	return FormatDate(l.DueDate)
}

// Overdue reports whether it has passed.
func (l Limit) Overdue() bool { return l.Left < 0 }

// now is what it says when nothing is left and nothing is over.
func (l Limit) now() string {
	if l.ByDistance {
		return "due now"
	}
	return "due today"
}

// ToGo is what is left, under its target: "2 000 km to go", "due today",
// "33 days overdue".
func (l Limit) ToGo() string {
	switch {
	case l.Left < 0:
		return l.amount() + " overdue"
	case l.Left == 0:
		return l.now()
	}
	return l.amount() + " to go"
}

// Countdown is what is left as the end of a sentence: "in 2 000 km", "due
// today", "overdue by 33 days".
func (l Limit) Countdown() string {
	switch {
	case l.Left < 0:
		return "overdue by " + l.amount()
	case l.Left == 0:
		return l.now()
	}
	return "in " + l.amount()
}

// By is Countdown beside a badge that already says Overdue: "by 33 days".
func (l Limit) By() string {
	if l.Left < 0 {
		return "by " + l.amount()
	}
	return l.Countdown()
}

// Sentence says what is next and when, by its Lead: "Halfway
// in 2 000 km", "Halfway overdue by 33 days" with the service's name, "Due
// in 2 000 km", "Overdue by 33 days" without one (a kit with one schedule).
// Empty without an interval.
func (d Due) Sentence(name string) string {
	l := d.Lead()
	switch {
	case l == nil:
		return ""
	case name != "":
		return name + " " + l.Countdown()
	case l.Left < 0:
		return "Overdue by " + l.amount()
	case l.Left == 0:
		return "D" + l.now()[1:]
	}
	return "Due " + l.Countdown()
}

// Targets says when it falls due, in full: "14 May 2027 or 19 900 km", the
// Lead first; overdue, the one that passed: "was due at
// 19 900 km", "was due 20 Nov 2026". Empty without an interval.
func (d Due) Targets() string {
	l := d.Lead()
	switch {
	case l == nil:
		return ""
	case l.Left < 0 && l.ByDistance:
		return "was due at " + l.At()
	case l.Left < 0:
		return "was due " + l.At()
	}
	if o := d.Other(); o != nil {
		return l.At() + " or " + o.At()
	}
	return l.At()
}

// spanDays is where FormatSpan starts to count in months. How a time reads
// beside its date, not a setting: nothing is due by it.
const spanDays = 60

// FormatSpan writes a counted number of days (left, over, passed) as you
// would say it, beside the day itself: days under two months ("33 days"),
// then the nearest month, as FormatMonths writes it ("5 months", "1 year").
// Only here a time over Settings.MonthsUpTo is rounded, to a tenth of a year
// ("3.2 years").
func FormatSpan(days int) string {
	if days < spanDays {
		return plural(days, "day")
	}
	if months := int(math.Round(float64(days) / 30.44)); months%12 == 0 || months <= cur().MonthsUpTo {
		return FormatMonths(months)
	}
	return formatYears(int(math.Round(float64(days) / 36.525)))
}

// FormatMonths writes a set time, such as a kit's interval: whole years as
// years ("1 year", "2 years"), others in months up to Settings.MonthsUpTo
// ("18 months"), and longer ones in years ("2.5 years"). It is never
// rounded: 25 months, no tenth of a year, stay months. The forms take
// months whatever it is. app.js (monthsText) writes the kit form's
// inspection steps the same.
func FormatMonths(m int) string {
	if m == 0 || m%12 != 0 && (m <= cur().MonthsUpTo || m*10%12 != 0) {
		return plural(m, "month")
	}
	return formatYears(m * 10 / 12)
}

// formatYears writes tenths of a year: "1 year", "2.5 years".
func formatYears(tenths int) string {
	if tenths == 10 {
		return "1 year"
	}
	return grouped(strconv.FormatFloat(float64(tenths)/10, 'f', -1, 64), cur().NumberFormat) + " years"
}

// NextTier is which of the kit's services is next (Due).
func (k Kit) NextTier(currentOdo int, today time.Time) KitTier {
	switch {
	case k.NextIsBreakIn(currentOdo, today):
		return TierBreakIn
	case k.NextIsInspection(currentOdo, today):
		return TierInspection
	case k.NextIsHalfway(currentOdo, today):
		return TierHalfway
	}
	return TierFull
}
