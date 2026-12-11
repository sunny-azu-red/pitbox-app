package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// ---------- the matrix page's data (docs/kit-matrix/data.json) ----------

// pageRun is one run of scripts/kitscan.sh as the page shows it.
type pageRun struct {
	ID        string                    `json:"id"`
	Title     string                    `json:"title"`
	What      string                    `json:"what"`
	Command   string                    `json:"command"`
	Scenarios int                       `json:"scenarios"`
	Days      int64                     `json:"days"`
	Time      string                    `json:"time"`
	Result    string                    `json:"result"`
	Broken    map[string]int            `json:"broken,omitempty"`  // scenarios broken, by rule
	Checked   map[string]int            `json:"checked,omitempty"` // scenarios checked, by rule
	Events    map[string]int            `json:"events,omitempty"`
	Examples  []example                 `json:"examples,omitempty"`
	Profiles  map[string]map[string]int `json:"profiles,omitempty"`
	Entered   map[string]int            `json:"entered,omitempty"`
	Missing   bool                      `json:"missing,omitempty"`
}

type pageRule struct {
	ID      string            `json:"id"`
	Text    string            `json:"text"`
	Checked int               `json:"checked"`
	Broken  int               `json:"broken"`
	ByRun   map[string][2]int `json:"byRun"` // run → checked, broken
}

// pageCell is a grid cell: a kit shape (with Required or not) and a group
// of vehicles (or a service book's profile).
type pageCell struct {
	Run     string         `json:"run"`
	Shape   string         `json:"shape"`
	Group   string         `json:"group"`
	N       int            `json:"n"`
	Lost    [3]int         `json:"lost"`
	LostOf  [3]int         `json:"lostOf"`
	MaxKm   int            `json:"maxKm"`
	MaxDays int            `json:"maxDays"`
	Broken  map[string]int `json:"broken,omitempty"`
}

type pageQ1 struct {
	ID        string         `json:"id"`
	Title     string         `json:"title"`
	Scenarios int            `json:"scenarios"`
	Broken    map[string]int `json:"broken"`
	X10       int            `json:"x10"`
}

type pageData struct {
	Commit     string     `json:"commit"`
	Generated  string     `json:"generated"`
	Rules      []pageRule `json:"rules"`
	Runs       []pageRun  `json:"runs"`
	Grid       []pageCell `json:"grid"`
	Situations struct {
		Shapes       []string            `json:"shapes"`
		InspShapes   []string            `json:"inspShapes"`
		Vehicles     map[string][]string `json:"vehicles"` // group → names
		Riders       []string            `json:"riders"`
		InspRiders   []string            `json:"inspRiders"`
		Profiles     []string            `json:"profiles"`
		BookVehicles []string            `json:"bookVehicles"`
		BookRiders   []string            `json:"bookRiders"`
	} `json:"situations"`
	ICases  json.RawMessage `json:"icases"`
	Sims    json.RawMessage `json:"sims"`
	Samples struct {
		Samples int            `json:"samples"`
		Tries   int            `json:"tries"`
		Refused map[string]int `json:"refused"` // the store's reason → tries
	} `json:"samples"`
	Real    json.RawMessage `json:"real"`
	Subsets string          `json:"subsets,omitempty"` // -note: the subsets run instead of a whole run
	Q1      []pageQ1        `json:"q1"`
}

// runDefs are the runs in the order MATRIX.md has them, each with its
// output name in -in and what it varies.
var runDefs = []struct{ id, title, what, cmd string }{
	{"rules", "Rules", "Every rule the scans check, with its text.", "scripts/kitscan.sh run rules -mode rules"},
	{"icases", "Inspection cases", "I1–I15: one kit, vehicle and rider each, day by day, with the services a rider on time logs.", "scripts/kitscan.sh run icases -mode icases"},
	{"sims", "Simulations", "The sample kit (10 000 km / 12 months, Halfway, break-in at 1 000 km) on new and used vehicles, with and without a warranty, for light, normal and heavy riders on time, late and past the grace.", "scripts/kitscan.sh run sims -mode sims"},
	{"samples", "Samples", "Every kit shape on the used vehicles without a warranty and one bought new, with six service books: what Log service offers and which services the store's checks refuse, at readings around the break-in window and the purchase.", "scripts/kitscan.sh run samples -mode samples"},
	{"real", "Your kits (dev)", "Every kit in dev (read-only export) on its own vehicle and services, as it stands today.", "scripts/kitscan.sh export && scripts/kitscan.sh run real -mode real"},
	{"diff", "Differential", "Every kit shape without inspections × vehicles × riders, four years, every day's answer hashed on the code before inspections (b66292d) and on this code: IDENTICAL means kits without inspections schedule exactly as before.", "scripts/kitscan.sh diff"},
	{"scan", "Full scan", "Every kit shape the form accepts without inspections (Halfway or not, break-in or not, Required or not) × every vehicle × every rider, four years; then the used vehicles with each service-book profile.", "scripts/kitscan.sh run scan -mode scan"},
	{"insp", "Inspection scan", "Every kit shape with 1–3 inspections the form accepts × every vehicle × every rider (also early, and never inspecting), four years, no service book.", "scripts/kitscan.sh run insp -mode insp -no-books"},
	{"books1", "Books, 1 inspection", "Kits with 1 inspection on the used vehicles with each service-book profile, riders at 10 and 60 km a day, three years.", `SCAN_SHAPE=" · 1 insp" scripts/kitscan.sh run books1 -mode insp -books-only`},
	{"books2", "Books, 2 inspections", "The same, kits with 2 inspections.", `SCAN_SHAPE=" · 2 insp" scripts/kitscan.sh run books2 -mode insp -books-only`},
	{"books3", "Books, 3 inspections", "The same, kits with 3 inspections.", `SCAN_SHAPE=" · 3 insp" scripts/kitscan.sh run books3 -mode insp -books-only`},
}

var elapsedRe = regexp.MustCompile(`, ([0-9hms.]+) elapsed`)

// runTime is how long a run took: from times.txt ("<run> <duration>" a
// line, written around each run: a run in parts writes a progress line per
// part), else from its progress lines.
func runTime(dir, id string, progress ...string) string {
	b, _ := os.ReadFile(filepath.Clean(filepath.Join(dir, "times.txt")))
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) == 2 && f[0] == id {
			return f[1]
		}
	}
	var total time.Duration
	for _, p := range progress {
		b, err := os.ReadFile(filepath.Clean(filepath.Join(dir, p+".progress")))
		if err != nil {
			continue
		}
		if m := elapsedRe.FindStringSubmatch(string(b)); m != nil {
			if d, err := time.ParseDuration(m[1]); err == nil {
				total += d
			}
		}
	}
	if total > 0 {
		return total.Round(time.Minute).String()
	}
	return ""
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// brokenBeyond lists the rules a run broke beyond the stated one (FI3's
// I4, kept on 2026-12-09).
func brokenBeyond(m map[string]int) []string {
	var out []string
	for k := range m {
		if k != "I4" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func runPage() {
	dir := *inDir
	var d pageData
	if c, err := exec.Command("git", "rev-parse", "--short", "HEAD").Output(); err == nil {
		d.Commit = strings.TrimSpace(string(c))
	}
	d.Generated = time.Now().Format("2006-01-02")
	d.Subsets = *note

	var ruleText [][2]string
	if err := readJSON(filepath.Join(dir, "rules.json"), &ruleText); err != nil {
		panic(err)
	}
	rules := map[string]*pageRule{}
	for _, t := range ruleText {
		r := &pageRule{ID: t[0], Text: t[1], ByRun: map[string][2]int{}}
		rules[t[0]] = r
		d.Rules = append(d.Rules, *r)
	}

	for _, def := range runDefs {
		r := pageRun{ID: def.id, Title: def.title, What: def.what, Command: def.cmd}
		switch def.id {
		case "rules":
			r.Scenarios, r.Result = len(ruleText), fmt.Sprintf("%d rules", len(ruleText))
			r.Time = runTime(dir, def.id)
		case "icases":
			var cs []json.RawMessage
			if err := readJSON(filepath.Join(dir, "icases.json"), &cs); err != nil {
				panic(err)
			}
			d.ICases, _ = json.Marshal(cs)
			r.Scenarios, r.Result, r.Time = len(cs), fmt.Sprintf("%d cases", len(cs)), runTime(dir, def.id)
		case "sims":
			var ls []json.RawMessage
			if err := readJSON(filepath.Join(dir, "sims.json"), &ls); err != nil {
				panic(err)
			}
			d.Sims, _ = json.Marshal(ls)
			r.Scenarios, r.Result, r.Time = len(ls), fmt.Sprintf("%d riders' timelines", len(ls)), runTime(dir, def.id)
		case "samples":
			var ss []sample
			if err := readJSON(filepath.Join(dir, "samples.json"), &ss); err != nil {
				panic(err)
			}
			d.Samples.Samples, d.Samples.Refused = len(ss), map[string]int{}
			for _, s := range ss {
				d.Samples.Tries += len(s.Try)
				for _, w := range s.Want {
					if w != "" {
						d.Samples.Refused[w]++
					}
				}
			}
			r.Scenarios, r.Time = len(ss), runTime(dir, def.id)
			r.Result = fmt.Sprintf("%d samples, %d tries", len(ss), d.Samples.Tries)
		case "real":
			var rs []json.RawMessage
			if err := readJSON(filepath.Join(dir, "real.json"), &rs); err != nil {
				panic(err)
			}
			d.Real, _ = json.Marshal(rs)
			r.Scenarios, r.Result, r.Time = len(rs), fmt.Sprintf("%d kits", len(rs)), runTime(dir, def.id)
		case "diff":
			res, err := os.ReadFile(filepath.Clean(filepath.Join(dir, "diff.result")))
			if err != nil {
				r.Missing = true
				break
			}
			r.Result = strings.TrimSpace(string(res))
			log, _ := os.ReadFile(filepath.Clean(filepath.Join(dir, "diff-now.log")))
			var n, days int
			if i := strings.Index(string(log), "diff: "); i >= 0 {
				_, _ = fmt.Sscanf(string(log[i:]), "diff: %d scenarios", &n)
			}
			if i := strings.Index(string(log), "riders), "); i >= 0 {
				_, _ = fmt.Sscanf(string(log[i:]), "riders), %d days each", &days)
			}
			r.Scenarios, r.Days = n, int64(n)*int64(days)
			r.Time = runTime(dir, def.id, "diff-base.bin", "diff-now.bin")
		default:
			var R results
			if err := readJSON(filepath.Join(dir, def.id+".json"), &R); err != nil {
				r.Missing = true
				break
			}
			r.Scenarios, r.Days, r.Broken, r.Checked, r.Events = R.Scenarios, R.Days, R.RuleScen, R.Checked, R.Events
			r.Examples, r.Profiles, r.Entered = R.Examples, R.Profiles, R.Entered
			r.Time = runTime(dir, def.id, def.id+".json")
			if b := brokenBeyond(R.RuleScen); len(b) > 0 {
				r.Result = "broken: " + strings.Join(b, ", ")
			} else if R.RuleScen["I4"] > 0 {
				r.Result = fmt.Sprintf("only FI3's I4 (%d scenarios)", R.RuleScen["I4"])
			} else {
				r.Result = "nothing broken"
			}
			for id, n := range R.Checked {
				if p := rules[id]; p != nil {
					p.Checked += n
					p.ByRun[def.id] = [2]int{n, R.RuleScen[id]}
				}
			}
			for id, n := range R.RuleScen {
				p := rules[id]
				if p == nil {
					p = &pageRule{ID: id, Text: "(no text)", ByRun: map[string][2]int{}}
					rules[id] = p
					d.Rules = append(d.Rules, *p)
				}
				p.Broken += n
				p.ByRun[def.id] = [2]int{R.Checked[id], n}
			}
			if def.id == "scan" || def.id == "insp" {
				for k, c := range R.Grid {
					sh, g, _ := strings.Cut(k, "|")
					d.Grid = append(d.Grid, pageCell{Run: def.id, Shape: sh, Group: g, N: c.N, Lost: c.Lost, LostOf: c.LostOf, MaxKm: c.MaxKm, MaxDays: c.MaxDays, Broken: c.Broken})
				}
			}
		}
		d.Runs = append(d.Runs, r)
	}
	for i := range d.Rules {
		d.Rules[i] = *rules[d.Rules[i].ID]
	}
	sort.Slice(d.Grid, func(i, j int) bool {
		a, b := d.Grid[i], d.Grid[j]
		if a.Run != b.Run {
			return a.Run > b.Run // scan before insp
		}
		if a.Shape != b.Shape {
			return a.Shape < b.Shape
		}
		return a.Group < b.Group
	})

	// The situations, from the scans' own lists.
	s := &d.Situations
	for _, x := range shapes() {
		s.Shapes = append(s.Shapes, x.name())
	}
	ins, _ := inspShapes()
	for _, x := range ins {
		s.InspShapes = append(s.InspShapes, x.name())
	}
	s.Vehicles = map[string][]string{}
	for _, v := range vehicles() {
		s.Vehicles[v.Group] = append(s.Vehicles[v.Group], v.Name)
	}
	for _, r := range riders() {
		s.Riders = append(s.Riders, r.Name)
	}
	for _, r := range inspRiders() {
		s.InspRiders = append(s.InspRiders, r.Name)
	}
	s.Profiles = profiles
	for _, v := range bookVehicles() {
		s.BookVehicles = append(s.BookVehicles, v.Name)
	}
	for _, r := range bookRiders() {
		s.BookRiders = append(s.BookRiders, r.Name)
	}

	// Q1 of 2026-12-09: the subset runs kept beside the page.
	for _, q := range []struct{ id, title string }{
		{"sub-opt1", "Option 1: the Full takes over within half a step by either measure"},
		{"sub-opt2", "Option 2, literal: it takes over only in the measure the inspection comes first by"},
		{"sub-opt2p", "Option 2 with the pace (built)"},
	} {
		var R results
		if err := readJSON(filepath.Join(*q1Dir, q.id+".json"), &R); err != nil {
			panic(err)
		}
		x10 := 0
		for k, n := range R.Events {
			if strings.HasPrefix(k, "X10") {
				x10 += n
			}
		}
		d.Q1 = append(d.Q1, pageQ1{ID: q.id, Title: q.title, Scenarios: R.Scenarios, Broken: R.RuleScen, X10: x10})
	}

	b, err := json.Marshal(d)
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil { //nolint:gosec // the page's data, committed and published
		panic(err)
	}
	fmt.Fprintf(os.Stderr, "page: %d rules, %d runs, %d grid cells, %d bytes\n", len(d.Rules), len(d.Runs), len(d.Grid), len(b))
}
