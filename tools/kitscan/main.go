// Command kitscan is the kit schedule matrix's scan: every kit shape the
// kit form accepts × vehicles × riders (× service books), followed every
// day, checked against the rules of docs/kit-schedules.md. Run it with
// scripts/kitscan.sh (docs/kit-matrix/README.md, Kit schedule scans), which
// builds it, writes to .kitscan/ and shows each run's progress.
package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

var (
	mode      = flag.String("mode", "scan", "diff | difflist | scan | insp | sims | samples | icases | rules | page | merge | same")
	out       = flag.String("out", "", "output file")
	years     = flag.Int("years", 4, "years followed after the purchase")
	inDir     = flag.String("in", ".kitscan", "the runs' outputs (-mode page, difflist)")
	note      = flag.String("note", "", "the subsets run instead of a whole run, for the page (-mode page)")
	commit    = flag.String("commit", "", "the commit the runs were made on, for the page (-mode page; default HEAD)")
	booksOnly = flag.Bool("books-only", false, "scan only the vehicles with a service book")
	noBooks   = flag.Bool("no-books", false, "scan only the vehicles without a service book")
	cpuProf   = flag.String("cpuprofile", "", "write a CPU profile to this file (go tool pprof)")
)

// scanSet is the settings the scan judges by, the defaults: read once,
// as stock.Current copies them on every call.
var scanSet = stock.Current()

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
func ds(t time.Time) string  { return string(appendDate(make([]byte, 0, 10), t)) }

// appendDate appends t's day as 2006-01-02, the same text as time.Format
// writes, without it: the scan writes the day's keys millions of times.
func appendDate(b []byte, t time.Time) []byte {
	y, m, d := t.Date()
	if y < 0 || y > 9999 {
		return t.AppendFormat(b, "2006-01-02")
	}
	const dig = "0123456789"
	return append(b, dig[y/1000], dig[y/100%10], dig[y/10%10], dig[y%10], '-',
		dig[m/10], dig[m%10], '-', dig[d/10], dig[d%10])
}

// ---------- the dimensions ----------

type shape struct {
	Dist, Months *int
	Inter        bool
	Insp         int // inspections between full services
	BI           *int
	BIMonths     *int // Break-in by (stock.Kit.BreakInMonths), only with BI
	Req          bool
}

// biTime is the break-in's time: Break-in by, or the kit's months.
func (s shape) biTime() *int {
	if s.BIMonths != nil {
		return s.BIMonths
	}
	return s.Months
}

// biDay is the day the break-in is due by: its time from the registration
// (the purchase, bought new), as a manual counts from new. Nil without one,
// or in a build that judged it by its reading only.
func biDay(sh shape, v veh) *time.Time {
	m := sh.biTime()
	if m == nil || !breakInByTime {
		return nil
	}
	d := addMonths(regOf(v), *m)
	return &d
}

// inBIWindow reports whether a service n is inside the break-in window: read
// by Break-in at + the grace, and done by the break-in's day + its grace
// (10% of the time, at most Grace cap days).
func inBIWindow(sh shape, v veh, n svc) bool {
	if n.Odo > *sh.BI+grace(*sh.BI) {
		return false
	}
	d := biDay(sh, v)
	return d == nil || !n.Date.After(d.AddDate(0, 0, graceDays(*d, *sh.biTime())))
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
		if s.BIMonths != nil {
			n += fmt.Sprintf(" or %dmo", *s.BIMonths)
		}
	}
	return n
}

func (s shape) withReq(r bool) shape { s.Req = r; return s }

// valid is KitInput.Validate on the shape.
func (s shape) valid() bool {
	in := stock.KitInput{VehicleID: 1, Unit: stock.UnitKm, Name: "Kit", IntervalDistance: s.Dist, IntervalMonths: s.Months, BreakInAt: s.BI}
	inputBIMonths(&in, s.BIMonths)
	inputHalfway(&in, s.Inter)
	inputInsp(&in, s.Insp)
	return len(in.Validate()) == 0
}

// inspShapes are every kit with inspections the kit form accepts, over
// distances and months that divide into 2, 3 or 4 (and some that don't,
// which it refuses), the manual's 20 000 / 12 grid among them, and long
// ones that divide many ways (a coolant checked every 2 years and replaced
// every 20: 240 months, 9 inspections), up to stock.MaxInspections (maxInsp). I7:
// none with Halfway is accepted.
func inspShapes() ([]shape, int) {
	var out []shape
	refusedBoth := 0
	dists := []*int{nil, ip(8000), ip(10000), ip(12000), ip(15000), ip(20000), ip(40000), ip(60000), ip(100000), ip(120000)}
	months := []*int{nil, ip(6), ip(12), ip(24), ip(36), ip(48), ip(60), ip(72), ip(120), ip(144), ip(240)}
	bis := []*int{nil, ip(1000), ip(3000)}
	for _, d := range dists {
		for _, m := range months {
			for n := 1; n <= maxInsp; n++ {
				for _, bi := range bis {
					for _, by := range biMonthsChoices() {
						if by != nil && bi == nil {
							continue
						}
						sh := shape{Dist: d, Months: m, Insp: n, BI: bi, BIMonths: by}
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
					for _, by := range biMonthsChoices() {
						if by != nil && bi == nil {
							continue
						}
						sh := shape{Dist: d, Months: m, Inter: in, BI: bi, BIMonths: by}
						if !sh.valid() {
							continue
						}
						out = append(out, sh)
					}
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
	for _, odo := range []int{0, 600, 2350, 7900, 9800, 10000, 10300, 16200, 31000} {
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
	// A rider's services come in order; less is a strict order (the IDs
	// are unique), so a list already in it is the one sorting would give.
	if !slices.IsSortedFunc(o, func(a, b svc) int { return cmpSvc(a, b) }) {
		sort.Slice(o, func(i, j int) bool { return o[i].less(o[j]) })
	}
	return o
}

// cmpSvc is less as a comparison, for slices.IsSortedFunc.
func cmpSvc(a, b svc) int {
	switch {
	case a.less(b):
		return -1
	case b.less(a):
		return 1
	}
	return 0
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
	setBIMonths(&k, sh.BIMonths)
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
		setWBIMonths(&wk, sh.BIMonths)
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

func grace(n int) int { return n * scanSet.GracePercent / 100 }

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
	// A break-in on the vehicle: bought below Break-in at and before its
	// day, or its first service from the book inside the window, or logged.
	var day *time.Time
	if at != nil {
		day = biDay(sh, v)
	}
	breakIn := at != nil && ((v.Podo < *at && (day == nil || v.Purchased.Before(*day))) || ft == stock.TierBreakIn ||
		(f.Date.Before(v.Purchased) && inBIWindow(sh, v, f)))
	inWindow := at != nil && inBIWindow(sh, v, n)
	bookOverdue := at != nil && !earlier && n.Date.Before(v.Purchased) && !inWindow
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
	case n.Tier == stock.TierFull && breakIn && !earlier && !otherBI && inWindow:
		return "window: log it as Break-in"
	case n.Tier == stock.TierBreakIn && breakIn && !inWindow:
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
	return answerKit(sh, v, k, all, odo, today), k
}

// answerKit is answer on k, the kit buildKit makes of all at odo.
func answerKit(sh shape, v veh, k stock.Kit, all []svc, odo int, today time.Time) ans {
	a := ans{Next: next(k, odo, today), Due: k.Due(odo, today), Inter: halfwayDue(k, odo, today), Full: k.FullDue(odo, today),
		BI: k.BreakInDue(odo, today), Insp: inspDue(k, odo, today), W: k.Warranty(odo, today), Offered: offered(k, v, false)}
	a.Save = canSave(sh, v, all, svc{Date: today, Odo: odo, Tier: a.Next})
	return a
}

// kitMemo keeps the kit buildKit made of a history that only grows (a
// rider's, day by day): it is built again when a service is added, and
// only the reading changes in between, the one field buildKit takes from
// odo. Nothing reading a kit writes into it.
type kitMemo struct {
	n  int
	ok bool
	k  stock.Kit
}

func (m *kitMemo) kit(sh shape, v veh, all []svc, odo int) stock.Kit {
	if !m.ok || m.n != len(all) {
		m.k, m.n, m.ok = buildKit(sh, v, all, odo), len(all), true
	}
	k := m.k
	k.VehicleOdometer = odo
	return k
}

// The day's keys are built in a buffer with strconv and appendDate, not
// fmt: the same text, written millions of times a run.

func dueKey(d stock.Due) string { return string(appendDue(make([]byte, 0, 32), d)) }

// appendDue appends dueKey's text: the state, the reading, the day.
func appendDue(b []byte, d stock.Due) []byte {
	b = append(b, d.State...)
	if d.DueOdometer != nil {
		b = strconv.AppendInt(append(b, ' '), int64(*d.DueOdometer), 10)
	}
	if d.DueDate != nil {
		b = appendDate(append(b, ' '), *d.DueDate)
	}
	return b
}

func missKey(m stock.WarrantyMiss) string {
	b := append(make([]byte, 0, 64), m.Tier...)
	if m.DueOdometer != nil {
		b = strconv.AppendInt(append(b, ' '), int64(*m.DueOdometer), 10)
	}
	if m.DueDate != nil {
		b = appendDate(append(b, ' '), *m.DueDate)
	}
	if m.Done != nil {
		b = strconv.AppendInt(append(b, " done "...), int64(m.Done.Odometer), 10)
		b = appendDate(append(b, ' '), m.Done.PerformedOn)
	}
	if m.Kinds {
		b = append(b, " kinds"...)
	}
	return string(b)
}

// schedKey is what a page shows of the schedule (not the warranty).
func (a ans) schedKey() string {
	b := append(make([]byte, 0, 160), a.Next...)
	for _, d := range []stock.Due{a.Due, a.Inter, a.Full, a.BI, a.Insp} {
		b = appendDue(append(b, '|'), d)
	}
	return string(b)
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
// inside the grace 5% and 15 days (half the time's grace when that is
// shorter: a 3-month break-in has 9 days), past it 15% and 45 days; early
// 10% and 30 days before.
func lateBy(r rider, sh shape, kind stock.KitTier) (int, int) {
	base := 0
	stepD, _ := sh.step()
	inside := 15
	months := sh.Months
	if kind == stock.TierBreakIn {
		months = sh.biTime()
	}
	if months != nil && kind != tierInspection {
		// Its grace in the shortest months (from February).
		inside = min(inside, graceDays(addMonths(day("2025-02-01"), *months), *months)/2)
	}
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
		return base * 5 / 100, inside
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
	var km kitMemo
	for d := 0; d <= days; d++ {
		today := from.AddDate(0, 0, d)
		odo := fromOdo + int(r.Rate*float64(d))
		k := km.kit(sh, v, all, odo)
		a := answerKit(sh, v, k, all, odo, today)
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
	return cutBook(ownerRide(sh, v, lateOf(p)), sh, v, p)
}

// lateOf is how late profile p's previous owner rode (lateBy's Late).
func lateOf(p string) int {
	switch p {
	case "serviced early":
		return -1
	case "late inside the grace":
		return 1
	case "late past it":
		return 2
	}
	return 0
}

// ownerPace is the previous owner's days and km a day.
func ownerPace(v veh) (int, float64) {
	days := int(v.Purchased.Sub(*v.Reg).Hours() / 24)
	return days, float64(v.Podo) / float64(days)
}

// ownerRide is the previous owner's services, every one: they rode from the
// registration at 0 to the purchase reading, following the app, late by
// late (lateBy). It depends on no profile but by its lateness, so the book
// scan rides once for the profiles that cut it differently.
func ownerRide(sh shape, v veh, late int) []svc {
	days, rate := ownerPace(v)
	pv := prevOwner(v)
	// The previous owner's rider, at a fractional rate: the reading on day d
	// is rate*d, the purchase reading on the purchase day.
	var all []svc
	id := int64(0)
	var km kitMemo
	for d := 0; d < days; d++ {
		today := v.Reg.AddDate(0, 0, d)
		odo := int(rate * float64(d))
		a := answerKit(sh, pv, km.kit(sh, pv, all, odo), all, odo, today)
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
	return all
}

// cutBook is profile p's book, cut from the owner's ride (never changed:
// it is cut from a copy) and entered as the store takes it.
func cutBook(ride []svc, sh shape, v veh, p string) ([]svc, bool) {
	days, rate := ownerPace(v)
	all := append([]svc(nil), ride...)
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

// diffScenarios are the differential's shapes (each unticked and, when it
// can be, ticked), vehicles and riders, in its order.
func diffScenarios() ([]shape, []veh, []rider) {
	var all []shape
	for _, s := range shapes() {
		if s.BIMonths != nil {
			continue // the baseline has no Break-in by: the empty field only
		}
		all = append(all, s.withReq(false))
		if s.canReq() {
			all = append(all, s.withReq(true))
		}
	}
	return all, vehicles(), riders()
}

// readDigests reads a file runDiff wrote.
func readDigests(path string) []uint64 {
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		panic(err)
	}
	var n uint64
	r := bytes.NewReader(b)
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		panic(err)
	}
	dig := make([]uint64, n)
	if err := binary.Read(r, binary.LittleEndian, dig); err != nil {
		panic(err)
	}
	return dig
}

// runDiffList names the scenarios whose digests differ between the
// baseline's and the working tree's diff files (in -in), each with what
// explains it, the changes since the baseline that may change a kit
// without inspections:
//   - "by time": its break-in, with the kit's months as its time, was
//     waited for past that time and its grace while still below Break-in
//     at and its grace (now missed, and the Full next in its place);
//   - "short grace": a kit of under 10 months, whose time grace is now 10%
//     of it, under the 30 days it had;
//   - "bought past its day": a used vehicle bought on or after the
//     break-in's day below Break-in at (now no break-in);
//   - "warranty by time": a kit ticked Required whose break-in was missed
//     past its day too, also when its reading was missed first: the
//     warranty's miss now names the day and is dated by the limit missed
//     first, so it may come before the Full's (checked on the first full
//     run: those that differ for this alone match the baseline once the
//     misses are sorted and the break-in's day is dropped).
//
// One with none of them is "UNEXPLAINED", and the run exits 1.
func runDiffList() {
	base, now := readDigests(*inDir+"/diff-base.bin"), readDigests(*inDir+"/diff-now.bin")
	all, vs, rs := diffScenarios()
	if len(base) != len(now) || len(now) != len(all)*len(vs)*len(rs) {
		fmt.Fprintf(os.Stderr, "difflist: %d and %d digests, %d scenarios: run the diff again\n", len(base), len(now), len(all)*len(vs)*len(rs))
		os.Exit(2)
	}
	days := 365**years + 1
	counts := map[string]int{}
	var lines []string
	for i := range now {
		if base[i] == now[i] {
			continue
		}
		s, v, r := all[i/(len(vs)*len(rs))], vs[i/len(rs)%len(vs)], rs[i%len(rs)]
		var why []string
		if s.BI != nil {
			if d := biDay(s, v); d != nil && v.Podo < *s.BI && !v.Purchased.Before(*d) {
				why = append(why, "bought past its day")
			}
		}
		if s.Months != nil && *s.Months < 10 {
			why = append(why, "short grace")
		}
		if s.BI != nil && v.Podo < *s.BI {
			late, card := false, false
			sim(s, v, r, nil, v.Purchased, v.Podo, days, func(_ int, today time.Time, odo int, a ans, _ stock.Kit, done []svc) {
				// The warranty judges the break-in by its time too: a miss
				// past its day names it (DueDate), also when the reading
				// was missed first.
				for _, m := range a.W.Misses {
					card = card || m.Tier == stock.TierBreakIn && m.DueDate != nil
				}
				if late || len(kitServices(done)) > 0 || odo > *s.BI+grace(*s.BI) {
					return
				}
				late = !inBIWindow(s, v, svc{Date: today, Odo: odo})
			})
			if late {
				why = append(why, "by time")
			}
			if card && s.Req {
				why = append(why, "warranty by time")
			}
		}
		if len(why) == 0 {
			why = []string{"UNEXPLAINED"}
		}
		for _, w := range why {
			counts[w]++
		}
		req := ""
		if s.Req {
			req = " · required"
		}
		lines = append(lines, fmt.Sprintf("%s%s | %s | %s: %s", s.name(), req, v.Name, r.Name, strings.Join(why, ", ")))
	}
	for _, l := range lines {
		fmt.Println(l)
	}
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Fprintf(os.Stderr, "difflist: %d of %d scenarios differ", len(lines), len(now))
	for _, k := range keys {
		fmt.Fprintf(os.Stderr, "; %s %d", k, counts[k])
	}
	fmt.Fprintln(os.Stderr)
	if counts["UNEXPLAINED"] > 0 {
		os.Exit(1)
	}
}

// runDiff writes one digest per scenario without a book: every day's
// answer, hashed. scripts/kitscan.sh diff runs it on the baseline and on
// the working tree and compares the two files.
func runDiff() {
	all, vs, rs := diffScenarios()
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
	if os.Getenv("GOGC") == "" {
		// Collect garbage a quarter as often: the collector took a fifth
		// of a scan's time, and the heap stays small (an insp run on 16
		// cores peaks at about 350 MB).
		debug.SetGCPercent(400)
	}
	if *cpuProf != "" {
		f, err := os.Create(filepath.Clean(*cpuProf))
		if err != nil {
			panic(err)
		}
		if err := pprof.StartCPUProfile(f); err != nil {
			panic(err)
		}
		defer pprof.StopCPUProfile()
	}
	switch *mode {
	case "diff":
		runDiff()
	case "difflist":
		runDiffList() // after a diff: the scenarios that differ, and why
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
	case "rules":
		writeJSON(ruleText) // every rule the scans check, for the matrix page
	case "page":
		runPage() // docs/kit-matrix/data.json from the runs
	case "same":
		runSame(flag.Args())
	case "merge":
		runMerge(flag.Args()) // one run from its parts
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
