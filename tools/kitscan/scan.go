package main

import (
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// addMonths is stock's (clamped to the month's end).
func addMonths(t time.Time, n int) time.Time {
	y, m, d := t.Date()
	first := time.Date(y, m+time.Month(n), 1, 0, 0, 0, 0, t.Location())
	last := first.AddDate(0, 1, -1).Day()
	return time.Date(first.Year(), first.Month(), min(d, last), 0, 0, 0, 0, t.Location())
}

// monthsOn is n months after t, and from a month's last day the last day
// of the month n on (28 Feb + 3 is 31 May): the longest gap a step allows
// (I9).
func monthsOn(t time.Time, n int) time.Time {
	on := addMonths(t, n)
	if t.AddDate(0, 0, 1).Day() == 1 { // a month's last day
		on = time.Date(on.Year(), on.Month()+1, 0, 0, 0, 0, 0, on.Location())
	}
	return on
}

// milestone is the manual's last milestone at or before (on, odo), worked
// out again here: a multiple of the distance from 0, a step of months from
// the registration reg. And the next date step after on.
func milestone(sh shape, reg, on time.Time, odo int) (int, time.Time, time.Time) {
	mo := 0
	if sh.Dist != nil {
		mo = odo / *sh.Dist * *sh.Dist
	}
	last, nxt := on, on
	if sh.Months != nil {
		n := 0
		for !addMonths(reg, (n+1)**sh.Months).After(on) {
			n++
		}
		last, nxt = addMonths(reg, n**sh.Months), addMonths(reg, (n+1)**sh.Months)
		if !reg.Before(on) {
			last, nxt = on, addMonths(on, *sh.Months)
		}
	}
	return mo, last, nxt
}

func regOf(v veh) time.Time {
	if v.Reg != nil {
		return *v.Reg
	}
	return v.Purchased
}

// ---------- results ----------

// countedRules are the rules that count how evenly the services fall
// (docs/kit-schedules.md, The dealer principle): a break of one confined
// to rare combinations is written down in Decisions and kept. Every other
// rule must hold.
var countedRules = map[string]bool{"I4": true, "I8": true, "I9": true, "I11": true, "R10": true, "H8": true}

// ruleText is every rule the scans check, with what it says (-mode rules).
var ruleText = [][2]string{
	{"R1", "The kind Log service starts with is one it offers."},
	{"R2", "That kind can be saved at today's reading (the store's checks)."},
	{"R3", "Break-in is next only on a kit with one on this vehicle, with nothing logged."},
	{"R4", "The state matches the numbers: overdue exactly when past the reading or the date; nothing when the kit has no interval."},
	{"R5", "The next service is never due at or before the service it counts from (the book's included)."},
	{"R6", "Warranty lost only on a kit ticked Required, only while the warranty would run, with the missed service done late or past its limit now."},
	{"R7", "A rider who logs what the app asks, on time, never loses the warranty by a service of their own."},
	{"R8", "A rider late inside the grace never loses it by a service of their own."},
	{"R9", "Under warranty, a rider who follows the app keeps the full parts in no longer than the kit's distance and months."},
	{"R10", "The next kind changes without a service only from Halfway or Inspection to Full (the Full came close), from Break-in to Full (missed), when the warranty changes, while the break-in is waited for from Break-in to Inspection when the pace becomes known or changes and back when an overdue inspection gives way or the Full comes within half a step (counted), or, on a kit whose inspection comes first by only one measure, from Full to Inspection when the vehicle's pace becomes known or changes (counted)."},
	{"R11", "A kit not ticked schedules the same as the ticked one until the ticked one's warranty is lost."},
	{"R12", "While the break-in is waited for, the Full is due by the manual's next time milestone, with a warranty or without."},
	{"R13", "A new vehicle's break-in is due by its reading or its time (Break-in by, or the kit's months, from new), whichever comes first; past either and its grace it was missed and the Full is next, overdue. A vehicle bought on or after its day has none."},
	{"N1", "Without a book, what is due first (next, Full, Halfway, break-in) falls after the purchase, in reading and date."},
	{"N3", "Without a book, no warranty miss has a limit at or before the purchase."},
	{"H0", "Every entry of a book saves through the store's checks, entered as decided (a first Full inside the break-in window as a stamp, F1; a break-in past it as a Full, F3)."},
	{"H1", "A book kept on time, early or late inside the grace never loses the warranty."},
	{"H2", "A partial book alone (its second half, the last Full only, a break-in at the window's edge or past it) never loses it."},
	{"H3", "The book loses only what the previous owner's own app lost: lost by the book means lost on the bike bought new with the same services, each miss done late is one there too."},
	{"H5", "A break-in restarts nothing: with only the break-in logged, the Full is due at the kit's distance from 0."},
	{"H7", "Stamps (services with no kit) change no schedule and no verdict."},
	{"H8", "A book kept from new schedules every day after the purchase exactly as the same services on the bike bought new, while the warranty runs alike in both, except which of the Full and an inspection first by only one measure is next: the pace decides it, each bike's from its own purchase (counted)."},
	{"I0", "An inspection is a service with no kit for every other rule: the same history with each inspection a kit-less service, on the kit without inspections, gives the same Full, break-in, warranty and misses, the same next kind and due unless an inspection is next (then the Full), and the same kinds offered but Inspection."},
	{"I1", "Without a book, the first inspection due falls after the purchase, in reading and date."},
	{"I2", "While the break-in is waited for, an inspection is next only when it comes before the break-in (by reading and by date until the vehicle's pace is known, then in days at the rider's pace), and an overdue one gives way to the break-in within half a step of it."},
	{"I3", "An inspection is next only when it comes before the Full (by reading or by date), and never when the Full is overdue or within half a step of it: by distance or by days when the inspection comes first by both, in days at the rider's pace when it comes first by only one (a used vehicle whose reading and months are at different steps: then it must also come first in days)."},
	{"I4", "A rider who logs what the app asks, on time, logs exactly as many inspections between two Fulls as the kit has."},
	{"I5", "The inspection is due a step after the later of the last inspection and the service the Full counts from, keeping that service's day of the month when a short month cut the last inspection short of it (31 Aug: 30 Nov, 28 Feb, 31 May), or at the step's first milestone after the purchase before either."},
	{"I6", "The due shown is the due of the kind that is next."},
	{"I7", "The kit form refuses Halfway and inspections together."},
	{"I8", "A rider, on time, early, late or skipping, never logs more inspections between two Fulls, or before the first, than the kit has."},
	{"I9", "After the first Full, a rider on time never goes more than a step (by distance and by months, a day's riding of slack; from a month's last day, to the last day of the month a step on) without a service of the kit, to the end of the scan too. When the first Full is a break-in (by time: its time counts from the break-in and its distance from 0), from the next Full on; the gaps before are counted."},
	{"I11", "A rider on time never logs an inspection that only a target it shares with the Full (or one past the Full's) brought due: the manual's grid has the replacement there, not an inspection and then the replacement."},
}

type example struct {
	Rule, Shape, Veh, Rider, Book, Day, Detail string
}

type cell struct {
	N       int    `json:"n"`
	Lost    [3]int `json:"lost"`
	LostOf  [3]int `json:"lostOf"`
	MaxKm   int    `json:"maxKm"`
	MaxDays int    `json:"maxDays"`
	Broken  map[string]int
}

type results struct {
	mu        sync.Mutex
	Commit    string
	Scenarios int
	Days      int64
	Rules     map[string]int // days broken
	RuleScen  map[string]int // scenarios broken
	Examples  []example
	Grid      map[string]*cell // "shape|group"
	Events    map[string]int
	Profiles  map[string]map[string]int
	Entered   map[string]int
	Checked   map[string]int // scenarios a rule was checked in
}

func newResults() *results {
	return &results{Rules: map[string]int{}, RuleScen: map[string]int{}, Grid: map[string]*cell{}, Events: map[string]int{},
		Profiles: map[string]map[string]int{}, Entered: map[string]int{}, Checked: map[string]int{}}
}

// scen collects one scenario's findings, merged at its end.
type scen struct {
	sh        shape
	v         veh
	r         rider
	book      string
	broken    map[string]int
	examples  []example
	events    map[string]int
	checked   map[string]bool
	lost      bool
	maxKm     int
	maxDays   int
	days      int
	profStats map[string]bool
	twin      kitMemo // I0's twin kit (checkInsp), its history growing with the rider's
}

func newScen(sh shape, v veh, r rider, b string) *scen {
	return &scen{sh: sh, v: v, r: r, book: b, broken: map[string]int{}, events: map[string]int{}, checked: map[string]bool{}, profStats: map[string]bool{}}
}

func (s *scen) fail(rule string, today time.Time, detail string, a ...any) {
	s.broken[rule]++
	if s.broken[rule] == 1 && len(s.examples) < 20 {
		s.examples = append(s.examples, example{Rule: rule, Shape: s.sh.name() + reqName(s.sh), Veh: s.v.Name, Rider: s.r.Name, Book: s.book, Day: ds(today), Detail: fmt.Sprintf(detail, a...)})
	}
}

// examplesPer is how many examples a rule keeps.
const examplesPer = 6

func (e example) less(x example) bool {
	a := [...]string{e.Rule, e.Shape, e.Veh, e.Rider, e.Book, e.Day, e.Detail}
	b := [...]string{x.Rule, x.Shape, x.Veh, x.Rider, x.Book, x.Day, x.Detail}
	return slices.Compare(a[:], b[:]) < 0
}

// keep adds e to the examples, keeping a rule's examplesPer least (by its
// fields, in order) and the whole list sorted: the same examples whatever
// order the scenarios finish in, so two runs of one grid, or a run and the
// merge of its parts, are byte for byte the same.
func (R *results) keep(e example) {
	i, _ := slices.BinarySearchFunc(R.Examples, e, func(x, y example) int {
		if x.less(y) {
			return -1
		}
		if y.less(x) {
			return 1
		}
		return 0
	})
	if i < len(R.Examples) && R.Examples[i] == e {
		return
	}
	R.Examples = slices.Insert(R.Examples, i, e)
	n, last := 0, -1
	for j, x := range R.Examples {
		if x.Rule == e.Rule {
			n, last = n+1, j
		}
	}
	if n > examplesPer {
		R.Examples = slices.Delete(R.Examples, last, last+1)
	}
}

func reqName(sh shape) string {
	if sh.Req {
		return " · required"
	}
	return ""
}

func (R *results) merge(s *scen, group string) {
	R.mu.Lock()
	defer R.mu.Unlock()
	R.Scenarios++
	R.Days += int64(s.days)
	for k, n := range s.broken {
		R.Rules[k] += n
		R.RuleScen[k]++
	}
	for k := range s.checked {
		R.Checked[k]++
	}
	for _, e := range s.examples {
		R.keep(e)
	}
	for k, n := range s.events {
		R.Events[k] += n
	}
	key := s.sh.name() + reqName(s.sh) + "|" + group
	c := R.Grid[key]
	if c == nil {
		c = &cell{Broken: map[string]int{}}
		R.Grid[key] = c
	}
	c.N++
	if s.r.Late >= 0 && s.r.Late <= 2 {
		c.LostOf[s.r.Late]++
		if s.lost {
			c.Lost[s.r.Late]++
		}
	}
	if s.r.Late == 0 {
		c.MaxKm, c.MaxDays = max(c.MaxKm, s.maxKm), max(c.MaxDays, s.maxDays)
	}
	for k, n := range s.broken {
		c.Broken[k] += n
	}
	if s.book != "" {
		p := R.Profiles[s.book]
		if p == nil {
			p = map[string]int{}
			R.Profiles[s.book] = p
		}
		p["scenarios"]++
		for k, b := range s.profStats {
			if b {
				p[k]++
			}
		}
	}
}

// ---------- the rules, every day ----------

type state struct {
	prev    *ans
	prevN   int
	prevD   int     // the day before's day since the purchase and reading,
	prevOdo int     // for its pace (R10)
	fullRef *[2]any // odo int, date time.Time
}

func ownMiss(m stock.WarrantyMiss, v veh) bool {
	if m.DueDate != nil && m.DueDate.Before(v.Purchased) {
		return false
	}
	if m.DueOdometer != nil && *m.DueOdometer < v.Podo {
		return false
	}
	return true
}

func onlyBreakIn(all []svc) bool {
	n := 0
	for _, s := range all {
		if s.Tier == stock.TierBreakIn {
			n++
		} else if s.Tier != "" && s.Tier != tierInspection {
			return false
		}
	}
	return n == 1
}

// kitServices are the kit's services but its inspections, oldest first.
func kitServices(all []svc) []svc {
	var o []svc
	for _, s := range sorted(all) {
		if s.Tier != "" && s.Tier != tierInspection {
			o = append(o, s)
		}
	}
	return o
}

// inspections are the kit's inspections, oldest first.
func inspections(all []svc) []svc {
	var o []svc
	for _, s := range sorted(all) {
		if s.Tier == tierInspection {
			o = append(o, s)
		}
	}
	return o
}

// check runs the per-day rules on one day's answer.
func (s *scen) check(st *state, d int, today time.Time, odo int, a ans, k stock.Kit, all []svc, bookN int) {
	sh, v := s.sh, s.v
	s.days++
	kit := kitServices(all)
	// Checked every day: R1, R3, R4.
	for _, rule := range []string{"R1", "R3", "R4"} {
		s.checked[rule] = true
	}
	// R1
	ok := false
	for _, t := range a.Offered {
		ok = ok || t == a.Next
	}
	if !ok {
		s.fail("R1", today, "starts with %s, offers %v", a.Next, a.Offered)
	}
	// R2
	if sh.Dist != nil || sh.Months != nil {
		s.checked["R2"] = true
	}
	if a.Save != "" && (sh.Dist != nil || sh.Months != nil) {
		s.fail("R2", today, "starts with %s at %d: %s", a.Next, odo, a.Save)
	}
	// R3
	if a.Next == stock.TierBreakIn && (!k.HasBreakIn() || len(kit) > 0) {
		s.fail("R3", today, "break-in next with %d services", len(kit))
	}
	// R4
	noInterval := sh.Dist == nil && sh.Months == nil
	for name, due := range map[string]stock.Due{"due": a.Due, "inter": a.Inter, "full": a.Full, "break-in": a.BI, "insp": a.Insp} {
		if due.State == stock.DueNone {
			if name == "due" && !noInterval {
				s.fail("R4", today, "no interval on a kit with one")
			}
			continue
		}
		past := (due.DueOdometer != nil && *due.DueOdometer < odo) || (due.DueDate != nil && due.DueDate.Before(today))
		if past != (due.State == stock.DueOverdue) {
			s.fail("R4", today, "%s %s at %d", name, dueKey(due), odo)
		}
	}
	if noInterval && a.Due.State != stock.DueNone {
		s.fail("R4", today, "a due on a kit with no interval")
	}
	// R5: never due at or before what it counts from.
	if len(kit) > 0 && a.Due.State != stock.DueNone {
		var from *svc
		under := a.W.Runs()
		pool := kit
		if a.Next == tierInspection {
			pool = sorted(append(append([]svc(nil), kit...), inspections(all)...))
		}
		for i := range pool {
			sv := pool[i]
			switch {
			case sv.Tier == stock.TierBreakIn:
			case a.Next == stock.TierFull && under && kitHalfway(k) && sv.Tier != stock.TierFull:
			default:
				from = &pool[i]
			}
		}
		if from != nil {
			s.checked["R5"] = true
			if (a.Due.DueOdometer != nil && *a.Due.DueOdometer <= from.Odo) || (a.Due.DueDate != nil && !a.Due.DueDate.After(from.Date)) {
				s.fail("R5", today, "%s due %s, counted from %s at %d on %s", a.Next, dueKey(a.Due), from.Tier, from.Odo, ds(from.Date))
			}
		}
	}
	// R6
	if a.W.State == stock.WarrantyLost {
		s.checked["R6"] = true
		s.lost = true
		base := stock.WarrantyOf(v.WOn, v.WAt, stock.UnitKm, odo, today)
		if !sh.Req || !base.Runs() {
			s.fail("R6", today, "lost: required %v, runs %v", sh.Req, base.Runs())
		}
		for _, m := range a.W.Misses {
			gOdo, months := 0, sh.Months
			if m.Tier == stock.TierBreakIn {
				gOdo, months = grace(*sh.BI), sh.biTime()
			} else if sh.Dist != nil {
				gOdo = grace(*sh.Dist)
			}
			atOdo, on := odo, today
			if m.Done != nil {
				atOdo, on = m.Done.Odometer, m.Done.PerformedOn
			}
			byOdo := m.DueOdometer != nil && atOdo > *m.DueOdometer+gOdo
			byDate := m.DueDate != nil && months != nil && on.After(m.DueDate.AddDate(0, 0, graceDays(*m.DueDate, *months)))
			if !byOdo && !byDate {
				s.fail("R6", today, "miss %s not past its limit", missKey(m))
			}
			if (m.DueOdometer != nil && !byOdo) || (m.DueDate != nil && !byDate) {
				s.fail("R6", today, "miss %s names a limit it didn't miss", missKey(m))
			}
		}
	}
	// R7, R8: no miss of the rider's own.
	if s.r.Late == 0 || s.r.Late == 1 {
		rule := map[int]string{0: "R7", 1: "R8"}[s.r.Late]
		s.checked[rule] = true
		// Lost by the book first, the app schedules as without a warranty
		// (W13): later misses are not the rider's to keep.
		if len(a.W.Misses) > 0 && !ownMiss(a.W.Misses[0], v) {
			s.events["R7/R8: lost by the book before the rider's own services"]++
		} else {
			for _, m := range a.W.Misses {
				if ownMiss(m, v) {
					s.fail(rule, today, "own miss %s", missKey(m))
				}
			}
		}
	}
	// R10
	if st.prev != nil && st.prevN == len(all) {
		s.checked["R10"] = true
	}
	if st.prev != nil && st.prevN == len(all) && st.prev.Next != a.Next {
		p := st.prev
		why := ""
		switch {
		case p.W.State != a.W.State:
			why = "the warranty changed: " + string(p.W.State) + " → " + string(a.W.State)
		case p.Next == tierHalfway && a.Next == stock.TierFull:
			why = "the Full came close"
		case p.Next == tierInspection && a.Next == stock.TierFull:
			why = "the Full came close (an inspection left out): " + lateName(s.r.Late) + map[bool]string{true: ", never inspects"}[s.r.Skip]
		case p.Next == stock.TierBreakIn && a.Next == stock.TierFull:
			why = "the break-in was missed"
		case p.Next == stock.TierFull && a.Next == tierInspection && s.paceTurned(st, d, odo, a):
			why = eventPaceKnown
		case p.Next == stock.TierBreakIn && a.Next == tierInspection && s.paceChanged(st, d, odo):
			why = eventBreakInPace
		case p.Next == tierInspection && a.Next == stock.TierBreakIn && (a.Insp.State == stock.DueOverdue || s.paceChanged(st, d, odo)):
			why = eventBreakInClose
		case p.Next == tierInspection && a.Next == stock.TierBreakIn && fullClose(k, a.Full):
			why = eventBreakInFull
		}
		if why == "" {
			s.fail("R10", today, "%s → %s with no service", p.Next, a.Next)
		} else {
			s.events[why]++
			if p.Next == tierInspection && s.r.Late == 0 && !s.r.Skip {
				s.events["X10: on time, an inspection within half a step of the Full left out (a used vehicle's first cycle)"]++
			}
		}
	}
	// R12: waiting for the break-in, the Full by the next time milestone.
	// Once missed, the Full is due since the break-in's limit instead (R13).
	if sh.Months != nil && len(kit) == 0 && k.HasBreakIn() && (sh.Dist == nil || odo < *sh.Dist) && a.Full.DueDate != nil &&
		(!breakInByTime || inBIWindow(sh, v, svc{Date: today, Odo: odo})) {
		s.checked["R12"] = true
		_, _, nxt := milestone(sh, regOf(v), v.Purchased, v.Podo)
		if !a.Full.DueDate.Equal(nxt) {
			s.fail("R12", today, "Full due %s, the milestone %s", ds(*a.Full.DueDate), ds(nxt))
		}
	}
	// R13: a new vehicle's break-in is due by its reading or its time
	// (Break-in by, or the kit's months, from new), whichever comes first;
	// past either and its grace it was missed, and the Full is next in its
	// place, overdue. A vehicle bought on or after its day has none.
	if breakInByTime && sh.BI != nil && v.Podo < *sh.BI && len(kit) == 0 && (s.book == "" || s.book == "none") {
		s.checked["R13"] = true
		day := biDay(sh, v)
		waiting := sh.Dist == nil || odo < *sh.Dist
		switch {
		case day != nil && !v.Purchased.Before(*day):
			if a.Next == stock.TierBreakIn || a.BI.State != stock.DueNone {
				s.fail("R13", today, "a break-in on a vehicle bought on or after its day (%s)", ds(*day))
			}
		case waiting && inBIWindow(sh, v, svc{Date: today, Odo: odo}):
			if a.Next != stock.TierBreakIn && a.Next != tierInspection {
				s.fail("R13", today, "waiting for the break-in: %s next", a.Next)
			}
			if a.Next == stock.TierBreakIn && (a.BI.DueOdometer == nil || *a.BI.DueOdometer != *sh.BI ||
				(day == nil) != (a.BI.DueDate == nil) || day != nil && !a.BI.DueDate.Equal(*day)) {
				s.fail("R13", today, "break-in due %s, want %d km or %v", dueKey(a.BI), *sh.BI, day)
			}
		case waiting:
			if a.Next == stock.TierBreakIn || a.BI.State != stock.DueNone {
				s.fail("R13", today, "the break-in missed (%d km, %v) but still due", odo, day)
			}
			if a.Full.State != stock.DueOverdue {
				s.fail("R13", today, "the break-in missed, the Full %s", dueKey(a.Full))
			}
		}
	}
	// N1, N3 without a book.
	if s.book == "" || s.book == "none" {
		s.checked["N3"] = true
		if d == 0 && len(kit) == 0 {
			s.checked["N1"] = true
			if a.Insp.State != stock.DueNone {
				s.checked["I1"] = true
			}
			for name, due := range map[string]stock.Due{"due": a.Due, "inter": a.Inter, "full": a.Full, "break-in": a.BI, "insp": a.Insp} {
				if due.State == stock.DueNone {
					continue
				}
				if (due.DueOdometer != nil && *due.DueOdometer <= v.Podo) || (due.DueDate != nil && !due.DueDate.After(v.Purchased)) {
					rule := "N1"
					if name == "insp" {
						rule = "I1"
					}
					s.fail(rule, today, "%s due %s, bought at %d on %s", name, dueKey(due), v.Podo, ds(v.Purchased))
				}
			}
		}
		for _, m := range a.W.Misses {
			if (m.DueOdometer != nil && *m.DueOdometer <= v.Podo) || (m.DueDate != nil && !m.DueDate.After(v.Purchased)) {
				s.fail("N3", today, "miss %s", missKey(m))
			}
		}
	}
	// H5
	if sh.Dist != nil && onlyBreakIn(all) && a.Full.DueOdometer != nil {
		s.checked["H5"] = true
	}
	if sh.Dist != nil && onlyBreakIn(all) && a.Full.DueOdometer != nil && *a.Full.DueOdometer != *sh.Dist {
		s.fail("H5", today, "Full due %s with only the break-in logged", dueKey(a.Full))
	}
	// R9: full parts under warranty, on time.
	if s.r.Late == 0 && len(all) > st.prevN && d > 0 {
		// A service was logged yesterday: all[len-1] is it.
		last := all[len(all)-1]
		s.r9(st, last, a, k)
	}
	if sh.Insp > 0 {
		s.checkInsp(st, d, today, odo, a, k, all)
	}
	st.prev, st.prevN, st.prevD, st.prevOdo = &a, len(all), d, odo
}

// paceTurned reports whether the vehicle's pace (the distance ridden since
// the purchase over the days, known after paceDays with some riding) became
// known or changed today, on a kit with a distance and a time whose
// inspection comes first by only one measure: then the pace orders the two.
func (s *scen) paceTurned(st *state, d, odo int, a ans) bool {
	if s.sh.Dist == nil || s.sh.Months == nil {
		return false
	}
	f, in := a.Full, a.Insp
	byOdo := in.DueOdometer != nil && (f.DueOdometer == nil || *in.DueOdometer < *f.DueOdometer)
	byDate := in.DueDate != nil && (f.DueDate == nil || in.DueDate.Before(*f.DueDate))
	if byOdo == byDate {
		return false
	}
	pace := func(d, odo int) (float64, bool) {
		if d < paceDays || odo <= s.v.Podo {
			return 0, false
		}
		return float64(odo-s.v.Podo) / float64(d), true
	}
	now, known := pace(d, odo)
	was, knew := pace(st.prevD, st.prevOdo)
	return known && (!knew || now != was)
}

// eventPaceKnown counts R10's turn from the Full back to an inspection the
// vehicle's pace brings first, the day the pace becomes known or changes.
// eventPaceH8 is H8's counted difference: the bike with its book and the
// same bike bought new disagree on which of the Full and an inspection is
// next because each one's pace runs from its own purchase.
const eventPaceH8 = "H8: the pace decides, each bike's from its own purchase: Full and Inspection differ (counted)"

// paceSplit reports whether a and o differ only in which of the Full and an
// inspection is next (and so what is due), on a kit with a distance and a
// time, where the inspection comes first by only one measure: there the
// vehicle's pace decides (inspectionFirst), and the two bikes' paces run from
// different purchases.
func paceSplit(sh shape, a, o ans) bool {
	if sh.Dist == nil || sh.Months == nil {
		return false
	}
	kinds := a.Next == stock.TierFull && o.Next == tierInspection || a.Next == tierInspection && o.Next == stock.TierFull
	if !kinds || dueKey(a.Inter) != dueKey(o.Inter) || dueKey(a.Full) != dueKey(o.Full) || dueKey(a.BI) != dueKey(o.BI) || dueKey(a.Insp) != dueKey(o.Insp) {
		return false
	}
	f, i := a.Full, a.Insp
	if f.DueOdometer == nil || f.DueDate == nil || i.DueOdometer == nil || i.DueDate == nil {
		return false
	}
	byReading, byDate := *i.DueOdometer < *f.DueOdometer, i.DueDate.Before(*f.DueDate)
	return byReading != byDate
}

// svcKey is enough of a history to tell when two riders' services part:
// both start from the same book and log at most one service a day, so the
// count and the last one differ on the first day they do.
func svcKey(all []svc) string {
	if len(all) == 0 {
		return ""
	}
	x := all[len(all)-1]
	return fmt.Sprintf("%d %s %d %s", len(all), ds(x.Date), x.Odo, x.Tier)
}

const eventPaceKnown = "R10: the pace became known or changed: Full → Inspection (an inspection first by only one measure)"

// eventBreakInPace and eventBreakInClose count R10's turns while the
// break-in is waited for: an inspection the pace brings first, the day the
// pace becomes known or changes (or a vehicle not ridden is kept paceDays),
// and an overdue one giving way to the break-in within half a step of it.
// eventBreakInFull counts the third: the Full comes within half a step
// while the break-in, due with it (its time the kit's months), is waited
// for, so the inspection is left out as before any Full and the break-in
// shows in the Full's place.
const (
	eventBreakInPace  = "R10: waiting for the break-in, the pace became known or changed: Break-in → Inspection"
	eventBreakInClose = "R10: waiting for the break-in, an overdue inspection gave way (or the pace changed): Inspection → Break-in"
	eventBreakInFull  = "R10: waiting for the break-in, the Full came within half a step (an inspection left out): Inspection → Break-in"
)

// fullClose reports whether the Full (full, FullDue) is within half an
// inspection's step, by distance or by date, as the rules say an
// inspection gives way to it (kit-schedules.md, Inspections).
func fullClose(k stock.Kit, full stock.Due) bool {
	if step := inspStep(k); step != nil && full.DistanceLeft != nil && *full.DistanceLeft <= *step/2 {
		return true
	}
	if m := inspMonths(k); m != nil && full.DaysLeft != nil && full.DueDate != nil {
		days := int(full.DueDate.Sub(addMonths(*full.DueDate, -*m)).Hours() / 24)
		return *full.DaysLeft <= days/2
	}
	return false
}

// paceChanged reports whether the vehicle's pace, as the kit reads it while
// the break-in is waited for (known after paceDays, 0 if not ridden), became
// known or changed today.
func (s *scen) paceChanged(st *state, d, odo int) bool {
	pace := func(d, odo int) (float64, bool) {
		if d < paceDays {
			return 0, false
		}
		return float64(max(odo-s.v.Podo, 0)) / float64(d), true
	}
	now, known := pace(d, odo)
	was, knew := pace(st.prevD, st.prevOdo)
	return known && (!knew || now != was)
}

// r9 measures how long the full parts stayed in, for an on-time rider,
// while the warranty ran: from the last Full (or a break-in that is the
// first Full by time, its distance from 0; or the manual's milestone before
// the purchase) to the next.
func (s *scen) r9(st *state, last svc, a ans, k stock.Kit) {
	sh := s.sh
	if st.fullRef == nil {
		return
	}
	isFull := last.Tier == stock.TierFull
	if last.Tier == stock.TierBreakIn {
		start := stock.Start{Registered: regOf(s.v), Purchased: s.v.Purchased, Odo: s.v.Podo, Unit: stock.UnitKm}
		if stock.BreakInIsFull(*ref(last), start, sh.Months) {
			st.fullRef = &[2]any{0, last.Date}
		}
		return
	}
	if !isFull {
		return
	}
	refOdo, refDate := st.fullRef[0].(int), st.fullRef[1].(time.Time)
	// Lost (by the book: the rider here is on time), the app schedules as
	// without a warranty (W13).
	if a.W.State != stock.WarrantyLost && (a.W.Runs() || stock.WarrantyOf(s.v.WOn, s.v.WAt, stock.UnitKm, last.Odo, last.Date).Runs()) {
		s.checked["R9"] = true
		km, days := last.Odo-refOdo, int(last.Date.Sub(refDate).Hours()/24)
		if sh.Dist != nil {
			s.maxKm = max(s.maxKm, km)
			if km > max(*sh.Dist, s.v.Podo-refOdo)+int(s.r.Rate)+1 {
				s.fail("R9", last.Date, "full parts in for %d km (from %d to %d)", km, refOdo, last.Odo)
			}
		}
		if sh.Months != nil {
			s.maxDays = max(s.maxDays, days)
			if lim := addMonths(refDate, *sh.Months); last.Date.After(lim) && last.Date.After(s.v.Purchased) {
				s.fail("R9", last.Date, "full parts in from %s to %s", ds(refDate), ds(last.Date))
			}
		}
	}
	st.fullRef = &[2]any{last.Odo, last.Date}
}

// ---------- running a scenario ----------

// runOne follows the rider on the ticked kit and its unticked twin (R11),
// with the book b (nil without one), checking every day.
func runOne(R *results, sh shape, v veh, r rider, bname string, b []svc, days int, group string) {
	type twin struct {
		s   *scen
		st  *state
		day []string
	}
	var tw []*twin
	reqs := []bool{false}
	if sh.canReq() {
		reqs = append(reqs, true)
	}
	for _, req := range reqs {
		s2 := sh.withReq(req)
		t := &twin{s: newScen(s2, v, r, bname), st: &state{}}
		mo, last, _ := milestone(s2, regOf(v), v.Purchased, v.Podo)
		t.st.fullRef = &[2]any{mo, last}
		if len(b) > 0 {
			t.st.fullRef = nil // R9 counts from the user's own first Full on
			for _, x := range kitServices(b) {
				if x.Tier == stock.TierFull {
					t.st.fullRef = &[2]any{x.Odo, x.Date}
				}
			}
		}
		lost := -1
		final := sim(s2, v, r, b, v.Purchased, v.Podo, days, func(d int, today time.Time, odo int, a ans, k stock.Kit, all []svc) {
			t.s.check(t.st, d, today, odo, a, k, all, len(b))
			if req && lost < 0 && a.W.State == stock.WarrantyLost {
				lost = d
			}
			if !req || lost < 0 {
				t.day = append(t.day, a.schedKey())
			}
		})
		if s2.Insp > 0 && len(b) == 0 {
			t.s.i4(final, days)
		}
		tw = append(tw, t)
	}
	if len(tw) == 2 {
		tw[1].s.checked["R11"] = true
		for i := range tw[1].day {
			if i < len(tw[0].day) && tw[0].day[i] != tw[1].day[i] {
				tw[1].s.fail("R11", v.Purchased.AddDate(0, 0, i), "ticked %s, not ticked %s", tw[1].day[i], tw[0].day[i])
				break
			}
		}
	}
	for _, t := range tw {
		R.merge(t.s, group)
	}
}

func runScan() {
	R := newResults()
	R.Commit = build
	sh, vs, rs := filterShapes(shapes()), filterVehicles(vehicles()), filterRiders(riders())
	days := 365**years + 1
	n := len(sh) * len(vs) * len(rs)
	fmt.Fprintf(os.Stderr, "scan: %d shapes × %d vehicles × %d riders = %d\n", len(sh), len(vs), len(rs), n)
	if *booksOnly {
		n = 0
	}
	parallel(n, func(i int) {
		s, v, r := sh[i/(len(vs)*len(rs))], vs[i/len(rs)%len(vs)], rs[i%len(rs)]
		runOne(R, s, v, r, "", nil, days, v.Group)
	})
	fmt.Fprintf(os.Stderr, "scan: %d scenarios, %d days\n", R.Scenarios, R.Days)
	if !*noBooks {
		bookScanOf(R, sh, bookRiders())
	}
	writeJSON(R)
}

// bookVehicles are the used vehicles the book scan follows: bought on
// 1 Jan 2025 at five readings, registered four ways before it.
func bookVehicles() []veh {
	var out []veh
	for _, v := range vehicles() {
		if !v.bookDays() {
			continue
		}
		switch v.Podo {
		case 600, 2350, 7900, 16200, 31000:
		default:
			continue
		}
		if strings.Contains(v.Name, "on a 31st") || strings.Contains(v.Name, "4 months") && v.Podo > 7900 {
			continue
		}
		out = append(out, v)
	}
	return out
}

func bookRiders() []rider {
	var out []rider
	for _, r := range riders() {
		if r.Rate == 10 || r.Rate == 60 {
			out = append(out, r)
		}
	}
	return out
}

func bookScanOf(R *results, sh []shape, rs []rider) {
	vs := bookVehicles()
	if f := os.Getenv("SCAN_VEH"); f != "" {
		var o []veh
		for _, v := range vs {
			if strings.Contains(v.Name, f) {
				o = append(o, v)
			}
		}
		vs = o
	}
	days := 365*3 + 1
	n := len(sh) * len(vs)
	var mu sync.Mutex
	// One unit a kit shape and vehicle: its profiles cut their books from
	// the previous owner's rides, one a Required and lateness (ownerRide).
	parallel(n, func(i int) {
		s, v := sh[i/len(vs)], vs[i%len(vs)]
		type rideKey struct {
			req  bool
			late int
		}
		rides := map[rideKey][]svc{}
		bookOf := func(s2 shape, p string) ([]svc, bool) {
			if p == "none" {
				return nil, true
			}
			if !v.bookDays() || v.Podo == 0 {
				return nil, false
			}
			k := rideKey{s2.Req, lateOf(p)}
			ride, ok := rides[k]
			if !ok {
				ride = ownerRide(s2, v, k.late)
				rides[k] = ride
			}
			return cutBook(ride, s2, v, p)
		}
		for _, p := range profiles {
			for _, req := range []bool{false, true} {
				if req && !s.canReq() {
					continue
				}
				s2 := s.withReq(req)
				b, ok := bookOf(s2, p)
				if !ok {
					continue
				}
				if p != "none" {
					mu.Lock()
					R.Entered[p] += len(b)
					for _, x := range b {
						if x.Tier == "" && p != "stamps only" {
							R.Entered["F1: a first entry inside the window, entered as a stamp"]++
						}
					}
					mu.Unlock()
					bookRules(R, s2, v, p, b)
				}
			}
			if p == "none" {
				continue // the no-book scan covers it
			}
			b, ok := bookOf(s, p)
			if !ok || len(b) == 0 {
				continue // no book here: the no-book scan covers it
			}
			for _, r := range rs {
				runOne(R, s, v, r, p, b, days, "Book: "+p)
				if p == "kept from new" || p == "serviced early" || p == "late inside the grace" || p == "late past it" {
					for _, req := range []bool{false, true} {
						if req && !s.canReq() {
							continue
						}
						s2 := s.withReq(req)
						// A book the profile can't give here (the late
						// previous owner's first service fell after the
						// purchase) is no book: N1 and N3 cover it.
						// A book of inspections only is no book for the
						// Full (I0, as stamps, H7): a milestone on the
						// purchase day is taken as kept, as without one,
						// while the bike bought new has it due that day.
						if b2, ok := bookOf(s2, p); ok && len(kitServices(b2)) > 0 {
							equivNew(R, s2, v, r, p, b2, days)
						}
					}
				}
				if p == "kept from new" || p == "stamps only" {
					stampsChangeNothing(R, s, v, r, p, b, days)
				}
			}
		}
	})
	fmt.Fprintf(os.Stderr, "with books: %d scenarios, %d days\n", R.Scenarios, R.Days)
}

// bookRules checks H1–H3 on the day of the purchase, for the book alone.
func bookRules(R *results, sh shape, v veh, p string, b []svc) {
	s := newScen(sh, v, rider{Name: "the purchase day"}, p)
	a, _ := answer(sh, v, b, v.Podo, v.Purchased)
	lost := a.W.State == stock.WarrantyLost
	s.profStats["lost on the day of the purchase"] = lost
	s.checked["H0"] = true
	switch p {
	case "kept from new", "serviced early", "late inside the grace":
		// Where the previous owner could keep it: a fast rider passes the
		// break-in window between two days (80 km a day from 1 000), and
		// then their own app lost it too (H3 holds it to that).
		s.checked["H1"] = true
		if lost {
			if pa, _ := answer(sh, prevOwner(v), b, v.Podo, v.Purchased); pa.W.State == stock.WarrantyLost {
				s.events["H1: the previous owner's own app lost it too"]++
			} else {
				s.fail("H1", v.Purchased, "lost: %s", missesText(a.W))
			}
		}
	case "the second half only", "the last Full only", "break-in at the window's edge", "break-in past the window":
		s.checked["H2"] = true
		if lost {
			s.fail("H2", v.Purchased, "lost: %s", missesText(a.W))
		}
	}
	// H3: the same services on the bike bought new.
	pv := prevOwner(v)
	pa, _ := answer(sh, pv, b, v.Podo, v.Purchased)
	s.checked["H3"] = true
	if lost && pa.W.State != stock.WarrantyLost {
		s.fail("H3", v.Purchased, "lost by the book (%s), not on the bike bought new", missesText(a.W))
	}
	for _, m := range a.W.Misses {
		if m.Done == nil {
			found := false
			for _, q := range pa.W.Misses {
				found = found || q.Done == nil
			}
			if !found {
				s.fail("H3", v.Purchased, "book miss %s not done, none on the bike bought new", missKey(m))
			}
			continue
		}
		found := false
		for _, q := range pa.W.Misses {
			found = found || q.Done != nil && q.Done.ID == m.Done.ID
		}
		if !found {
			s.fail("H3", v.Purchased, "book miss %s, not on the bike bought new (%s)", missKey(m), missesText(pa.W))
		}
	}
	R.merge(s, "Book: the purchase day")
}

func missesText(w stock.Warranty) string {
	var o []string
	for _, m := range w.Misses {
		o = append(o, missKey(m))
	}
	return strings.Join(o, "; ")
}

// equivNew is H8: the bike with its book, and the same bike bought new on
// its registration day with the same services as its own, followed by the
// same rider from the purchase: the schedules agree every day while the
// warranty runs alike, except where the pace decides which of the Full and
// an inspection is next (paceSplit): the bike bought new averages in the
// first owner's riding (decided 2026-12-12, counted). From the day the two
// log different services they are compared no further.
func equivNew(R *results, sh shape, v veh, r rider, p string, b []svc, days int) {
	s := newScen(sh, v, r, p)
	s.checked["H8"] = true
	pv := prevOwner(v)
	var other []ans
	var otherSvc []string
	sim(sh, pv, r, b, v.Purchased, v.Podo, days, func(d int, today time.Time, odo int, a ans, k stock.Kit, all []svc) {
		other = append(other, a)
		otherSvc = append(otherSvc, svcKey(all))
	})
	split, h8noted := false, false
	sim(sh, v, r, b, v.Purchased, v.Podo, days, func(d int, today time.Time, odo int, a ans, k stock.Kit, all []svc) {
		s.days++
		if d >= len(other) || split {
			return
		}
		o := other[d]
		if a.W.Runs() != o.W.Runs() {
			// From here the two follow different schedules, so their
			// riders log different services: compared no further.
			s.events["H8: the warranty runs in one only (the bike bought new judges the first entry)"]++
			split = true
			return
		}
		if svcKey(all) != otherSvc[d] {
			// The pace had them log different services: compared no further.
			split = true
			return
		}
		if a.schedKey() == o.schedKey() {
			return
		}
		if paceSplit(sh, a, o) {
			s.events[eventPaceH8]++
			return
		}
		s.fail("H8", today, "with the book %s; bought new %s", a.schedKey(), o.schedKey())
		if !h8noted {
			h8noted = true
			kitSvc := len(kitServices(b)) > 0
			_, last, _ := milestone(sh, regOf(v), v.Purchased, v.Podo)
			s.events[fmt.Sprintf("H8 broken: kit services in the book %v, purchase on a Full milestone day %v", kitSvc, last.Equal(v.Purchased))]++
		}
	})
	R.merge(s, "Book: as bought new (H8)")
}

// stampsChangeNothing is H7: the book with a stamp between each two
// entries (and before the first), against the book without them.
func stampsChangeNothing(R *results, sh shape, v veh, r rider, p string, b []svc, days int) {
	s := newScen(sh, v, r, p)
	s.checked["H7"] = true
	var with []svc
	prevDate, prevOdo := regOf(v), 0
	id := int64(500)
	if p == "stamps only" {
		b = nil // against no book at all
		with = nil
		with = append(with, bookStamps(v)...)
	} else {
		for _, x := range sorted(b) {
			mid := prevDate.Add(x.Date.Sub(prevDate) / 2)
			if mid.After(prevDate) && mid.Before(x.Date) {
				id++
				with = append(with, svc{ID: id, Date: mid.Truncate(24 * time.Hour), Odo: (prevOdo + x.Odo) / 2})
			}
			with = append(with, x)
			prevDate, prevOdo = x.Date, x.Odo
		}
	}
	for _, req := range []bool{false, true} {
		if req && !sh.canReq() {
			continue
		}
		s2 := sh.withReq(req)
		var A, B []string
		sim(s2, v, r, b, v.Purchased, v.Podo, days, func(d int, today time.Time, odo int, a ans, k stock.Kit, all []svc) {
			A = append(A, a.schedKey()+"|"+string(a.W.State)+"|"+sortedMisses(a.W))
		})
		sim(s2, v, r, with, v.Purchased, v.Podo, days, func(d int, today time.Time, odo int, a ans, k stock.Kit, all []svc) {
			B = append(B, a.schedKey()+"|"+string(a.W.State)+"|"+sortedMisses(a.W))
		})
		for i := range A {
			s.days++
			if i < len(B) && A[i] != B[i] {
				s.fail("H7", v.Purchased.AddDate(0, 0, i), "without stamps %s; with %s", A[i], B[i])
				break
			}
		}
	}
	R.merge(s, "Book: stamps (H7)")
}

// bookStamps are kitless stamps once a year from the registration.
func bookStamps(v veh) []svc {
	var o []svc
	days := v.Purchased.Sub(*v.Reg).Hours() / 24
	for y := 1; ; y++ {
		on := v.Reg.AddDate(y, 0, 0)
		if !on.Before(v.Purchased) {
			break
		}
		odo := int(float64(v.Podo) * on.Sub(*v.Reg).Hours() / 24 / days)
		o = append(o, svc{ID: int64(900 + y), Date: on, Odo: odo})
	}
	return o
}

func sortedMisses(w stock.Warranty) string {
	var o []string
	for _, m := range w.Misses {
		o = append(o, missKey(m))
	}
	sort.Strings(o)
	return strings.Join(o, ";")
}
