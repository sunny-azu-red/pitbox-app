package stock

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// Short forms typed into number boxes, read when a form is saved as app.js
// writes them out while it is filled in (docs/user-guide.md, Typing
// shortcuts): a sum ("2*17.3554+21%", "4*1.5 L"), a distance with its unit
// ("2000 km"), a time in years ("2y"). A k for a thousand is splitAmount's.

// maxSum is the longest sum read, in bytes: far more than a receipt's line,
// little enough that working it out exactly costs nothing.
const maxSum = 200

// errNotSum is a sum that can't be read: a number missing, a division by
// zero, a % that isn't added or taken off. The reader names what was typed.
var errNotSum = errors.New("not a sum")

// timesRe is an x or × between two numbers: "2 x 17.36". An x with nothing
// after it counts pieces (suffixes).
var timesRe = regexp.MustCompile(`\s*[xX×]\s*([0-9.,])`)

// isSum reports whether s is more than one number: it has an operator after
// its first character (a sign before a number makes no sum).
func isSum(s string) bool {
	s = timesRe.ReplaceAllString(strings.TrimSpace(s), "*$1")
	return s != "" && strings.ContainsAny(s[1:], "+-*/%")
}

// solve works out a sum exactly: × and ÷ ("*", "x", "/") before + and −, no
// brackets, and a percentage added to or taken off everything before it:
// "2*17.3554+21%" is 34.7108 and its 21%. Each number is read with read,
// which refuses it or returns it plain with the unit typed after it; only
// the last may have one, the whole sum's ("4*1.5 L"). nums are the numbers,
// for CheckAmbiguous.
func solve(s string, read func(string) (num, suffix string, err error)) (total *big.Rat, suffix string, nums []string, err error) {
	if len(s) > maxSum {
		return nil, "", nil, errNotSum
	}
	s = timesRe.ReplaceAllString(s, "*$1")
	total = new(big.Rat)
	term := new(big.Rat) // not in total yet: a × or ÷ may follow
	op, percent := byte('+'), false
	for first := true; ; first = false {
		end := strings.IndexAny(s, "+-*/")
		last := end < 0
		if last {
			end = len(s)
		}
		text, isPercent := s[:end], false
		if strings.Contains(text, "%") {
			text, isPercent = strings.Replace(text, "%", " ", 1), true
		}
		adds := op == '+' || op == '-'
		if (isPercent && (first || !adds)) || (percent && !adds) {
			return nil, "", nil, errNotSum
		}
		num, unit, err := read(strings.TrimSpace(text))
		if err != nil {
			return nil, "", nil, err
		}
		if unit != "" && !last {
			return nil, "", nil, errors.New("write one unit, at the end")
		}
		v, ok := new(big.Rat).SetString(num)
		if !ok {
			return nil, "", nil, errNotSum
		}
		if op == '-' {
			v.Neg(v)
		}
		switch {
		case isPercent:
			total.Add(total, term)
			total.Mul(total, v.Add(big.NewRat(1, 1), v.Quo(v, big.NewRat(100, 1))))
			term = new(big.Rat)
		case adds:
			total.Add(total, term)
			term = v
		case op == '*':
			term.Mul(term, v)
		case v.Sign() == 0:
			return nil, "", nil, errNotSum
		default:
			term.Quo(term, v)
		}
		nums, suffix, percent = append(nums, num), unit, isPercent
		if last {
			return total.Add(total, term), suffix, nums, nil
		}
		op, s = s[end], s[end+1:]
	}
}

// ratText is r as a plain decimal, and whether that is r: false for one
// with no end, such as a third.
func ratText(r *big.Rat) (string, bool) {
	prec, exact := r.FloatPrec()
	return r.FloatString(prec), exact
}

// amountNumber reads one number of a sum of amounts, with its unit.
func amountNumber(text string) (num, suffix string, err error) {
	s, err := plainNumber(normalizeSuffix(text))
	if err != nil {
		return "", "", err
	}
	num, suffix, ok := splitAmount(s)
	if !ok {
		return "", "", errNotSum
	}
	return num, suffix, nil
}

// decimalNumber reads one number that has no unit: a price, or years.
func decimalNumber(text string) (num, suffix string, err error) {
	num, suffix, err = amountNumber(text)
	if err == nil && suffix != "" {
		err = errNotSum
	}
	return num, "", err
}

// groupedIntRe matches whole numbers written with thousands separators.
var groupedIntRe = regexp.MustCompile(`^-?[0-9]{1,3}(?:[ ,._\x{00a0}\x{202f}][0-9]{3})+$`)

var ungroup = strings.NewReplacer(" ", "", ",", "", ".", "", "_", "", " ", "", " ", "")

// wholeNumber reads one number of a sum that must come out whole: with
// thousands separators ("11 200"), else a decimal ("1.5", "7.5k").
func wholeNumber(text string) (num, suffix string, err error) {
	if groupedIntRe.MatchString(text) {
		return ungroup.Replace(text), "", nil
	}
	return decimalNumber(text)
}

// checkSumNumbers is CheckAmbiguous for the numbers of a sum, where a price
// can have three decimals: one more says it is one.
func checkSumNumbers(nums []string) error {
	for _, n := range nums {
		if CheckAmbiguous(n) != nil {
			return fmt.Errorf("%s could mean %s: write %s0 for the decimal", n, strings.Replace(n, ".", "", 1), n)
		}
	}
	return nil
}

// sumError is what a sum's reader says about typed: kind is what it isn't
// ("a valid amount").
func sumError(typed, kind string, err error) error {
	if errors.Is(err, errNotSum) {
		return fmt.Errorf("%q is not %s", typed, kind)
	}
	return fmt.Errorf("%q: %w", typed, err)
}

// PlainPrice is PlainNumber for a price, which can be a sum: "2*17.3554+21%"
// is 42, to the cent, as a receipt rounds its lines.
func PlainPrice(s string) (string, error) {
	typed := strings.TrimSpace(s)
	if !isSum(typed) {
		return PlainNumber(typed)
	}
	r, _, nums, err := solve(typed, decimalNumber)
	if err == nil {
		err = checkSumNumbers(nums)
	}
	if err != nil {
		return "", sumError(typed, "a valid amount", err)
	}
	return strings.TrimSuffix(r.FloatString(2), ".00"), nil
}

// ParseWhole reads a whole number. Thousands separators are fine ("12 345",
// "12,345", "12.345", or the narrow space the app prints), but "1.5" is not
// read as 15. A k is a thousand ("20k", "7.5k"), the number before it a
// decimal, as in an amount (PlainNumber): "12.500k" is 12500. A sum is
// worked out, when it comes out whole: "11 200+350", "2*7.5k".
func ParseWhole(s string) (int, error) {
	typed := strings.TrimSpace(s) // quoted in errors as typed
	s = typed
	switch {
	case isSum(s):
		r, _, _, err := solve(s, wholeNumber)
		if err != nil {
			return 0, sumError(typed, "a whole number", err)
		}
		if !r.IsInt() {
			return 0, sumError(typed, "a whole number", errNotSum)
		}
		s = r.Num().String()
	case strings.HasSuffix(strings.ToLower(strings.TrimSuffix(s, ".")), "k"):
		var err error
		if s, err = PlainNumber(s); err != nil {
			return 0, err
		}
	case groupedIntRe.MatchString(s):
		s = ungroup.Replace(s)
	}
	n, err := strconv.Atoi(s)
	if errors.Is(err, strconv.ErrRange) || n > math.MaxInt32 || n < math.MinInt32 { // the database columns are 32 bit
		return 0, fmt.Errorf("%q is too large", typed)
	}
	if err != nil {
		return 0, fmt.Errorf("%q is not a whole number", typed)
	}
	return n, nil
}

// distanceRe is a distance with its unit typed after it.
var distanceRe = regexp.MustCompile(`(?i)^(.*?)\s*(?:(km|kms|kilomet(?:er|re)s?)|mi|miles?)\.?$`)

// ParseDistance reads a distance in unit, which may be typed after it:
// "2000 km", "20k km". The other unit is refused, never converted: what
// (the vehicle, the setting) is in unit. With no unit yet ("", no vehicle
// picked) either is fine.
func ParseDistance(s string, unit DistanceUnit, what string) (int, error) {
	typed := strings.TrimSpace(s)
	if m := distanceRe.FindStringSubmatch(typed); m != nil {
		u := UnitMi
		if m[2] != "" {
			u = UnitKm
		}
		if unit != "" && u != unit {
			return 0, fmt.Errorf("this %s is in %s", what, unit)
		}
		typed = m[1]
	}
	if strings.HasPrefix(typed, "+") {
		return 0, fmt.Errorf("%q is not a whole number", typed)
	}
	return ParseWhole(typed)
}

var (
	yearsRe  = regexp.MustCompile(`(?i)^(.*?)\s*(?:y|yrs?|years?)\.?$`)
	monthsRe = regexp.MustCompile(`(?i)^(.*?)\s*(?:mos?|months?)\.?$`)
)

// ParseMonths reads a time in months, which may be typed in years: "2y" and
// "2 years" are 24, "1.5y" 18.
func ParseMonths(s string) (int, error) {
	typed := strings.TrimSpace(s)
	if m := monthsRe.FindStringSubmatch(typed); m != nil {
		return ParseWhole(m[1])
	}
	m := yearsRe.FindStringSubmatch(typed)
	if m == nil {
		return ParseWhole(typed)
	}
	r, _, _, err := solve(m[1], decimalNumber)
	if err != nil {
		return 0, sumError(typed, "a whole number", err)
	}
	if !r.Mul(r, big.NewRat(12, 1)).IsInt() {
		return 0, fmt.Errorf("%q is not a whole number of months", typed)
	}
	return ParseWhole(r.Num().String())
}
