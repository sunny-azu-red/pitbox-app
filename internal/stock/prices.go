package stock

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Purchase is a purchase paid for: what an item's prices are drawn from.
type Purchase struct {
	On       time.Time
	Amount   float64 // in the item's base unit
	Total    float64
	Unit     float64 // the price of one base unit, worked out where the last price is (the store)
	Supplier string
}

// Prices is what an item page's Prices card shows: what the item cost each
// time it was bought, per the unit it is shown in, over time and by shop.
// Display only.
type Prices struct {
	List    []Price     // by day, oldest first
	Per     string      // the unit a price is for: "L", "piece"
	Average float64     // all that was paid over all that was bought
	Ticks   []PriceTick // beside the timeline, lowest first
	Shops   []PriceShop // the lowest last price first
}

// Price is one purchase on the graph.
type Price struct {
	On     time.Time
	Shop   string // "" for none
	Value  float64
	Bought string  // how much: "4 L"
	Total  float64 // what it cost in all
	Day    float64 // days since the first one
	Height float64 // the price's place between the first tick (0) and the last (1)
	Lowest bool    // the latest at the lowest price
	Last   bool
	Year   string    // written under the first one of each year
	Named  bool      // its price is written where there is room
	Under  bool      // written under its dot, clear of the line
	Before int       // in a shop's row, how many earlier ones there cost the same
	Also   time.Time // the day of the latest of those
}

// PriceTick is a price written beside the timeline.
type PriceTick struct {
	Label  string
	Height float64 // as Price.Height
}

// PriceShop is what the item cost at one shop.
type PriceShop struct {
	Name   string  // "" for the purchases without a shop
	Count  int     // purchases there
	Prices []Price // each price once, by its latest purchase, the lowest first
	Last   Price   // the latest there
}

// The graph's shape, not settings: nothing else reads them. A scale spans
// at least priceSpan of the price, so a small rise looks small, and up to
// pricesNamed purchases have each price written; past that only the lowest
// and the last do.
const (
	priceSpan   = .4
	pricesNamed = 6
)

// PricesOf works out the prices of an item counted in u and shown in shown
// from its purchases paid for, oldest first. Nil without any.
func PricesOf(purchases []Purchase, u Unit, shown string) *Prices {
	if len(purchases) == 0 {
		return nil
	}
	p := &Prices{}
	var paid, amount float64
	lowest := 0
	for i, b := range purchases {
		var v float64
		v, p.Per = PriceIn(b.Unit, u, shown)
		on := DateOnly(b.On)
		p.List = append(p.List, Price{On: on, Shop: strings.TrimSpace(b.Supplier), Value: v, Bought: FormatIn(b.Amount, u, shown), Total: b.Total,
			Day: daysBetween(DateOnly(purchases[0].On), on), Last: i == len(purchases)-1})
		if i == 0 || on.Year() != p.List[i-1].On.Year() {
			p.List[i].Year = strconv.Itoa(on.Year())
		}
		if p.List[i].Cents() <= p.List[lowest].Cents() {
			lowest = i
		}
		paid, amount = paid+b.Total, amount+b.Amount
	}
	p.Average, _ = PriceIn(paid/amount, u, shown)
	p.List[lowest].Lowest = true
	for i := range p.List {
		m := &p.List[i]
		m.Named = m.Lowest || m.Last || len(p.List) <= pricesNamed
		// Under its dot where the line comes down to it, and the lowest
		// where the line goes up from it.
		m.Under = i > 0 && p.List[i-1].Cents() > m.Cents() || m.Lowest && !m.Last
	}
	p.scale()
	p.shops()
	return p
}

// Cents is the price as it is written, in hundredths: two that read the
// same are the same. Rounded as FormatDecimal does, which isn't always as
// Value*100 would be: 9.125 is written 9.12.
func (p Price) Cents() int64 {
	n, _ := strconv.ParseInt(strings.Replace(strconv.FormatFloat(p.Value, 'f', 2, 64), ".", "", 1), 10, 64)
	return n
}

// Last is the latest purchase.
func (p *Prices) Last() Price { return p.List[len(p.List)-1] }

// Lowest is the latest purchase at the lowest price.
func (p *Prices) Lowest() Price {
	return p.List[slices.IndexFunc(p.List, func(m Price) bool { return m.Lowest })]
}

// Graph reports whether there is more than one price to draw.
func (p *Prices) Graph() bool { return len(p.List) > 1 }

// ByShop reports whether the shops can be compared: the item was bought at
// more than one (a purchase without a shop names none).
func (p *Prices) ByShop() bool {
	named := 0
	for _, s := range p.Shops {
		if s.Name != "" {
			named++
		}
	}
	return named > 1
}

// Change says how the last price compares with the one before: "19% more
// than the time before". "" for a first purchase.
func (p *Prices) Change() string {
	if !p.Graph() {
		return ""
	}
	last, before := p.Last(), p.List[len(p.List)-2]
	if last.Cents() == before.Cents() {
		return "the same as the time before"
	}
	percent := math.Round((last.Value/before.Value - 1) * 100)
	switch {
	case percent > 999:
		return "more than 10 times the time before"
	case percent == 0:
		return "about the same as the time before"
	case percent < 0:
		return FormatInt(int(min(99, -percent))) + "% less than the time before"
	}
	return FormatInt(int(percent)) + "% more than the time before"
}

// scale sets the prices beside the timeline, on round steps (1, 2 or 5 of a
// decimal place, from a cent up) and never below 0, and each one's height.
func (p *Prices) scale() {
	lo, hi := p.List[0].Value, p.List[0].Value
	for _, m := range p.List {
		lo, hi = min(lo, m.Value), max(hi, m.Value)
	}
	mid := (lo + hi) / 2
	span := max((hi-lo)*1.5, mid*priceSpan)
	// In hundredths, so a step is a whole number.
	step := int64(1)
	for i := 0; span*100 > 4.2*float64(step); i++ {
		step = []int64{1, 2, 5}[(i+1)%3] * int64(math.Pow10((i+1)/3))
	}
	from := max(0, int64(math.Floor((mid-span/2)*100/float64(step))))
	to := max(from+1, int64(math.Ceil((mid+span/2)*100/float64(step))))
	height := func(v float64) float64 {
		return math.Round((v*100/float64(step)-float64(from))/float64(to-from)*1e4) / 1e4
	}
	decimals := 0
	switch {
	case step%10 != 0:
		decimals = 2
	case step%100 != 0:
		decimals = 1
	}
	for n := from; n <= to; n++ {
		v := float64(n*step) / 100
		p.Ticks = append(p.Ticks, PriceTick{Label: grouped(strconv.FormatFloat(v, 'f', decimals, 64), Current().NumberFormat), Height: height(v)})
	}
	for i := range p.List {
		p.List[i].Height = height(p.List[i].Value)
	}
}

// shops groups the purchases by shop, whatever the case it is written in.
func (p *Prices) shops() {
	at := map[string]int{}
	for _, m := range p.List {
		key := strings.ToLower(m.Shop)
		i, ok := at[key]
		if !ok {
			i = len(p.Shops)
			at[key] = i
			p.Shops = append(p.Shops, PriceShop{})
		}
		s := &p.Shops[i]
		s.Count++
		// The same price again takes the earlier one's place, or its dot
		// would lie under this one, out of reach.
		if j := slices.IndexFunc(s.Prices, func(o Price) bool { return o.Cents() == m.Cents() }); j >= 0 {
			m.Before, m.Also = s.Prices[j].Before+1, s.Prices[j].On
			s.Prices = slices.Delete(s.Prices, j, j+1)
		}
		s.Name, s.Last = m.Shop, m
		s.Prices = append(s.Prices, m)
	}
	for i := range p.Shops {
		s := &p.Shops[i]
		for j := range s.Prices { // in a shop's row the last one there is
			s.Prices[j].Last = j == len(s.Prices)-1
		}
		slices.SortStableFunc(s.Prices, func(a, b Price) int { return int(a.Cents() - b.Cents()) })
	}
	slices.SortStableFunc(p.Shops, func(a, b PriceShop) int {
		if c := int(a.Last.Cents() - b.Last.Cents()); c != 0 {
			return c
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
}
