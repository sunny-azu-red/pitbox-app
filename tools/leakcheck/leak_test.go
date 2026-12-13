package main

import (
	"slices"
	"testing"
	"time"
)

// The values here are made up: the real ones come from the database only.
func TestMatcherFindsEverySpelling(t *testing.T) {
	generic := genericWords()
	var toks []token
	toks = append(toks, textTokens([]string{"Bluebell", "AB 12 XYZ", "Oil Filter", "Air Filter", "  ", "2024-05-06", "12.50"}, "v.name", true, generic)...)
	toks = append(toks, textTokens([]string{"Shop of Somewhere", "note"}, "m.supplier", false, generic)...)
	toks = append(toks, numberTokens(23457, "v.odometer")...)
	toks = append(toks, numberTokens(12000, "v.odometer")...) // round: everyone's
	toks = append(toks, dateTokens(time.Date(2022, 3, 7, 0, 0, 0, 0, time.UTC), "v.purchased_on")...)
	m := newMatcher(toks)

	for _, tt := range []struct {
		text string
		want []string // the texts found, in order
	}{
		{`name: "Bluebell"`, []string{"Bluebell"}},
		{"BLUEBELL and bluebell", []string{"BLUEBELL", "bluebell"}},
		{"Bluebells and NotBluebell", nil},
		{"plate AB 12 XYZ or AB12XYZ", []string{"AB 12 XYZ", "AB12XYZ"}},
		{"Shop of Somewhere, again", []string{"Shop of Somewhere"}},
		{"23457 km, 23 457 km, 23\u202f457, 23\\u202f457, 23,457, 23.457", []string{"23457", "23 457", "23\u202f457", `23\u202f457`, "23,457", "23.457"}},
		{"123457 and 23457.5x", []string{"23457"}},
		{"12000 and 12 000", nil},
		{"2022-03-07, 7 Mar 2022, d(2022, 3, 7), time.Date(2022, 3, 7, 0, 0, 0, 0, time.UTC)", []string{"2022-03-07", "7 Mar 2022", "2022, 3, 7", "2022, 3, 7"}},
		{"2022-03-17", nil},
		{"an Oil Filter, an Air Filter, a note", nil}, // generic, a built-in kit name, too short
		{"2024-05-06 and 12.50", nil},                 // a day and a number aren't names
	} {
		var got []string
		for _, h := range m.find([]byte(tt.text)) {
			got = append(got, h.text)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("find(%q) = %q, want %q", tt.text, got, tt.want)
		}
	}
	codes := newMatcher(codeTokens("XQ-123", "s.code"))
	for _, s := range []string{"XQ123", "xq-123", "XQ 123"} {
		if len(codes.find([]byte(s))) != 1 {
			t.Errorf("code %q not found", s)
		}
	}
	if hs := m.find([]byte("one\ntwo Bluebell\n")); len(hs) != 1 || hs[0].line != 2 || hs[0].label != "v.name" {
		t.Errorf("line and label: %+v", hs)
	}
	if hs := m.find([]byte("Bluebell\x00binary")); hs != nil {
		t.Errorf("binary file: %+v", hs)
	}

	// The kit matrix's data is checked for all but days.
	if !skipDays["docs/kit-matrix/data.json"] {
		t.Fatal("docs/kit-matrix/data.json is checked for days")
	}
	noDays := newMatcher(withoutDays(toks))
	var got []string
	for _, h := range noDays.find([]byte(`{"date":"2022-03-07","vehicle":"Bluebell","odo":23457}`)) {
		got = append(got, h.text)
	}
	if want := []string{"Bluebell", "23457"}; !slices.Equal(got, want) {
		t.Errorf("without days found %q, want %q", got, want)
	}
}
