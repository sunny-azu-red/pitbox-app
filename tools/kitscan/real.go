package main

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"sort"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// runReal is the regression on dev's own kits: every day from each
// vehicle's purchase to today, with the services logged by then and the
// reading worked out between them, every kit's answer (one ticked kit per
// warranty, as the scan's kits are alone on their vehicles).
func runReal() {
	var d struct {
		Vehicles []struct {
			ID, Odo, Podo int
			Name          string
			Purchased     string
			Reg, Won      *string
			Wat           *int
		}
		Kits []struct {
			ID, Vehicle      int
			Name             string
			Dist, Months, Bi *int
			Halfway, Req     bool
			Insp             int
			Archived         bool
		}
		Services []struct {
			ID, Vehicle int
			Kit         *int
			Tier, Date  string
			Odo         int
		}
	}
	b, _ := os.ReadFile(*export)
	if err := json.Unmarshal(b, &d); err != nil {
		panic(err)
	}
	today := stock.DateOnly(time.Now()) // the kits as they are today
	type row struct {
		Vehicle, Kit, Today, Words string
		Digest                     uint64
		Days                       int
	}
	var out []row
	for _, k := range d.Kits {
		if k.Archived {
			continue
		}
		for _, v := range d.Vehicles {
			if v.ID != k.Vehicle {
				continue
			}
			vv := veh{Name: v.Name, Purchased: day(v.Purchased), Podo: v.Podo, WAt: v.Wat}
			if v.Reg != nil {
				vv.Reg = dp(*v.Reg)
			}
			if v.Won != nil {
				vv.WOn = dp(*v.Won)
			}
			sh := shape{Dist: k.Dist, Months: k.Months, Inter: k.Halfway, Insp: k.Insp, BI: k.Bi, Req: k.Req}
			var all []svc
			for _, s := range d.Services {
				if s.Vehicle != v.ID {
					continue
				}
				t := stock.KitTier("")
				if s.Kit != nil && *s.Kit == k.ID {
					t = stock.KitTier(s.Tier)
					if s.Tier == "intermediate" || s.Tier == "halfway" { // before or after 00003
						t = tierHalfway
					}
				}
				all = append(all, svc{ID: int64(s.ID), Date: day(s.Date), Odo: s.Odo, Tier: t})
			}
			all = sorted(all)
			// readings: purchase, each service, today
			type pt struct {
				t   time.Time
				odo int
			}
			pts := []pt{{vv.Purchased, v.Podo}}
			for _, s := range all {
				if !s.Date.Before(vv.Purchased) {
					pts = append(pts, pt{s.Date, s.Odo})
				}
			}
			pts = append(pts, pt{today, v.Odo})
			sort.SliceStable(pts, func(i, j int) bool { return pts[i].t.Before(pts[j].t) })
			h := fnv.New64a()
			n := 0
			var last, words string
			for t := vv.Purchased; !t.After(today); t = t.AddDate(0, 0, 1) {
				odo := pts[0].odo
				for i := 1; i < len(pts); i++ {
					if !t.After(pts[i].t) {
						a, c := pts[i-1], pts[i]
						span := c.t.Sub(a.t).Hours()
						odo = a.odo
						if span > 0 {
							odo = a.odo + int(float64(c.odo-a.odo)*t.Sub(a.t).Hours()/span)
						}
						break
					}
				}
				var upto []svc
				for _, s := range all {
					if !s.Date.After(t) {
						upto = append(upto, s)
					}
				}
				a, _ := answer(sh, vv, upto, odo, t)
				last, words = a.key(), dueWords(a)
				h.Write([]byte(last))
				n++
			}
			out = append(out, row{Vehicle: v.Name, Kit: k.Name, Today: last, Words: words, Digest: h.Sum64(), Days: n})
		}
	}
	writeJSON(out)
	fmt.Fprintf(os.Stderr, "%d kits\n", len(out))
}
