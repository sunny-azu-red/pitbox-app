package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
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
		R.add(readResults(p))
	}
	fmt.Fprintf(os.Stderr, "merge: %d runs, %d scenarios, %d days\n", len(paths), R.Scenarios, R.Days)
	writeJSON(R)
}

func readResults(path string) *results {
	b, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		panic(err)
	}
	var x results
	if err := json.Unmarshal(b, &x); err != nil {
		panic(fmt.Errorf("%s: %w", path, err))
	}
	return &x
}

// runSame compares two runs of one grid, by two builds (a faster scanner
// against the one before it, as the fast scanner against the old one): `kitscan -mode same a.json b.json`. Every
// count, cell and example must be the same; only the build (Commit) may
// differ. It names each part that differs and exits 1, or says SAME.
func runSame(paths []string) {
	if len(paths) != 2 {
		fmt.Fprintln(os.Stderr, "same: name two runs")
		os.Exit(2)
	}
	a, b := readResults(paths[0]), readResults(paths[1])
	diff := differ(a, b)
	for _, k := range diff {
		fmt.Printf("DIFFERENT: %s\n", k)
	}
	if len(diff) > 0 {
		os.Exit(1)
	}
	fmt.Printf("SAME: %d scenarios, %d days\n", a.Scenarios, a.Days)
}

// differ names the parts of two runs that differ, the build aside.
func differ(a, b *results) []string {
	parts := func(R *results) map[string]any {
		return map[string]any{"scenarios": R.Scenarios, "days": R.Days, "rules": R.Rules, "rule scenarios": R.RuleScen,
			"examples": R.Examples, "grid": R.Grid, "events": R.Events, "profiles": R.Profiles, "entered": R.Entered, "checked": R.Checked}
	}
	pa, pb := parts(a), parts(b)
	var out []string
	for _, k := range slices.Sorted(maps.Keys(pa)) {
		ja, _ := json.Marshal(pa[k])
		jb, _ := json.Marshal(pb[k])
		if !bytes.Equal(ja, jb) {
			out = append(out, k)
		}
	}
	return out
}

// add sums another run's results into R, keeping a rule's least examples, as
// merge does: the parts' merge is the whole run's.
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
	for _, e := range x.Examples {
		R.keep(e)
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
