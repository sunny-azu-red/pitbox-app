// Command kitscan is the kit schedule matrix's scan: every kit shape the
// kit form accepts × vehicles × riders (× service books), followed every
// day, checked against the rules of docs/kit-schedules.md. Run it with
// scripts/kitscan.sh (docs/development.md, Kit schedule scans), which
// builds it, writes to .kitscan/ and shows each run's progress.
package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

var (
	mode      = flag.String("mode", "scan", "diff | scan | insp | sims | samples | icases | real | rules | page")
	out       = flag.String("out", "", "output file")
	export    = flag.String("export", ".kitscan/dev-export.json", "the dev schema's vehicles, kits and services, for -mode real")
	years     = flag.Int("years", 4, "years followed after the purchase")
	inDir     = flag.String("in", ".kitscan", "the runs' outputs (-mode page)")
	q1Dir     = flag.String("q1", "docs/kit-matrix/q1", "the 2026-12-09 Q1 subset runs (-mode page)")
	note      = flag.String("note", "", "the subsets run instead of a whole run, for the page (-mode page)")
	booksOnly = flag.Bool("books-only", false, "scan only the vehicles with a service book")
	noBooks   = flag.Bool("no-books", false, "scan only the vehicles without a service book")
)

func ip(n int) *int { return &n }

// insp is the kit's inspections (0 in a build without them).
func insp(k stock.Kit) int { return inspCount(k) }

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}
func dp(s string) *time.Time { t := day(s); return &t }
func ds(t time.Time) string  { return t.Format("2006-01-02") }

// ---------- the dimensions ----------

type shape struct {
	Dist, Months *int
	Inter        bool
	Insp         int // inspections between full services
	BI           *int
	Req          bool
}

// step is the inspections' step (distance, months), nil without.
func (s shape) step() (*int, *int) {
	if s.Insp == 0 {
		return nil, nil
	}
	var d, m *int
	if s.Dist != nil {
		d = ip(*s.Dist / (s.Insp + 1))
	}
	if s.Months != nil {
		m = ip(*s.Months / (s.Insp + 1))
	}
	return d, m
}

func (s shape) name() string {
	p := func(v *int, unit string) string {
		if v == nil {
			return "no " + unit
		}
		if unit == "km" {
			return fmt.Sprintf("%dk", *v/1000)
		}
		return fmt.Sprintf("%dmo", *v)
	}
	n := p(s.Dist, "km") + " / " + p(s.Months, "mo")
	if s.Inter {
		n += " · halfway"
	}
	if s.Insp > 0 {
		n += fmt.Sprintf(" · %d insp", s.Insp)
	}
	if s.BI != nil {
		n += fmt.Sprintf(" · break-in %dk", *s.BI/1000)
	}
	return n
}

func (s shape) withReq(r bool) shape { s.Req = r; return s }

// valid is KitInput.Validate on the shape.
func (s shape) valid() bool {
	in := stock.KitInput{VehicleID: 1, Unit: stock.UnitKm, Name: "Kit", IntervalDistance: s.Dist, IntervalMonths: s.Months, BreakInAt: s.BI}
	inputHalfway(&in, s.Inter)
	inputInsp(&in, s.Insp)
	return len(in.Validate()) == 0
}

// inspShapes are every kit with inspections the kit form accepts, over
// distances and months that divide into 2, 3 or 4 (and some that don't,
// which it refuses), the manual's 20 000 / 12 grid among them. I7: none
// with Halfway is accepted.
func inspShapes() ([]shape, int) {
	var out []shape
	refusedBoth := 0
	dists := []*int{nil, ip(8000), ip(10000), ip(12000), ip(15000), ip(20000), ip(40000), ip(60000)}
	months := []*int{nil, ip(6), ip(12), ip(24), ip(36)}
	bis := []*int{nil, ip(1000), ip(3000)}
	for _, d := range dists {
		for _, m := range months {
			for n := 1; n <= 3; n++ {
				for _, bi := range bis {
					sh := shape{Dist: d, Months: m, Insp: n, BI: bi}
					if !sh.valid() {
						continue
					}
					both := sh
					both.Inter = true
					if both.valid() {
						panic("I7: Halfway and inspections accepted together: " + both.name())
					}
					refusedBoth++
					out = append(out, sh)
				}
			}
		}
	}
	return out, refusedBoth
}

// shapes are every kit the kit form accepts (KitInput.Validate), without
// Required (each scenario runs both, R11).
func shapes() []shape {
	var out []shape
	dists := []*int{nil, ip(8000), ip(10000), ip(15000)}
	months := []*int{nil, ip(6), ip(12), ip(24)}
	bis := []*int{nil, ip(1000), ip(3000)}
	for _, d := range dists {
		for _, m := range months {
			for _, in := range []bool{false, true} {
				for _, bi := range bis {
					sh := shape{Dist: d, Months: m, Inter: in, BI: bi}
					if !sh.valid() {
						continue
					}
					out = append(out, sh)
				}
			}
		}
	}
	return out
}

func (s shape) canReq() bool { return s.Dist != nil || s.Months != nil }

type veh struct {
	Name      string
	Group     string
	Reg       *time.Time // nil: bought new
	Purchased time.Time
	Podo      int
	WOn       *time.Time
	WAt       *int
	Warranty  string
}

func (v veh) bookDays() bool {
	return v.Reg != nil && v.Reg.Before(v.Purchased)
}

var warranties = []struct {
	name string
	on   *time.Time
	at   *int
}{
	{"no warranty", nil, nil},
	{"warranty to 2029", dp("2029-12-31"), nil},
	{"warranty ends 30 Jun 2026", dp("2026-06-30"), nil},
}

func vehicles() []veh {
	var out []veh
	bought := day("2025-01-01")
	for _, w := range warranties {
		out = append(out, veh{Name: "new · " + w.name, Group: "New", Purchased: bought, WOn: w.on, WAt: w.at, Warranty: w.name})
	}
	out = append(out, veh{Name: "new · warranty to 2029 or 20 000 km", Group: "New", Purchased: bought, WOn: dp("2029-12-31"), WAt: ip(20000), Warranty: "warranty to 2029 or 20 000 km"})
	regs := []struct{ name, d string }{
		{"reg the same day", "2025-01-01"}, {"reg 4 months before", "2024-09-01"}, {"reg on a 31st", "2024-08-31"},
		{"reg 10 Dec 2023", "2023-12-10"}, {"reg 3 years before", "2022-01-01"}, {"reg 29 Feb 2020", "2020-02-29"},
	}
	for _, odo := range []int{0, 600, 2148, 7900, 9800, 10000, 10300, 16200, 31000} {
		for _, r := range regs {
			for _, w := range warranties {
				g := fmt.Sprintf("Used at %d", odo)
				out = append(out, veh{Name: fmt.Sprintf("used %d km · %s · %s", odo, r.name, w.name), Group: g, Reg: dp(r.d), Purchased: bought, Podo: odo, WOn: w.on, WAt: w.at, Warranty: w.name})
			}
		}
	}
	return out
}

type rider struct {
	Name string
	Rate float64 // km a day
	Late int     // 0 on time, 1 inside the grace, 2 past it, -1 early
	Skip bool    // never logs an inspection
}

func riders() []rider {
	var out []rider
	for _, rate := range []float64{3, 10, 25, 60} {
		for _, l := range []int{0, 1, 2} {
			out = append(out, rider{Name: fmt.Sprintf("%g km/day, %s", rate, lateName(l)), Rate: rate, Late: l})
		}
	}
	return out
}

// inspRiders are riders() plus early riders and riders who never inspect.
func inspRiders() []rider {
	out := riders()
	for _, rate := range []float64{3, 10, 25, 60} {
		out = append(out, rider{Name: fmt.Sprintf("%g km/day, early", rate), Rate: rate, Late: -1})
	}
	for _, rate := range []float64{10, 60} {
		out = append(out, rider{Name: fmt.Sprintf("%g km/day, on time, never inspects", rate), Rate: rate, Skip: true})
	}
	return out
}

func lateName(l int) string {
	switch l {
	case 1:
		return "late inside the grace"
	case 2:
		return "late past it"
	case -1:
		return "early"
	}
	return "on time"
}

// ---------- services and the kit as the store loads it ----------

type svc struct {
	ID   int64
	Date time.Time
	Odo  int
	Tier stock.KitTier // "" for a stamp: a service with no kit
}

func (a svc) less(b svc) bool {
	if !a.Date.Equal(b.Date) {
		return a.Date.Before(b.Date)
	}
	if a.Odo != b.Odo {
		return a.Odo < b.Odo
	}
	return a.ID < b.ID
}

func sorted(s []svc) []svc {
	o := append([]svc(nil), s...)
	sort.Slice(o, func(i, j int) bool { return o[i].less(o[j]) })
	return o
}

func ref(s svc) *stock.ServiceRef {
	return &stock.ServiceRef{ID: s.ID, PerformedOn: s.Date, Odometer: s.Odo, Tier: s.Tier}
}

// buildKit is the kit as store.ListKits and loadWarrantyKits load it.
func buildKit(sh shape, v veh, all []svc, odo int) stock.Kit {
	all = sorted(all)
	k := stock.Kit{ID: 1, VehicleID: 1, VehicleName: "V", VehicleDistanceUnit: stock.UnitKm, VehicleOdometer: odo,
		VehicleFirstRegisteredOn: v.Reg, VehiclePurchasedOn: v.Purchased, VehicleOdometerAtPurchase: v.Podo,
		VehicleWarrantyEndsOn: v.WOn, VehicleWarrantyEndsAt: v.WAt,
		Name: "Kit", IntervalDistance: sh.Dist, IntervalMonths: sh.Months, BreakInAt: sh.BI, WarrantyRequired: sh.Req}
	setHalfway(&k, sh.Inter)
	var kit []svc
	var since []stock.ServiceRef // the store loads them apart from the rest
	for _, s := range all {
		switch s.Tier {
		case "":
		case tierInspection:
			since = append(since, *ref(s))
		case stock.TierFull:
			since = nil
			kit = append(kit, s)
		default:
			kit = append(kit, s)
		}
	}
	setInsp(&k, sh.Insp, since)
	var lastFull *svc
	for i := range kit {
		s := kit[i]
		if s.Tier == stock.TierFull {
			lastFull = &kit[i]
		}
		if s.Tier == stock.TierBreakIn && k.BreakIn == nil {
			k.BreakIn = ref(s)
		}
	}
	if n := len(kit); n > 0 {
		k.LastService = ref(kit[n-1])
		k.FirstServiceID = kit[0].ID
		setFirst(&k, ref(kit[0]))
	}
	if lastFull != nil {
		k.LastFullService = ref(*lastFull)
	}
	for _, s := range kit {
		if s.Tier == tierHalfway && (lastFull == nil || lastFull.less(s)) {
			setHalfwaySinceFull(&k)
		}
	}
	if sh.Req {
		wk := stock.WarrantyKit{KitID: 1, Name: "Kit", IntervalDistance: sh.Dist, IntervalMonths: sh.Months, BreakInAt: sh.BI}
		setWHalfway(&wk, sh.Inter)
		for _, s := range kit {
			if s.Tier == stock.TierFull || s.Tier == stock.TierBreakIn {
				wk.Services = append(wk.Services, *ref(s))
			}
		}
		for _, s := range all {
			wk.Readings = append(wk.Readings, stock.ServiceRef{ID: s.ID, PerformedOn: s.Date, Odometer: s.Odo})
		}
		if len(kit) > 0 {
			setWFirst(&wk, ref(kit[0]))
		}
		k.VehicleWarrantyKits = []stock.WarrantyKit{wk}
	}
	return k
}

// ---------- copies of the store's refusals and Log service's kinds ----------
// (checked against the real store and handler by the web side of the sweep)

func grace(n int) int { return n * stock.Current().GracePercent / 100 }

// canSave is store.checkServiceOdometer's floor and order and
// store.checkKitTier for a new service n with the kit (n.Tier != "") or
// none; "" when it saves, else what refuses it.
func canSave(sh shape, v veh, all []svc, n svc) string {
	if n.Date.Before(v.Purchased) {
		switch {
		case v.Reg == nil:
			return "before the purchase of a vehicle bought new"
		case n.Date.Before(*v.Reg):
			return "before the first registration"
		case n.Odo > v.Podo:
			return "book above the purchase reading"
		}
	} else if n.Odo < v.Podo {
		return "below the purchase reading"
	}
	for _, s := range all {
		if s.Date.Before(n.Date) && s.Odo > n.Odo {
			return "reading lower than an earlier day's"
		}
		if s.Date.After(n.Date) && s.Odo < n.Odo {
			return "reading higher than a later day's"
		}
	}
	if n.Tier == "" {
		return ""
	}
	if n.Tier == tierInspection {
		if sh.Insp == 0 {
			return "no inspections"
		}
		return "" // no order rules: no other rule reads it
	}
	n.ID = 1 << 62
	var kit []svc
	for _, s := range sorted(all) {
		if s.Tier != "" && s.Tier != tierInspection {
			kit = append(kit, s)
		}
	}
	earlier, otherBI, laterBI := false, false, false
	var first *svc
	for i, s := range kit {
		if s.less(n) {
			earlier = true
			if first == nil {
				first = &kit[i]
			}
		}
		if s.Tier == stock.TierBreakIn {
			otherBI = true
			if n.less(s) {
				laterBI = true
			}
		}
	}
	f := n
	if earlier {
		f = *first
	}
	at := sh.BI
	// The service being saved has no kind yet (a break-in logged first is one).
	ft := f.Tier
	if !earlier {
		ft = ""
	}
	breakIn := at != nil && (v.Podo < *at || ft == stock.TierBreakIn || (f.Date.Before(v.Purchased) && f.Odo <= *at+grace(*at)))
	bookOverdue := at != nil && !earlier && n.Date.Before(v.Purchased) && n.Odo > *at+grace(*at)
	switch {
	case n.Tier == tierHalfway && !sh.Inter:
		return "no halfway service"
	case n.Tier == stock.TierBreakIn && !breakIn && bookOverdue:
		return "break-in overdue: log it as Full"
	case n.Tier == stock.TierBreakIn && !breakIn:
		return "no break-in on this vehicle"
	case n.Tier == stock.TierBreakIn && earlier:
		return "an earlier service: only its first is the break-in"
	case n.Tier != stock.TierBreakIn && laterBI:
		return "first service is its break-in: date this one after it"
	case n.Tier == stock.TierBreakIn && otherBI:
		return "a break-in already"
	case n.Tier == tierHalfway && breakIn && !earlier:
		return "first service is its break-in: log it as Break-in or Full"
	case n.Tier == stock.TierFull && breakIn && !earlier && !otherBI && n.Odo <= *at+grace(*at):
		return "window: log it as Break-in"
	case n.Tier == stock.TierBreakIn && breakIn && n.Odo > *at+grace(*at):
		return "break-in overdue: log it as Full"
	}
	return ""
}

// offered is handlers_services.go's kitTiers for a new service: the kinds
// Log service offers, for a date of the user's own and for one before the
// purchase (the book).
func offered(k stock.Kit, v veh, book bool) []stock.KitTier {
	tiers := []stock.KitTier{stock.TierFull}
	first := k.HasBreakIn() && k.FirstServiceID == 0
	if kitHalfway(k) && !first {
		tiers = append(tiers, tierHalfway)
	}
	if insp(k) > 0 {
		tiers = append(tiers, tierInspection)
	}
	onlyBook := !k.HasBreakIn()
	canBook := onlyBook && k.BreakInAt != nil && v.bookDays()
	if (k.HasBreakIn() || canBook) && k.BreakIn == nil {
		if !onlyBook || book {
			tiers = append(tiers, stock.TierBreakIn)
		}
	}
	return tiers
}

// next is the kind Log service starts with.
func next(k stock.Kit, odo int, today time.Time) stock.KitTier {
	switch {
	case k.NextIsBreakIn(odo, today):
		return stock.TierBreakIn
	case nextIsInsp(k, odo, today):
		return tierInspection
	case nextIsHalfway(k, odo, today):
		return tierHalfway
	}
	return stock.TierFull
}

// ---------- one day's answer ----------

type ans struct {
	Next                 stock.KitTier
	Due, Inter, Full, BI stock.Due
	Insp                 stock.Due
	W                    stock.Warranty
	Offered              []stock.KitTier
	Save                 string // the store on the kind it starts with, at today's reading
}

func answer(sh shape, v veh, all []svc, odo int, today time.Time) (ans, stock.Kit) {
	k := buildKit(sh, v, all, odo)
	a := ans{Next: next(k, odo, today), Due: k.Due(odo, today), Inter: halfwayDue(k, odo, today), Full: k.FullDue(odo, today),
		BI: k.BreakInDue(odo, today), Insp: inspDue(k, odo, today), W: k.Warranty(odo, today), Offered: offered(k, v, false)}
	a.Save = canSave(sh, v, all, svc{Date: today, Odo: odo, Tier: a.Next})
	return a, k
}

func dueKey(d stock.Due) string {
	s := string(d.State)
	if d.DueOdometer != nil {
		s += fmt.Sprintf(" %d", *d.DueOdometer)
	}
	if d.DueDate != nil {
		s += " " + ds(*d.DueDate)
	}
	return s
}

func missKey(m stock.WarrantyMiss) string {
	s := string(m.Tier)
	if m.DueOdometer != nil {
		s += fmt.Sprintf(" %d", *m.DueOdometer)
	}
	if m.DueDate != nil {
		s += " " + ds(*m.DueDate)
	}
	if m.Done != nil {
		s += fmt.Sprintf(" done %d %s", m.Done.Odometer, ds(m.Done.PerformedOn))
	}
	if m.Kinds {
		s += " kinds"
	}
	return s
}

// schedKey is what a page shows of the schedule (not the warranty).
func (a ans) schedKey() string {
	return strings.Join([]string{string(a.Next), dueKey(a.Due), dueKey(a.Inter), dueKey(a.Full), dueKey(a.BI), dueKey(a.Insp)}, "|")
}

func (a ans) key() string {
	ms := make([]string, len(a.W.Misses))
	for i, m := range a.W.Misses {
		ms[i] = missKey(m)
	}
	of := make([]string, len(a.Offered))
	for i, t := range a.Offered {
		of[i] = string(t)
	}
	k := a.schedKey() + "|" + string(a.W.State) + "|" + strings.Join(ms, ";") + "|" + strings.Join(of, ",") + "|" + a.Save
	// One name for the kind in both builds: the code before 00003 stores
	// Halfway as "intermediate", so the differential compares like with like.
	return strings.ReplaceAll(k, string(tierHalfway), "halfway")
}

// ---------- a rider ----------

// lateBy is how far past the mark a rider logs the kind due: on time 0,
// inside the grace 5% and 15 days, past it 15% and 45 days; early 10% and
// 30 days before.
func lateBy(r rider, sh shape, kind stock.KitTier) (int, int) {
	base := 0
	stepD, _ := sh.step()
	switch {
	case kind == stock.TierBreakIn && sh.BI != nil:
		base = *sh.BI
	case kind == tierInspection && stepD != nil:
		base = *stepD
	case sh.Dist != nil:
		base = *sh.Dist
	}
	switch r.Late {
	case 1:
		return base * 5 / 100, 15
	case 2:
		return base * 15 / 100, 45
	case -1:
		return -base * 10 / 100, -30
	}
	return 0, 0
}

// sim follows a rider from the purchase (from, at the reading fromOdo) for
// days days, logging what Log service starts with when it falls due; each
// day calls each, with the services before that day's log.
type dayFn func(d int, today time.Time, odo int, a ans, k stock.Kit, all []svc)

func sim(sh shape, v veh, r rider, book []svc, from time.Time, fromOdo, days int, each dayFn) []svc {
	all := append([]svc(nil), book...)
	id := int64(1000)
	for d := 0; d <= days; d++ {
		today := from.AddDate(0, 0, d)
		odo := fromOdo + int(r.Rate*float64(d))
		a, k := answer(sh, v, all, odo, today)
		if each != nil {
			each(d, today, odo, a, k, all)
		}
		if a.Due.State == stock.DueNone {
			continue
		}
		if r.Skip && a.Next == tierInspection {
			continue
		}
		lk, ld := lateBy(r, sh, a.Next)
		trig := (a.Due.DueOdometer != nil && odo >= *a.Due.DueOdometer+lk) || (a.Due.DueDate != nil && !today.Before(a.Due.DueDate.AddDate(0, 0, ld)))
		if !trig {
			continue
		}
		t := a.Next
		if canSave(sh, v, all, svc{Date: today, Odo: odo, Tier: t}) != "" && t == stock.TierBreakIn {
			t = stock.TierFull
		}
		if canSave(sh, v, all, svc{Date: today, Odo: odo, Tier: t}) != "" {
			continue // R2 reports it
		}
		id++
		all = append(all, svc{ID: id, Date: today, Odo: odo, Tier: t})
	}
	return all
}

// ---------- service books ----------

var profiles = []string{
	"none", "kept from new", "serviced early", "late inside the grace", "late past it", "a Full missing",
	"the second half only", "the last Full only", "halfway services only", "stamps only", "ends long before the purchase",
	"break-in at the window's edge", "break-in past the window",
}

// prevOwner is the vehicle as the first owner had it: bought new on its
// registration day, with the same warranty.
func prevOwner(v veh) veh {
	p := v
	p.Reg, p.Purchased, p.Podo = nil, *v.Reg, 0
	return p
}

// book makes the previous owner's service book for profile p: they rode
// from the registration at 0 to the purchase reading, following the app
// (as on a bike bought new), on time, early or late; then the book is cut
// as the profile says. Entries that the store would refuse are entered as
// the decided rules say: a first Full inside the break-in window as a stamp
// (F1), a break-in past it as a Full (F3). ok is false when the profile
// gives no book here.
func book(sh shape, v veh, p string) ([]svc, bool) {
	if p == "none" {
		return nil, true
	}
	if !v.bookDays() || v.Podo == 0 {
		return nil, false
	}
	days := int(v.Purchased.Sub(*v.Reg).Hours() / 24)
	rate := float64(v.Podo) / float64(days)
	late := 0
	switch p {
	case "serviced early":
		late = -1
	case "late inside the grace":
		late = 1
	case "late past it":
		late = 2
	}
	pv := prevOwner(v)
	// The previous owner's rider, at a fractional rate: the reading on day d
	// is rate*d, the purchase reading on the purchase day.
	var all []svc
	id := int64(0)
	for d := 0; d < days; d++ {
		today := v.Reg.AddDate(0, 0, d)
		odo := int(rate * float64(d))
		a, _ := answer(sh, pv, all, odo, today)
		if a.Due.State == stock.DueNone {
			continue
		}
		lk, ld := lateBy(rider{Late: late}, sh, a.Next)
		trig := (a.Due.DueOdometer != nil && odo >= *a.Due.DueOdometer+lk) || (a.Due.DueDate != nil && !today.Before(a.Due.DueDate.AddDate(0, 0, ld)))
		if !trig {
			continue
		}
		t := a.Next
		if canSave(sh, pv, all, svc{Date: today, Odo: odo, Tier: t}) != "" && t == stock.TierBreakIn {
			t = stock.TierFull
		}
		id++
		all = append(all, svc{ID: id, Date: today, Odo: odo, Tier: t})
	}
	switch p {
	case "a Full missing":
		var fulls []int
		for i, s := range all {
			if s.Tier == stock.TierFull {
				fulls = append(fulls, i)
			}
		}
		if len(fulls) < 3 {
			return nil, false
		}
		drop := fulls[len(fulls)/2]
		all = append(all[:drop:drop], all[drop+1:]...)
	case "the second half only":
		mid := v.Reg.AddDate(0, 0, days/2)
		var o []svc
		for _, s := range all {
			if !s.Date.Before(mid) {
				o = append(o, s)
			}
		}
		all = o
	case "the last Full only":
		var o []svc
		for _, s := range all {
			if s.Tier == stock.TierFull {
				o = []svc{s}
			}
		}
		all = o
	case "halfway services only":
		var o []svc
		for _, s := range all {
			if s.Tier == tierHalfway || s.Tier == tierInspection {
				o = append(o, s)
			}
		}
		all = o
	case "stamps only":
		for i := range all {
			all[i].Tier = ""
		}
	case "ends long before the purchase":
		cut := v.Reg.AddDate(0, 0, days/3)
		var o []svc
		for _, s := range all {
			if s.Date.Before(cut) {
				o = append(o, s)
			}
		}
		all = o
	case "break-in at the window's edge", "break-in past the window":
		if sh.BI == nil {
			return nil, false
		}
		at := *sh.BI + grace(*sh.BI)
		if p == "break-in past the window" {
			at++
		}
		if at > v.Podo {
			return nil, false
		}
		// The previous owner's book as kept, its first entry moved to the
		// window's edge (or one past it), on the day the ride got there.
		if len(all) == 0 || all[0].Odo > at {
			return nil, false
		}
		d := int(float64(at) / rate)
		on := v.Reg.AddDate(0, 0, d)
		var o []svc
		for _, s := range all[1:] {
			if s.Date.After(on) && s.Odo > at {
				o = append(o, s)
			}
		}
		all = append([]svc{{ID: all[0].ID, Date: on, Odo: at, Tier: stock.TierBreakIn}}, o...)
	}
	if len(all) == 0 {
		return nil, false
	}
	// Enter it as the user would, oldest first, through the store's checks.
	var entered []svc
	for _, s := range all {
		t := s.Tier
		if why := canSave(sh, v, entered, s); why != "" {
			switch {
			case t == stock.TierBreakIn && strings.Contains(why, "overdue"):
				s.Tier = stock.TierFull // F3: log it as Full
			case t == stock.TierFull && strings.HasPrefix(why, "window"),
				t == tierHalfway && strings.Contains(why, "log it as Break-in or Full"):
				s.Tier = "" // F1: a book starting inside the window starts with a stamp
			default:
				panic(fmt.Sprintf("book entry refused: %s %+v: %s", p, s, why))
			}
			if why := canSave(sh, v, entered, s); why != "" {
				panic(fmt.Sprintf("book entry refused twice: %s %+v: %s", p, s, why))
			}
		}
		entered = append(entered, s)
	}
	return entered, true
}

// ---------- digests ----------

// parallel runs f(0) … f(n-1) on every core, reporting its progress.
func parallel(n int, f func(i int)) {
	var wg sync.WaitGroup
	var done atomic.Int64
	ch := make(chan int, 1024)
	for w := 0; w < runtime.NumCPU(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range ch {
				f(i)
				done.Add(1)
			}
		}()
	}
	stop := progress(n, &done)
	for i := 0; i < n; i++ {
		ch <- i
	}
	close(ch)
	wg.Wait()
	stop()
}

// progressEvery is how often a long run says how far it is.
const progressEvery = 30 * time.Second

var phase int // which parallel run of the mode this is (scan has two)

// progress reports a parallel run's progress every progressEvery and at
// its end: a line on stderr, and the same line in <out>.progress, written
// over each time, for checking a run in the background (scripts/kitscan.sh
// status).
func progress(n int, done *atomic.Int64) (stop func()) {
	phase++
	start, name := time.Now(), *mode
	if phase > 1 {
		name = fmt.Sprintf("%s, part %d", *mode, phase)
	}
	report := func(final bool) {
		d, el := done.Load(), time.Since(start).Round(time.Second)
		line := fmt.Sprintf("%s %s: %d of %d done (%.1f%%), %s elapsed", time.Now().Format("15:04:05"), name, d, n, 100*float64(d)/float64(max(n, 1)), el)
		switch {
		case final:
			line += ", done"
		case d > 0:
			left := time.Duration(float64(time.Since(start)) * float64(int64(n)-d) / float64(d))
			if left > 10*time.Minute {
				left = left.Round(time.Minute)
			} else {
				left = left.Round(time.Second)
			}
			line += fmt.Sprintf(", about %s left", left)
		}
		fmt.Fprintln(os.Stderr, line)
		if *out != "" {
			_ = os.WriteFile(*out+".progress", []byte(line+"\n"), 0o600)
		}
	}
	report(false)
	tick := time.NewTicker(progressEvery)
	quit := make(chan struct{})
	go func() {
		for {
			select {
			case <-tick.C:
				report(false)
			case <-quit:
				return
			}
		}
	}()
	return func() {
		tick.Stop()
		close(quit)
		report(true)
	}
}

// runDiff writes one digest per scenario without a book: every day's
// answer, hashed. scripts/kitscan.sh diff runs it on the baseline and on
// the working tree and compares the two files.
func runDiff() {
	sh, vs, rs := shapes(), vehicles(), riders()
	var all []shape
	for _, s := range sh {
		all = append(all, s.withReq(false))
		if s.canReq() {
			all = append(all, s.withReq(true))
		}
	}
	n := len(all) * len(vs) * len(rs)
	dig := make([]uint64, n)
	days := 365**years + 1
	parallel(n, func(i int) {
		s, v, r := all[i/(len(vs)*len(rs))], vs[i/len(rs)%len(vs)], rs[i%len(rs)]
		h := fnv.New64a()
		sim(s, v, r, nil, v.Purchased, v.Podo, days, func(d int, today time.Time, odo int, a ans, k stock.Kit, _ []svc) {
			h.Write([]byte(a.key()))
			h.Write([]byte{0})
		})
		dig[i] = h.Sum64()
	})
	f, err := os.Create(*out)
	if err != nil {
		panic(err)
	}
	w := bufio.NewWriter(f)
	if err := binary.Write(w, binary.LittleEndian, uint64(n)); err != nil {
		panic(err)
	}
	if err := binary.Write(w, binary.LittleEndian, dig); err != nil {
		panic(err)
	}
	if err := w.Flush(); err != nil {
		panic(err)
	}
	if err := f.Close(); err != nil {
		panic(err)
	}
	fmt.Fprintf(os.Stderr, "diff: %d scenarios (%d shapes × %d vehicles × %d riders), %d days each\n", n, len(all), len(vs), len(rs), days)
}

func main() {
	flag.Parse()
	switch *mode {
	case "diff":
		runDiff()
	case "scan":
		runScan()
	case "sims":
		runSims()
	case "samples":
		runSamples()
	case "insp":
		runInsp()
	case "icases":
		runICases()
	case "real":
		runReal()
	case "rules":
		writeJSON(ruleText) // every rule the scans check, for the matrix page
	case "page":
		runPage() // docs/kit-matrix/data.json from the runs
	default:
		fmt.Fprintln(os.Stderr, "unknown mode")
		os.Exit(2)
	}
}

func writeJSON(v any) {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(*out, b, 0o600); err != nil {
		panic(err)
	}
}
