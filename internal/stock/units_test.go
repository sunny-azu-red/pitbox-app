package stock

import (
	"errors"
	"strings"
	"testing"
)

func TestParseAmount(t *testing.T) {
	tests := []struct {
		in   string
		unit Unit
		sub  string
		want float64
	}{
		{"2", UnitPiece, "", 2},
		{"6x", UnitPiece, "", 6},
		{"3 pcs", UnitPiece, "pcs", 3},
		{"525", UnitML, "ml", 525},
		{"525 ml", UnitML, "", 525},
		{"1.5", UnitML, "l", 1500},
		{"1,5 L", UnitML, "", 1500},
		{"1.5L", UnitML, "ml", 1500}, // suffix wins over selector
		{".5 l", UnitML, "", 500},
		{"0.0005 l", UnitML, "", 0.5},
		{"400g", UnitGram, "", 400},
		{"1.2 kg", UnitGram, "", 1200},
		{"0", UnitPiece, "", 0},
		{"  4 litres ", UnitML, "", 4000},
		{"1,500 L", UnitML, "", 1500}, // in L "1,500" can only be 1.5
		{"2.500", UnitGram, "kg", 2500},
		{"0,250 ml", UnitML, "", 0.25}, // a leading zero is no thousands group
		{"12.25 ml", UnitML, "", 12.25},
		{"1500.5 g", UnitGram, "", 1500.5},
		{"1000", UnitPiece, "", 1000},
		{"0.23 g", UnitGram, "", 0.23},
		{"1.2345 kg", UnitGram, "", 1234.5}, // two decimals of g once in g
		{"1.23456 l", UnitML, "", 1234.56},  // the most L can take
		{"99999999.99 ml", UnitML, "", 99999999.99},
		{"2.00", UnitPiece, "", 2}, // zero decimals are whole
		{"0.00001 l", UnitML, "", 0.01},
	}
	for _, tt := range tests {
		got, err := ParseAmount(tt.in, tt.unit, tt.sub)
		if err != nil {
			t.Errorf("ParseAmount(%q, %s, %q) error: %v", tt.in, tt.unit, tt.sub, err)
			continue
		}
		if got != tt.want {
			t.Errorf("ParseAmount(%q, %s, %q) = %v, want %v", tt.in, tt.unit, tt.sub, got, tt.want)
		}
	}
}

func TestParseAmountErrors(t *testing.T) {
	tests := []struct {
		in   string
		unit Unit
		sub  string
	}{
		{"abc", UnitPiece, ""},
		{"-1", UnitPiece, ""},
		{"1.5", UnitPiece, ""},   // fractional pieces
		{"2 L", UnitPiece, ""},   // wrong dimension
		{"2 kg", UnitML, ""},     // wrong dimension
		{"2", UnitML, "kg"},      // selector of the wrong dimension
		{"2 cups", UnitML, ""},   // unknown suffix
		{"1.2.3", UnitML, "ml"},  // malformed
		{"100001 l", UnitML, ""}, // above MaxQuantity
		{"NaN", UnitML, ""},
		{"1e3", UnitML, ""},
		{"1,500 ml", UnitML, ""}, // 1500 or 1.5?
		{"1.500", UnitML, "ml"},
		{"1,500", UnitML, ""},
		{"2.500 g", UnitGram, ""},
		{"1.000", UnitPiece, ""},
		{"12,000 pcs", UnitPiece, ""},
		{"12.125 ml", UnitML, ""},
		{"0.234", UnitGram, ""},       // three decimals of g
		{"0.001 ml", UnitML, ""},      // finer than 0.01 ml
		{"1.234567 kg", UnitGram, ""}, // 1234.567 g
		{"0.000001 l", UnitML, ""},    // 0.001 ml
		{"1.0004", UnitPiece, ""},     // not rounded to 1 first
		{"2.0000001", UnitPiece, ""},
	}
	for _, tt := range tests {
		if _, err := ParseAmount(tt.in, tt.unit, tt.sub); err == nil {
			t.Errorf("ParseAmount(%q, %s, %q) expected an error", tt.in, tt.unit, tt.sub)
		}
	}
	if _, err := ParseAmount("  ", UnitML, ""); !errors.Is(err, ErrEmpty) {
		t.Errorf("blank input: want ErrEmpty, got %v", err)
	}
}

// The reasons say what to type instead; one typed in L or kg says what
// it comes to in ml or g.
func TestParseAmountFinerThanTwoDecimals(t *testing.T) {
	tests := []struct {
		in   string
		unit Unit
		sub  string
		want string
	}{
		{"0.234", UnitGram, "g", "use at most two decimals of g"},
		{"0,001 ml", UnitML, "", "use at most two decimals of ml"},
		{"1.234567 kg", UnitGram, "", "1.234567 kg is 1234.567 g: use at most two decimals of g"},
		{"0.000001", UnitML, "l", "0.000001 L is 0.001 ml: use at most two decimals of ml"},
		{".0000015 l", UnitML, "", ".0000015 L is 0.0015 ml: use at most two decimals of ml"},
		{"1.0004", UnitPiece, "", "pieces must be a whole number"},
	}
	for _, tt := range tests {
		_, err := ParseAmount(tt.in, tt.unit, tt.sub)
		if err == nil || err.Error() != tt.want {
			t.Errorf("ParseAmount(%q, %s, %q) = %v, want %q", tt.in, tt.unit, tt.sub, err, tt.want)
		}
	}
}

// TestThousands checks the k for a thousand, with a decimal comma (the
// default number format): after the number, before a unit or alone, its
// number read as a decimal; a unit that starts with k wins.
func TestThousands(t *testing.T) {
	for _, tt := range []struct {
		in   string
		unit Unit
		sub  string
		want float64
	}{
		{"2k", UnitPiece, "pcs", 2000},
		{"2 K", UnitPiece, "", 2000},
		{"1.5k pcs", UnitPiece, "", 1500},
		{"2kpcs", UnitPiece, "", 2000},
		{"2k", UnitML, "ml", 2000},
		{"2k", UnitML, "l", 2_000_000},
		{"2k ml", UnitML, "l", 2000},
		{"2kml", UnitML, "", 2000},
		{"1,5k ml", UnitML, "", 1500},
		{"1.500k", UnitML, "ml", 1500}, // not ambiguous: before a k it is a decimal
		{".5k g", UnitGram, "", 500},
		{"2kg", UnitGram, "", 2000}, // 2 kg, as before
		{"2 kg", UnitGram, "g", 2000},
		{"2k kg", UnitGram, "", 2_000_000},
		{"1k fl oz", UnitFlOz, "", 1000},
		{"1.23456k", UnitGram, "g", 1234.56}, // exact, two decimals of g
	} {
		if got, err := ParseAmount(tt.in, tt.unit, tt.sub); err != nil || got != tt.want {
			t.Errorf("ParseAmount(%q, %s, %q) = %v, %v; want %v", tt.in, tt.unit, tt.sub, got, err, tt.want)
		}
	}
	for in, want := range map[string]string{
		"1.2345k":   "pieces must be a whole number",
		"k":         "not a valid amount",
		"2kk":       `unknown unit "kk"`,
		"2 km":      `unknown unit "km"`,
		"2k cups":   `unknown unit "cups"`,
		"2k L":      "can't use L for an item counted in pcs",
		"1 000k":    "not a valid amount",
		"200000k":   "more than",
		"-2k":       "not a valid amount",
		"1.234.5 k": "not a valid amount",
	} {
		if got, err := ParseAmount(in, UnitPiece, ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseAmount(%q) = %v, %v; want %q", in, got, err, want)
		}
	}
	// The unit after a k counts as typed.
	if got := UnitOf(UnitML, "1k qt", "ml"); got != UnitFlOz {
		t.Errorf("UnitOf(1k qt) = %s, want fl_oz", got)
	}
	if v, u, err := ParseAmountAnyUnit("2k ml", "pcs"); err != nil || u != UnitML || v != 2000 {
		t.Errorf("ParseAmountAnyUnit(2k ml) = %v %s, %v", v, u, err)
	}
	for in, want := range map[string]string{"20k": "20000", "7,5 K": "7500", "1.2345k": "1234.5", "0k": "0", "2kg": "2kg"} {
		if got, err := PlainNumber(in); err != nil || got != want {
			t.Errorf("PlainNumber(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

// sum adds at run time, with float noise: 0.1 + 0.2 is 0.30000000000000004
// (a constant expression would be exact).
func sum(a, b float64) float64 { return a + b }

func TestCheckQuantity(t *testing.T) {
	tests := []struct {
		q    float64
		unit Unit
		ok   bool
	}{
		{2, UnitPiece, true},
		{1.0004, UnitPiece, false},
		{0.5, UnitPiece, false},
		{0.23, UnitGram, true},
		{sum(0.1, 0.2), UnitML, true}, // float noise is no third decimal
		{sum(1234.56, 0.01), UnitML, true},
		{0.234, UnitGram, false},
		{0.005, UnitML, false},
		{99999999.99, UnitML, true},
		{99999999.995, UnitML, false},
	}
	for _, tt := range tests {
		if err := CheckQuantity(tt.q, tt.unit); (err == nil) != tt.ok {
			t.Errorf("CheckQuantity(%v, %s) = %v, want ok %v", tt.q, tt.unit, err, tt.ok)
		}
	}
}

func TestRoundQty(t *testing.T) {
	for in, want := range map[float64]float64{sum(0.1, 0.2): 0.3, sum(1234.56, 0.01): 1234.57, -6.006: -6.01, 0.004: 0, 1234.56: 1234.56} {
		if got := RoundQty(in); got != want {
			t.Errorf("RoundQty(%v) = %v, want %v", in, got, want)
		}
	}
}

func TestCheckAmbiguous(t *testing.T) {
	tests := map[string]string{
		"1,500":    "could mean 1500 or 1.5: type one of those",
		"12.000":   "could mean 12000 or 12: type one of those",
		"999,999":  "could mean 999999 or 999.999: type one of those",
		"1.5":      "",
		"1.50":     "",
		"0.500":    "",
		"1500":     "",
		"1234.567": "",
		"1.5000":   "",
	}
	for in, want := range tests {
		got := ""
		if err := CheckAmbiguous(in); err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("CheckAmbiguous(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatQuantity(t *testing.T) {
	tests := []struct {
		q    float64
		unit Unit
		want string
	}{
		{1, UnitPiece, "1 pcs"},
		{6, UnitPiece, "6 pcs"},
		{525, UnitML, "525 ml"},
		{640, UnitML, "640 ml"},
		{1500, UnitML, "1.5 L"},
		{1000, UnitML, "1 L"},
		{4000, UnitML, "4 L"},
		{1750, UnitML, "1.75 L"},
		{1234.5, UnitML, "1 234.5 ml"},
		{1475, UnitML, "1 475 ml"}, // not "1.475 L", which reads as 1475 L
		{12345, UnitML, "12 345 ml"},
		{0, UnitML, "0 ml"},
		{400, UnitGram, "400 g"},
		{1200, UnitGram, "1.2 kg"},
		{2125, UnitGram, "2 125 g"},
		{0.5, UnitML, "0.5 ml"},
		{1.234, UnitGram, "1.23 g"}, // not "1.234 g", which reads as 1234 g
		{1234.567, UnitML, "1 234.57 ml"},
		{0.004, UnitML, "<0.01 ml"},
		{-0.004, UnitML, "0 ml"},
		{999.996, UnitML, "1 L"}, // rounds to 1000, shown like it
		{1500, UnitPiece, "1 500 pcs"},
	}
	for _, tt := range tests {
		if got := FormatQuantity(tt.q, tt.unit); got != tt.want {
			t.Errorf("FormatQuantity(%v, %s) = %q, want %q", tt.q, tt.unit, got, tt.want)
		}
	}
}

func TestDeltaIn(t *testing.T) {
	if got := DeltaIn(-500, UnitML, ""); got != "−500 ml" {
		t.Errorf("got %q", got)
	}
	if got := DeltaIn(-1475, UnitML, ""); got != "−1 475 ml" {
		t.Errorf("got %q", got)
	}
	if got := DeltaIn(2, UnitPiece, ""); got != "+2 pcs" {
		t.Errorf("got %q", got)
	}
}

func TestSplitForInput(t *testing.T) {
	tests := []struct {
		q          float64
		unit       Unit
		value, sub string
	}{
		{1500, UnitML, "1.5", "l"},
		{525, UnitML, "525", "ml"},
		{3, UnitPiece, "3", "pcs"},
		{2500, UnitGram, "2.5", "kg"},
		{1475, UnitML, "1475", "ml"}, // ungrouped, so it parses back
		{1.23, UnitML, "1.23", "ml"}, // two decimals never read as a thousands group
		{12.34, UnitGram, "12.34", "g"},
		{1234.5, UnitGram, "1234.5", "g"},
		{1230, UnitML, "1.23", "l"},
		{99999999.99, UnitML, "99999999.99", "ml"},
		{0.5, UnitGram, "0.5", "g"},
		{0.01, UnitML, "0.01", "ml"},
	}
	for _, tt := range tests {
		v, s := SplitForInput(tt.q, tt.unit)
		if v != tt.value || s != tt.sub {
			t.Errorf("SplitForInput(%v, %s) = %q,%q want %q,%q", tt.q, tt.unit, v, s, tt.value, tt.sub)
		}
		// Round trip back through the parser.
		back, err := ParseAmount(v, tt.unit, s)
		if err != nil || back != tt.q {
			t.Errorf("round trip of %v %s = %v, %v", tt.q, tt.unit, back, err)
		}
	}
}

func TestSubUnitsFor(t *testing.T) {
	if got := SubUnitsFor(UnitML); len(got) != 2 || got[0].Value != "ml" || got[1].Value != "l" {
		t.Errorf("SubUnitsFor(ml) = %+v", got)
	}
	if got := SubUnitsFor(UnitPiece); len(got) != 1 {
		t.Errorf("SubUnitsFor(piece) = %+v", got)
	}
}

func TestParseAmountAnyUnitWithSelect(t *testing.T) {
	tests := []struct {
		in, sub string
		want    float64
		unit    Unit
	}{
		{"4", "l", 4000, UnitML},
		{"500", "g", 500, UnitGram},
		{"500 g", "l", 500, UnitGram}, // the typed suffix wins
		{"2", "pcs", 2, UnitPiece},
	}
	for _, tt := range tests {
		got, u, err := ParseAmountAnyUnit(tt.in, tt.sub)
		if err != nil || got != tt.want || u != tt.unit {
			t.Errorf("%q with %q = %v %s, %v; want %v %s", tt.in, tt.sub, got, u, err, tt.want, tt.unit)
		}
	}
}

func TestParseAmountAnyUnit(t *testing.T) {
	tests := []struct {
		in      string
		want    float64
		unit    Unit
		wantErr bool
	}{
		{"2", 2, UnitPiece, false},
		{"3x", 3, UnitPiece, false},
		{"4 L", 4000, UnitML, false},
		{"1,5 l", 1500, UnitML, false},
		{"250 ml", 250, UnitML, false},
		{"500g", 500, UnitGram, false},
		{"2 kg", 2000, UnitGram, false},
		{"1.5", 0, UnitPiece, true}, // pieces are whole
		{"3 bananas", 0, UnitPiece, true},
		{"", 0, UnitPiece, true},
	}
	for _, tt := range tests {
		got, u, err := ParseAmountAnyUnit(tt.in, "")
		if (err != nil) != tt.wantErr {
			t.Errorf("%q: err = %v, want error %v", tt.in, err, tt.wantErr)
			continue
		}
		if !tt.wantErr && (got != tt.want || u != tt.unit) {
			t.Errorf("%q = %v %s, want %v %s", tt.in, got, u, tt.want, tt.unit)
		}
	}
}

func TestSentenceAndShort(t *testing.T) {
	for in, want := range map[string]string{
		"pieces must be a whole number": "Pieces must be a whole number",
		`"12a" is not a valid amount`:   `"12a" is not a valid amount`,
		"1.5 L is 1500 ml":              "1.5 L is 1500 ml",
		"Already capital":               "Already capital",
		"":                              "",
	} {
		if got := Sentence(in); got != want {
			t.Errorf("Sentence(%q) = %q, want %q", in, got, want)
		}
	}
	for u, want := range map[Unit]string{UnitPiece: "pcs", UnitML: "ml", UnitGram: "g"} {
		if got := u.Short(); got != want {
			t.Errorf("%s.Short() = %q, want %q", u, got, want)
		}
	}
}

// An item counted in US imperial units stores fl oz or oz, and its larger
// units convert exactly (32, 128, 16): nothing is rounded, a third decimal
// is refused as for L, and the other system's units are refused.
func TestImperialUnits(t *testing.T) {
	for _, tt := range []struct {
		in   string
		unit Unit
		sub  string
		want float64
	}{
		{"12 fl oz", UnitFlOz, "", 12},
		{"12 fl. oz", UnitFlOz, "", 12},
		{"12floz", UnitFlOz, "", 12},
		{"33", UnitFlOz, "floz", 33},
		{"1.5", UnitFlOz, "qt", 48},
		{"2 quarts", UnitFlOz, "", 64},
		{"1.25 gal", UnitFlOz, "", 160},
		{"0.1 qt", UnitFlOz, "", 3.2},
		{"8 oz", UnitOz, "", 8},
		{"1.5 lb", UnitOz, "", 24},
		{"2 lbs", UnitOz, "", 32},
	} {
		got, err := ParseAmount(tt.in, tt.unit, tt.sub)
		if err != nil || got != tt.want {
			t.Errorf("ParseAmount(%q, %s, %q) = %v, %v; want %v", tt.in, tt.unit, tt.sub, got, err, tt.want)
		}
	}
	for _, tt := range []struct {
		in   string
		unit Unit
		sub  string
		want string // in the error
	}{
		{"0.333 qt", UnitFlOz, "", "0.333 qt is 10.656 fl oz: use at most two decimals of fl oz"},
		{"12 fl oz", UnitML, "", "can't use fl oz for an item counted in ml"},
		{"1 L", UnitFlOz, "", "can't use L for an item counted in fl oz"},
		{"8 oz", UnitGram, "", "can't use oz for an item counted in g"},
		{"2", UnitOz, "kg", "can't use kg for an item counted in oz"},
		{"2 cups", UnitFlOz, "", "use pcs, ml, L, g, kg, fl oz, qt, gal, oz or lb"},
	} {
		if _, err := ParseAmount(tt.in, tt.unit, tt.sub); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("ParseAmount(%q, %s, %q): %v, want %q", tt.in, tt.unit, tt.sub, err, tt.want)
		}
	}
	// Shown in the largest unit that reads it exactly in two decimals.
	for q, want := range map[float64]string{
		12: "12 fl oz", 33: "33 fl oz", 32: "1 qt", 40: "1.25 qt", 64: "2 qt", 100: "100 fl oz", // 3.125 qt would take three decimals
		128: "1 gal", 160: "1.25 gal", 0.5: "0.5 fl oz",
	} {
		if got := FormatQuantity(q, UnitFlOz); got != want {
			t.Errorf("FormatQuantity(%v fl oz) = %q, want %q", q, got, want)
		}
	}
	for q, want := range map[float64]string{8: "8 oz", 16: "1 lb", 24: "1.5 lb", 20: "1.25 lb", 17: "17 oz"} {
		if got := FormatQuantity(q, UnitOz); got != want {
			t.Errorf("FormatQuantity(%v oz) = %q, want %q", q, got, want)
		}
	}
	if v, u := SplitForInput(40, UnitFlOz); v != "1.25" || u != "qt" {
		t.Errorf("SplitForInput(40 fl oz) = %s %s", v, u)
	}
	if v, u := SplitForInput(33, UnitFlOz); v != "33" || u != "floz" {
		t.Errorf("SplitForInput(33 fl oz) = %s %s", v, u)
	}
	if p, per := PricePer(0.5, UnitFlOz); p != 16 || per != "qt" {
		t.Errorf("PricePer(fl oz) = %v per %s", p, per)
	}
	if p, per := PricePer(0.5, UnitOz); p != 8 || per != "lb" {
		t.Errorf("PricePer(oz) = %v per %s", p, per)
	}
	if got := SubUnitsFor(UnitFlOz); len(got) != 3 || got[0].SepBefore {
		t.Errorf("SubUnitsFor(fl oz) = %+v, want fl oz, qt, gal and no separator", got)
	}
	if !UnitFlOz.Valid() || UnitFlOz.Kind() != UnitML || UnitOz.Kind() != UnitGram || UnitFlOz.Label() != "Volume" {
		t.Error("fl oz is a volume and oz a weight")
	}
}

// TestImperialSpellings checks the ways a US unit is typed, and that a
// plain "oz" on an item counted in fl oz is its fluid ounce.
func TestImperialSpellings(t *testing.T) {
	for _, tt := range []struct {
		in   string
		unit Unit
		want float64
	}{
		{"2 qts", UnitFlOz, 64},
		{"1 gals", UnitFlOz, 128},
		{"12 fl ozs", UnitFlOz, 12},
		{"12 fluid ounces", UnitFlOz, 12},
		{"1 fluid ounce", UnitFlOz, 1},
		{"12 oz", UnitFlOz, 12}, // "12 oz" of oil on a US label
		{"12 ounces", UnitFlOz, 12},
		{"3 ozs", UnitOz, 3},
		{"12 ounces", UnitOz, 12},
		{"1 ounce", UnitOz, 1},
	} {
		got, err := ParseAmount(tt.in, tt.unit, "")
		if err != nil || got != tt.want {
			t.Errorf("ParseAmount(%q, %s) = %v, %v; want %v", tt.in, tt.unit, got, err, tt.want)
		}
	}
	// A weight item's oz stays a weight, a metric item takes neither, and
	// something new typed in oz is a weight.
	if _, err := ParseAmount("12 oz", UnitML, ""); err == nil || !strings.Contains(err.Error(), "can't use oz for an item counted in ml") {
		t.Errorf("12 oz on ml: %v", err)
	}
	if _, u, err := ParseAmountAnyUnit("12 oz", "floz"); err != nil || u != UnitOz {
		t.Errorf("ParseAmountAnyUnit(12 oz) = %s, %v; want oz", u, err)
	}
}

// TestCommaFollowsNumberFormat checks that a comma groups thousands with
// the 1,500.50 number format, in every unit, and is the decimal mark with
// the others.
func TestCommaFollowsNumberFormat(t *testing.T) {
	for _, tt := range []struct {
		in   string
		unit Unit
		want float64
	}{
		{"1,5 qt", UnitFlOz, 48},
		{"1,000 qt", UnitFlOz, 32}, // a decimal comma: 1.000 qt
		{"1,5 L", UnitML, 1500},
	} {
		if got, err := ParseAmount(tt.in, tt.unit, ""); err != nil || got != tt.want {
			t.Errorf("default format: ParseAmount(%q) = %v, %v; want %v", tt.in, got, err, tt.want)
		}
	}
	useSettings(t, func(s *Settings) { s.NumberFormat = NumberCommaDot })
	for _, tt := range []struct {
		in   string
		unit Unit
		want float64
	}{
		{"1,000 qt", UnitFlOz, 32000},
		{"1,000 gal", UnitFlOz, 128000},
		{"1,000 lb", UnitOz, 16000},
		{"1,500 ml", UnitML, 1500},
		{"1,500.5 L", UnitML, 1500500},
		{"1,000,000 ml", UnitML, 1000000},
		{"1.5 qt", UnitFlOz, 48},
	} {
		if got, err := ParseAmount(tt.in, tt.unit, ""); err != nil || got != tt.want {
			t.Errorf("1,500.50: ParseAmount(%q) = %v, %v; want %v", tt.in, got, err, tt.want)
		}
	}
	for _, in := range []string{"1,5 qt", "1,50 L", "1,5000 ml", "12,00,000 ml"} {
		if _, err := ParseAmount(in, UnitML, "ml"); err == nil || !strings.Contains(err.Error(), "commas group thousands") {
			t.Errorf("1,500.50: ParseAmount(%q) = %v, want refused", in, err)
		}
	}
	if n, err := PlainNumber("1,250.50"); err != nil || n != "1250.50" {
		t.Errorf("PlainNumber(1,250.50) = %q, %v", n, err)
	}
	// A k changes nothing about the comma.
	if n, err := PlainNumber("1,250.5k"); err != nil || n != "1250500" {
		t.Errorf("PlainNumber(1,250.5k) = %q, %v", n, err)
	}
	if n, err := PlainNumber("7,5k"); err == nil || !strings.Contains(err.Error(), `"7,5k": commas group thousands`) {
		t.Errorf("PlainNumber(7,5k) = %q, %v, want refused", n, err)
	}
	if v, u, err := ParseAmountAnyUnit("1,000,000 gal", "pcs"); err != nil || u != UnitFlOz || v != 0 {
		// 128 000 000 fl oz is more than MaxQuantity: refused, but read as gal.
		if err == nil || !strings.Contains(err.Error(), "more than") || u != UnitFlOz {
			t.Errorf("ParseAmountAnyUnit(1,000,000 gal) = %v %s, %v", v, u, err)
		}
	}
}

// TestConvertedTextIsExact checks the figure a two-decimals refusal quotes
// after a conversion: exact, never rounded to read as allowed.
func TestConvertedTextIsExact(t *testing.T) {
	for in, want := range map[string]string{
		"0.0153 qt":     "0.0153 qt is 0.4896 fl oz",
		"1.00001 qt":    "1.00001 qt is 32.00032 fl oz",
		"0.33333 gal":   "0.33333 gal is 42.66624 fl oz",
		"0.0000001 gal": "0.0000001 gal is 0.0000128 fl oz",
		"1.2345678 L":   "1.2345678 L is 1234.5678 ml",
	} {
		u := UnitFlOz
		if strings.HasSuffix(in, "L") {
			u = UnitML
		}
		if _, err := ParseAmount(in, u, ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseAmount(%q) = %v, want %q", in, err, want)
		}
	}
	for in, want := range map[string]string{"3.0000004 lb": "3.0000004 lb is 48.0000064 oz"} {
		if _, err := ParseAmount(in, UnitOz, ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseAmount(%q) = %v, want %q", in, err, want)
		}
	}
}

// TestUnitOf checks the base unit a new item's In stock says: its typed
// unit, else the picked one, when of Counted in's kind.
func TestUnitOf(t *testing.T) {
	for _, tt := range []struct {
		kind      Unit
		text, sub string
		want      Unit
	}{
		{UnitML, "5 qt", "ml", UnitFlOz},
		{UnitML, "1 gallon", "ml", UnitFlOz},
		{UnitML, "12 oz", "ml", UnitFlOz}, // a volume's oz is fl oz
		{UnitGram, "12 oz", "g", UnitOz},
		{UnitGram, "3 LBS", "g", UnitOz},
		{UnitML, "5", "qt", UnitFlOz},
		{UnitML, "5 L", "floz", UnitML}, // typed wins
		{UnitML, "", "gal", UnitFlOz},
		{UnitML, "2", "", UnitML},
		{UnitML, "2 lb", "ml", UnitML}, // a weight's unit says nothing of a volume
		{UnitPiece, "5 qt", "pcs", UnitPiece},
		{UnitML, "1,5 qt", "ml", UnitFlOz},
	} {
		if got := UnitOf(tt.kind, tt.text, tt.sub); got != tt.want {
			t.Errorf("UnitOf(%s, %q, %q) = %s, want %s", tt.kind, tt.text, tt.sub, got, tt.want)
		}
	}
}

// TestFormatIn checks amounts read in the unit an item is shown in: in it
// when at least one of it and exact in two decimals, else in the base
// unit; none is the largest unit that fits, as before.
func TestFormatIn(t *testing.T) {
	for _, tt := range []struct {
		q     float64
		u     Unit
		shown string
		want  string
	}{
		{160, UnitFlOz, "qt", "5 qt"}, // not 1.25 gal
		{152, UnitFlOz, "qt", "4.75 qt"},
		{204, UnitFlOz, "qt", "204 fl oz"}, // 6.375 qt takes three decimals
		{24, UnitFlOz, "qt", "24 fl oz"},   // less than one qt
		{160, UnitFlOz, "gal", "1.25 gal"},
		{32, UnitFlOz, "floz", "32 fl oz"}, // not 1 qt
		{160, UnitFlOz, "", "1.25 gal"},    // none: the largest that fits
		{1500, UnitML, "l", "1.5 L"},
		{1475, UnitML, "l", "1\u202f475 ml"},
		{1000, UnitML, "ml", "1\u202f000 ml"},
		{24, UnitOz, "lb", "1.5 lb"},
		{14, UnitOz, "lb", "14 oz"},
		{3, UnitPiece, "pcs", "3 pcs"},
		{160, UnitFlOz, "kg", "1.25 gal"}, // another kind's unit: as none
	} {
		if got := FormatIn(tt.q, tt.u, tt.shown); got != tt.want {
			t.Errorf("FormatIn(%v %s, %q) = %q, want %q", tt.q, tt.u, tt.shown, got, tt.want)
		}
	}
	if got := DeltaIn(-32, UnitFlOz, "qt"); got != "−1 qt" {
		t.Errorf("DeltaIn = %q", got)
	}
	for _, tt := range []struct {
		q          float64
		u          Unit
		shown      string
		value, sub string
	}{
		{160, UnitFlOz, "qt", "5", "qt"},
		{24, UnitFlOz, "qt", "0.75", "qt"}, // a box takes less than one
		{204, UnitFlOz, "qt", "204", "floz"},
		{0, UnitFlOz, "gal", "0", "gal"}, // a new amount starts in the item's unit
		{1475, UnitML, "l", "1475", "ml"},
		{160, UnitFlOz, "", "1.25", "gal"},
	} {
		if v, sub := SplitIn(tt.q, tt.u, tt.shown); v != tt.value || sub != tt.sub {
			t.Errorf("SplitIn(%v %s, %q) = %s %s, want %s %s", tt.q, tt.u, tt.shown, v, sub, tt.value, tt.sub)
		}
	}
	for _, tt := range []struct {
		kind            Unit
		text, sub, want string
	}{
		{UnitML, "5 qt", "ml", "qt"},
		{UnitML, "5", "l", "l"},
		{UnitML, "12 oz", "ml", "floz"},
		{UnitGram, "", "lb", "lb"},
		{UnitPiece, "", "pcs", "pcs"},
		{UnitML, "", "", "ml"},
	} {
		if got := ShownOf(tt.kind, tt.text, tt.sub); got != tt.want {
			t.Errorf("ShownOf(%s, %q, %q) = %q, want %q", tt.kind, tt.text, tt.sub, got, tt.want)
		}
	}
	// Auto (""): 640 ml, then 1.64 L after a 1 L bottle.
	for q, want := range map[float64]string{640: "640 ml", 1640: "1.64 L", 1475: "1\u202f475 ml"} {
		if got := FormatIn(q, UnitML, ""); got != want {
			t.Errorf("FormatIn(%v ml, Auto) = %q, want %q", q, got, want)
		}
	}
	for _, tt := range []struct {
		u         Unit
		sub, want string
	}{
		{UnitML, "l", ""}, {UnitML, "ml", ""}, {UnitGram, "kg", ""}, {UnitPiece, "pcs", ""},
		{UnitFlOz, "qt", "qt"}, {UnitFlOz, "floz", "floz"}, {UnitOz, "lb", "lb"},
		{UnitFlOz, "l", ""}, // not one of its units
	} {
		if got := DefaultShown(tt.u, tt.sub); got != tt.want {
			t.Errorf("DefaultShown(%s, %q) = %q, want %q", tt.u, tt.sub, got, tt.want)
		}
	}
	if p, per := PriceIn(0.5, UnitFlOz, "gal"); p != 64 || per != "gal" {
		t.Errorf("PriceIn(gal) = %v per %s", p, per)
	}
	if p, per := PriceIn(0.5, UnitFlOz, "floz"); p != 16 || per != "qt" {
		t.Errorf("PriceIn(fl oz) = %v per %s, want per qt as shops quote it", p, per)
	}
	if ValidShown(UnitML, "qt") || !ValidShown(UnitML, "") || !ValidShown(UnitFlOz, "gal") {
		t.Error("ValidShown")
	}
}
