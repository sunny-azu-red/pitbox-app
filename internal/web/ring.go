package web

import (
	"cmp"
	"math"
	"strconv"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// ring is a progress circle (the "ring" partial): how much of a kit's
// interval is used. Green fills it to 100%, amber once it is due soon.
// Overdue there is nothing left to measure: it is all red with an
// exclamation mark in it, the same however far overdue, and the words
// beside it say by how much. A dashed circle is a kit without an interval,
// or one archived.
type ring struct {
	Used  int // stock.Limit.Used, -1 without one
	State stock.DueState
	Of    string // what the percentage is of, "interval" when empty
	Big   bool   // the kit page's
	Icon  string // shown in it instead of a percentage
}

// dueRing is the circle of a kit's next service: the share used
// of the limit its sentence is about, in the colour of its state.
func dueRing(d stock.Due) ring { return ring{Used: d.Used(), State: d.State} }

// limitRing is the circle of one of its limits.
func limitRing(l *stock.Limit) ring {
	r := ring{Used: l.Used, State: l.State, Of: "time"}
	if l.ByDistance {
		r.Of = "distance"
	}
	return r
}

// bigRing is dueRing, the kit page's size.
func bigRing(d stock.Due) ring {
	r := dueRing(d)
	r.Big = true
	return r
}

// kitRing is a kit's circle in a list. A kit no longer reminded of, itself
// or its vehicle archived, has an icon in it instead.
func kitRing(v kitView) ring {
	switch {
	case v.Kit.Archived(), v.VehicleArchived:
		return ring{Used: -1, Icon: "archive"}
	case !v.Reminds():
		return ring{Used: -1}
	}
	return dueRing(v.Due)
}

// None is a circle without a percentage.
func (r ring) None() bool { return r.Used < 0 }

// Overdue is past 100%.
func (r ring) Overdue() bool { return r.Used > 100 }

// Text is the percentage in it, which one overdue doesn't show.
func (r ring) Text() string {
	if r.None() {
		return "–"
	}
	return strconv.Itoa(r.Used) + "%"
}

// Label is what a screen reader says of it.
func (r ring) Label() string {
	switch {
	case r.Icon != "":
		return "Archived"
	case r.None():
		return "No interval"
	case r.Overdue():
		return "Overdue"
	}
	return strconv.Itoa(r.Used) + "% of the " + cmp.Or(r.Of, "interval") + " used"
}

// The circle's drawing, in a 100 by 100 box: its line's width and radius,
// and how much of its length, in percent, a round end adds at each end. An
// arc is drawn that much shorter, so its ends are where they should be. The
// width is also .ring's stroke-width (app.css), the radius the partial's r.
const (
	ringWidth  = 11.0
	ringRadius = 50 - ringWidth/2
	ringCap    = ringWidth / 2 / (2 * math.Pi * ringRadius) * 100
)

// ringArc is the arc from the top, in percent of the circle's length.
type ringArc struct {
	Dash   string // stroke-dasharray, none for all of it: a dash's ends would show a slit
	Offset string // stroke-dashoffset
}

// nextRing is the vehicle page's dial (the "dial" partial): dueRing of the
// vehicle's next service, without a percentage when none is planned.
func nextRing(next *kitView) ring {
	if next == nil {
		return ring{Used: -1}
	}
	return dueRing(next.Due)
}

// DialFill is the dial's arc, "" for none. The dial is three quarters of a
// circle, open at the bottom: 75 of its 100 is all of it. Its ends are
// round like its track's, so they need no allowance (Fill's ringCap).
func (r ring) DialFill() string {
	if r.Used <= 0 || r.Overdue() {
		return ""
	}
	return num2(.75*float64(r.Used)) + " 200"
}

func num2(f float64) string { return strconv.FormatFloat(math.Round(f*100)/100, 'f', -1, 64) }

// Fill is the green or amber arc, nil for none.
func (r ring) Fill() *ringArc {
	switch {
	case r.Used <= 0 || r.Overdue():
		return nil
	case r.Used == 100:
		return &ringArc{}
	}
	return &ringArc{Dash: num2(max(.01, float64(r.Used)-2*ringCap)) + " 200", Offset: num2(-ringCap)}
}
