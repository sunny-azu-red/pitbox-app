package stock

import (
	"cmp"
	"math"
	"slices"
	"time"
)

// History is what a kit page's graph draws: the kit's services, the day the
// vehicle was bought, now and the next service due, each at its day and
// reading. Display only: where the next one is drawn is an estimate that no
// schedule reads. A vehicle's page draws one of all its services
// (VehicleHistory).
type History struct {
	Marks []HistoryMark // by day, oldest first
	Ticks []HistoryTick // the readings beside the distance graph, lowest first
	Unit  DistanceUnit
	// State is the next service's, DueNone without one: what the line from
	// the last service to now says.
	State DueState
	// ended says the vehicle is archived: "now" is that day.
	ended bool
}

// HistoryKind is what a mark stands for.
type HistoryKind string

// The marks of a History.
const (
	MarkService HistoryKind = "service"
	MarkBought  HistoryKind = "bought"
	MarkNow     HistoryKind = "now"
	MarkDue     HistoryKind = "due"
)

// HistoryMark is one mark of a History.
type HistoryMark struct {
	Kind      HistoryKind
	Tier      KitTier // a service's and the next one's
	ServiceID int64
	On        time.Time // zero for the next service, whose place is no day to name
	Day       float64   // days since the first mark
	Odometer  int
	Height    float64      // its reading's place between the first tick (0) and the last (1)
	Book      bool         // a previous owner's service
	Jobs      []HistoryJob // on a vehicle's history, the day's services
	Label     string       // "Halfway", "Bought", "Now", "Full overdue"
	Under     []string
	Lines     []HistoryLine // what the graph doesn't say of it already
}

// HistoryJob is one of the services of a day.
type HistoryJob struct {
	ServiceID int64
	Title     string
}

// HistoryLine is a line of a mark's card: its figures in bold, then the
// rest: "7 210 km" and "8 months", "after the break-in".
type HistoryLine struct {
	Figure, And, Rest string
}

// HistoryTick is a reading written beside the distance graph.
type HistoryTick struct {
	Label  string
	Height float64 // as HistoryMark.Height
}

// Estimating where the next service lands (History.due): the slowest pace a
// distance is counted at, in the vehicle's unit a day, and the furthest
// ahead one is drawn, in days (a date is drawn where it falls). The graph's shape, not settings: nothing
// else reads them.
const (
	slowestPace  = .5
	furthestDays = 900
)

// History works out the kit's graph from its services on the vehicle, in
// any order, with the next one (due and next: Kit.Due and Kit.NextTier, or
// a Due without an interval for none). The line ends today, or, on an
// archived vehicle, the day it was archived. Nil when there is nothing to
// draw: no service and none due.
func (k Kit) History(services []ServiceRecord, due Due, next KitTier, currentOdo int, today time.Time, archived *time.Time) *History {
	if len(services) == 0 && due.Lead() == nil {
		return nil
	}
	h := &History{Unit: k.VehicleDistanceUnit, State: DueNone, ended: archived != nil}
	var marks []HistoryMark
	for _, s := range services {
		tier := s.KitTier
		marks = append(marks, HistoryMark{Kind: MarkService, Tier: tier, ServiceID: s.ID, On: DateOnly(s.PerformedOn),
			Odometer: s.Odometer, Book: s.BeforePurchase(), Label: tier.Label()})
	}
	slices.SortFunc(marks, func(a, b HistoryMark) int {
		if c := a.On.Compare(b.On); c != 0 {
			return c
		}
		if a.Odometer != b.Odometer {
			return a.Odometer - b.Odometer
		}
		return int(a.ServiceID - b.ServiceID)
	})
	h.place(marks, k.VehiclePurchasedOn, k.VehicleOdometerAtPurchase, currentOdo, today, archived)
	h.lines(k)
	if due.Lead() != nil {
		h.State = due.State
		h.due(due, next)
	}
	h.scale()
	return h
}

// VehicleHistory is a vehicle's odometer over time: the day it was bought,
// each day with services at its highest reading, and now, or the day it was
// archived. Only readings with a date can be drawn: one typed in the dial
// replaces the last. Nil without a service: it would be a line from the
// purchase to now.
func VehicleHistory(v Vehicle, services []ServiceRecord, today time.Time) *History {
	if len(services) == 0 {
		return nil
	}
	h := &History{Unit: v.DistanceUnit, State: DueNone, ended: v.Archived()}
	services = slices.Clone(services)
	slices.SortFunc(services, func(a, b ServiceRecord) int {
		return cmp.Or(DateOnly(a.PerformedOn).Compare(DateOnly(b.PerformedOn)), cmp.Compare(a.ID, b.ID))
	})
	var marks []HistoryMark
	for _, s := range services {
		if n := len(marks) - 1; n >= 0 && marks[n].On.Equal(DateOnly(s.PerformedOn)) {
			m := &marks[n]
			m.Jobs = append(m.Jobs, HistoryJob{s.ID, s.Title})
			m.ServiceID, m.Label = 0, plural(len(m.Jobs), "service")
			m.Odometer = max(m.Odometer, s.Odometer)
			continue
		}
		marks = append(marks, HistoryMark{Kind: MarkService, ServiceID: s.ID, On: DateOnly(s.PerformedOn), Odometer: s.Odometer,
			Book: s.BeforePurchase(), Label: s.Title, Jobs: []HistoryJob{{s.ID, s.Title}}})
	}
	h.place(marks, v.PurchasedOn, v.OdometerAtPurchase, v.Odometer, today, v.ArchivedAt)
	bought, now := h.Marks[h.bought()], &h.Marks[len(h.Marks)-1]
	since, same := "since you bought it", "Bought today"
	if h.ended {
		since, same = "after you bought it", "The day you bought it"
	}
	now.Lines = []HistoryLine{h.since(bought, *now, since, same)}
	h.scale()
	return h
}

// Yearly is how far the vehicle was ridden a year since it was bought, to
// two figures ("9 000 km"), empty before it was kept PaceDays or ridden.
func (h *History) Yearly() string {
	bought, now := h.Marks[h.bought()], h.Marks[len(h.Marks)-1]
	days, ridden := now.Day-bought.Day, now.Odometer-bought.Odometer
	if days < PaceDays || ridden <= 0 {
		return ""
	}
	year := float64(ridden) / days * 365.25
	step := math.Pow(10, max(0, math.Floor(math.Log10(year))-1))
	n := int(math.Round(year/step) * step)
	if n == 0 {
		return ""
	}
	return FormatDistance(n, h.Unit)
}

// place puts the services (marks, by day), the purchase and now, or the day
// the vehicle was archived, in order, each at its day.
func (h *History) place(marks []HistoryMark, purchased time.Time, odoAtPurchase, currentOdo int, today time.Time, archived *time.Time) {
	// Bought comes before the services of its own day, which are the user's.
	bought := HistoryMark{Kind: MarkBought, On: DateOnly(purchased), Odometer: odoAtPurchase, Label: "Bought"}
	at := slices.IndexFunc(marks, func(m HistoryMark) bool { return !m.On.Before(bought.On) })
	if at < 0 {
		at = len(marks)
	}
	marks = slices.Insert(marks, at, bought)
	now := HistoryMark{Kind: MarkNow, On: DateOnly(today), Odometer: currentOdo, Label: "Now"}
	if archived != nil {
		now.On, now.Label = DateOnly(*archived), "Archived"
	}
	marks = append(marks, now)
	for i := range marks {
		marks[i].Day = daysBetween(marks[0].On, marks[i].On)
		if i > 0 { // now is drawn no earlier than a service dated tomorrow
			marks[i].Day = max(marks[i].Day, marks[i-1].Day)
		}
		marks[i].Under = []string{FormatDate(marks[i].On), FormatDistance(marks[i].Odometer, h.Unit)}
	}
	h.Marks = marks
}

// Events counts what has happened on the graph: the purchase and the
// services, not now or the next one.
func (h *History) Events() int {
	n := 0
	for _, m := range h.Marks {
		if m.Kind == MarkBought || m.Kind == MarkService {
			n++
		}
	}
	return n
}

// Tiers are the kinds of service on the graph, in the order its legend
// names them.
func (h *History) Tiers() []KitTier {
	var out []KitTier
	for _, t := range []KitTier{TierBreakIn, TierHalfway, TierFull, TierInspection} {
		if slices.ContainsFunc(h.Marks, func(m HistoryMark) bool { return m.Tier == t }) {
			out = append(out, t)
		}
	}
	return out
}

func daysBetween(a, b time.Time) float64 { return math.Round(b.Sub(a).Hours() / 24) }

// last is the place of the latest service, -1 without one.
func (h *History) last() int {
	for i := len(h.Marks) - 1; i >= 0; i-- {
		if h.Marks[i].Kind == MarkService {
			return i
		}
	}
	return -1
}

func (h *History) bought() int {
	return slices.IndexFunc(h.Marks, func(m HistoryMark) bool { return m.Kind == MarkBought })
}

// since is the line saying how far b is after a: "7 210 km and 8 months"
// and rest. What is nothing (the same day, no distance) is left out; when
// both are, the line is same alone.
func (h *History) since(a, b HistoryMark, rest, same string) HistoryLine {
	var figures []string
	if d := b.Odometer - a.Odometer; d > 0 {
		figures = append(figures, FormatDistance(d, h.Unit))
	}
	if d := int(b.Day - a.Day); d > 0 {
		figures = append(figures, FormatSpan(d))
	}
	switch len(figures) {
	case 0:
		return HistoryLine{Rest: same}
	case 1:
		return HistoryLine{Figure: figures[0], Rest: rest}
	}
	return HistoryLine{Figure: figures[0], And: figures[1], Rest: rest}
}

// The services as a sentence names them.
var historyNames = map[KitTier]string{
	TierFull: "the full service", TierHalfway: "the halfway service", TierBreakIn: "the break-in", TierInspection: "the inspection",
}

// lines writes each mark's card: how far it is from the one before, which
// the graph shows and never says.
func (h *History) lines(k Kit) {
	bought, now := h.Marks[h.bought()], h.Marks[len(h.Marks)-1]
	kinds := k.Halfway || k.Inspections > 0 || k.HasBreakIn()
	ago, boughtToday, newToday, doneToday := "ago", "Today", "Bought today", "Serviced today"
	if h.ended {
		ago, boughtToday, newToday, doneToday = "before it was archived", "The day it was archived", "Bought that day", "Serviced that day"
	}
	var before *HistoryMark
	for i := range h.Marks {
		m := &h.Marks[i]
		var l HistoryLine
		switch {
		case m.Kind == MarkBought:
			// Its distance is Now's to say on the day itself: "300 km ago"
			// is no time.
			if l = (HistoryLine{Rest: boughtToday}); now.Day > bought.Day {
				l = h.since(bought, now, ago, boughtToday)
			}
		case m.Kind == MarkNow && before == nil:
			l = h.since(bought, now, "since you bought it", newToday)
		case m.Kind == MarkNow:
			name := historyNames[before.Tier]
			if !kinds {
				name = "the last service"
			}
			l = h.since(*before, now, "since "+name, doneToday)
		case before != nil && before.Tier == m.Tier:
			l = h.since(*before, *m, "after the one before", "The same day as the one before")
		case before != nil:
			l = h.since(*before, *m, "after "+historyNames[before.Tier], "The same day as "+historyNames[before.Tier])
		case !m.Book:
			l = h.since(bought, *m, "after you bought it", "The day you bought it")
		default:
			l = HistoryLine{Rest: "The first one logged"}
		}
		m.Lines = []HistoryLine{l}
		if m.Kind == MarkService {
			before = m
		}
	}
}

// due places the next service on the line, where the first of its limits
// is reached: once it has passed, between the marks before and after that
// moment; until then, ahead of now, at the pace since the last service.
// It is named by that limit, or by the only one due soon (Due.Lead).
func (h *History) due(due Due, next KitTier) {
	m := HistoryMark{Kind: MarkDue, Tier: next}
	dist, tm := due.Distance(), due.Time()
	if lead := due.Lead(); lead.Overdue() {
		m.Label = next.Label() + " overdue"
		h.passed(m, dist, tm)
		return
	}
	m.Label = next.Label() + " due"
	now := h.Marks[len(h.Marks)-1]
	pace := h.pace()
	byDistance, byTime := math.Inf(1), math.Inf(1)
	if dist != nil {
		byDistance = float64(dist.Left) / max(slowestPace, pace)
	}
	if tm != nil {
		byTime = float64(tm.Left)
	}
	first, other, days := dist, tm, min(furthestDays, byDistance)
	if byTime < byDistance {
		first, other, days = tm, dist, byTime
	}
	// The one due soon is named, as in the kit's sentence, even where the
	// other may come first at this pace.
	if lead := due.Lead(); lead.State == DueSoon && first.State != DueSoon {
		first, other = other, first
	}
	m.Day = now.Day + days
	if first.ByDistance {
		m.Odometer = first.DueOdometer
	} else {
		m.Odometer = now.Odometer + int(math.Round(pace*days))
	}
	m.Under = []string{first.At()}
	m.Lines = []HistoryLine{first.line()}
	if other != nil {
		how := "or by "
		if other.ByDistance {
			how = "or at "
		}
		m.Lines = append(m.Lines, HistoryLine{Rest: how + other.At() + ", " + other.ToGo()})
	}
	h.Marks = append(h.Marks, m)
}

// line is a limit's own line of the next service's card: "2 000 km" in
// bold, "to go".
func (l Limit) line() HistoryLine {
	switch {
	case l.Left < 0:
		return HistoryLine{Figure: l.amount(), Rest: "overdue"}
	case l.Left == 0:
		return HistoryLine{Figure: l.now()}
	}
	return HistoryLine{Figure: l.amount(), Rest: "to go"}
}

// notUntil is when a limit that hasn't passed does, beside the one that has:
// "not until 14 May 2027", or "due today".
func (l Limit) notUntil() string {
	if l.Left == 0 {
		return l.now()
	}
	return "not until " + l.At()
}

// passed places an overdue service m where the first of its limits passed.
func (h *History) passed(m HistoryMark, dist, tm *Limit) {
	last := len(h.Marks) - 1
	place := last
	m.Day = math.Inf(1)
	put := func(at int, day float64, odo int) {
		if day < m.Day {
			place, m.Day, m.Odometer = at, day, odo
		}
	}
	// The date first, as its line is.
	if tm != nil && tm.Overdue() {
		m.Under = append(m.Under, tm.At())
		day := max(0, daysBetween(h.Marks[0].On, DateOnly(tm.DueDate)))
		i := 1
		for i < last && h.Marks[i].Day <= day {
			i++
		}
		a, b := h.Marks[i-1], h.Marks[i]
		share := 0.0
		if b.Day > a.Day {
			share = (day - a.Day) / (b.Day - a.Day)
		}
		put(i, day, a.Odometer+int(math.Round(share*float64(b.Odometer-a.Odometer))))
	}
	if dist != nil && dist.Overdue() {
		m.Under = append(m.Under, dist.At())
		// The last time the reading went past it.
		i := last
		for i > 1 && h.Marks[i-1].Odometer > dist.DueOdometer {
			i--
		}
		a, b := h.Marks[i-1], h.Marks[i]
		share := 0.0
		if b.Odometer > a.Odometer {
			share = max(0, float64(dist.DueOdometer-a.Odometer)/float64(b.Odometer-a.Odometer))
		}
		put(i, a.Day+share*(b.Day-a.Day), max(dist.DueOdometer, a.Odometer))
	}
	for _, l := range []*Limit{tm, dist} {
		if l != nil && l.Overdue() {
			m.Lines = append(m.Lines, l.line())
		}
	}
	switch {
	case dist != nil && !dist.Overdue():
		m.Lines = append(m.Lines, HistoryLine{Rest: "by distance, " + dist.notUntil()})
	case tm != nil && !tm.Overdue():
		m.Lines = append(m.Lines, HistoryLine{Rest: "by date, " + tm.notUntil()})
	}
	h.Marks = slices.Insert(h.Marks, place, m)
}

// pace is how far the vehicle is ridden a day, for the graph alone: since
// the last service once that is PaceDays old and it has been ridden, else
// since it was bought. Over fewer days than PaceDays (ridden home the day
// after it was bought) it counts as ridden over that many.
func (h *History) pace() float64 {
	now := h.Marks[len(h.Marks)-1]
	from := h.Marks[h.bought()]
	if i := h.last(); i >= 0 {
		if l := h.Marks[i]; now.Day-l.Day >= PaceDays && now.Odometer > l.Odometer {
			from = l
		}
	}
	return float64(max(0, now.Odometer-from.Odometer)) / max(PaceDays, now.Day-from.Day)
}

// tickSteps are the steps between the readings beside the distance graph:
// the smallest that divides what the marks span into five or fewer,
// up to MaxOdometer.
var tickSteps = []int{500, 1000, 2000, 2500, 5000, 10000, 20000, 25000, 50000, 100000, 200000, 250000, 500000, 1000000, 2000000, 2500000}

// scale sets the readings beside the graph and each mark's height.
func (h *History) scale() {
	lo, hi := h.Marks[0].Odometer, h.Marks[0].Odometer
	for _, m := range h.Marks {
		lo, hi = min(lo, m.Odometer), max(hi, m.Odometer)
	}
	step := tickSteps[len(tickSteps)-1]
	for _, s := range tickSteps {
		if hi-lo <= 5*s {
			step = s
			break
		}
	}
	from := lo / step * step
	to := max(from+step, (hi+(hi-lo)/50+step-1)/step*step)
	height := func(odo int) float64 { return math.Round(float64(odo-from)/float64(to-from)*1e4) / 1e4 }
	for r := from; r <= to; r += step {
		h.Ticks = append(h.Ticks, HistoryTick{Label: FormatInt(r), Height: height(r)})
	}
	for i := range h.Marks {
		h.Marks[i].Height = height(h.Marks[i].Odometer)
	}
}
