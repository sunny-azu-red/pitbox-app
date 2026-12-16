package main

import (
	"fmt"
	"reflect"
	"testing"
)

// TestMergeSums checks that runs over parts of a grid sum into one result:
// counts and cells added, the worst readings kept, a rule's six least
// examples, the same in either order; and that differ tells two runs apart
// by anything but their build.
func TestMergeSums(t *testing.T) {
	part := func(n int) *results {
		R := newResults()
		R.Commit = build
		R.Scenarios, R.Days = n, int64(n*100)
		R.Checked["R1"], R.RuleScen["R6"], R.Events["the break-in was missed"] = n, 1, 2
		for i := range 4 {
			R.keep(example{Rule: "R6", Day: fmt.Sprintf("2025-01-%02d", n+i)})
		}
		R.Grid["10k / 12mo|new"] = &cell{N: n, Lost: [3]int{0, 1, 2}, LostOf: [3]int{n, n, n}, MaxKm: n * 10, MaxDays: n, Broken: map[string]int{"R6": 3}}
		return R
	}
	R := newResults()
	R.add(part(5))
	R.add(part(7))
	if R.Scenarios != 12 || R.Days != 1200 || R.Checked["R1"] != 12 || R.RuleScen["R6"] != 2 || R.Events["the break-in was missed"] != 4 {
		t.Errorf("sums: %d scenarios, %d days, R1 %d, R6 %d, events %v", R.Scenarios, R.Days, R.Checked["R1"], R.RuleScen["R6"], R.Events)
	}
	var days []string
	for _, e := range R.Examples {
		days = append(days, e.Day)
	}
	if want := []string{"2025-01-05", "2025-01-06", "2025-01-07", "2025-01-08", "2025-01-09", "2025-01-10"}; !reflect.DeepEqual(days, want) {
		t.Errorf("examples of R6 on %v, want %v", days, want)
	}
	R2 := newResults()
	R2.add(part(7))
	R2.add(part(5))
	if !reflect.DeepEqual(R.Examples, R2.Examples) {
		t.Errorf("examples in the other order: %v, want %v", R2.Examples, R.Examples)
	}
	R2.Commit = "another build"
	if d := differ(R, R2); d != nil {
		t.Errorf("the same runs differ in %v", d)
	}
	R2.Grid["10k / 12mo|new"].MaxKm++
	R2.keep(example{Rule: "R6", Day: "2025-01-01"})
	if d := differ(R, R2); !reflect.DeepEqual(d, []string{"examples", "grid"}) {
		t.Errorf("differ: %v, want examples and grid", d)
	}
	c := R.Grid["10k / 12mo|new"]
	if c.N != 12 || c.Lost != [3]int{0, 2, 4} || c.LostOf != [3]int{12, 12, 12} || c.MaxKm != 70 || c.MaxDays != 7 || c.Broken["R6"] != 6 {
		t.Errorf("cell: %+v", *c)
	}
}

// TestCountedRules checks that every counted rule is a rule the scans
// check: a misspelt one would be shown red, or a broken rule amber.
func TestCountedRules(t *testing.T) {
	text := map[string]bool{}
	for _, r := range ruleText {
		text[r[0]] = true
	}
	for id := range countedRules {
		if !text[id] {
			t.Errorf("counted rule %s isn't in ruleText", id)
		}
	}
	if len(countedRules) != 6 {
		t.Errorf("%d counted rules, docs/kit-schedules.md names 6 (I4, I8, I9, I11, R10, H8)", len(countedRules))
	}
}
