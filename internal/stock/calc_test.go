package stock

import (
	"strings"
	"testing"
)

// withFormat reads fn's numbers with Settings' number format f.
func withFormat(t *testing.T, f NumberFormat, fn func()) {
	t.Helper()
	was := Current()
	s := was
	s.NumberFormat = f
	Use(s)
	defer Use(was)
	fn()
}

// A receipt's four lines: prices before TVA (21%), each rounded to the cent
// with it, as the shop does.
func TestPlainPriceReceipt(t *testing.T) {
	for in, want := range map[string]string{
		"1*9.0909+21%":    "11",
		"2*17.3554+21%":   "42",
		"1*17.3554+21%":   "21",
		"1*3.3058+21%":    "4",
		"2*17.3554+7.29":  "42",
		"34.71+7.29":      "42",
		"11+42+21+4":      "78",
		"2 x 17.36":       "34.72",
		"2×17.36":         "34.72",
		"2*17.3554 + 21%": "42",
	} {
		got, err := PlainPrice(in)
		if err != nil || got != want {
			t.Errorf("PlainPrice(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestPlainPrice(t *testing.T) {
	for in, want := range map[string]string{
		"24.90": "24.90", "1.2k": "1200", "10+2*5": "20", "10+2*5+21%": "24.20", "100-10%": "90", "100-10%+5": "95",
		"10/4": "2.50", "10/3": "3.33", "0.01/2": "0.01", "2*1.5k": "3000", "0.1+0.2": "0.30", "5-5": "0",
		"17.3550*2": "34.71", "100+10%+10%": "121",
	} {
		got, err := PlainPrice(in)
		if err != nil || got != want {
			t.Errorf("PlainPrice(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for in, want := range map[string]string{
		"5/0": "not a valid amount", "4*": "not a valid amount", "4**2": "not a valid amount",
		"21%": "not a valid amount", "100*21%": "not a valid amount", "100+21%*2": "not a valid amount", "5%+5": "not a valid amount",
		"(1+2)*3": "not a valid amount", "2*3 L": "not a valid amount", "17.355*2": "17.355 could mean 17355: write 17.3550",
		strings.Repeat("9*", 150) + "9": "not a valid amount",
	} {
		if got, err := PlainPrice(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("PlainPrice(%q) = %q, %v; want an error with %q", in, got, err, want)
		}
	}
	// A comma in a sum reads as the number format writes it.
	withFormat(t, NumberCommaDot, func() {
		if got, err := PlainPrice("2*1,250.50"); err != nil || got != "2501" {
			t.Errorf("1,500.50: %q, %v", got, err)
		}
		if _, err := PlainPrice("2*17,36"); err == nil {
			t.Error("1,500.50: 2*17,36 should be refused")
		}
	})
	withFormat(t, NumberDotComma, func() {
		if got, err := PlainPrice("2*17,3554+21%"); err != nil || got != "42" {
			t.Errorf("1.500,50: %q, %v", got, err)
		}
	})
}

func TestParseAmountSums(t *testing.T) {
	for _, c := range []struct {
		in   string
		u    Unit
		sub  string
		want float64
	}{
		{"4*1.5 L", UnitML, "ml", 6000},
		{"4x1.5", UnitML, "l", 6000},
		{"1/2 gal", UnitFlOz, "floz", 64},
		{"1/2", UnitGram, "kg", 500},
		{"2*4", UnitPiece, "pcs", 8},
		{"2 x 4 pcs", UnitPiece, "pcs", 8},
		{"6-2", UnitPiece, "", 4},
		{"2*2k ml", UnitML, "l", 4000},
		{"1.5+0.5 fl oz", UnitFlOz, "qt", 2},
		{"2x", UnitPiece, "pcs", 2}, // pieces, no sum
	} {
		if got, err := ParseAmount(c.in, c.u, c.sub); err != nil || got != c.want {
			t.Errorf("ParseAmount(%q, %s, %s) = %v, %v; want %v", c.in, c.u, c.sub, got, err, c.want)
		}
	}
	for _, c := range []struct {
		in   string
		u    Unit
		sub  string
		want string
	}{
		{"1/3 L", UnitML, "", "at most two decimals of ml"},
		{"10/3", UnitPiece, "", "pieces must be a whole number"},
		{"1/2", UnitPiece, "", "pieces must be a whole number"},
		{"5-7", UnitPiece, "", "less than 0"},
		{"1 L+500 ml", UnitML, "", "write one unit, at the end"},
		{"2*4 L", UnitPiece, "", "can't use L"},
		{"2*1.500", UnitML, "ml", "could mean 1500"},
		{"2*", UnitML, "ml", "not a valid amount"},
	} {
		if got, err := ParseAmount(c.in, c.u, c.sub); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("ParseAmount(%q) = %v, %v; want an error with %q", c.in, got, err, c.want)
		}
	}
	// The unit at a sum's end says what a new item is counted in.
	if v, u, err := ParseAmountAnyUnit("4*1.5 L", "pcs"); v != 6000 || u != UnitML || err != nil {
		t.Errorf("ParseAmountAnyUnit: %v %v %v", v, u, err)
	}
	if u := UnitOf(UnitML, "2*5 qt", "ml"); u != UnitFlOz {
		t.Errorf("UnitOf: %v", u)
	}
}

func TestWholeDistancesAndMonths(t *testing.T) {
	whole := func(s string) (int, error) { return ParseWhole(s) }
	km := func(s string) (int, error) { return ParseDistance(s, UnitKm, "vehicle") }
	mi := func(s string) (int, error) { return ParseDistance(s, UnitMi, "vehicle") }
	none := func(s string) (int, error) { return ParseDistance(s, "", "vehicle") }
	for _, c := range []struct {
		name string
		read func(string) (int, error)
		in   string
		want int
		err  string
	}{
		{"whole", whole, "11200+350", 11550, ""},
		{"whole", whole, "11 200+350", 11550, ""},
		{"whole", whole, "12.345+5", 12350, ""},
		{"whole", whole, "2*7.5k", 15000, ""},
		{"whole", whole, "1.5*2", 3, ""},
		{"whole", whole, "-5", -5, ""},
		{"whole", whole, "10/3", 0, "not a whole number"},
		{"whole", whole, "99999*99999", 0, "too large"},
		{"whole", whole, "99999999999999999999", 0, "too large"},
		{"km", km, "2000 km", 2000, ""},
		{"km", km, "2000km", 2000, ""},
		{"km", km, "20k km", 20000, ""},
		{"km", km, "20kkm", 20000, ""},
		{"km", km, "2000 KM.", 2000, ""},
		{"km", km, "11200+350 km", 11550, ""},
		{"km", km, "2000 mi", 0, "this vehicle is in km"},
		{"km", km, "2000 miles", 0, "this vehicle is in km"},
		{"km", km, "km", 0, "not a whole number"},
		{"km", km, "+350", 0, "not a whole number"},
		{"mi", mi, "2000 miles", 2000, ""},
		{"mi", mi, "2000 km", 0, "this vehicle is in mi"},
		{"none", none, "2000 mi", 2000, ""},
		{"months", ParseMonths, "2y", 24, ""},
		{"months", ParseMonths, "1.5y", 18, ""},
		{"months", ParseMonths, "1,5 y", 18, ""},
		{"months", ParseMonths, "2 years", 24, ""},
		{"months", ParseMonths, "1 Year", 12, ""},
		{"months", ParseMonths, "1+1y", 24, ""},
		{"months", ParseMonths, "1/4 y", 3, ""},
		{"months", ParseMonths, "18 months", 18, ""},
		{"months", ParseMonths, "18", 18, ""},
		{"months", ParseMonths, "1.3y", 0, "not a whole number of months"},
		{"months", ParseMonths, "1/7 y", 0, "not a whole number of months"},
		{"months", ParseMonths, "3km", 0, "not a whole number"},
		{"months", ParseMonths, "y", 0, "not a whole number"},
		{"months", ParseMonths, "2d", 0, "not a whole number"},
	} {
		got, err := c.read(c.in)
		if c.err == "" && (err != nil || got != c.want) {
			t.Errorf("%s %q = %d, %v; want %d", c.name, c.in, got, err, c.want)
		}
		if c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s %q = %d, %v; want an error with %q", c.name, c.in, got, err, c.err)
		}
	}
}
