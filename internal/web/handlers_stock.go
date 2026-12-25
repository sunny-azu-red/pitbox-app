package web

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

// stockFilter is the stock page filter, kept in the URL, so every filter is
// a plain link that works without JavaScript and with Back.
type stockFilter struct {
	VehicleIDs []int64
	MatchAll   bool
	General    bool
	Query      string
	Category   string
	Low        bool
	Expiring   bool
	InStock    bool
	Archived   bool // show archived items instead of active ones
	Sort       sortOrder
	// Working is the vehicle being worked on (0 for none); never read from
	// the address.
	Working int64
	// View is how this device shows the stock (stockView), "grouped" or
	// "list": its choice, so never in the address either.
	View string
}

func parseStockFilter(q url.Values) stockFilter {
	return stockFilter{
		VehicleIDs: parseIDs(q["v"]),
		MatchAll:   q.Get("match") == "all",
		General:    q.Get("general") == "1",
		Query:      strings.TrimSpace(q.Get("q")),
		Category:   strings.TrimSpace(q.Get("cat")),
		Low:        q.Get("low") == "1",
		Expiring:   q.Get("exp") == "1",
		InStock:    q.Get("instock") == "1",
		Archived:   q.Get("archived") == "1",
		Sort:       parseStockSort(q),
	}
}

// parseStockSort reads the stock page's sort. The filter form also sends
// the order the page was showing (was_sort, was_dir): when only the key
// was changed, the new key starts in its natural direction (newest first
// for Recently changed, A to Z for Name), as a column header would.
func parseStockSort(q url.Values) sortOrder {
	o := stockSorts.parse(q)
	if was := q.Get("was_sort"); was != "" && was != o.Key && q.Get("dir") == q.Get("was_dir") {
		o.Desc = stockSorts.natural(o.Key)
	}
	return o
}

// fromFilterForm reports whether the request comes from the filter form,
// which always sends was_sort and was_dir: only the server reads them, and
// the address bar gets the filter's own, shorter URL instead.
func fromFilterForm(q url.Values) bool { return q.Has("was_sort") || q.Has("was_dir") }

// followsWorking reports whether the filter is the vehicle being worked on
// with General: what the page shows while one is.
func (f stockFilter) followsWorking() bool {
	return f.Working != 0 && !f.MatchAll && f.General && slices.Equal(f.VehicleIDs, []int64{f.Working})
}

// Narrowed reports whether anything but the vehicles narrows the stock.
func (f stockFilter) Narrowed() bool { return f.Searched() || f.Archived }

// Searched is Narrowed but for Archived, which is another list rather than
// a search in this one: its heading counts "3 items", not "3 items match".
func (f stockFilter) Searched() bool {
	return f.Query != "" || f.Category != "" || f.Low || f.Expiring || f.InStock
}

func (f stockFilter) store() store.ItemFilter {
	sf := store.ItemFilter{
		VehicleIDs: f.VehicleIDs, MatchAll: f.MatchAll, General: f.General, Query: f.Query, Category: f.Category,
		LowStock: f.Low, Expiring: f.Expiring, InStock: f.InStock, Sort: f.Sort.Key, Desc: f.Sort.Desc,
	}
	if f.Archived {
		sf.Archived = store.ArchivedOnly
	}
	return sf
}

// Values encodes the filter as query parameters.
func (f stockFilter) Values() url.Values {
	q := url.Values{}
	for _, id := range f.VehicleIDs {
		q.Add("v", strconv.FormatInt(id, 10))
	}
	set := func(k string, on bool) {
		if on {
			q.Set(k, "1")
		}
	}
	if f.MatchAll {
		q.Set("match", "all")
	}
	set("general", f.General)
	set("low", f.Low)
	set("exp", f.Expiring)
	set("instock", f.InStock)
	set("archived", f.Archived)
	if f.Query != "" {
		q.Set("q", f.Query)
	}
	if f.Category != "" {
		q.Set("cat", f.Category)
	}
	f.Sort.set(q)
	return q
}

// Encode is the query string, e.g. "v=1&low=1".
func (f stockFilter) Encode() string { return f.Values().Encode() }

// Active reports whether any narrowing filter is applied (the sort doesn't
// narrow anything, and neither does the vehicle being worked on: Clear
// filters goes back to it).
func (f stockFilter) Active() bool {
	vehicles := (len(f.VehicleIDs) > 0 || f.General) && !f.followsWorking()
	return vehicles || f.Narrowed()
}

// HasVehicle reports whether vehicle id is selected.
func (f stockFilter) HasVehicle(id int64) bool {
	for _, v := range f.VehicleIDs {
		if v == id {
			return true
		}
	}
	return false
}

// AllVehicles returns the query string without the vehicle filter, keeping
// the search, category, toggles and sort.
func (f stockFilter) AllVehicles() string {
	f.VehicleIDs, f.General, f.MatchAll = nil, false, false
	return f.Encode()
}

// Cleared returns the query string without any filter, keeping only the
// sort.
func (f stockFilter) Cleared() string {
	return stockFilter{Sort: f.Sort}.Encode()
}

// IsCategory reports whether c is the selected category. The store
// matches categories case-insensitively, and so does this.
func (f stockFilter) IsCategory(c string) bool { return strings.EqualFold(c, f.Category) }

// SortKeys are the choices of Sort by.
func (f stockFilter) SortKeys() []sortKey { return stockSorts.Keys }

// DirLabels names the two directions of the current sort key, ascending
// first: "A–Z" and "Z–A" for names, "Newest first" for Recently changed.
func (f stockFilter) DirLabels() [2]string {
	switch f.Sort.Key {
	case store.SortQuantity:
		return [2]string{"Low first", "High first"}
	case store.SortExpiry:
		return [2]string{"Soonest first", "Latest first"}
	case store.SortRecent:
		return [2]string{"Oldest first", "Newest first"}
	}
	return [2]string{"A–Z", "Z–A"}
}

type stockPage struct {
	Filter      stockFilter
	Vehicles    []stock.Vehicle // active ones, for the filter chips
	AllVehicles []stock.Vehicle // archived too, for grouping and exports
	VehicleMap  map[int64]stock.Vehicle
	Sections    []stock.Section
	Items       []stock.Item
	Categories  []string
	Selected    []stock.Vehicle
	Sole        int64 // soleVehicle
	// TitleName is the vehicle the title names ("KTM 390 stock"): the one
	// selected, unless it is the one worked on, which the bar names. While
	// one is worked on, the filter's vehicle chips are hidden (the bar is
	// the vehicle control), and the title says when the page shows another.
	TitleName string
	// Others is how many more items the search and filters find in other
	// vehicles, while the stock follows the vehicle being worked on.
	Others int
	// Worth is what the items listed are worth, as the dashboard's Stock
	// value counts it: 0, and not said, for archived ones and those never
	// paid for.
	Worth float64
	// Barcode is the search when it is a barcode that nothing in stock
	// has (in no vehicle): the empty state offers a new item with it.
	Barcode string
	// OnlyArchived: there are items, all of them archived.
	OnlyArchived bool
	// defaulted: the address asked for other vehicles than the one worked
	// on (with General), which a page with the bar always shows.
	defaulted bool
}

// Title is the page's name: "Stock", "KTM 390 stock", or, listing what was
// archived, "Archived items" and "KTM 390 archived items".
func (p stockPage) Title() string {
	title := "Stock"
	if p.Filter.Archived {
		title = "Archived items"
	}
	if p.TitleName != "" {
		title = p.TitleName + " " + strings.ToLower(title)
	}
	return title
}

// Heading names what the list under it holds, in the words of a vehicle's
// page ("Stock for KTM 390").
func (p stockPage) Heading() string {
	switch {
	case p.Filter.Archived && len(p.Selected) > 0:
		return "Archived items for " + p.Chosen()
	case p.Filter.Archived && p.Filter.General:
		return "Archived General items"
	case p.Filter.Archived:
		return "All archived items"
	case len(p.Selected) > 0:
		return "Stock for " + p.Chosen()
	case p.Filter.General:
		return "General stock"
	}
	return "All stock"
}

// Line says under the title what the page lists: everything, what fits the
// vehicles chosen (named in the title or the heading) or what the filters
// leave. Each fits one line of a phone: the filters under it would jump as
// one is used.
func (p stockPage) Line() string {
	f := p.Filter
	what := ""
	switch {
	case f.Archived && len(p.Items) == 0:
		return "Items you no longer keep."
	case f.Archived:
		return "Items you no longer keep. Open one to restore it."
	case f.Searched():
		return "Only what matches your filters."
	case p.TitleName != "":
		what = "Everything that fits it"
	case len(p.Selected) == 1: // the bar names it
		what = "What fits the vehicle you work on"
	case len(p.Selected) > 0 && f.MatchAll:
		what = "What fits all of the vehicles chosen"
	case len(p.Selected) > 0:
		what = "What fits any of the vehicles chosen"
	case f.General:
		return "Everything that fits no vehicle."
	case f.View == "list":
		return "Everything on the shelf."
	default:
		return "Everything on the shelf, grouped by vehicle."
	}
	if f.General {
		what += ", and General"
	}
	return what + "."
}

// NoneArchived says that nothing in the stock shown was archived.
func (p stockPage) NoneArchived() string {
	switch {
	case len(p.Selected) > 0:
		return "No archived items for " + p.Chosen()
	case p.Filter.General:
		return "No archived General items"
	}
	return "No archived items"
}

// Chosen names the vehicles the stock is filtered to, up to two of them by
// name, and General with them: "KTM 390 and General".
func (p stockPage) Chosen() string {
	var of []string
	if len(p.Selected) > 2 {
		of = append(of, fmt.Sprintf("%d vehicles", len(p.Selected)))
	} else {
		for _, v := range p.Selected {
			of = append(of, v.Name)
		}
	}
	if p.Filter.General {
		of = append(of, "General")
	}
	return andList(of)
}

// andList is names as a sentence lists them: "A", "A and B", "A, B and C".
func andList(of []string) string {
	if last := len(of) - 1; last > 0 {
		return strings.Join(of[:last], ", ") + " and " + of[last]
	}
	return strings.Join(of, "")
}

// AllArchived reports whether the stock is only that of archived vehicles
// (General with them is not).
func (p stockPage) AllArchived() bool {
	return len(p.Selected) > 0 && !p.Filter.General && !slices.ContainsFunc(p.Selected, func(v stock.Vehicle) bool { return !v.Archived() })
}

// AddHref is the form Add item opens: for the one vehicle the stock is
// filtered to, unless it is archived.
func (p stockPage) AddHref() string {
	if len(p.Selected) == 1 && !p.Selected[0].Archived() {
		return "/items/new?vehicle=" + strconv.FormatInt(p.Selected[0].ID, 10)
	}
	return "/items/new"
}

// Here is the one vehicle the stock is filtered to, or 0: the page names it
// once in its title, its rows and headings leave out its chip.
func (p stockPage) Here() int64 {
	if len(p.Selected) == 1 {
		return p.Selected[0].ID
	}
	return 0
}

// RowScope is the vehicle whose chip the list rows leave out: Here, else
// the only active vehicle.
func (p stockPage) RowScope() int64 {
	if h := p.Here(); h != 0 {
		return h
	}
	return p.Sole
}

// loadStock reads the stock the address asks for. For the page (forPage),
// while a vehicle is worked on, that is always its stock with General:
// whatever else the address asks for is replaced (defaulted, so the page
// goes to its own address). The exports follow their address only: the
// page links to them with its own.
func (s *Server) loadStock(r *http.Request, forPage bool) (stockPage, error) {
	ctx := r.Context()
	q := r.URL.Query()
	f := parseStockFilter(q)
	vehicles, err := s.store.ListVehicles(ctx)
	if err != nil {
		return stockPage{}, err
	}
	// A vehicle that doesn't exist (deleted, a typo) isn't chosen.
	f.VehicleIDs = slices.DeleteFunc(f.VehicleIDs, func(id int64) bool {
		return !slices.ContainsFunc(vehicles, func(v stock.Vehicle) bool { return v.ID == id })
	})
	if forPage {
		f.Working, f.View = workingOn(r, vehicles), stockView.from(r)
	}
	defaulted := false
	if f.Working != 0 && !f.followsWorking() {
		f.VehicleIDs, f.General, f.MatchAll, defaulted = []int64{f.Working}, true, false, true
	}
	sf := f.store()
	sf.Today = s.now()
	items, err := s.store.ListItems(ctx, sf)
	if err != nil {
		return stockPage{}, err
	}
	p := stockPage{Filter: f, Vehicles: activeVehicles(vehicles, f.VehicleIDs...), AllVehicles: vehicles, VehicleMap: vehicleMap(vehicles), Items: items,
		Sole: soleVehicle(vehicles), defaulted: defaulted}
	for _, v := range vehicles {
		if f.HasVehicle(v.ID) {
			p.Selected = append(p.Selected, v)
		}
	}
	if f.View != "list" {
		p.Sections = stock.GroupByVehicles(items, vehicles)
	}
	return p, nil
}

func (s *Server) stockPage(w http.ResponseWriter, r *http.Request) error {
	if code := strings.Join(strings.Fields(r.URL.Query().Get("scan")), ""); code != "" {
		// A scanned barcode is a lookup, not a filter: the item that has
		// it as a barcode, archived too and whichever vehicle is worked on
		// (an item isn't work on a vehicle), else a search for it. Only an
		// exact barcode opens an item: the search also finds the digits in
		// notes or inside a longer number.
		ids, err := s.store.ItemsWithBarcode(r.Context(), code)
		if err != nil {
			return err
		}
		to := "/stock?" + url.Values{"q": {code}}.Encode()
		if len(ids) == 1 {
			to = itemPath(ids[0])
		}
		http.Redirect(w, r, to, http.StatusSeeOther)
		return nil
	}
	p, err := s.loadStock(r, true)
	if err != nil {
		return err
	}
	if p.defaulted {
		to := joinQuery("/stock", p.Filter.Encode())
		if isHTMX(r) {
			// A filter from a page opened before the vehicle was chosen:
			// the whole page changes (its vehicle chips go), not the results.
			w.Header().Set("HX-Redirect", to)
			return nil
		}
		http.Redirect(w, r, to, http.StatusSeeOther)
		return nil
	}
	if fromFilterForm(r.URL.Query()) {
		canonical := joinQuery("/stock", p.Filter.Encode())
		if !isHTMX(r) {
			http.Redirect(w, r, canonical, http.StatusSeeOther)
			return nil
		}
		w.Header().Set("HX-Push-Url", canonical)
	}
	if p.Categories, err = s.store.Categories(r.Context()); err != nil {
		return err
	}
	if p.Worth, err = s.store.StockValue(r.Context(), itemIDs(p.Items)); err != nil {
		return err
	}
	f := p.Filter
	if f.followsWorking() && f.Narrowed() {
		// A search while working on a vehicle says what it found elsewhere,
		// so the vehicle never hides an item without saying so.
		sf := f.store()
		sf.VehicleIDs, sf.General, sf.Today = nil, false, s.now()
		all, err := s.store.ListItems(r.Context(), sf)
		if err != nil {
			return err
		}
		p.Others = len(all) - len(p.Items)
	}
	if code := strings.Join(strings.Fields(f.Query), ""); len(p.Items) == 0 && stock.ValidGTIN(code) {
		// Nothing here has it; is it anywhere (another vehicle, a filter,
		// archived: a new item with it couldn't be saved)?
		sf := stockFilter{Query: code}.store()
		sf.Today, sf.Archived = s.now(), store.ArchivedAll
		all, err := s.store.ListItems(r.Context(), sf)
		if err != nil {
			return err
		}
		if len(all) == 0 {
			p.Barcode = code
		}
	}
	if len(p.Items) == 0 && !f.Active() {
		archived, err := s.store.ListItems(r.Context(), store.ItemFilter{Archived: store.ArchivedOnly})
		if err != nil {
			return err
		}
		p.OnlyArchived = len(archived) > 0
	}
	if len(p.Selected) == 1 && p.Selected[0].ID != f.Working {
		p.TitleName = p.Selected[0].Name
	}
	s.render(w, r, http.StatusOK, "stock", View{Title: p.Title(), Nav: "stock", Data: p})
	return nil
}

// Listed is the ids of the items listed, "1,2,3": the heading asks with them
// what they are worth after a quick -/+ (stockWorth).
func (p stockPage) Listed() string {
	ids := make([]string, len(p.Items))
	for i, it := range p.Items {
		ids[i] = strconv.FormatInt(it.ID, 10)
	}
	return strings.Join(ids, ",")
}

// stockWorth is what the heading says the items on the page (listed) are
// worth now: those, though a quick -/+ may have taken one out of the filter.
func (s *Server) stockWorth(w http.ResponseWriter, r *http.Request) error {
	worth, err := s.store.StockValue(r.Context(), parseIDs(strings.Split(r.URL.Query().Get("listed"), ",")))
	if err != nil {
		return err
	}
	s.renderPartial(w, r, "stock-worth", worth)
	return nil
}

// itemIDs is the ids of items.
func itemIDs(items []stock.Item) []int64 {
	ids := make([]int64, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	return ids
}

func (s *Server) stockExportText(w http.ResponseWriter, r *http.Request) error {
	p, err := s.loadStock(r, false)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	text := stock.ExportText(p.Sections)
	if p.Filter.Archived {
		text = "Archived items\n\n" + text
	}
	_, err = w.Write([]byte(text))
	return err
}

func (s *Server) stockExportCSV(w http.ResponseWriter, r *http.Request) error {
	p, err := s.loadStock(r, false)
	if err != nil {
		return err
	}
	last, err := s.store.LastPurchases(r.Context(), itemIDs(p.Items))
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := stock.WriteCSV(&buf, p.Items, p.AllVehicles, last); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	name := "stock-"
	if p.Filter.Archived {
		name = "archived-stock-"
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+s.now().Format("2006-01-02")+`.csv"`)
	_, err = buf.WriteTo(w)
	return err
}
