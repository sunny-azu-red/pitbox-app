package stock

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// Unit is the base unit an item is counted in. Quantities are always
// stored in the base unit: pieces, millilitres or grams, or for an item
// counted in US imperial units, fluid ounces or ounces. An item keeps to
// its own system: within one, every unit converts exactly (1 L is
// 1000 ml, 1 qt 32 fl oz, 1 lb 16 oz), so nothing is ever rounded, and
// metric and imperial never mix on an item (1 fl oz is 29.5735… ml).
type Unit string

const (
	UnitPiece Unit = "piece"
	UnitML    Unit = "ml"
	UnitGram  Unit = "g"
	UnitFlOz  Unit = "fl_oz" // a US fluid ounce
	UnitOz    Unit = "oz"    // an avoirdupois ounce
)

// Units lists the kinds an item can be counted in, as the item form
// offers them: pieces, a volume or a weight (each as its metric base
// unit; the unit picked beside the amount says which system, Kind).
var Units = []Unit{UnitPiece, UnitML, UnitGram}

// Valid reports whether u is a known unit.
func (u Unit) Valid() bool {
	switch u {
	case UnitPiece, UnitML, UnitGram, UnitFlOz, UnitOz:
		return true
	}
	return false
}

// Kind is what the unit counts, as its metric base unit: a volume (ml,
// also for fl oz), a weight (g, also for oz) or pieces.
func (u Unit) Kind() Unit {
	switch u {
	case UnitFlOz:
		return UnitML
	case UnitOz:
		return UnitGram
	}
	return u
}

// Imperial reports whether u is a US imperial unit (fl oz, oz).
func (u Unit) Imperial() bool { return u == UnitFlOz || u == UnitOz }

// Label is a human readable name for what the unit counts.
func (u Unit) Label() string {
	switch u.Kind() {
	case UnitML:
		return "Volume"
	case UnitGram:
		return "Weight"
	default:
		return "Pieces"
	}
}

// Short is the unit's own label in amounts: "pcs", "ml" or "g".
func (u Unit) Short() string {
	for _, s := range SubUnits {
		if s.Base == u && s.Factor == 1 {
			return s.Label
		}
	}
	return string(u)
}

// SubUnit is an input unit that can be converted to a base unit.
type SubUnit struct {
	Value  string // form value, e.g. "l"
	Label  string // display, e.g. "L"
	Base   Unit
	Factor float64 // a whole number of base units: conversions are exact
	// SepBefore marks the first imperial unit of a list that has metric
	// ones before it: a picker draws a separator there.
	SepBefore bool
}

// SubUnits are all input units, grouped by base unit: metric first, then
// imperial.
var SubUnits = []SubUnit{
	{"pcs", "pcs", UnitPiece, 1, false},
	{"ml", "ml", UnitML, 1, false},
	{"l", "L", UnitML, 1000, false},
	{"g", "g", UnitGram, 1, false},
	{"kg", "kg", UnitGram, 1000, false},
	{"floz", "fl oz", UnitFlOz, 1, true},
	{"qt", "qt", UnitFlOz, 32, false},
	{"gal", "gal", UnitFlOz, 128, false},
	{"oz", "oz", UnitOz, 1, false},
	{"lb", "lb", UnitOz, 16, false},
}

// suffixes maps typed suffixes to sub unit values ("fl oz" is read as
// "floz", normalizeSuffix). A plain "oz" is a weight, except for an item
// counted in fl oz (ParseAmount).
var suffixes = map[string]string{
	"": "", "x": "pcs", "pc": "pcs", "pcs": "pcs", "piece": "pcs", "pieces": "pcs", "buc": "pcs",
	"ml": "ml", "l": "l", "lt": "l", "ltr": "l", "litre": "l", "liter": "l", "liters": "l", "litres": "l",
	"g": "g", "gr": "g", "kg": "kg",
	"floz": "floz", "qt": "qt", "qts": "qt", "quart": "qt", "quarts": "qt",
	"gal": "gal", "gals": "gal", "gallon": "gal", "gallons": "gal",
	"oz": "oz", "ozs": "oz", "ounce": "oz", "ounces": "oz", "lb": "lb", "lbs": "lb", "pound": "lb", "pounds": "lb",
}

// fluidOunce is "fl oz" as people type it ("12 fl oz", "12 fl. oz",
// "12fl.oz", "12 fl ozs", "12 fluid ounces"), read as the suffix "floz".
var fluidOunce = regexp.MustCompile(`fl(?:uid)?\.?\s*(?:ounces?|ozs?)`)

// normalizeSuffix lowers s and writes a fluid ounce as "floz", so the
// suffix is one word (amountRe).
func normalizeSuffix(s string) string {
	return fluidOunce.ReplaceAllString(strings.ToLower(s), "floz")
}

// unitList is how a message names the units: "pcs, ml, L, g, kg, fl oz,
// qt, gal, oz or lb".
func unitList() string {
	labels := make([]string, len(SubUnits))
	for i, su := range SubUnits {
		labels[i] = su.Label
	}
	return strings.Join(labels[:len(labels)-1], ", ") + " or " + labels[len(labels)-1]
}

// Suffixes returns a copy of the unit suffixes ParseAmount reads after a
// number ("l", "litre", …), each mapped to its SubUnit value, so a page
// script can read amounts the same way.
func Suffixes() map[string]string { return maps.Clone(suffixes) }

// SubUnitsFor returns the sub units valid for base unit u (one system,
// so with no separator).
func SubUnitsFor(u Unit) []SubUnit {
	var out []SubUnit
	for _, s := range SubUnits {
		if s.Base == u {
			s.SepBefore = false
			out = append(out, s)
		}
	}
	return out
}

// largeUnits are u's sub units above its base, largest first: the units
// a quantity reads in when it fits them exactly (gal, then qt).
func largeUnits(u Unit) []SubUnit {
	var out []SubUnit
	for i := len(SubUnits) - 1; i >= 0; i-- {
		if s := SubUnits[i]; s.Base == u && s.Factor > 1 {
			out = append(out, s)
		}
	}
	return out
}

func findSubUnit(value string) (SubUnit, bool) {
	for _, s := range SubUnits {
		if s.Value == value {
			return s, true
		}
	}
	return SubUnit{}, false
}

// ErrEmpty is returned by ParseAmount for blank input.
var ErrEmpty = errors.New("empty amount")

// MaxQuantity is the largest amount (in base units) one item can hold or
// one input can carry. It keeps sums well inside the numeric(12,2) columns.
const MaxQuantity = 100_000_000

// amountRe is a number, a k apart from the unit after it ("2k ml"), and a
// suffix, which may start with one ("20k", "2kml": splitAmount).
var amountRe = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?|\.[0-9]+)\s*(?:(k)\s+)?([a-z]*)\.?$`)

// splitAmount splits an amount (lower case, with a point for its decimal
// mark: normalizeSuffix, plainNumber) into its number and the suffix typed
// after it. A k after the number is a thousand, written out in num: "20k"
// is 20000, "1.5k ml" 1500 and ml. A suffix that is a unit wins, so "2kg"
// is 2 kg (as much as 2k g). What follows a k isn't checked here.
func splitAmount(s string) (num, suffix string, ok bool) {
	m := amountRe.FindStringSubmatch(s)
	if m == nil {
		return "", "", false
	}
	num, suffix = m[1], m[3]
	thousand := m[2] != ""
	if _, unit := suffixes[suffix]; !unit && !thousand {
		if rest, k := strings.CutPrefix(suffix, "k"); k {
			if _, unit := suffixes[rest]; unit {
				thousand, suffix = true, rest
			}
		}
	}
	if thousand {
		num = convertedText(num, 1000)
	}
	return num, suffix, true
}

// ParseAmount parses a user typed amount such as "2", "525 ml", "1,5 L" or
// "400g" (or "12 fl oz", "2 qt", "1.5 lb") into the base unit of u. A
// suffix in the text wins over subUnit (the value of a unit selector next
// to the input); with neither, the base unit is assumed. Pieces must be
// whole numbers, and the others take at most two decimals of the base unit
// (see CheckQuantity), also when typed in a larger unit: "1.2345 L" is
// 1234.5 ml, "1.234567 L" is refused, "0.333 qt" (10.656 fl oz) too.
// Nothing is rounded away. A unit of the other system is refused (an item
// counted in ml takes no fl oz); a plain "oz" on an item counted in fl oz is
// its fluid ounce. A comma reads as Settings' number format writes it
// (plainNumber): it groups thousands with 1,500.50, else it is the decimal
// mark. In a base unit a number like "1.500" (or "1,500" read as 1.500) is
// refused as ambiguous (see CheckAmbiguous); in a larger one it is read as
// a decimal. A k after the number is a thousand ("2k", "1.5k ml"), its
// number a decimal too: "1.500k" is 1500 (splitAmount). A sum is worked out
// first ("4*1.5 L" is 6 L, "1/2 gal" 64 fl oz: solve), and refused like any
// amount when it has more decimals than can be stored ("1/3 L").
func ParseAmount(s string, u Unit, subUnit string) (float64, error) {
	typed := strings.TrimSpace(s) // quoted in errors as typed
	s = normalizeSuffix(typed)
	if s == "" {
		return 0, ErrEmpty
	}
	var num, suffix string
	var nums []string // a sum's
	if isSum(s) {
		r, unit, ns, err := solve(s, amountNumber)
		if err != nil {
			return 0, sumError(typed, "a valid amount", err)
		}
		if r.Sign() < 0 {
			return 0, fmt.Errorf("%q is less than 0", typed)
		}
		text, exact := ratText(r)
		if !exact { // nor in the base unit: a third of a litre has no end in ml
			return 0, fmt.Errorf("%q: %w", typed, CheckQuantity(1.0/3, u))
		}
		num, suffix, nums = text, unit, ns
	} else {
		plain, err := plainNumber(s)
		if err != nil {
			return 0, fmt.Errorf("%q: %w", typed, err)
		}
		var ok bool
		if num, suffix, ok = splitAmount(plain); !ok {
			return 0, fmt.Errorf("%q is not a valid amount", typed)
		}
	}
	n, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a valid amount", typed)
	}
	sub, ok := suffixes[suffix]
	if !ok {
		return 0, fmt.Errorf("unknown unit %q: use %s", suffix, unitList())
	}
	if sub == "" {
		sub = strings.ToLower(strings.TrimSpace(subUnit))
	}
	// On an item counted in fl oz a plain "oz" can only be its fluid
	// ounce, as US labels write it ("12 oz" of oil).
	if sub == "oz" && u == UnitFlOz {
		sub = "floz"
	}
	factor := 1.0
	if sub != "" {
		su, ok := findSubUnit(sub)
		if !ok {
			return 0, fmt.Errorf("unknown unit %q: use %s", sub, unitList())
		}
		if su.Base != u {
			return 0, fmt.Errorf("can't use %s for an item counted in %s", su.Label, u.Short())
		}
		factor = su.Factor
	}
	if factor == 1 {
		if nums != nil {
			err = checkSumNumbers(nums)
		} else {
			err = CheckAmbiguous(num)
		}
		if err != nil {
			return 0, err
		}
	}
	v := n * factor
	if v > MaxQuantity {
		return 0, fmt.Errorf("that amount is more than %s", FormatInt(MaxQuantity))
	}
	// Checked before rounding, so "1.0004" pieces is refused, not read as 1.
	if err := CheckQuantity(v, u); err != nil {
		if factor != 1 && u != UnitPiece {
			return 0, fmt.Errorf("%s %s is %s %s: %w", num, findLabel(sub), convertedText(num, factor), u.Short(), err)
		}
		return 0, err
	}
	return RoundQty(v), nil
}

// CheckQuantity reports why q, in the base unit u, can't be stored: pieces
// must be whole, and ml and g take at most two decimals (the columns are
// numeric(12,2)). It never rounds; RoundQty only takes off float noise.
func CheckQuantity(q float64, u Unit) error {
	if u == UnitPiece && q != math.Trunc(q) {
		return errors.New("pieces must be a whole number")
	}
	// q*100 is a whole number, give or take float noise (far below 0.0001
	// up to MaxQuantity).
	if c := q * 100; math.Abs(c-math.Round(c)) > 1e-4 {
		return fmt.Errorf("use at most two decimals of %s", u.Short())
	}
	return nil
}

// convertedText is num (a plain decimal: digits and a point) times a whole
// factor for a message, exactly: "0.0153 qt is 0.4896 fl oz", never a
// rounded figure that would read as allowed.
func convertedText(num string, factor float64) string {
	r, ok := new(big.Rat).SetString(num)
	if !ok {
		return num
	}
	r.Mul(r, new(big.Rat).SetInt64(int64(factor)))
	// A whole factor adds no decimals: num's are enough.
	_, frac, _ := strings.Cut(num, ".")
	out := r.FloatString(len(frac))
	if strings.Contains(out, ".") {
		out = strings.TrimRight(strings.TrimRight(out, "0"), ".")
	}
	return out
}

// RoundQty rounds an amount in base units to the two decimals it is
// stored with. Amounts computed from stored ones (sums, differences, L
// times 1000) only need it to drop float noise such as 0.30000000000000004.
func RoundQty(f float64) float64 {
	return math.Round(f*100) / 100
}

// findLabel is the display label of a sub unit value ("l" → "L").
func findLabel(value string) string {
	su, _ := findSubUnit(value)
	return su.Label
}

// commaGroupedRe is a number whose commas group thousands, as the
// 1,500.50 number format writes it: "1,500", "12,000.5", "1,000,000".
var commaGroupedRe = regexp.MustCompile(`^[0-9]{1,3}(?:,[0-9]{3})+(?:\.[0-9]+)?$`)

// plainNumber writes the number at the start of s with a point for its
// decimal mark and no thousands separator, reading a comma as Settings'
// number format writes it: with 1,500.50 a comma groups thousands ("1,000
// qt" is 1000 qt, "1,250.50" a price) and any other comma is refused, as
// "1,5" is unclear there; with the others it is the decimal mark ("1,5 L").
// A point is always the decimal mark; CheckAmbiguous refuses "1.500" where
// a point could group thousands.
func plainNumber(s string) (string, error) {
	if !strings.Contains(s, ",") {
		return s, nil
	}
	if Current().NumberFormat != NumberCommaDot {
		return strings.ReplaceAll(s, ",", "."), nil
	}
	// The whole number must be grouped: "1,5000" is not "1,500" and a 0.
	end := strings.IndexFunc(s, func(r rune) bool { return (r < '0' || r > '9') && r != '.' && r != ',' })
	if end < 0 {
		end = len(s)
	}
	if num := s[:end]; commaGroupedRe.MatchString(num) && !strings.Contains(s[end:], ",") {
		return strings.ReplaceAll(num, ",", "") + s[end:], nil
	}
	return "", errors.New("commas group thousands in 1,500.50, so write a decimal with a point")
}

// thousandRe is a number alone with a k for a thousand: "20k", "1.5 K" (and
// "20k.", as amountRe lets a suffix end in a point).
var thousandRe = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?|\.[0-9]+)\s*[kK]\.?$`)

// PlainNumber is plainNumber for a number alone, such as a price: "1,250.50"
// is 1250.50 with the 1,500.50 number format, "19,90" 19.90 with the others.
// A k after it is a thousand, as in an amount: "1.2k" is 1200.
func PlainNumber(s string) (string, error) {
	typed := strings.TrimSpace(s)
	n, err := plainNumber(typed)
	if err != nil {
		return "", fmt.Errorf("%q: %w", typed, err)
	}
	if m := thousandRe.FindStringSubmatch(n); m != nil {
		return convertedText(m[1], 1000), nil
	}
	return n, nil
}

// typedSubUnit is the sub unit value typed after the number in s ("5 qt"
// is "qt"), or "" for none or one it doesn't know.
func typedSubUnit(s string) string {
	clean := normalizeSuffix(strings.TrimSpace(s))
	if isSum(clean) {
		_, suffix, _, _ := solve(clean, amountNumber)
		return suffixes[suffix]
	}
	if n, err := plainNumber(clean); err == nil {
		clean = n
	} else {
		clean = strings.ReplaceAll(clean, ",", ".")
	}
	_, suffix, _ := splitAmount(clean)
	return suffixes[suffix]
}

// UnitOf is the base unit an amount box says for a new item of kind
// (pieces, ml or g, from Counted in): the unit typed after the number ("5
// qt" makes a volume counted in fl oz; "12 oz" on a volume is fl oz), else
// the one picked beside it (subUnit), when of that kind; else kind. It is
// the base of the unit the item is shown in (ShownOf).
func UnitOf(kind Unit, text, subUnit string) Unit {
	su, _ := findSubUnit(ShownOf(kind, text, subUnit))
	return su.Base
}

// groupedRe matches a number that reads as a whole number with a thousands
// separator as well as a decimal: one to three digits without a leading
// zero, a comma or point, then exactly three digits ("1,500", "12.000").
var groupedRe = regexp.MustCompile(`^[1-9][0-9]{0,2}[.,][0-9]{3}$`)

// CheckAmbiguous returns an error when num could be a whole number written
// with a thousands separator as well as a decimal, so that "1.500" copied
// from a Romanian price is not silently read as 1.5.
func CheckAmbiguous(num string) error {
	if !groupedRe.MatchString(num) {
		return nil
	}
	whole := num[:len(num)-4] + num[len(num)-3:]
	n, _ := strconv.ParseFloat(strings.Replace(num, ",", ".", 1), 64)
	return fmt.Errorf("could mean %s or %s: type one of those", whole, FormatNumber(n))
}

// ParseAmountAnyUnit parses an amount for something that is not an item
// yet, taking the unit from the text itself ("4 L" is 4000 ml, "500g" is
// 500 g), else from subUnit (the unit select next to the input), else
// counting pieces.
func ParseAmountAnyUnit(s, subUnit string) (float64, Unit, error) {
	u := UnitPiece
	if su, ok := findSubUnit(strings.ToLower(strings.TrimSpace(subUnit))); ok {
		u = su.Base
	}
	if su, ok := findSubUnit(typedSubUnit(s)); ok {
		u = su.Base
	}
	v, err := ParseAmount(s, u, subUnit) // a typed suffix wins over subUnit
	return v, u, err
}

// FormatQuantity renders a base unit quantity for people:
// "6 pcs", "525 ml", "1.5 L", "1 475 ml", "400 g", "1.2 kg", "40 fl oz",
// "1.25 gal", "1.5 lb". A quantity reads in its largest unit that shows it
// exactly in two decimals (largeUnit), else in the base unit, which shows
// at most two decimals, as stored ("1.234 g" would read as 1234 g).
func FormatQuantity(q float64, u Unit) string {
	if u == UnitPiece || !u.Valid() {
		return formatGrouped(q) + " pcs"
	}
	if su, ok := largeUnit(RoundQty(q), u); ok {
		return decimalMark(FormatNumber(RoundQty(q)/su.Factor)) + " " + su.Label
	}
	return formatSmall(q) + " " + u.Short()
}

// formatSmall is formatGrouped to two decimals; a little that would show
// as nothing shows as "<0.01".
func formatSmall(q float64) string {
	r := RoundQty(q)
	if r == 0 {
		if q > 0 {
			return "<0.01"
		}
		return "0" // not "-0" for a tiny negative
	}
	return formatGrouped(r)
}

// formatGrouped is FormatNumber in the number format in use
// (Settings.NumberFormat), with thousands separators: "1 234.5".
func formatGrouped(f float64) string { return grouped(FormatNumber(f), Current().NumberFormat) }

// decimalMark is a FormatNumber with the decimal mark in use, for a large
// unit's figure (1.5 L), which isn't grouped.
func decimalMark(s string) string {
	_, dec := Current().NumberFormat.Separators()
	return strings.Replace(s, ".", dec, 1)
}

// SplitForInput turns a base quantity into an input value and sub unit,
// picking the larger unit when it reads better (1500 ml -> "1.5", "l").
// The value parses back to exactly q (a stored amount, so with at most
// two decimals, which never read as a thousands group).
func SplitForInput(q float64, u Unit) (string, string) {
	if u == UnitPiece || !u.Valid() {
		return FormatNumber(q), "pcs"
	}
	if su, ok := largeUnit(q, u); ok {
		return FormatNumber(q / su.Factor), su.Value
	}
	return FormatNumber(q), SubUnitsFor(u)[0].Value
}

// FormatNumber prints up to three decimals without trailing zeros. Stored
// amounts have at most two; the third is for numbers people typed, such as
// the 999.999 an error message quotes.
func FormatNumber(f float64) string {
	r := round3(f)
	if r == 0 {
		return "0" // not "-0" for a tiny negative
	}
	return strconv.FormatFloat(r, 'f', -1, 64)
}

// MlPerFlOz and GramsPerOz are the US units' sizes in metric (exact, by
// their definitions), only to put amounts of both systems in order
// (SortKey): an amount is never converted between them.
const (
	MlPerFlOz  = 29.5735295625
	GramsPerOz = 28.349523125
)

// SortKey is where q of u goes in an order by amount: pieces, then
// volumes, then weights (kind), and within a kind by how much there really
// is (amount, in ml or g), so 1 gal (3 785 ml) comes after 2 L whatever
// system each item is counted in. For ordering only.
func SortKey(q float64, u Unit) (kind int, amount float64) {
	switch u.Kind() {
	case UnitML:
		kind = 1
	case UnitGram:
		kind = 2
	}
	switch u {
	case UnitFlOz:
		return kind, q * MlPerFlOz
	case UnitOz:
		return kind, q * GramsPerOz
	}
	return kind, q
}

// QuickStep is the amount a stock row's quick + and - change for an item
// counted in u: a setting for each base unit (Settings.StepML, …).
func QuickStep(u Unit) float64 {
	s := Current()
	switch u {
	case UnitML:
		return float64(s.StepML)
	case UnitGram:
		return float64(s.StepGram)
	case UnitFlOz:
		return float64(s.StepFlOz)
	case UnitOz:
		return float64(s.StepOz)
	default:
		return float64(s.StepPiece)
	}
}

// largeUnit is the largest unit above u's base that q reads in: q is at
// least one of it and shows exactly in at most two decimals of it (1000 ml
// is 1 L, 1010 ml 1.01 L, but 1475 ml stays 1 475 ml: "1.475 L" would read
// as 1475 L where a point groups thousands; 40 fl oz is 1.25 qt, 33 stays
// 33 fl oz).
func largeUnit(q float64, u Unit) (SubUnit, bool) {
	for _, su := range largeUnits(u) {
		if readsIn(q, su) {
			return su, true
		}
	}
	return SubUnit{}, false
}

// readsIn reports whether q (base units) reads in su, a unit above its
// base: at least one of it, and exact in two decimals of it.
func readsIn(q float64, su SubUnit) bool {
	q = math.Abs(RoundQty(q))
	c := q / su.Factor * 100
	return q >= su.Factor && math.Abs(c-math.Round(c)) < 1e-6
}

// shownSub is the sub unit shown names (Item.ShownIn: "qt", "l", "floz"),
// when it is one of u's units.
func shownSub(u Unit, shown string) (SubUnit, bool) {
	su, ok := findSubUnit(shown)
	return su, ok && su.Base == u
}

// ValidShown reports whether shown can be the unit an item counted in u
// is shown in: "" (Auto, the largest unit that fits) or one of u's sub
// units.
func ValidShown(u Unit, shown string) bool {
	_, ok := shownSub(u, shown)
	return shown == "" || ok
}

// FormatIn renders q of an item counted in u and shown in shown (its
// Shown in, Item.ShownIn): in that unit when q is at least
// one of it and exact in two decimals of it ("5 qt", "1.5 L"), else in the
// base unit ("204 fl oz", "24 fl oz", "1 475 ml"), never rounded. An item
// shown in its base unit always reads in it ("32 fl oz", "1 000 ml"). An
// empty shown (Auto) is FormatQuantity's rule: the largest unit that fits
// ("640 ml", then "1.64 L").
func FormatIn(q float64, u Unit, shown string) string {
	su, ok := shownSub(u, shown)
	if !ok || u == UnitPiece {
		return FormatQuantity(q, u)
	}
	if su.Factor > 1 && readsIn(q, su) {
		return decimalMark(FormatNumber(RoundQty(q)/su.Factor)) + " " + su.Label
	}
	return formatSmall(q) + " " + u.Short()
}

// DeltaIn renders a signed change of an item counted in u and shown in
// shown (FormatIn): "+2 pcs", "−500 ml", "−1 qt".
func DeltaIn(q float64, u Unit, shown string) string {
	if q < 0 {
		return "−" + FormatIn(-q, u, shown)
	}
	return "+" + FormatIn(q, u, shown)
}

// SplitIn is SplitForInput for an item shown in shown: the value in that
// unit when it is exact in two decimals of it, also below one of it ("0.75"
// qt in an edit box), else in the base unit; 0 is "0" in shown, so a new
// amount's box starts on the item's unit. An empty shown is
// SplitForInput's rule.
func SplitIn(q float64, u Unit, shown string) (string, string) {
	su, ok := shownSub(u, shown)
	if !ok || u == UnitPiece {
		return SplitForInput(q, u)
	}
	r := RoundQty(q)
	if c := r / su.Factor * 100; math.Abs(c-math.Round(c)) < 1e-6 {
		return FormatNumber(r / su.Factor), su.Value
	}
	return FormatNumber(q), SubUnitsFor(u)[0].Value
}

// ShownOf is the sub unit an amount box says for kind (pieces, ml or g,
// from the item form's Counted in), as UnitOf reads it: the unit typed
// after the number ("5 qt" is "qt", "12 oz" on a volume "floz"), else the
// one picked beside it. A SKU's pack keeps it (SKU.PackUnit); an item's
// Shown in starts from it (DefaultShown).
func ShownOf(kind Unit, text, subUnit string) string {
	for _, v := range []string{typedSubUnit(text), subUnit} {
		if v == "oz" && kind.Kind() == UnitML {
			v = "floz"
		}
		if su, ok := findSubUnit(v); ok && su.Base.Kind() == kind.Kind() {
			return su.Value
		}
	}
	return SubUnitsFor(kind.Kind())[0].Value
}

// DefaultShown is the Shown in a new item counted in u, or a free-text
// shopping list entry, starts with, when its amount was typed or picked in sub
// (ShownOf): Auto ("") for pieces and metric, which read in the largest
// unit that fits (640 ml, 1.64 L); for a US unit, that unit, as US
// products are thought of per product (a 5 qt jug read 1.25 gal on Auto,
// a 32 fl oz bottle 1 qt).
func DefaultShown(u Unit, sub string) string {
	if !u.Imperial() || !ValidShown(u, sub) {
		return ""
	}
	return sub
}

// round3 is FormatNumber's rounding, not an amount's (see RoundQty).
func round3(f float64) float64 {
	return math.Round(f*1000) / 1000
}

func itoa(i int) string { return strconv.Itoa(i) }
