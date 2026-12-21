package main

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// checkInsp runs the inspections' rules on one day's answer of a kit with
// inspections.
func (s *scen) checkInsp(st *state, d int, today time.Time, odo int, a ans, k stock.Kit, all []svc) {
	sh, v := s.sh, s.v
	noBook := s.book == "" || s.book == "none"
	kit := kitServices(all)
	stepD, stepM := sh.step()

	// I0: the same history with each inspection a kit-less service, on the
	// kit without inspections.
	s.checked["I0"] = true
	twinSh := sh
	twinSh.Insp = 0
	conv := make([]svc, len(all))
	for i, x := range all {
		if x.Tier == tierInspection {
			x.Tier = ""
		}
		conv[i] = x
	}
	b := answerKit(twinSh, v, s.twin.kit(twinSh, v, conv, odo), conv, odo, today)
	switch {
	case dueKey(a.Full) != dueKey(b.Full):
		s.fail("I0", today, "Full %s, as kit-less %s", dueKey(a.Full), dueKey(b.Full))
	case dueKey(a.BI) != dueKey(b.BI):
		s.fail("I0", today, "break-in %s, as kit-less %s", dueKey(a.BI), dueKey(b.BI))
	case a.W.State != b.W.State || missesText(a.W) != missesText(b.W):
		s.fail("I0", today, "warranty %s [%s], as kit-less %s [%s]", a.W.State, missesText(a.W), b.W.State, missesText(b.W))
	case a.Next == tierInspection && b.Next != stock.TierFull && b.Next != stock.TierBreakIn:
		s.fail("I0", today, "inspection next, as kit-less %s", b.Next)
	case a.Next != tierInspection && (a.Next != b.Next || dueKey(a.Due) != dueKey(b.Due)):
		s.fail("I0", today, "%s %s, as kit-less %s %s", a.Next, dueKey(a.Due), b.Next, dueKey(b.Due))
	default:
		var of []stock.KitTier
		for _, t := range a.Offered {
			if t != tierInspection {
				of = append(of, t)
			}
		}
		if fmt.Sprint(of) != fmt.Sprint(b.Offered) {
			s.fail("I0", today, "offers %v, as kit-less %v", a.Offered, b.Offered)
		}
	}

	// I2: while the break-in is waited for, only when it comes before the
	// break-in: by reading and date until the pace is known, then in days at
	// the rider's pace (a day's slack: the code estimates it from the
	// readings); an overdue one gives way within half a step of it.
	if noBook && k.HasBreakIn() && len(kit) == 0 {
		mo, _, _ := milestone(sh, regOf(v), v.Purchased, v.Podo)
		waiting := sh.Dist == nil || odo < mo+*sh.Dist
		if waiting && a.BI.State != stock.DueNone {
			s.checked["I2"] = true
		}
		if waiting && a.Next == tierInspection && a.BI.State != stock.DueNone {
			in, bi := a.Insp, a.BI
			days := func(x stock.Due) float64 {
				left := 1e18
				if x.DueDate != nil {
					left = x.DueDate.Sub(today).Hours() / 24
				}
				if x.DueOdometer != nil {
					left = min(left, float64(*x.DueOdometer-odo)/s.r.Rate)
				}
				return left
			}
			byOdo := in.DueOdometer != nil && (bi.DueOdometer == nil || *in.DueOdometer < *bi.DueOdometer)
			byDate := in.DueDate != nil && (bi.DueDate == nil || in.DueDate.Before(*bi.DueDate))
			var half float64
			if stepM != nil {
				half = addMonths(today, *stepM).Sub(today).Hours() / 24 / 2
			} else if stepD != nil {
				half = float64(*stepD) / s.r.Rate / 2
			}
			switch {
			case d < paceDays && (!byOdo || !byDate):
				s.fail("I2", today, "inspection next before the pace is known, due %s, the break-in %s", dueKey(in), dueKey(bi))
			case d >= paceDays && days(in) > days(bi)+1:
				s.fail("I2", today, "inspection next in %.0f days, the break-in in %.0f at %g km a day", days(in), days(bi), s.r.Rate)
			case in.State == stock.DueOverdue && days(bi) < half-1:
				s.fail("I2", today, "overdue inspection next, the break-in %.0f days away (half a step %.0f days)", days(bi), half)
			}
		}
	}

	// I3: only when it comes before the Full, by reading or by date, and
	// not when the Full is overdue or within half a step: by reading or by
	// days when the inspection comes first by both (or the kit has one, or
	// the vehicle's pace isn't known yet); in days at the rider's pace when
	// it comes first by only one. The rider keeps one pace, so its days are
	// when each really comes (the code estimates the pace from the readings).
	if a.Next == tierInspection {
		s.checked["I3"] = true
		f, in := a.Full, a.Insp
		byOdo := in.DueOdometer != nil && (f.DueOdometer == nil || *in.DueOdometer < *f.DueOdometer)
		byDate := in.DueDate != nil && (f.DueDate == nil || in.DueDate.Before(*f.DueDate))
		paced := byOdo != byDate && stepD != nil && stepM != nil && d >= paceDays && odo > v.Podo
		days := func(x stock.Due) float64 {
			left := 1e18
			if x.DueDate != nil {
				left = x.DueDate.Sub(today).Hours() / 24
			}
			if x.DueOdometer != nil {
				left = min(left, float64(*x.DueOdometer-odo)/s.r.Rate)
			}
			return left
		}
		switch {
		case f.State == stock.DueOverdue:
			s.fail("I3", today, "inspection next, Full overdue %s", dueKey(f))
		case !byOdo && !byDate:
			s.fail("I3", today, "inspection next, due %s, not before the Full %s", dueKey(in), dueKey(f))
		case paced:
			half := addMonths(today, *stepM).Sub(today).Hours() / 24 / 2
			if left := days(f); days(in) >= left {
				s.fail("I3", today, "inspection next in %.0f days, the Full in %.0f at %g km a day", days(in), left, s.r.Rate)
			} else if left <= half {
				s.fail("I3", today, "inspection next, Full %.0f days away at %g km a day (half a step %.0f days)", left, s.r.Rate, half)
			}
		case stepD != nil && f.DistanceLeft != nil && *f.DistanceLeft <= *stepD/2:
			s.fail("I3", today, "inspection next, Full %d km away (step %d)", *f.DistanceLeft, *stepD)
		case stepM != nil && f.DueDate != nil:
			days := int(f.DueDate.Sub(addMonths(*f.DueDate, -*stepM)).Hours() / 24)
			if left := int(f.DueDate.Sub(today).Hours() / 24); left <= days/2 {
				s.fail("I3", today, "inspection next, Full %d days away (step %d days)", left, days)
			}
		}
	}

	// I5: a step after the later of the last inspection and what the Full
	// counts from, keeping that one's day of the month when a short month
	// cut the last inspection short of it, or the step's first milestone
	// after the purchase.
	if noBook && a.Insp.State != stock.DueNone {
		s.checked["I5"] = true
		var from *svc
		for i := range kit {
			if kit[i].Tier == stock.TierFull {
				from = &kit[i]
			}
		}
		if from == nil {
			for _, x := range kit {
				start := stock.Start{Registered: regOf(v), Purchased: v.Purchased, Odo: v.Podo, Unit: stock.UnitKm}
				if x.Tier == stock.TierBreakIn && stock.BreakInIsFull(*ref(x), start, sh.Months) {
					mo, _, _ := milestone(sh, regOf(v), v.Purchased, v.Podo)
					y := x
					y.Odo = mo
					from = &y
				}
			}
		}
		// The day of the month the steps keep: what the Full counts from,
		// else the registration's (the purchase's when registered then).
		keep := regOf(v).Day()
		if !regOf(v).Before(v.Purchased) {
			keep = v.Purchased.Day()
		}
		if from != nil {
			keep = from.Date.Day()
		}
		ins := inspections(all)
		if n := len(ins); n > 0 && (from == nil || laterSvc(ins[n-1], *from)) {
			from = &ins[n-1]
		}
		var wantOdo *int
		var wantDate *time.Time
		if from != nil {
			if stepD != nil {
				wantOdo = ip(from.Odo + *stepD)
			}
			if stepM != nil {
				t := addMonths(from.Date, *stepM)
				if from.Date.AddDate(0, 0, 1).Day() == 1 && keep > from.Date.Day() { // cut short by a short month
					t = time.Date(t.Year(), t.Month(), min(keep, time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()), 0, 0, 0, 0, time.UTC)
				}
				wantDate = &t
			}
		} else {
			stepSh := shape{Dist: stepD, Months: stepM}
			mo, _, nxt := milestone(stepSh, regOf(v), v.Purchased, v.Podo)
			if stepD != nil {
				wantOdo = ip(mo + *stepD)
			}
			if stepM != nil {
				wantDate = &nxt
			}
		}
		got := a.Insp
		if !eqInt(got.DueOdometer, wantOdo) || !eqDate(got.DueDate, wantDate) {
			s.fail("I5", today, "inspection due %s, want %s", dueKey(got), dueKey(stock.Due{State: got.State, DueOdometer: wantOdo, DueDate: wantDate}))
		}
	}

	// I11: an inspection logged on time was brought due by a target of its
	// own that comes before the Full's in that measure.
	if st.prev != nil && len(all) > st.prevN && s.r.Late == 0 && !s.r.Skip {
		if x := all[len(all)-1]; x.Tier == tierInspection {
			s.checked["I11"] = true
			p := *st.prev
			ins, f := p.Insp, p.Full
			byOdo := ins.DueOdometer != nil && x.Odo >= *ins.DueOdometer
			byDate := ins.DueDate != nil && !x.Date.Before(*ins.DueDate)
			ownOdo := byOdo && (f.DueOdometer == nil || *ins.DueOdometer < *f.DueOdometer)
			ownDate := byDate && (f.DueDate == nil || ins.DueDate.Before(*f.DueDate))
			if (byOdo || byDate) && !ownOdo && !ownDate {
				s.fail("I11", x.Date, "inspection at %d on %s brought due by %s, the Full's %s", x.Odo, ds(x.Date), dueKey(ins), dueKey(f))
			}
		}
	}

	// I6: the due shown is the next kind's.
	s.checked["I6"] = true
	want := map[stock.KitTier]stock.Due{stock.TierFull: a.Full, tierHalfway: a.Inter, stock.TierBreakIn: a.BI, tierInspection: a.Insp}[a.Next]
	if a.Due.State != stock.DueNone && dueKey(a.Due) != dueKey(want) {
		s.fail("I6", today, "%s next, due %s, its own %s", a.Next, dueKey(a.Due), dueKey(want))
	}
}

// laterSvc reports whether a was done after b: by day, then reading.
func laterSvc(a, b svc) bool {
	if !a.Date.Equal(b.Date) {
		return a.Date.After(b.Date)
	}
	return a.Odo > b.Odo
}

func eqInt(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func eqDate(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

// i4 counts the inspections between each two full services of a rider who
// logged what the app asked, on time: a Full, or the break-in when it is
// also the first Full.
func (s *scen) i4(all []svc, days int) {
	sh, v := s.sh, s.v
	s.checked["I8"] = true
	if s.r.Late == 0 && !s.r.Skip {
		s.checked["I4"] = true
	}
	start := stock.Start{Registered: regOf(v), Purchased: v.Purchased, Odo: v.Podo, Unit: stock.UnitKm}
	var marks []svc
	for _, x := range kitServices(all) {
		if x.Tier == stock.TierFull || x.Tier == stock.TierBreakIn && stock.BreakInIsFull(*ref(x), start, sh.Months) {
			marks = append(marks, x)
		}
	}
	ins := inspections(all)
	for i := 1; i < len(marks); i++ {
		a, b := marks[i-1], marks[i]
		n := 0
		for _, x := range ins {
			if a.less(x) && x.less(b) {
				n++
			}
		}
		s.events[fmt.Sprintf("I4: %d of %d inspections between two Fulls", n, sh.Insp)]++
		if n > sh.Insp {
			s.fail("I8", b.Date, "%d inspections between the Full at %d on %s and the one at %d on %s, the kit has %d", n, a.Odo, ds(a.Date), b.Odo, ds(b.Date), sh.Insp)
		}
		if s.r.Late == 0 && !s.r.Skip && n != sh.Insp {
			s.fail("I4", b.Date, "%d inspections between the Full at %d on %s and the one at %d on %s, the kit has %d", n, a.Odo, ds(a.Date), b.Odo, ds(b.Date), sh.Insp)
		}
	}
	// Before the first: from the purchase (or new) to the first Full.
	if len(marks) > 0 {
		n := 0
		for _, x := range ins {
			if x.less(marks[0]) {
				n++
			}
		}
		if n > sh.Insp {
			s.fail("I8", marks[0].Date, "%d inspections before the first Full at %d on %s, the kit has %d", n, marks[0].Odo, ds(marks[0].Date), sh.Insp)
		}
		key := "used"
		if v.Podo == 0 && !regOf(v).Before(v.Purchased) {
			key = "new"
		}
		s.events[fmt.Sprintf("I4 first cycle (%s): %d of %d", key, n, sh.Insp)]++
		if key == "new" && s.r.Late == 0 && !s.r.Skip && n != sh.Insp {
			s.fail("I4", marks[0].Date, "%d inspections before the first Full at %d on %s (bought new), the kit has %d", n, marks[0].Odo, ds(marks[0].Date), sh.Insp)
		}
	}
	s.i9(all, marks, days)
}

// i9 measures the gaps between a rider on time's services of the kit (any
// kind): after the first Full the grids of the distance and the months
// line up, so none is longer than a step (by the app's months: from a
// month's last day, to the last day of the month a step on); before it (a
// used vehicle's first cycle, the break-in's wait) they are counted, not
// judged. So is the cycle after a break-in that is the first Full (by
// time): its time counts from the break-in and its distance from 0, so the
// grids line up only from the next Full.
func (s *scen) i9(all []svc, marks []svc, days int) {
	if s.r.Late != 0 || s.r.Skip {
		return
	}
	sh, v := s.sh, s.v
	stepD, stepM := sh.step()
	slack := int(s.r.Rate) + 1
	end := svc{Date: v.Purchased.AddDate(0, 0, days), Odo: v.Podo + int(s.r.Rate*float64(days))}
	var kit []svc
	for _, x := range sorted(all) {
		if x.Tier != "" {
			kit = append(kit, x)
		}
	}
	long := func(a, b svc) string {
		if stepD != nil && b.Odo-a.Odo > *stepD+slack {
			return fmt.Sprintf("%d km", b.Odo-a.Odo)
		}
		if stepM != nil && b.Date.After(monthsOn(a.Date, *stepM)) {
			return fmt.Sprintf("%d days", int(b.Date.Sub(a.Date).Hours()/24))
		}
		return ""
	}
	// Judged from the first Full on, or from the second when the first is
	// a break-in.
	judgeFrom := -1
	for i, m := range marks {
		if m.Tier == stock.TierFull || i > 0 {
			judgeFrom = i
			break
		}
	}
	prev := svc{Date: v.Purchased, Odo: v.Podo}
	stage := 0 // 0 before the first Full, 1 after a break-in that is it, 2 judged
	key := "used"
	if v.Podo == 0 && !regOf(v).Before(v.Purchased) {
		key = "new"
	}
	for _, x := range append(kit, end) {
		if g := long(prev, x); g != "" {
			switch stage {
			case 2:
				s.fail("I9", x.Date, "%s from %d on %s to %d on %s", g, prev.Odo, ds(prev.Date), x.Odo, ds(x.Date))
			case 1:
				s.events[fmt.Sprintf("I9 after a break-in that is the first Full (%s): a gap over a step", key)]++
			default:
				s.events[fmt.Sprintf("I9 before the first Full (%s): a gap over a step", key)]++
				over := (stepD != nil && x.Odo-prev.Odo > *stepD*3/2+slack) || (stepM != nil && x.Date.After(addMonths(prev.Date, *stepM).AddDate(0, 0, int(float64(*stepM)*30.44/2))))
				if over {
					s.events[fmt.Sprintf("I10 before the first Full (%s): a gap over a step and a half", key)]++
					if os.Getenv("SCAN_I10") != "" {
						s.fail("XI10", x.Date, "%s gap from %d on %s to %d on %s (%s)", key, prev.Odo, ds(prev.Date), x.Odo, ds(x.Date), x.Tier)
					}
				}
			}
		}
		if stage == 2 {
			s.checked["I9"] = true
		}
		for i, m := range marks {
			if x == m {
				stage = max(stage, 1) // past the first Full
				if i == judgeFrom {
					stage = 2
				}
			}
		}
		prev = x
	}
}

// eventI7 counts the inspection shapes the kit form refused with Halfway:
// all of them, or inspShapes would have panicked.
const eventI7 = "I7: the kit form refused Halfway with inspections, on every inspection shape"

func runInsp() {
	R := newResults()
	R.Commit = build
	sh, refusedBoth := inspShapes()
	sh = filterShapes(sh)
	// I7 is the kit form's, checked once a shape, not a scenario (inspShapes
	// panics on a shape it accepts with Halfway): counted over the shapes
	// this run takes, so the parts of a run split by a filter add up to the
	// whole (merge).
	if len(sh) > refusedBoth {
		panic("I7: more shapes than were checked")
	}
	R.Events[eventI7] += len(sh)
	vs, rs := filterVehicles(vehicles()), filterRiders(inspRiders())
	days := 365**years + 1
	n := len(sh) * len(vs) * len(rs)
	fmt.Fprintf(os.Stderr, "insp: %d shapes × %d vehicles × %d riders = %d\n", len(sh), len(vs), len(rs), n)
	if *booksOnly {
		n = 0
	}
	parallel(n, func(i int) {
		s, v, r := sh[i/(len(vs)*len(rs))], vs[i/len(rs)%len(vs)], rs[i%len(rs)]
		runOne(R, s, v, r, "", nil, days, v.Group)
	})
	fmt.Fprintf(os.Stderr, "insp scan: %d scenarios, %d days\n", R.Scenarios, R.Days)
	if !*noBooks {
		var br []rider
		for _, r := range filterRiders(inspRiders()) {
			if r.Rate == 10 || r.Rate == 60 {
				br = append(br, r)
			}
		}
		bookScanOf(R, sh, br)
	}
	writeJSON(R)
}

// filterShapes keeps the shapes whose name holds SCAN_SHAPE ("break-in"),
// and that SCAN_INSP ("4-19": counts from 4 to 19) and SCAN_MONTHS ("72-":
// 72 months and more, or a distance only with "0-") ask for, all of them
// without any.
func filterShapes(sh []shape) []shape {
	lo, hi, ok := scanRange("SCAN_INSP")
	mlo, mhi, mok := scanRange("SCAN_MONTHS")
	name := os.Getenv("SCAN_SHAPE")
	var out []shape
	for _, s := range sh {
		if !strings.Contains(s.name(), name) {
			continue
		}
		if ok && (s.Insp < lo || s.Insp > hi) {
			continue
		}
		m := 0
		if s.Months != nil {
			m = *s.Months
		}
		if mok && (m < mlo || m > mhi) {
			continue
		}
		out = append(out, s)
	}
	return out
}

// filterRiders keeps the riders whose km a day SCAN_RATES ("10,60") lists,
// all of them without it.
func filterRiders(rs []rider) []rider {
	f := os.Getenv("SCAN_RATES")
	if f == "" {
		return rs
	}
	keep := map[string]bool{}
	for _, r := range strings.Split(f, ",") {
		keep[strings.TrimSpace(r)] = true
	}
	var out []rider
	for _, r := range rs {
		if keep[fmt.Sprintf("%g", r.Rate)] {
			out = append(out, r)
		}
	}
	return out
}

// scanRange reads "lo-hi", "lo-" or "n" from the environment variable.
func scanRange(name string) (lo, hi int, ok bool) {
	v := os.Getenv(name)
	if v == "" {
		return 0, 0, false
	}
	a, b, dash := strings.Cut(v, "-")
	lo, err := strconv.Atoi(a)
	if err != nil {
		panic(name + ": " + v)
	}
	hi = lo
	if dash {
		hi = math.MaxInt
		if b != "" {
			if hi, err = strconv.Atoi(b); err != nil {
				panic(name + ": " + v)
			}
		}
	}
	return lo, hi, true
}

// filterVehicles adds the old used vehicles with SCAN_OLD set (a long kit's
// Start counts from a registration years before the purchase) and keeps
// the vehicles bought below SCAN_BELOW (a break-in only waits on those)
// whose name holds SCAN_VEH, all of them without either.
func filterVehicles(vs []veh) []veh {
	if os.Getenv("SCAN_OLD") != "" {
		vs = append(vs, oldVehicles()...)
	}
	if b := os.Getenv("SCAN_BELOW"); b != "" {
		below, err := strconv.Atoi(b)
		if err != nil {
			panic("SCAN_BELOW: " + b)
		}
		var out []veh
		for _, v := range vs {
			if v.Podo < below {
				out = append(out, v)
			}
		}
		vs = out
	}
	f := os.Getenv("SCAN_VEH")
	if f == "" {
		return vs
	}
	var out []veh
	for _, v := range vs {
		if strings.Contains(v.Name, f) {
			out = append(out, v)
		}
	}
	return out
}

// oldVehicles are used vehicles registered 6 to 15 years before the
// purchase, at readings past a long kit's first milestones, with no
// warranty (SCAN_OLD).
func oldVehicles() []veh {
	bought := day("2025-01-01")
	var out []veh
	for _, o := range []struct {
		odo int
		reg string
	}{
		{60000, "2018-08-31"}, {114600, "2015-06-10"}, {114600, "2014-02-28"},
		{150000, "2012-02-29"}, {200000, "2010-01-01"}, {35000, "2016-07-15"},
	} {
		out = append(out, veh{Name: fmt.Sprintf("old %d km · reg %s · no warranty", o.odo, o.reg), Group: "Old", Reg: dp(o.reg), Purchased: bought, Podo: o.odo, Warranty: "no warranty"})
	}
	return out
}
