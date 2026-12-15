package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// runMerge sums runs over parts of one grid (insp split by SCAN_INSP, say)
// into one result, as if it had been one run: `kitscan -mode merge -out
// .kitscan/insp.json .kitscan/insp1.json .kitscan/insp2.json …`. The parts
// must not overlap, or their scenarios count twice.
func runMerge(paths []string) {
	if len(paths) < 2 {
		fmt.Fprintln(os.Stderr, "merge: name two runs or more")
		os.Exit(2)
	}
	R := newResults()
	for _, p := range paths {
		b, err := os.ReadFile(filepath.Clean(p))
		if err != nil {
			panic(err)
		}
		var x results
		if err := json.Unmarshal(b, &x); err != nil {
			panic(fmt.Errorf("%s: %w", p, err))
		}
		R.add(&x)
	}
	fmt.Fprintf(os.Stderr, "merge: %d runs, %d scenarios, %d days\n", len(paths), R.Scenarios, R.Days)
	writeJSON(R)
}

// add sums another run's results into R, keeping at most six examples a
// rule, as merge does.
func (R *results) add(x *results) {
	if R.Commit == "" {
		R.Commit = x.Commit
	} else if x.Commit != R.Commit {
		panic(fmt.Errorf("merge: runs of different builds (%s, %s)", R.Commit, x.Commit))
	}
	R.Scenarios += x.Scenarios
	R.Days += x.Days
	sum := func(to, from map[string]int) {
		for k, n := range from {
			to[k] += n
		}
	}
	sum(R.Rules, x.Rules)
	sum(R.RuleScen, x.RuleScen)
	sum(R.Events, x.Events)
	sum(R.Entered, x.Entered)
	sum(R.Checked, x.Checked)
	for p, m := range x.Profiles {
		if R.Profiles[p] == nil {
			R.Profiles[p] = map[string]int{}
		}
		sum(R.Profiles[p], m)
	}
	per := map[string]int{}
	for _, e := range R.Examples {
		per[e.Rule]++
	}
	for _, e := range x.Examples {
		if per[e.Rule] < 6 {
			R.Examples = append(R.Examples, e)
			per[e.Rule]++
		}
	}
	for k, c := range x.Grid {
		d := R.Grid[k]
		if d == nil {
			d = &cell{Broken: map[string]int{}}
			R.Grid[k] = d
		}
		d.N += c.N
		for i := range c.Lost {
			d.Lost[i] += c.Lost[i]
			d.LostOf[i] += c.LostOf[i]
		}
		d.MaxKm, d.MaxDays = max(d.MaxKm, c.MaxKm), max(d.MaxDays, c.MaxDays)
		sum(d.Broken, c.Broken)
	}
}
