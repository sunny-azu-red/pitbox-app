package stock

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

// NoteSep joins the reasons and the user's own words in a shopping list
// entry's note, as a suggestion shows its reasons.
const NoteSep = " · "

// shortFor starts every reason a part is on the shopping list for a kit or
// a service (ShortNote).
const shortFor = "Short for the "

// belowMinimum starts the reason of an item below its Keep at least.
const belowMinimum = "Below the minimum of "

// belowMinimumRe is that reason whole (Item.Qty): one with more words in it
// is the user's.
var belowMinimumRe = regexp.MustCompile(`^` + belowMinimum + `\d\P{L}*(pcs|ml|L|g|kg|fl oz|qt|gal|oz|lb)$`)

// ShortNote is the reason a part goes on the shopping list: "Short for the
// Air Filter kit", "Short for the Oil change service", or, needed by
// several, "Short for the Air Filter, Coolant and Winter kits". It names
// what needs the part, never its vehicle: the list shows that as a chip,
// so two vehicles' kits of one name are said once. The noun (kit, service)
// is left out when a name ends with it already ("Short for the Oil
// service", not "… Oil service service").
func ShortNote(noun string, names ...string) string {
	var said, bare []string // the names, and without the noun
	for _, n := range names {
		// "Winter" and "Winter kit" read the same with the noun after them.
		if n = strings.TrimSpace(n); n != "" && !containsFold(bare, withoutNoun(n, noun)) {
			said, bare = append(said, n), append(bare, withoutNoun(n, noun))
		}
	}
	switch len(said) {
	case 0:
		return "Short for a " + noun
	case 1:
		if strings.HasSuffix(strings.ToLower(said[0]), noun) {
			return shortFor + said[0]
		}
		return shortFor + said[0] + " " + noun
	}
	last := len(bare) - 1
	return shortFor + strings.Join(bare[:last], ", ") + " and " + bare[last] + " " + noun + "s"
}

// TidyShortNotes says once, in a saved note, what the item is short for:
// "Short for the A kit · sintered · Short for the B and A kits", as the list
// adds one reason after another, becomes "Short for the A and B kits ·
// sintered". kits are the kits' names: one may have a comma or an "and" of
// its own. Of two minimums (Keep at least was changed) the last one added
// stays, in the first one's place. A note with one reason, or none, isn't
// changed.
func TidyShortNotes(note string, kits []string) string {
	parts := strings.Split(note, NoteSep)
	first := -1
	for i := 0; i < len(parts); i++ {
		switch {
		case !belowMinimumRe.MatchString(parts[i]):
		case first < 0:
			first = i
		default:
			parts[first] = parts[i]
			parts = slices.Delete(parts, i, i+1)
			i--
		}
	}
	for _, noun := range []string{"kit", "service"} {
		var known, names []string
		if noun == "kit" {
			for _, k := range kits {
				known = append(known, withoutNoun(strings.TrimSpace(k), noun))
			}
		}
		// A name alone in a reason of its own is known too, a service's.
		for _, p := range parts {
			if rest, ok := strings.CutPrefix(p, shortFor); ok && withoutNoun(rest, noun) != rest {
				known = append(known, withoutNoun(rest, noun))
			}
		}
		at := []int{}
		for i, p := range parts {
			if n := shortNames(p, noun, known); n != nil {
				at, names = append(at, i), append(names, n...)
			}
		}
		if len(at) < 2 {
			continue
		}
		// One name in two spellings stays as it was first written.
		if note := ShortNote(noun, names...); !strings.EqualFold(note, parts[at[0]]) {
			parts[at[0]] = note
		}
		for _, i := range slices.Backward(at[1:]) {
			parts = slices.Delete(parts, i, i+1)
		}
	}
	return strings.Join(parts, NoteSep)
}

// shortNames are the names in one ShortNote of noun; nil when text isn't.
func shortNames(text, noun string, known []string) []string {
	rest, ok := strings.CutPrefix(text, shortFor)
	if !ok {
		return nil
	}
	if several, ok := strings.CutSuffix(rest, " "+noun+"s"); ok {
		if names := splitNames(several, known); names != nil {
			return names
		}
	}
	if one := withoutNoun(rest, noun); one != rest {
		return []string{one}
	}
	return nil
}

// splitNames undoes "A, B and C": of the ways to cut it, the one that makes
// the most names in known, then the fewest others, and then the most names.
// nil without an " and ".
func splitNames(s string, known []string) []string {
	const and, comma = " and ", ", "
	unknown := func(names []string) (n int) {
		for _, name := range names {
			if !containsFold(known, name) {
				n++
			}
		}
		return n
	}
	better := func(a, b []string) bool {
		if b == nil {
			return true
		}
		ua, ub := unknown(a), unknown(b)
		return cmp.Or(cmp.Compare(len(a)-ua, len(b)-ub), cmp.Compare(ub, ua), cmp.Compare(len(a), len(b))) > 0
	}
	// The best way to cut what is before each comma, a longer one each time.
	list := func(s string) []string {
		pieces := strings.Split(s, comma)
		best := make([][]string, len(pieces)+1)
		best[0] = []string{}
		for end := 1; end <= len(pieces); end++ {
			for start := range end {
				names := append(slices.Clone(best[start]), strings.Join(pieces[start:end], comma))
				if better(names, best[end]) {
					best[end] = names
				}
			}
		}
		return best[len(pieces)]
	}
	var best []string
	for i := len(s); ; {
		i = strings.LastIndex(s[:i], and)
		if i <= 0 {
			return best
		}
		if names := append(list(s[:i]), s[i+len(and):]); better(names, best) {
			best = names
		}
	}
}

// withoutNoun is a name without the noun it ends with ("Winter kit").
func withoutNoun(name, noun string) string {
	if cut := len(name) - len(noun) - 1; cut > 0 && strings.EqualFold(name[cut:], " "+noun) {
		return strings.TrimSpace(name[:cut])
	}
	return name
}

func containsFold(list []string, s string) bool {
	return slices.ContainsFunc(list, func(l string) bool { return strings.EqualFold(l, s) })
}
