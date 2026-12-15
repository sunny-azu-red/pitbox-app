package main

import "testing"

// TestMergeSums checks that runs over parts of a grid sum into one result:
// counts and cells added, the worst readings kept, six examples a rule.
func TestMergeSums(t *testing.T) {
	part := func(n int) *results {
		R := newResults()
		R.Commit = build
		R.Scenarios, R.Days = n, int64(n*100)
		R.Checked["R1"], R.RuleScen["R6"], R.Events["the break-in was missed"] = n, 1, 2
		for range 4 {
			R.Examples = append(R.Examples, example{Rule: "R6"})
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
	if len(R.Examples) != 6 {
		t.Errorf("%d examples of R6, want 6", len(R.Examples))
	}
	c := R.Grid["10k / 12mo|new"]
	if c.N != 12 || c.Lost != [3]int{0, 2, 4} || c.LostOf != [3]int{12, 12, 12} || c.MaxKm != 70 || c.MaxDays != 7 || c.Broken["R6"] != 6 {
		t.Errorf("cell: %+v", *c)
	}
}
