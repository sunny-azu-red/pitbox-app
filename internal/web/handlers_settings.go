package web

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

// The Settings page (stock.Settings): one form, its sections from the
// widest reach to the narrowest (units and formats, lists, then stock,
// services and the warranty, in the nav's order), every field with its
// "?" and, when it differs from its default, a tinted box and a ↺ showing
// the default. settingDefs is the one list of the fields:
// TestSettingsComplete checks it against the settings table.

// settingKind is how a setting is entered.
type settingKind string

const (
	settingText   settingKind = "text"
	settingNumber settingKind = "number" // a whole number
	settingSelect settingKind = "select"
	settingList   settingKind = "list" // one per line
)

// settingDef is one field of the Settings page: its column and form name,
// its label, its "?", how it is entered, and how it reads and writes a
// stock.Settings.
type settingDef struct {
	Name  string
	Label string
	// Unit, for a number: "days", "%", "km" or "mi".
	Unit string
	// Bare leaves the unit out of a label that says it already.
	Bare bool
	Tip  string
	Kind settingKind
	Span string // "", "span-2" or "span-all" (Forms rules: 4, 2 or 1 a row)
	// Example, for a box that can be empty: its placeholder.
	Example string
	// get writes the setting as its box holds it; set reads it from the
	// box into a Settings, saying what is wrong ("" when nothing).
	get func(stock.Settings) string
	set func(*stock.Settings, string) string
	// shown is the default as people read it, for the ↺ ("EUR", "10%") and
	// its title ("Reset to the 14 built-in categories"); short is the ↺'s
	// own text when shown is long.
	shown func(stock.Settings) (short, long string)
	// options, for a select: the values and what each reads.
	options func() []settingOption
}

// settingOption is one choice of a select.
type settingOption struct{ Value, Label string }

// settingSection is a section of the page: its heading ("" for the first,
// which has none) and note.
type settingSection struct {
	Title string
	Note  string
	Names []string
}

var settingSections = []settingSection{
	{Names: []string{"currency", "number_format", "date_format", "days_ago", "months_up_to", "dashboard_recent"}},
	{Title: "Lists", Note: "How many rows the longer lists show at once. Fewer loads faster on a phone.",
		Names: []string{"item_history", "services_page_size", "vehicle_services", "activity_page_size"}},
	{Title: "Stock", Note: "Part number links, best-before warnings and the categories the item form offers.",
		Names: []string{"sku_search_url", "sku_search_prefix", "expiring_days", "categories"}},
	{Title: "Quick + and −", Note: "How much a stock row's + and − add or take, by what the item is counted in. Items in US units have steps of their own.",
		Names: []string{"quick_step_piece", "quick_step_ml", "quick_step_g", "quick_step_fl_oz", "quick_step_oz"}},
	{Title: "Services", Note: "When a kit's next service shows Due soon, and the names its forms offer. Overdue always starts at the limit itself.",
		Names: []string{"due_soon_days", "due_soon_percent", "due_soon_min_km", "due_soon_min_mi", "work_names"}},
	{Title: "Warranty", Note: "When a warranty shows Ends soon, and how overdue a service it asks for may be before it's lost. " +
		"Changing these checks every vehicle again at once. The grace is applied, never shown: pages aim at the limit itself, since a dealer may not give it.",
		Names: []string{"warranty_soon_km", "warranty_soon_mi", "warranty_soon_days", "warranty_grace_percent", "warranty_grace_cap_days"}},
}

// textSetting is a setting typed as text.
func textSetting(name, label, tip, span string, p func(*stock.Settings) *string, shown func(string) string) settingDef {
	return settingDef{Name: name, Label: label, Tip: tip, Kind: settingText, Span: span,
		get: func(s stock.Settings) string { return *p(&s) },
		set: func(s *stock.Settings, v string) string { *p(s) = v; return "" },
		shown: func(s stock.Settings) (string, string) {
			v := shown(*p(&s))
			return v, v
		},
	}
}

// numberSetting is a whole number, in unit, read as any other whole number
// box is ("1 000", "1k": parseOptInt); one in km or mi takes its unit too
// ("1000 km": stock.ParseDistance).
func numberSetting(name, label, unit, tip, span string, p func(*stock.Settings) *int) settingDef {
	return settingDef{Name: name, Label: label, Unit: unit, Tip: tip, Kind: settingNumber, Span: span,
		get: func(s stock.Settings) string { return strconv.Itoa(*p(&s)) },
		set: func(s *stock.Settings, v string) string {
			read := stock.ParseWhole
			if u := stock.DistanceUnit(unit); u.Valid() {
				read = func(v string) (int, error) { return stock.ParseDistance(v, u, "setting") }
			}
			n, err := optInt(v, read)
			if err != nil || n == nil {
				return "Enter a whole number"
			}
			*p(s) = *n
			return ""
		},
		shown: func(s stock.Settings) (string, string) {
			n := *p(&s)
			switch unit {
			case "days":
				return stock.FormatInt(n), plural(n, "day")
			case "months":
				return stock.FormatInt(n), plural(n, "month")
			case "%":
				return strconv.Itoa(n) + "%", strconv.Itoa(n) + "%"
			case "km", "mi":
				return stock.FormatInt(n), stock.FormatDistance(n, stock.DistanceUnit(unit))
			}
			return stock.FormatInt(n), stock.FormatInt(n)
		},
	}
}

// listSetting is a list, one per line.
func listSetting(name, label, tip, what string, p func(*stock.Settings) *[]string) settingDef {
	return settingDef{Name: name, Label: label, Tip: tip, Kind: settingList, Span: "span-all",
		get: func(s stock.Settings) string { return strings.Join(*p(&s), "\n") },
		set: func(s *stock.Settings, v string) string { *p(s) = strings.Split(v, "\n"); return "" },
		shown: func(s stock.Settings) (string, string) {
			return "built-in", fmt.Sprintf("the %d built-in %s", len(*p(&s)), what)
		},
	}
}

// spanning returns d taking span columns of its row.
func (d settingDef) spanning(span string) settingDef {
	d.Span = span
	return d
}

// bare returns d with its label as it is, without its unit.
func (d settingDef) bare() settingDef {
	d.Bare = true
	return d
}

// example returns d with a placeholder, for a box that can be empty.
func (d settingDef) example(text string) settingDef {
	d.Example = text
	return d
}

// selectSetting is one of a few choices.
func selectSetting(name, label, tip string, p func(*stock.Settings) *string, options func() []settingOption) settingDef {
	label1 := func(v string) string {
		for _, o := range options() {
			if o.Value == v {
				return o.Label
			}
		}
		return v
	}
	return settingDef{Name: name, Label: label, Tip: tip, Kind: settingSelect, options: options,
		get: func(s stock.Settings) string { return *p(&s) },
		set: func(s *stock.Settings, v string) string { *p(s) = v; return "" },
		shown: func(s stock.Settings) (string, string) {
			l := label1(*p(&s))
			return l, l
		},
	}
}

// same is the text itself, or "none" for nothing.
func same(v string) string {
	if v == "" {
		return "none"
	}
	return v
}

var settingDefs = []settingDef{
	textSetting("currency", "Currency",
		"Shown with every price and total. Only a label: prices stay as typed, nothing is converted. Up to 10 characters, such as LEI, €, USD.",
		"", func(s *stock.Settings) *string { return &s.Currency }, same),
	selectSetting("number_format", "Numbers",
		"Thousands and decimals on every page. Forms take a dot as the decimal mark, and a comma too, except with 1,500.50, where a comma groups thousands. The CSV exports' number columns always write 1500.50 (their display columns follow this).",
		func(s *stock.Settings) *string { return (*string)(&s.NumberFormat) },
		func() []settingOption {
			var o []settingOption
			for _, f := range stock.NumberFormats {
				o = append(o, settingOption{string(f), f.Example()})
			}
			return o
		}),
	// A label is short enough to stand on one line with its reset link beside
	// it: the "?" says the rest.
	// Three in the first row: Dates takes two columns (Forms rules).
	selectSetting("date_format", "Dates",
		"Every date the pages show. Date boxes follow your browser's own format, and the exports write 2026-01-02.",
		func(s *stock.Settings) *string { return &s.DateFormat },
		func() []settingOption {
			var o []settingOption
			for _, f := range stock.DateFormats {
				o = append(o, settingOption{f, stock.DateExample(f)})
			}
			return o
		}).spanning("span-2"),
	numberSetting("days_ago", "“Days ago” up to", "days",
		"Dates this many days back or fewer read as “3 days ago”, today and yesterday as words. 0 shows every date in full.",
		"", func(s *stock.Settings) *int { return &s.DaysAgo }).bare(),
	numberSetting("months_up_to", "“Months” up to", "months",
		"Times up to this long read in months (“18 months”), longer ones in years (“2.5 years”). Whole years always read as years. Forms take months either way.",
		"", func(s *stock.Settings) *int { return &s.MonthsUpTo }).bare(),
	numberSetting("dashboard_recent", "Recent changes on the dashboard", "",
		"How many of the latest stock changes the dashboard shows, from 1 to 50.",
		"span-2", func(s *stock.Settings) *int { return &s.DashboardRecent }),
	numberSetting("item_history", "Changes per item", "",
		"The changes an item's page shows, newest first, from 10 to 1 000. Older ones are under All activity.",
		"", func(s *stock.Settings) *int { return &s.ItemHistory }),
	numberSetting("services_page_size", "Visits per page", "",
		"Visits on one page of Service history (Services), and of Previous owners under it, the older ones behind Older, from 10 to 1 000. A visit is a vehicle's services on one day at one workshop.",
		"", func(s *stock.Settings) *int { return &s.ServicesPageSize }),
	numberSetting("vehicle_services", "Visits per vehicle", "",
		"The latest visits in a vehicle's Service history card, and in its Previous owners card, from 1 to 100. The rest are under All services.",
		"", func(s *stock.Settings) *int { return &s.VehicleServices }),
	numberSetting("activity_page_size", "Activity per page", "",
		"Stock changes on one Activity page, the older ones behind Older, from 10 to 1 000.",
		"", func(s *stock.Settings) *int { return &s.ActivityPageSize }),
	textSetting("sku_search_url", "Part number search",
		"Where a part number links to: {q} is where the number goes, and an item's brand goes in with it. Any http(s) address with one {q}, such as https://www.ebay.com/sch/i.html?_nkw={q}.",
		"span-2", func(s *stock.Settings) *string { return &s.SKUSearchURL }, func(v string) string {
			if v == stock.DefaultSKUSearchURL {
				return "Google"
			}
			return v
		}),
	textSetting("sku_search_prefix", "Search prefix",
		"Added to every part number search, to narrow it to a country or a shop.",
		"", func(s *stock.Settings) *string { return &s.SKUSearchPrefix }, same).example("e.g. site:ro"),
	numberSetting("expiring_days", "Expiring soon", "days",
		"Items in stock this close to their best-before date get an amber Expires badge and are on the dashboard's Expiring card and in the Expiring filter. An item with nothing left has nothing to expire.",
		"", func(s *stock.Settings) *int { return &s.ExpiringDays }),
	listSetting("categories", "Categories offered",
		"Offered as you type an item's category, after the ones in use. One per line. Removing one here changes no item, and categories in use are always offered.",
		"categories", func(s *stock.Settings) *[]string { return &s.Categories }),
	// Five in the section: Pieces two columns with the metric two, then
	// the US two, two columns each (Forms rules).
	numberSetting("quick_step_piece", "Pieces", "pcs",
		"What + and − change for an item counted in pieces.",
		"span-2", func(s *stock.Settings) *int { return &s.StepPiece }),
	numberSetting("quick_step_ml", "Volume", "ml",
		"What + and − change for a volume in ml and L. A multiple of 10 ml keeps a stock shown in L reading in L (1.5 L, then 1.4 L).",
		"", func(s *stock.Settings) *int { return &s.StepML }),
	numberSetting("quick_step_g", "Weight", "g",
		"What + and − change for a weight in g and kg. A multiple of 10 g keeps a stock shown in kg reading in kg.",
		"", func(s *stock.Settings) *int { return &s.StepGram }),
	numberSetting("quick_step_fl_oz", "Volume, US", "fl oz",
		"What + and − change for a volume in fl oz, qt and gal. A multiple of 8 fl oz (a quarter of a qt) keeps a stock shown in qt reading in qt (5 qt, then 4.75 qt); 4 fl oz would turn it into 156 fl oz.",
		"span-2", func(s *stock.Settings) *int { return &s.StepFlOz }),
	numberSetting("quick_step_oz", "Weight, US", "oz",
		"What + and − change for a weight in oz and lb. A multiple of 4 oz (a quarter of a lb) keeps a stock shown in lb reading in lb.",
		"span-2", func(s *stock.Settings) *int { return &s.StepOz }),
	numberSetting("due_soon_days", "Due soon", "days",
		"A service due by date shows Due soon this many days ahead, but never more than half the kit's months, so a monthly kit isn't soon right away. On a kit with a halfway service, the full one comes next once it is due soon, even in place of an overdue halfway one: on a 12-month kit, more than 91 days makes that start earlier than usual.",
		"", func(s *stock.Settings) *int { return &s.DueSoonDays }),
	numberSetting("due_soon_percent", "Due soon", "%",
		"A service due by reading shows Due soon within this share of the kit's distance (10% is 1 000 km before a 10 000 km service, or 600 mi before 6 000 mi), never more than half of it. On a kit with a halfway service, the full one comes next once it is due soon, even in place of an overdue halfway one: more than 25% makes that start earlier than usual.",
		"", func(s *stock.Settings) *int { return &s.DueSoonPercent }),
	numberSetting("due_soon_min_km", "…but at least", "km",
		"For a vehicle in km, the reading's Due soon never starts closer than this, so a short interval doesn't turn Due soon only at the last moment.",
		"", func(s *stock.Settings) *int { return &s.DueSoonMinKm }),
	numberSetting("due_soon_min_mi", "…but at least", "mi",
		"The same for a vehicle in mi.",
		"", func(s *stock.Settings) *int { return &s.DueSoonMinMi }),
	listSetting("work_names", "Work names offered",
		"Offered for a kit's name and a service's Work performed, after the ones in use. One per line. Removing one here changes no kit or service.",
		"names", func(s *stock.Settings) *[]string { return &s.WorkNames }),
	numberSetting("warranty_soon_km", "Ends soon", "km",
		"For a vehicle in km, the warranty shows Ends soon this close to its end reading.",
		"", func(s *stock.Settings) *int { return &s.WarrantySoonKm }),
	numberSetting("warranty_soon_mi", "Ends soon", "mi",
		"The same for a vehicle in mi.",
		"", func(s *stock.Settings) *int { return &s.WarrantySoonMi }),
	// Five in the section: three a row (this one two columns), then the
	// two Grace fields two columns each (Forms rules).
	numberSetting("warranty_soon_days", "Ends soon", "days",
		"The warranty shows Ends soon this many days before its end date.",
		"span-2", func(s *stock.Settings) *int { return &s.WarrantySoonDays }),
	numberSetting("warranty_grace_percent", "Grace", "%",
		"How far past its reading or its time a service the warranty asks for still keeps it, and how far past the break-in's a service still counts as the break-in: 10% is 100 km on a break-in at 1 000 km, or 60 mi at 600 mi, and 18 days on 6 months. Dealers allow about 10%; some terms state none, so 0 is the strict choice.",
		"span-2", func(s *stock.Settings) *int { return &s.GracePercent }),
	numberSetting("warranty_grace_cap_days", "Grace cap", "days",
		"The most days past a time limit the warranty forgives: Grace's % of the time, at most this many. 30 keeps a month on a yearly service or longer, while a 3-month break-in gets 9 days.",
		"span-2", func(s *stock.Settings) *int { return &s.GraceCapDays }),
}

// settingByName returns the field named name.
func settingByName(name string) settingDef {
	for _, d := range settingDefs {
		if d.Name == name {
			return d
		}
	}
	panic("no setting " + name)
}

// settingField is a field as the page shows it.
type settingField struct {
	settingDef
	Value   string // what its box holds
	Default string // its default as its box would hold it (data-default)
	Short   string // the ↺'s text: the default
	Long    string // the ↺'s title: "Reset to …"
	Changed bool
	Options []settingOption
}

// TipText is the field's "?".
func (f settingField) TipText() string { return f.Tip }

// Required reports whether the field can't be left empty: every number,
// and every text but the search prefix.
func (f settingField) Required() bool {
	return f.Kind == settingNumber || (f.Kind == settingText && f.Name != "sku_search_prefix")
}

// LabelText is the label with its unit: "Due soon (days)".
func (f settingField) LabelText() string {
	if f.Unit == "" || f.Bare {
		return f.Label
	}
	return f.Label + " (" + f.Unit + ")"
}

// settingSectionView is a section with its fields.
type settingSectionView struct {
	Title, Note string
	Fields      []settingField
	Changed     int
}

// settingsPage is the Settings page.
type settingsPage struct {
	Sections []settingSectionView
	Version  int
	FormKey  string
	Errors   stock.Errors
	Stale    *staleNote
	Back     string
	Changed  int // fields whose box differs from its default: Reset all shows
}

// sameSetting reports whether two box values are the same setting: text
// trimmed, a list by its lines (trimmed, blank ones left out).
func sameSetting(kind settingKind, a, b string) bool {
	if kind == settingList {
		return slices.Equal(listLines(a), listLines(b))
	}
	return strings.TrimSpace(a) == strings.TrimSpace(b)
}

func listLines(v string) []string {
	var out []string
	for _, l := range strings.Split(v, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// newSettingsPage lays out the page with values: each box as it holds it,
// the saved settings or what was typed.
func newSettingsPage(values map[string]string) settingsPage {
	def := stock.DefaultSettings()
	p := settingsPage{Errors: stock.Errors{}}
	for _, sec := range settingSections {
		sv := settingSectionView{Title: sec.Title, Note: sec.Note}
		for _, name := range sec.Names {
			d := settingByName(name)
			short, long := d.shown(def)
			f := settingField{settingDef: d, Value: values[name], Default: d.get(def), Short: short, Long: "Reset to " + long}
			f.Changed = !sameSetting(d.Kind, f.Value, f.Default)
			if d.options != nil {
				f.Options = d.options()
			}
			if f.Changed {
				sv.Changed++
			}
			sv.Fields = append(sv.Fields, f)
		}
		p.Changed += sv.Changed
		p.Sections = append(p.Sections, sv)
	}
	return p
}

// settingValues are the boxes of saved settings.
func settingValues(set stock.Settings) map[string]string {
	v := map[string]string{}
	for _, d := range settingDefs {
		v[d.Name] = d.get(set)
	}
	return v
}

func (s *Server) settingsEdit(w http.ResponseWriter, r *http.Request) error {
	set, err := s.store.GetSettings(r.Context())
	if err != nil {
		return err
	}
	p := newSettingsPage(settingValues(set))
	p.Version, p.FormKey = set.Version, newFormKey()
	p.Back = s.formBack(r, "/")
	s.renderSettings(w, r, http.StatusOK, p)
	return nil
}

func (s *Server) settingsUpdate(w http.ResponseWriter, r *http.Request) error {
	if err := parseForm(w, r); err != nil {
		return err
	}
	key := parseFormKey(r)
	page := "/settings"
	if back := postedBack(r, "/"); back != "/" {
		page = withBack(page, back) // Cancel still goes where it did
	}
	settingsPath := func(int64) string { return page }
	// Saved already comes first: the first save moved the version on.
	if done, err := s.savedBefore(w, r, key, store.WhatSettings, settingsPath, page); done || err != nil {
		return err
	}
	values := map[string]string{}
	in := stock.SettingsInput{FormKey: key}
	in.Version = parseVersion(r)
	errs := stock.Errors{}
	checkFormKey(errs, key)
	for _, d := range settingDefs {
		v := r.PostFormValue(d.Name)
		if d.Kind != settingList {
			v = strings.TrimSpace(v)
		}
		values[d.Name] = v
		if msg := d.set(&in.Settings, v); msg != "" {
			errs.Add(d.Name, msg)
		}
	}
	for k, v := range in.Validate() {
		if _, bad := errs[k]; !bad {
			errs.Add(k, v)
		}
	}
	var stale *staleNote
	if !errs.Any() {
		set, err := s.store.UpdateSettings(r.Context(), in)
		if err == nil {
			stock.UseSaved(set)
			s.redirect(w, r, page, "Saved settings")
			return nil
		}
		if s.savedAlready(w, r, err, settingsPath, page) {
			return nil
		}
		if stale = staleForm(err, page); stale == nil && !formConflict(errs, err) {
			return err
		}
	}
	p := newSettingsPage(values)
	p.Version, p.FormKey, p.Errors, p.Stale = in.Version, key, errs, stale
	p.Back = postedBack(r, "/")
	s.renderSettings(w, r, http.StatusUnprocessableEntity, p)
	return nil
}

func (s *Server) renderSettings(w http.ResponseWriter, r *http.Request, status int, p settingsPage) {
	s.render(w, r, status, "settings", View{Title: "Settings", Nav: "settings", Data: p})
}
