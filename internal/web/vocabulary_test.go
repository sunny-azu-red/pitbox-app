package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// TestVocabulary keeps the words Pitbox settled on (docs/conventions.md,
// "Words"): one name for each thing, in the pages, the messages, the code's
// comments and the docs. Each retired form says what to write instead.
func TestVocabulary(t *testing.T) {
	retired := []struct {
		re      string
		use     string
		uiOnly  bool   // templates only (not Go, JavaScript or docs)
		allowIn string // a file where it is right
		unless  string // a match that contains it is right
	}{
		{re: `\b[Oo]n stock\b`, use: `"in stock"`},
		{re: `in stock: \{\{|"in stock: "`, use: `the stock badge ({{template "stock-badge"}}): "3 pcs in stock"`},
		{re: `\b(Correction|Counted)\b`, use: `"Adjusted" (the kind's label; "adjustment" in a sentence)`},
		{re: `Initial stock`, use: `"Starting stock"`},
		{re: `\b[1-9][0-9]*x\b`, use: `"N pcs" (FormatQuantity)`},
		{re: `>\s*Everything\s*<|"Everything"|Everything (→|›|\{\{icon)`, use: `"All types", "All activity ›"`},
		{re: `\bTo buy\b`, use: `"Shopping list"`},
		{re: `\bsuggested (→|›|\{\{icon)`, use: `"All low stock ›" (the dashboard's card), "N suggestions" (on the shopping page)`},
		{re: `\bNew (item|vehicle|service kit|kit)\b`, use: `"Add item", "Add vehicle", "Add kit"`},
		{re: `Create a kit|Create a (<strong>)?service kit`, use: `"Add kit" ("Add a kit" in a sentence)`},
		{re: `[Dd]o this service`, use: `"Log service" (the kit page's button too)`},
		{re: `take parts from stock|Delete &amp; return parts|Delete & return parts`, use: `"Save service" and "Delete": the header line, Delete's tooltip and the message say what happens to the parts`},
		{re: `Something went wrong`, use: `what happened and what to do: "Pitbox hit an error. Try again."`},
		{re: `\bService log\b`, use: `"Service history"`},
		{re: `[Rr]unning low`, use: `"Low stock"`},
		{re: `\b[Dd]earer\b`, use: `"pricier" (an item's Prices by shop)`},
		{re: `Below minimum of`, use: `"Below the minimum of" (the stock badge's words)`},
		{re: `"Short for "\s*\+`, use: `stock.ShortNote: "Short for the Air Filter kit" (what needs it; its vehicle is a chip, never text)`},
		{re: `since you opened this`, use: `"since you opened it"`},
		{re: `aria-label="Kind"`, use: `"Type"`, uiOnly: true},
		{re: `Activity log`, use: `"Activity"`},
		{re: `Save changes`, use: `"Save <thing>"`},
		{re: `\bparts? (is |are )?short\b|\b\d+ short\b|"part"\}\} short`, use: `"missing": "1 part missing", "2 parts are missing from stock" (only a shopping reason says "Short for the Air Filter kit")`},
		{re: `Add (\{\{\.\}\} |[0-9]+ )?missing\b`, use: `"Add to shopping list" (what is missing is said beside it)`},
		{re: `\bWhat was done\b`, use: `"Work performed"`},
		// "Has a warranty" is the vehicle form's box (one that has ended too).
		{re: `\b([Ii]n|[Hh]as|[Oo]ut of) warranty\b|[Ww]arranty (expired|active|valid)\b`, use: `"Under warranty", "Warranty ends soon", "Warranty ended" (the warranty badge's words)`},
		{re: `Other items`, use: `"General": an item list heads a vehicle's items "For KTM 390", then "General" (docs/design.md, Item lists)`},
		{re: `[Ff]ocus mode|My [Gg]arage|>\s*Show all\s*<|Stop working on`, use: `"Working on X" (the bar), "Work on" (the chips), "All vehicles" (to stop)`},
		{re: `placeholder="optional"|\(optional\)</h2>`, use: "a red star on required fields instead", uiOnly: true},
		{re: `\b(Preferences|Configuration|Options) page\b|>\s*(Preferences|Configuration)\s*<`, use: `"Settings" (the page and its gear; Appearance is the device's palette)`},
		{re: `data-confirm`, use: `the "confirm-dialog" partial (a <dialog> opened with commandfor)`, uiOnly: true},
		// Asking first; the photo's viewer (item_show.html) asks nothing.
		{re: `<button[^>]*command="show-modal"`, use: "nothing: it can be undone. Only permanent deletes ask", uiOnly: true, allowIn: "trash.html", unless: `commandfor="photo-view"`},
		{re: `>\s*(Something new|Item in stock)\s*<`, use: `"Item": one field that suggests your stock and takes anything else as something new`, uiOnly: true},
		{re: `<noscript`, use: "nothing: JavaScript is assumed", uiOnly: true},
		{re: `[Ii]ntermediate schedule|services in between|[Hh]alf-way|[Hh]alf service|at thirds`, use: `"halfway service" (a kit's one halfway between full ones; "Halfway" for the kind)`},
		{re: `\b[Ii]ntermediates?\b`, use: `"halfway service", "Halfway" (the kind; kit_tier 'halfway'): "intermediate" sounded too close to "inspection"`},
		{re: `this many months|every X (km|mi) / months`, use: `a kit's "interval": its "distance or time"`},
		{re: `<label for="interval_months">Months<|<h2>Schedule</h2>`, use: `"Time (months)", in the kit form's "Interval" section`, uiOnly: true},
		{re: `\b[Ll]ate\b`, use: `"overdue": "300 km overdue", "done overdue", "how overdue"`},
		{re: `style="[^"{]*[0-9](px|rem|em)\b`, use: "a class in app.css (whole pixels, no lengths inline)", uiOnly: true},
		// A ride is a trip ("topped up after the trip"); a dealer's isn't.
		{re: `\b[Tt]rips? (to|at)\b|\b[Aa]ppointments?\b`, use: `"visit": a vehicle's services on one day at one workshop`},
		// A kit's "Done at 12 000 km" is its reading, not who did it.
		{re: `for="workshop">\s*(Shop|Done at|Location)\b|<dt>\s*Done at\s*</dt>`, use: `"Workshop" (who did a service)`, uiOnly: true},
		{re: `Nothing logged yet`, use: `"No services logged yet"`},
		{re: `\bCreated (kit|item|vehicle|service)\b|\bPhoto saved\b|Added to the shopping list`, use: `the verb, then the thing: "Added X", "Saved the photo of X", "Added X to the shopping list"`},
		{re: `(Manage|All) (→|›|\{\{icon)`, use: `where the link goes: "All services ›", "All activity ›"`},
		{re: `Full history|History of `, use: `"Activity": an item's stock changes too ("All activity ›", "X activity"); History is a kit's services`},
		{re: `[Ss]tock history|Its history (stays|is kept)`, use: `"stock changes": History is a kit's services`},
		{re: `\}\}(Never( done)?|Not done yet)\{\{`, use: `kitView.NotDone: "Not done yet", and "Never done" once it is archived`, uiOnly: true},
		{re: `[→←]\s*<|>\s*[→←]`, use: `the chevron, as everywhere: {{icon "chevron-right"}}`, uiOnly: true},
		{re: `>\s*Update( vehicle| odometer)?\s*<`, use: `"Save <thing>": "Save vehicle", "Save odometer"`, uiOnly: true},
		{re: `>\s*(Home|Cart|Menu)\s*<`, use: `the tab bar's "Dash", "Shop", "More"`, uiOnly: true},
		{re: `\b[0-9]+ (km|mi|days?) over\b`, use: `"overdue": "300 km overdue"`},
		{re: `\b[Nn]o services (yet|since|for this)\b`, use: `"No services logged yet", "No services logged since you bought it"`},
		{re: `greater than zero|greater than 0`, use: `"must be more than 0"`},
		{re: `\bcannot\b`, use: `"can't"`},
		{re: `[Ee]nter (an amount other|more) than 0`, use: `the field's name: "Amount bought must be more than 0" (stock.ZeroAmount)`},
		{re: `Check the SKU rows`, use: `"Check the highlighted rows"`},
		{re: `Nothing in stock for this`, use: `the vehicle's name: "Nothing in stock for KTM 390"`},
		{re: `No services logged for this|No activity for this`, use: `the vehicle's name: "No services logged for KTM 390 yet"`},
		{re: `[Mm]inimum quantity`, use: `the field's name: "Keep at least"`},
		{re: `\b[Ss]hopping[- ]entr(y|ies)\b|(\w+ )?\blist entr(y|ies)\b`, use: `"shopping list entry"`, unless: "hopping list entr"},
		{re: `[Vv]iew service\b`, use: `"Open service"`},
		{re: `(changes|change) are kept\b`, use: `"Its stock changes stay"`},
		{re: `Nothing matches th(e|is)`, use: `"Nothing matches", and what to try under it`},
		{re: `No (service kits|part numbers) yet`, use: `"No kits yet", "No SKUs yet"`},
		{re: `"Restore "\s*\+[^+]+\+\s*" to |Restore this (item|vehicle|kit) to change`, use: `"X is archived; restore it first."`},
		{re: `/vehicles\b`, use: `"/garage": the Garage is the place, and its vehicles' pages are under it`},
		{re: `nav's Vehicles|Vehicles (page|list|card|panel)\b`, use: `"Garage" (the page, the menu's entry, the dashboard's card)`},
		{re: `Short for %s: `, use: `stock.ShortNote: "Short for the Air Filter kit" (its vehicle is a chip, never text)`},
	}
	// A link's text starts with a capital, also mid-sentence.
	lowerClear := regexp.MustCompile(`\bclear filters\b`)

	var files []string
	add := func(pattern string) {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range matches {
			if !strings.HasSuffix(m, "_test.go") {
				files = append(files, m)
			}
		}
	}
	add("templates/*.html")
	add("templates/*/*.html")
	add("static/app.js")
	add("*.go")
	add("../stock/*.go")
	add("../store/*.go")
	add("../../docs/user-guide.md")
	add("../../README.md")
	if len(files) < 30 {
		t.Fatalf("found only %d files to check", len(files))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		isTemplate := strings.HasSuffix(f, ".html")
		for _, r := range retired {
			if (r.uiOnly && !isTemplate) || filepath.Base(f) == r.allowIn {
				continue
			}
			re := regexp.MustCompile(r.re)
			for _, loc := range re.FindAllStringIndex(text, -1) {
				if strings.HasPrefix(text[loc[0]:], "Counted in") {
					continue // the item form's unit label
				}
				if r.unless != "" && strings.Contains(text[loc[0]:loc[1]], r.unless) {
					continue
				}
				line := strings.Count(text[:loc[0]], "\n") + 1
				t.Errorf("%s:%d: %q: write %s", f, line, text[loc[0]:loc[1]], r.use)
			}
		}
		if isTemplate {
			for _, loc := range lowerClear.FindAllStringIndex(text, -1) {
				t.Errorf("%s:%d: %q: write \"Clear filters\"", f, strings.Count(text[:loc[0]], "\n")+1, text[loc[0]:loc[1]])
			}
		}
	}
}

// An × removes, closes or clears: it is always in a button or a link, never
// a sign beside words ("× 2 parts missing" read as a clear button).
func TestCrossIsAnAction(t *testing.T) {
	files, _ := filepath.Glob("templates/*/*.html")
	open := regexp.MustCompile(`</?(button|a)\b`)
	n := 0
	for _, f := range append(files, "templates/layout.html") {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		text := string(b)
		for i := 0; ; n++ {
			at := strings.Index(text[i:], `{{icon "x"}}`)
			if at < 0 {
				break
			}
			i += at + 1
			tags := open.FindAllString(text[:i], -1)
			if len(tags) == 0 || strings.HasPrefix(tags[len(tags)-1], "</") {
				t.Errorf("%s:%d: an × that isn't in a button or a link", f, strings.Count(text[:i], "\n")+1)
			}
		}
	}
	for _, level := range []stock.StockLevel{stock.LevelOut, stock.LevelShort, stock.LevelLow, stock.LevelOK} {
		if (stockBadge{Level: level}).Icon() == "x" {
			t.Errorf("the stock badge for %q has an ×", level)
		}
	}
	if n == 0 {
		t.Error("no × found: is the icon still \"x\"?")
	}
}
