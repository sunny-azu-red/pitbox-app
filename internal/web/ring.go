package web

import (
	"cmp"
	"math"
	"strconv"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// ring is a progress circle (the "ring" partial): how much of a kit's
// interval is used. Green fills it to 100%, amber once it is due soon;
// overdue, red covers the green from the top, all of it at 200%. A dashed
// circle is a kit without an interval, or one archived.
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

// maxRingText is the highest percentage written in full.
const maxRingText = 999

// Long is a text that needs a smaller size to fit.
func (r ring) Long() bool { return r.Used > maxRingText }

// Text is the percentage in it.
func (r ring) Text() string {
	switch {
	case r.None():
		return "–"
	case r.Long():
		return ">" + strconv.Itoa(maxRingText) + "%"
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
	// ringFull is the share at which all of it is red: twice the interval.
	// The drawing's shape, not a setting.
	ringFull = 200
)

// ringArc is one arc of the circle, in percent of its length.
type ringArc struct {
	Dash   string // stroke-dasharray, none for all of it: a dash's ends would show a slit
	Offset string // stroke-dashoffset
	Turn   string // where it starts, in degrees (-90 is the top)
	Round  bool   // with round ends
}

func roundArc(share float64) *ringArc {
	return &ringArc{Dash: num2(max(.01, share-2*ringCap)) + " 200", Offset: num2(-ringCap), Turn: "-90", Round: true}
}

func num2(f float64) string { return strconv.FormatFloat(math.Round(f*100)/100, 'f', -1, 64) }

// Fill is the green or amber arc, nil for none.
func (r ring) Fill() *ringArc {
	over := float64(r.Used - 100)
	switch {
	case r.Used <= 0 || r.Used >= ringFull:
		return nil
	case r.Used < 100:
		return roundArc(float64(r.Used))
	case r.Used == 100:
		return &ringArc{Turn: "-90"}
	}
	// What the red leaves, running a little under its round ends.
	share := 100 - over + 4*ringCap
	if share >= 100 {
		return &ringArc{Turn: "-90"}
	}
	return &ringArc{Dash: num2(share) + " 200", Turn: num2(-90 + (over-2*ringCap)*3.6)}
}

// Over is the red arc, nil until it is overdue.
func (r ring) Over() *ringArc {
	switch {
	case !r.Overdue():
		return nil
	case r.Used >= ringFull:
		return &ringArc{Turn: "-90"}
	}
	return roundArc(float64(r.Used - 100))
}
