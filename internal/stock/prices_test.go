package stock

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// paid is a purchase of amount for total on y-m-d.
func paid(y, m, d int, amount, total float64, shop string) Purchase {
	return Purchase{On: date(y, m, d), Amount: amount, Total: total, Unit: total / amount, Supplier: shop}
}

// text writes the prices one a line (day, price, shop, and what is said of
// it), then the figures, the scale and the shops.
func (p *Prices) text() string {
	var b strings.Builder
	for _, m := range p.List {
		fmt.Fprintf(&b, "%.0f %.2f %s", m.Day, m.Value, m.Shop)
		for _, f := range []struct {
			on   bool
			name string
		}{{m.Lowest, "lowest"}, {m.Last, "last"}, {m.Year != "", m.Year}, {m.Named, "named"}, {m.Under, "under"}} {
			if f.on {
				b.WriteString(" " + f.name)
			}
		}
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "average %.2f per %s, %s\n", p.Average, p.Per, p.Change())
	for _, t := range p.Ticks {
		b.WriteString(t.Label + " ")
	}
	b.WriteByte('\n')
	for _, s := range p.Shops {
		fmt.Fprintf(&b, "[%s]", s.Name)
		for _, m := range s.Prices {
			fmt.Fprintf(&b, " %.2f", m.Value)
			if m.Last {
				b.WriteByte('*')
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func TestPrices(t *testing.T) {
	for _, c := range []struct {
		name  string
		unit  Unit
		shown string
		in    []Purchase
		want  string
	}{
		{"once", UnitPiece, "", []Purchase{paid(2025, 4, 8, 2, 18.4, "Louis")}, `0 9.20 Louis lowest last 2025 named
average 9.20 per piece, 
7 8 9 10 11 12 
[Louis] 9.20*
`},
		// Totals of different amounts, compared per litre.
		{"a litre", UnitML, "", []Purchase{
			paid(2024, 3, 14, 4000, 62, "Moto24"), paid(2024, 10, 2, 1000, 17.9, "Louis"), paid(2025, 5, 11, 4000, 66, "moto24"),
			paid(2026, 2, 20, 4000, 59.6, "FC-Moto"), paid(2026, 11, 5, 4000, 71.2, "Moto24")}, `0 15.50 Moto24 2024 named
202 17.90 Louis named
423 16.50 moto24 2025 named under
708 14.90 FC-Moto lowest 2026 named under
966 17.80 Moto24 last named
average 16.28 per L, 19% more than the time before
12 14 16 18 20 
[FC-Moto] 14.90*
[Moto24] 15.50 16.50 17.80*
[Louis] 17.90*
`},
		// Bought twice in a day: in the order they were added. The latest at
		// the lowest price is the lowest.
		{"one day", UnitPiece, "", []Purchase{paid(2026, 3, 14, 1, 42, "A"), paid(2026, 3, 14, 1, 38.5, "B"), paid(2026, 3, 14, 2, 77, "")}, `0 42.00 A 2026 named
0 38.50 B named under
0 38.50  lowest last named
average 39.38 per piece, the same as the time before
30 35 40 45 50 
[] 38.50*
[B] 38.50*
[A] 42.00*
`},
		{"cents", UnitPiece, "", []Purchase{paid(2024, 6, 2, 100, 9, "A"), paid(2025, 4, 19, 50, 6, "B"), paid(2026, 8, 11, 100, 14, "A")}, `0 0.09 A lowest 2024 named under
321 0.12 B 2025 named
800 0.14 A last 2026 named
average 0.12 per piece, 17% more than the time before
0.06 0.08 0.10 0.12 0.14 0.16 
[B] 0.12*
[A] 0.09 0.14*
`},
		{"dear", UnitPiece, "", []Purchase{paid(2024, 1, 1, 1, 1240, "A"), paid(2024, 1, 2, 1, 1420.5, "A")}, `0 1240.00 A lowest 2024 named under
1 1420.50 A last named
average 1330.25 per piece, 15% more than the time before
1` + narrowSpace + `000 1` + narrowSpace + `200 1` + narrowSpace + `400 1` + narrowSpace + `600 
[A] 1240.00 1420.50*
`},
		// One far from the rest: the scale fits it, and never goes below 0.
		{"far out", UnitPiece, "", []Purchase{paid(2024, 1, 1, 1, 11.9, "A"), paid(2024, 1, 2, 1, 48, "A"), paid(2024, 1, 3, 1, 12.9, "A")}, `0 11.90 A lowest 2024 named under
1 48.00 A named
2 12.90 A last named under
average 24.27 per piece, 73% less than the time before
0 20 40 60 
[A] 11.90 12.90* 48.00
`},
		// In the unit the item is shown in, else the one shops quote.
		{"gallons", UnitFlOz, "gal", []Purchase{paid(2024, 1, 1, 128, 20, "A")}, `0 20.00 A lowest last 2024 named
average 20.00 per gal, 
16 18 20 22 24 
[A] 20.00*
`},
		{"grams", UnitGram, "g", []Purchase{paid(2024, 1, 1, 500, 10, "A")}, `0 20.00 A lowest last 2024 named
average 20.00 per kg, 
16 18 20 22 24 
[A] 20.00*
`},
	} {
		if got := PricesOf(c.in, c.unit, c.shown).text(); got != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", c.name, got, c.want)
		}
	}
	if PricesOf(nil, UnitML, "") != nil {
		t.Error("prices without a purchase")
	}
}

func TestPricesChange(t *testing.T) {
	for _, c := range []struct {
		before, last float64
		want         string
	}{
		{10, 10, "the same as the time before"},
		{10, 10.004, "the same as the time before"}, // reads 10.00 too
		{17.8, 17.82, "about the same as the time before"},
		{10, 10.1, "1% more than the time before"},
		{10, 5, "50% less than the time before"},
		{100, .05, "99% less than the time before"}, // never 100%: it cost something
		{1, 10.99, "999% more than the time before"},
		{1, 31, "more than 10 times the time before"},
		{1e-10, 1e8, "more than 10 times the time before"},
		{9.125, 9.13, "the same as the time before"}, // written 9.13 too
		{9.125, 9.12, "about the same as the time before"},
	} {
		p := PricesOf([]Purchase{paid(2024, 1, 1, 1, c.before, ""), paid(2024, 1, 2, 1, c.last, "")}, UnitPiece, "")
		if got := p.Change(); got != c.want {
			t.Errorf("%v then %v: %q, want %q", c.before, c.last, got, c.want)
		}
	}
}

// A price paid more than once at a shop is one dot there, its latest
// purchase, which knows of the ones before.
func TestPricesPaidAgain(t *testing.T) {
	p := PricesOf([]Purchase{paid(2024, 1, 1, 1, 10, "A"), paid(2024, 2, 1, 1, 10, "a"), paid(2024, 3, 1, 1, 12, "A"),
		paid(2024, 4, 1, 1, 10, "B"), paid(2024, 5, 1, 1, 10, "A")}, UnitPiece, "")
	a := p.Shops[0]
	if len(p.List) != 5 || a.Name != "A" || a.Count != 4 || len(a.Prices) != 2 {
		t.Fatalf("%d purchases, shops %+v", len(p.List), p.Shops)
	}
	if m := a.Prices[0]; m.Before != 2 || !m.Also.Equal(date(2024, 2, 1)) || !m.On.Equal(date(2024, 5, 1)) || !m.Last || a.Prices[1].Last || a.Prices[1].Before != 0 {
		t.Errorf("prices %+v", a.Prices)
	}
	if b := p.Shops[1]; b.Count != 1 || b.Prices[0].Before != 0 {
		t.Errorf("at B %+v", b)
	}
}

// Past six only the lowest and the last are written, and the shops can be
// compared only when there are two with a name.
func TestPricesNamedAndByShop(t *testing.T) {
	var many []Purchase
	for i := range 7 {
		many = append(many, paid(2024, 1, 1+i, 1, float64(20-i%5), "A"))
	}
	for n, want := range map[int]int{6: 6, 7: 2} {
		named := 0
		for _, m := range PricesOf(many[:n], UnitPiece, "").List {
			if m.Named {
				named++
			}
		}
		if named != want {
			t.Errorf("%d prices written of %d, want %d", named, n, want)
		}
	}
	// The lowest is the lowest as written: 9.124 reads 9.12.
	if p := PricesOf([]Purchase{paid(2024, 1, 1, 2, 18.248, "A"), paid(2024, 1, 2, 1, 9.13, "B")}, UnitPiece, ""); p.Lowest().Shop != "A" || p.Shops[0].Name != "A" {
		t.Errorf("lowest %+v, first shop %q; want A", p.Lowest(), p.Shops[0].Name)
	}
	for _, c := range []struct {
		shops []string
		want  bool
	}{{[]string{"A", "a", "A "}, false}, {[]string{"A", ""}, false}, {[]string{"", ""}, false}, {[]string{"A", "B"}, true}, {[]string{"A", "", "B"}, true}} {
		var in []Purchase
		for i, s := range c.shops {
			in = append(in, paid(2024, 1, 1+i, 1, 10, s))
		}
		if got := PricesOf(in, UnitPiece, "").ByShop(); got != c.want {
			t.Errorf("%q: by shop %v, want %v", c.shops, got, c.want)
		}
	}
}

// The scale holds every price, in few round steps and the number format in
// use, whatever they are.
func TestPricesScale(t *testing.T) {
	for _, lo := range []float64{.001, .01, .37, 1, 9.99, 250, 99999, MaxMoney} {
		for _, times := range []float64{1, 1.01, 3, 5000} {
			p := PricesOf([]Purchase{paid(2024, 1, 1, 1, lo, ""), paid(2024, 1, 2, 1, lo*times, "")}, UnitPiece, "")
			if n := len(p.Ticks); n < 2 || n > 7 {
				t.Errorf("%v to %v: %d ticks", lo, lo*times, n)
			}
			for _, m := range p.List {
				if m.Height < 0 || m.Height > 1 || math.IsNaN(m.Height) {
					t.Errorf("%v to %v: at %v", lo, lo*times, m.Height)
				}
			}
			if times == 1.01 && p.List[1].Height-p.List[0].Height > .03 {
				t.Errorf("a rise of 1%% on %v is drawn %v high", lo, p.List[1].Height-p.List[0].Height)
			}
		}
	}
	s := DefaultSettings()
	s.NumberFormat = NumberDotComma
	Use(s)
	defer Use(DefaultSettings())
	p := PricesOf([]Purchase{paid(2024, 1, 1, 1, .1, "")}, UnitPiece, "")
	if p.Ticks[0].Label != "0,08" {
		t.Errorf("first tick %q, want 0,08", p.Ticks[0].Label)
	}
}

// Pieces that read under 0.10 each are priced per 100, the whole card by the
// last price: at two decimals 0.007 and 0.014 both read 0.01.
func TestPricesPer100Pieces(t *testing.T) {
	p := PricesOf([]Purchase{paid(2026, 10, 1, 1000, 7, "Moto24"), paid(2026, 11, 11, 1000, 12, "Louis"), paid(2026, 12, 20, 500, 7, "Moto24")}, UnitPiece, "")
	if got, want := p.text(), `0 0.70 Moto24 lowest 2026 named under
41 1.20 Louis named
80 1.40 Moto24 last named
average 1.04 per 100 pcs, 17% more than the time before
0.5 1.0 1.5 2.0 
[Louis] 1.20*
[Moto24] 0.70 1.40*
`; got != want {
		t.Errorf("got\n%swant\n%s", got, want)
	}
	for _, c := range []struct {
		before, last float64 // for one piece
		value        float64 // the one before, as the card has it
		per          string
	}{
		{.05, .10, .05, "piece"},
		{.10, .09, 10, "100 pcs"},
		{5, .02, 500, "100 pcs"},
		{1, .096, 1, "piece"}, // reads 0.10
		{1, .0949, 100, "100 pcs"},
	} {
		p := PricesOf([]Purchase{paid(2026, 1, 1, 1, c.before, ""), paid(2026, 1, 2, 1, c.last, "")}, UnitPiece, "")
		if p.Per != c.per || math.Abs(p.List[0].Value-c.value) > 1e-9 {
			t.Errorf("%v then %v: %v per %s, want %v per %s", c.before, c.last, p.List[0].Value, p.Per, c.value, c.per)
		}
	}
	for _, c := range []struct {
		price float64
		unit  Unit
		shown string
		want  float64
		per   string
	}{{.007, UnitPiece, "", .7, "100 pcs"}, {0, UnitPiece, "", 0, "piece"}, {.007, UnitML, "", 7, "L"}, {.00005, UnitGram, "", .05, "kg"}, {.0005, UnitFlOz, "gal", .064, "gal"}} {
		if got, per := PriceIn(c.price, c.unit, c.shown); math.Abs(got-c.want) > 1e-9 || per != c.per {
			t.Errorf("PriceIn(%v, %s) = %v per %s, want %v per %s", c.price, c.unit, got, per, c.want, c.per)
		}
	}
}
