package main

import (
	"fmt"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// ---------- simulated riders, three years ----------

type simSvc struct {
	Tier     string  `json:"tier"`
	Date     string  `json:"date"`
	Month    float64 `json:"month"`
	Odo      int     `json:"odo"`
	Trigger  string  `json:"trigger"`
	DueKm    *int    `json:"dueKm"`
	DueDate  string  `json:"dueDate"`
	Warranty string  `json:"warranty"`
	FullKm   *int    `json:"fullKm"`
	FullDays *int    `json:"fullDays"`
	Refused  string  `json:"refused,omitempty"`
	Book     bool    `json:"book,omitempty"`
}

type flip struct {
	Month float64 `json:"month"`
	Date  string  `json:"date"`
	Odo   int     `json:"odo"`
	From  string  `json:"from"`
	To    string  `json:"to"`
	Why   string  `json:"why"`
}

type lane struct {
	Vehicle  string   `json:"vehicle"`
	Kind     string   `json:"kind"` // new, used, book
	Warranty string   `json:"warranty"`
	Inter    bool     `json:"inter"`
	BreakIn  bool     `json:"breakIn"`
	Rider    string   `json:"rider"`
	Rate     int      `json:"rate"` // km a month
	StartOdo int      `json:"startOdo"`
	First    dueJSON  `json:"first"`
	Services []simSvc `json:"services"`
	Book     []simSvc `json:"book,omitempty"`
	Flips    []flip   `json:"flips"`
	Lost     string   `json:"lost,omitempty"`
	LostOdo  int      `json:"lostOdo,omitempty"`
	WEnd     string   `json:"wend,omitempty"`
	MaxKm    int      `json:"maxKm"`
	MaxDays  int      `json:"maxDays"`
	Late     string   `json:"late,omitempty"`
}

type dueJSON struct {
	State   string `json:"state"`
	Label   string `json:"label"`
	Km      *int   `json:"km"`
	Date    string `json:"date,omitempty"`
	Summary string `json:"summary,omitempty"`
}

func dueJ(d stock.Due) dueJSON {
	j := dueJSON{State: string(d.State), Label: d.State.Label(), Km: d.DueOdometer, Summary: d.Summary()}
	if d.DueDate != nil {
		j.Date = ds(*d.DueDate)
	}
	return j
}

func tierLabel(t stock.KitTier) string {
	if t == "" {
		return "Stamp"
	}
	return t.Label()
}

func monthOf(t, from time.Time) float64 {
	return float64(int(t.Sub(from).Hours()/24/30.4375*10)) / 10
}

func runSims() {
	start := day("2025-01-01")
	sample := func(inter, bi bool) shape {
		s := shape{Dist: ip(10000), Months: ip(12), Inter: inter, Req: true}
		if bi {
			s.BI = ip(1000)
		}
		return s
	}
	ws := []struct {
		name string
		on   *time.Time
	}{{"None", nil}, {"Throughout", dp("2030-12-31")}, {"Ends month 18", dp("2026-06-30")}}
	type rd struct {
		name  string
		month float64
		late  int
	}
	rds := []rd{{"Heavy", 1500, 0}, {"Medium", 700, 0}, {"Light", 300, 0}, {"Late", 700, 1}, {"Later", 700, 2}}
	var lanes []lane
	for _, kind := range []string{"new", "used", "book"} {
		for _, w := range ws {
			for _, inter := range []bool{true, false} {
				for _, bi := range []bool{true, false} {
					if kind == "used" && bi || kind == "book" && !bi {
						continue
					}
					sh := sample(inter, bi)
					v := veh{Purchased: start, WOn: w.on, Warranty: w.name}
					vname := "New, bought 1 Jan 2025"
					var b []svc
					if kind != "new" {
						v.Reg, v.Podo = dp("2021-11-11"), 7900
						vname = "Used at 7 900 km, registered 11 Nov 2021"
					}
					if kind == "book" {
						var ok bool
						b, ok = book(sh, v, "kept from new")
						if !ok {
							panic("no book")
						}
						vname = "Used at 7 900 km, with the previous owner's book"
					}
					for _, r := range rds {
						lanes = append(lanes, simLane(sh, v, kind, vname, w.name, rider{Name: r.name, Rate: r.month / 30.4375, Late: r.late}, int(r.month), b))
					}
				}
			}
		}
	}
	writeJSON(lanes)
}

func simLane(sh shape, v veh, kind, vname, wname string, r rider, monthly int, b []svc) lane {
	l := lane{Vehicle: vname, Kind: kind, Warranty: wname, Inter: sh.Inter, BreakIn: sh.BI != nil, Rider: r.Name, Rate: monthly, StartOdo: v.Podo}
	if v.WOn != nil {
		l.WEnd = ds(*v.WOn)
	}
	switch r.Late {
	case 1:
		l.Late = "logs 5% or 15 days late"
	case 2:
		l.Late = "logs 15% or 45 days late"
	}
	for _, x := range b {
		l.Book = append(l.Book, simSvc{Tier: tierLabel(x.Tier), Date: ds(x.Date), Odo: x.Odo, Month: monthOf(x.Date, v.Purchased), Book: true})
	}
	var prev *ans
	prevN := len(b)
	var fullRef *[2]any
	mo, last, _ := milestone(sh, regOf(v), v.Purchased, v.Podo)
	fullRef = &[2]any{mo, last}
	for _, x := range kitServices(b) {
		if x.Tier == stock.TierFull {
			fullRef = &[2]any{x.Odo, x.Date}
		}
	}
	var pending *ans
	var pendingTrigger string
	all := sim(sh, v, r, b, v.Purchased, v.Podo, 365*3, func(d int, today time.Time, odo int, a ans, k stock.Kit, all []svc) {
		if d == 0 {
			l.First = dueJ(a.Due)
		}
		if a.W.State == stock.WarrantyLost && l.Lost == "" {
			l.Lost, l.LostOdo = ds(today), odo
		}
		if prev != nil && prevN == len(all) && prev.Next != a.Next {
			why := "the Full came close"
			switch {
			case prev.W.State != a.W.State:
				why = "the warranty " + map[stock.WarrantyState]string{stock.WarrantyEnded: "ended", stock.WarrantyLost: "was lost", stock.WarrantyActive: "runs", stock.WarrantySoon: "ends soon", stock.WarrantyNone: "is none"}[a.W.State]
			case prev.Next == stock.TierBreakIn:
				why = "the break-in was missed"
			}
			l.Flips = append(l.Flips, flip{Month: monthOf(today, v.Purchased), Date: ds(today), Odo: odo, From: prev.Next.Label(), To: a.Next.Label(), Why: why})
		}
		if len(all) > prevN && pending != nil {
			x := all[len(all)-1]
			s := simSvc{Tier: tierLabel(x.Tier), Date: ds(x.Date), Month: monthOf(x.Date, v.Purchased), Odo: x.Odo, Trigger: pendingTrigger,
				DueKm: pending.Due.DueOdometer, Warranty: pending.W.State.Label()}
			if s.Warranty == "" {
				s.Warranty = "No warranty"
			}
			if pending.Due.DueDate != nil {
				s.DueDate = ds(*pending.Due.DueDate)
			}
			if pending.Next == stock.TierBreakIn && x.Tier == stock.TierFull {
				s.Refused = "the break-in was due by 1 000 km: logged as Full"
			}
			if x.Tier == stock.TierFull && fullRef != nil {
				km, dd := x.Odo-fullRef[0].(int), int(x.Date.Sub(fullRef[1].(time.Time)).Hours()/24)
				s.FullKm, s.FullDays = &km, &dd
				if pending.W.Runs() {
					l.MaxKm, l.MaxDays = max(l.MaxKm, km), max(l.MaxDays, dd)
				}
				fullRef = &[2]any{x.Odo, x.Date}
			}
			if x.Tier == stock.TierBreakIn {
				st := stock.Start{Registered: regOf(v), Purchased: v.Purchased, Odo: v.Podo, Unit: stock.UnitKm}
				if stock.BreakInIsFull(*ref(x), st, sh.Months) {
					fullRef = &[2]any{0, x.Date}
				}
			}
			l.Services = append(l.Services, s)
		}
		// What it would log today (the trigger decides in sim).
		aa := a
		pending = &aa
		pendingTrigger = "km"
		if a.Due.DueDate != nil && (a.Due.DueOdometer == nil || !today.Before(*a.Due.DueDate)) {
			pendingTrigger = "date"
		}
		if a.Due.DueOdometer != nil && odo >= *a.Due.DueOdometer {
			pendingTrigger = "km"
		}
		prev, prevN = &aa, len(all)
	})
	_ = all
	return l
}

// ---------- samples for the web side: the copies against the store ----------

type sampleSvc struct {
	Date string `json:"date"`
	Odo  int    `json:"odo"`
	Tier string `json:"tier"` // "" for a stamp
}

type sample struct {
	Shape   string      `json:"shape"`
	Dist    *int        `json:"dist"`
	Months  *int        `json:"months"`
	Inter   bool        `json:"inter"`
	BI      *int        `json:"breakIn"`
	Reg     string      `json:"reg"`
	Bought  string      `json:"purchasedOn"`
	Podo    int         `json:"purchaseOdo"`
	Odo     int         `json:"odo"`
	Svcs    []sampleSvc `json:"services"`
	Try     []sampleSvc `json:"tries"`
	Want    []string    `json:"want"`
	OwnOf   []string    `json:"offeredOwn"`
	BookOf  []string    `json:"offeredBook"`
	Next    string      `json:"next"`
	BookDay string      `json:"bookDay"`
}

func runSamples() {
	var out []sample
	vs := []veh{}
	for _, v := range bookVehicles() {
		if v.Warranty == "no warranty" {
			vs = append(vs, v)
		}
	}
	// A vehicle bought new, and one bought used below Break-in at.
	vs = append(vs, veh{Name: "new", Purchased: day("2025-01-01")})
	for _, sh := range shapes() {
		for _, v := range vs {
			for _, p := range []string{"none", "kept from new", "late past it", "the second half only", "halfway services only", "break-in at the window's edge"} {
				b, ok := book(sh, v, p)
				if !ok {
					continue
				}
				// The rider's first year after the purchase, on time.
				all := sim(sh, v, rider{Rate: 20}, b, v.Purchased, v.Podo, 200, nil)
				last := v.Podo
				for _, x := range all {
					last = max(last, x.Odo)
				}
				k := buildKit(sh, v, all, last)
				s := sample{Shape: sh.name(), Dist: sh.Dist, Months: sh.Months, Inter: sh.Inter, BI: sh.BI, Bought: ds(v.Purchased), Podo: v.Podo, Odo: last + 10}
				if v.Reg != nil {
					s.Reg = ds(*v.Reg)
				}
				for _, x := range all {
					s.Svcs = append(s.Svcs, sampleSvc{Date: ds(x.Date), Odo: x.Odo, Tier: string(x.Tier)})
				}
				for _, t := range offered(k, v, false) {
					s.OwnOf = append(s.OwnOf, string(t))
				}
				bookDay := v.Purchased.AddDate(0, 0, -1)
				if v.bookDays() {
					s.BookDay = ds(bookDay)
					for _, t := range offered(k, v, true) {
						s.BookOf = append(s.BookOf, string(t))
					}
				}
				today := v.Purchased.AddDate(0, 0, 200)
				s.Next = string(next(k, last, today))
				// Tries: each kind, at readings around the window and the
				// purchase, on dates in the book, the purchase day and after.
				var dates []time.Time
				if v.Reg != nil && v.bookDays() {
					first := *v.Reg
					if len(b) > 0 {
						first = sorted(b)[0].Date
					}
					dates = append(dates, v.Reg.AddDate(0, 0, int(first.Sub(*v.Reg).Hours()/48)), bookDay)
				}
				dates = append(dates, v.Purchased, today)
				readings := []int{v.Podo, v.Podo + 1, last, last + 5}
				if sh.BI != nil {
					at := *sh.BI
					readings = append(readings, at-1, at, at+grace(at), at+grace(at)+1)
				}
				for _, on := range dates {
					for _, odo := range readings {
						for _, t := range []stock.KitTier{stock.TierFull, tierHalfway, stock.TierBreakIn, ""} {
							if odo < 0 {
								continue
							}
							n := svc{Date: on, Odo: odo, Tier: t}
							s.Try = append(s.Try, sampleSvc{Date: ds(on), Odo: odo, Tier: string(t)})
							s.Want = append(s.Want, canSave(sh, v, all, n))
						}
					}
				}
				out = append(out, s)
			}
		}
	}
	fmt.Printf("%d samples\n", len(out))
	writeJSON(out)
}
