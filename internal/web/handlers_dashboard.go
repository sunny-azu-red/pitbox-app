package web

import (
	"bytes"
	"cmp"
	"html/template"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

type dashboardPage struct {
	Tiles        []tile
	Vehicles     []stock.Vehicle
	VehicleMap   map[int64]stock.Vehicle
	ItemCount    int
	LowItems     []stock.Item
	Expiring     []stock.Item
	Upcoming     []kitView
	KitCount     int
	ArchivedKits bool // there are only archived ones
	// NoVehicles is a Pitbox without any vehicle; with only archived ones,
	// Vehicles is empty too.
	NoVehicles    bool
	Recent        []stock.Movement
	StockValue    float64
	Spent         float64 // this year, items and labour: on the vehicle alone, or on all and what is shared
	ShoppingCount int     // entries on the vehicle's part of the shopping list
	// VehicleID is the vehicle the dashboard is about (0 for all), and
	// VehicleName its name; Working the vehicle being worked on.
	VehicleID   int64
	VehicleName string
	Archived    bool // it is archived: no new work
	Working     int64
	// TitleName is the vehicle the title names: VehicleName, unless it is
	// the one worked on, which the bar names.
	TitleName string
}

// upcomingRows is how many kits Upcoming service shows when fewer need doing:
// how tall the card is, not a threshold, as what needs doing always shows.
const upcomingRows = 6

// upcomingShown are the kits of Upcoming service: all that are overdue or
// due soon, then what comes next up to upcomingRows. kits are the most
// pressing first (kitViews).
func upcomingShown(kits []kitView) []kitView {
	n := 0
	for n < len(kits) && (n < upcomingRows || kits[n].Due.State == stock.DueOverdue || kits[n].Due.State == stock.DueSoon) {
		n++
	}
	return kits[:n]
}

// Link is the list a tile or a "more" link opens: path with extra (an
// encoded query) for the dashboard's vehicle, so the number on the tile is
// the number of rows it opens. The stock and the activity include General,
// like the tiles (a vehicle's part of the shopping list always does).
func (p dashboardPage) Link(path, extra string) template.URL {
	q, _ := url.ParseQuery(extra)
	if path != "/services" && path != "/shopping" && p.VehicleID != 0 {
		q.Set("general", "1")
	}
	setVehicleParam(q, p.VehicleID)
	return template.URL(joinQuery(path, q.Encode())) //nolint:gosec // our own paths, and a query url.Values encoded
}

// SpentLink is where Spent is broken down: the vehicle's Spending, or the
// Garage's of that year.
func (p dashboardPage) SpentLink(year int) string {
	if p.VehicleID != 0 {
		return vehiclePath(p.VehicleID) + "#spending"
	}
	return "/garage?year=" + strconv.Itoa(year) + "#spending"
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	vehicles, err := s.store.ListVehicles(ctx)
	if err != nil {
		return err
	}
	// While a vehicle is worked on, the dashboard is about it, whatever the
	// address asks for.
	working := workingOn(r, vehicles)
	vid := vehicleParam(r.URL.Query())
	if working != 0 && vid != working {
		http.Redirect(w, r, "/?v="+strconv.FormatInt(working, 10), http.StatusSeeOther)
		return nil
	}
	v := activeVehicle(vehicles, vid)
	if v == nil {
		for _, x := range vehicles {
			if x.ID == vid {
				v = &x
			}
		}
	}
	if v == nil {
		vid = 0
	}
	items, err := s.store.ListItems(ctx, store.ItemFilter{})
	if err != nil {
		return err
	}
	kits, err := s.store.ListKits(ctx, store.KitFilter{})
	if err != nil {
		return err
	}
	recent, err := s.store.ListMovements(ctx, store.MovementFilter{Limit: stock.Current().DashboardRecent, VehicleID: vid, General: vid != 0})
	if err != nil {
		return err
	}
	value, err := s.store.StockValue(ctx, vid)
	if err != nil {
		return err
	}
	spent, err := s.store.Spent(ctx, s.now())
	if err != nil {
		return err
	}
	shopping, err := s.store.ListShopping(ctx)
	if err != nil {
		return err
	}

	p := dashboardPage{
		Vehicles: activeVehicles(vehicles), NoVehicles: len(vehicles) == 0, VehicleMap: vehicleMap(vehicles),
		Recent: recent, StockValue: value, Spent: stock.SpentIn(spent, s.today().Year(), vid), VehicleID: vid, Working: working,
	}
	// The vehicle's part of the shopping list, as its tile opens it.
	part, _ := stock.ShoppingFor(shopping, vid)
	p.ShoppingCount = len(part)
	// The rest is the vehicle's too: what fits it, and its own kits.
	if vid != 0 {
		p.VehicleName, p.Archived = v.Name, v.Archived()
		items = slices.DeleteFunc(items, func(it stock.Item) bool { return !it.Fits(vid) })
		kits = slices.DeleteFunc(kits, func(k stock.Kit) bool { return k.VehicleID != vid })
	}
	p.ItemCount, p.KitCount = len(items), len(kits)
	if p.KitCount == 0 {
		all, err := s.store.ListKits(ctx, store.KitFilter{IncludeArchived: true, VehicleID: vid})
		if err != nil {
			return err
		}
		p.ArchivedKits = slices.ContainsFunc(all, func(k stock.Kit) bool {
			return p.Archived || len(p.Vehicles) == 0 || p.VehicleMap[k.VehicleID].ArchivedAt == nil
		})
	}
	today := s.now()
	for _, it := range items {
		if it.IsLow() {
			p.LowItems = append(p.LowItems, it)
		}
		if it.ExpiryState(today, stock.Current().ExpiringDays) != "" {
			p.Expiring = append(p.Expiring, it)
		}
	}
	// The first to expire first, those of one day by name.
	slices.SortStableFunc(p.Expiring, func(a, b stock.Item) int { return a.ExpiresOn.Compare(*b.ExpiresOn) })
	for _, kv := range scopeKits(s.kitViews(kits, vehicles), cmp.Or(vid, soleVehicle(vehicles))) {
		if kv.Due.State != stock.DueNone {
			p.Upcoming = append(p.Upcoming, kv)
		}
	}
	p.Upcoming = upcomingShown(p.Upcoming)
	p.Tiles = s.dashboardTiles(p)
	if vid != working {
		p.TitleName = p.VehicleName
	}
	title := "Dashboard"
	if p.TitleName != "" {
		title = p.TitleName + " dashboard"
	}
	s.render(w, r, http.StatusOK, "dashboard", View{Title: title, Nav: "dashboard", Data: p})
	return nil
}

type activityPage struct {
	Movements []stock.Movement
	Kind      string
	Kinds     []stock.MovementKind
	Year      int         // 0 for every year
	Years     []int       // newest first, for the year picker
	Item      *stock.Item // set when showing one item's activity
	Page      int         // 1 is the newest
	More      bool        // there are older entries
	Any       bool        // the filters find something, on whichever page (for the CSV button)
	Sort      sortOrder
	// VehicleID is the vehicle whose stock changes are shown (0 for all;
	// ignored with an item), and General adds the items that fit no
	// vehicle (alone, it shows only theirs), like the stock's filter.
	// VehicleName is the vehicle's name, Vehicles the active ones for the
	// chips, Working the vehicle being worked on.
	VehicleID   int64
	General     bool
	VehicleName string
	Vehicles    []stock.Vehicle
	Working     int64
	// TitleName is the vehicle the title names: VehicleName, unless it is
	// the one worked on (with General), which the bar names.
	TitleName string
}

// ChipQuery is the query string for a vehicle (0 for none) and General,
// keeping the kind and the sort, and starting at the first page of every
// year (a vehicle may have none in the one shown).
func (p activityPage) ChipQuery(id int64, general bool) string {
	p.VehicleID, p.General = id, general
	return p.filterValues(p.Kind, 0).Encode()
}

// VehicleChip, GeneralChip and KindChip are where a vehicle's, General's and
// a type's chip lead: to what it filters by, or, the chosen one's, to the
// page without that filter and with the others, the year too.
func (p activityPage) VehicleChip(id int64) string {
	if id == p.VehicleID {
		p.VehicleID = 0
		return p.KindQuery(p.Kind)
	}
	return p.ChipQuery(id, p.General)
}

// GeneralChip: see VehicleChip.
func (p activityPage) GeneralChip() string {
	if p.General {
		p.General = false
		return p.KindQuery(p.Kind)
	}
	return p.ChipQuery(p.VehicleID, true)
}

// AllVehiclesChip takes off the vehicle and General, keeping the year.
func (p activityPage) AllVehiclesChip() string {
	p.VehicleID, p.General = 0, false
	return p.KindQuery(p.Kind)
}

// KindChip: see VehicleChip.
func (p activityPage) KindChip(kind string) string {
	if kind == p.Kind {
		kind = ""
	}
	return p.KindQuery(kind)
}

// KindQuery is the query string for the given kind ("" for all), keeping
// the year, the item filter and the sort, and starting at the first page.
func (p activityPage) KindQuery(kind string) string { return p.filterValues(kind, p.Year).Encode() }

// YearFields are the year picker's hidden fields: the kind, the item filter
// and the sort, so picking a year keeps them (and starts at the first page).
func (p activityPage) YearFields() []hiddenField {
	q := p.filterValues(p.Kind, 0)
	var fields []hiddenField
	for _, k := range slices.Sorted(maps.Keys(q)) {
		for _, v := range q[k] {
			fields = append(fields, hiddenField{Name: k, Value: v})
		}
	}
	return fields
}

// hiddenField is an <input type="hidden">.
type hiddenField struct{ Name, Value string }

// archived reports whether the item or vehicle shown is, so nothing more
// will come.
func (p activityPage) archived() bool {
	if p.Item != nil {
		return p.Item.Archived()
	}
	return slices.ContainsFunc(p.Vehicles, func(v stock.Vehicle) bool { return v.ID == p.VehicleID && v.Archived() })
}

// EmptyText says what will show up in an empty list; nothing when archived.
func (p activityPage) EmptyText() string {
	if p.archived() {
		return ""
	}
	return "What you buy, use and adjust shows up here, and the parts of your services."
}

// EmptyTitle says whose activity there is none of; "yet" unless it is
// archived.
func (p activityPage) EmptyTitle() string {
	of := ""
	switch {
	case p.Item != nil:
		of = p.Item.DisplayName()
	case p.VehicleID != 0:
		of = p.VehicleName
	case p.General:
		return "No general activity yet"
	default:
		return "No activity yet"
	}
	if p.archived() {
		return "No activity for " + of
	}
	return "No activity for " + of + " yet"
}

// AllQuery drops the kind and the year, keeping the item filter and the sort.
func (p activityPage) AllQuery() string { return p.filterValues("", 0).Encode() }

func (p activityPage) filterValues(kind string, year int) url.Values {
	q := p.Sort.Values()
	if kind != "" {
		q.Set("kind", kind)
	}
	if year != 0 {
		q.Set("year", strconv.Itoa(year))
	}
	if p.Item != nil {
		q.Set("item", strconv.FormatInt(p.Item.ID, 10))
	} else {
		setVehicleParam(q, p.VehicleID)
		if p.General {
			q.Set("general", "1")
		}
	}
	return q
}

// What says what the table lists, for the line under the title: "Every
// change to your stock", or of a type, "What you bought", and whose, in the
// year shown.
func (p activityPage) What() string {
	of, stk := "", "your stock" // whose: the items, and their stock
	switch {
	case p.Item != nil:
		of, stk = "this item", "this item's stock"
	case p.VehicleName != "" && p.General:
		of, stk = "the items that fit "+p.VehicleName+" (General too)", "the stock that fits "+p.VehicleName+" (General too)"
	case p.VehicleName != "":
		of = "the items tagged with " + p.VehicleName + " (shared ones too)"
		stk = of
	case p.General:
		of, stk = "the items that fit no vehicle", "the stock that fits no vehicle"
	}
	// A vehicle's list has its own services' parts, whichever vehicle they
	// are for, and no other service's.
	own := p.Item == nil && p.VehicleName != ""
	what, after := "", ""
	switch kind := stock.MovementKind(p.Kind); {
	case kind == stock.MoveService && own:
		what = "What " + p.VehicleName + "'s services took"
	case kind == stock.MoveAdjusted:
		what = "Every adjustment to " + stk
	case kind == "":
		what = "Every change to " + stk
		if own {
			after = ", counting only its own services"
		}
	case of == "":
		what = map[stock.MovementKind]string{stock.MoveBought: "What you bought", stock.MoveUsed: "What you used outside services",
			stock.MoveService: "What services took", stock.MoveStarting: "The stock you started with"}[kind]
	default:
		what = map[stock.MovementKind]string{stock.MoveBought: "Every purchase of ", stock.MoveUsed: "Every use outside services of ",
			stock.MoveService: "What services took of ", stock.MoveStarting: "The starting stock of "}[kind] + of
	}
	if p.Year != 0 {
		what += " in " + strconv.Itoa(p.Year)
	}
	return what + after
}

// SortNote says how the table is sorted, e.g. "by price, highest first":
// on a phone the sorted column may be scrolled out of view.
func (p activityPage) SortNote() string {
	words := map[string][3]string{
		store.MoveSortDate:   {"", "oldest first", "newest first"},
		store.MoveSortItem:   {"by item, ", "A–Z", "Z–A"},
		store.MoveSortKind:   {"by type, ", "A–Z", "Z–A"},
		store.MoveSortChange: {"by change, ", "smallest first", "largest first"},
		store.MoveSortPrice:  {"by price, ", "lowest first", "highest first"},
	}[p.Sort.Key]
	if p.Sort.Desc {
		return words[0] + words[2]
	}
	return words[0] + words[1]
}

// Heads are the table's column headers, keeping the kind, year and item filters.
func (p activityPage) Heads() sortHeads {
	return sortHeads{Order: p.Sort, Path: "/activity", Query: p.filterValues(p.Kind, p.Year)}
}

// PageQuery is the query string for page n with the current filters.
func (p activityPage) PageQuery(n int) string {
	q := p.filterValues(p.Kind, p.Year)
	if n > 1 {
		q.Set("page", strconv.Itoa(n))
	}
	return q.Encode()
}

var activityKinds = []stock.MovementKind{stock.MoveBought, stock.MoveUsed, stock.MoveService, stock.MoveAdjusted, stock.MoveStarting}

// activityKind reads the ?kind= filter, ignoring unknown kinds.
func activityKind(r *http.Request) stock.MovementKind {
	kind, _ := stock.ParseMovementKind(r.URL.Query().Get("kind"))
	return kind
}

// yearParam reads the ?year= filter, ignoring anything but a year.
func yearParam(r *http.Request) int {
	y, err := strconv.Atoi(r.URL.Query().Get("year"))
	if err != nil || y < 1 || y > 9999 {
		return 0
	}
	return y
}

// activityItem reads the ?item= filter; nil for all items.
func (s *Server) activityItem(r *http.Request) (*stock.Item, error) {
	id := parseOptID(r.URL.Query().Get("item"))
	if id == nil {
		return nil, nil
	}
	it, err := s.store.GetItem(r.Context(), *id)
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// activityChoice is the Activity page's vehicle filter, read by
// activityVehicle.
type activityChoice struct {
	vehicles  []stock.Vehicle
	id        int64 // the vehicle, 0 for none
	general   bool
	working   int64
	name      string // the vehicle's
	defaulted bool   // the address chose nothing and got the vehicle worked on
}

// activityVehicle reads the ?v= and ?general= filter of the Activity page
// (forPage) and of its export. For the page, while a vehicle is worked on
// and no item is asked for, that is always the vehicle with General,
// whatever the address asks for (defaulted, so the page goes to its own
// address), like the stock. The export follows its address only.
func (s *Server) activityVehicle(r *http.Request, item *stock.Item, forPage bool) (activityChoice, error) {
	var c activityChoice
	var err error
	if c.vehicles, err = s.store.ListVehicles(r.Context()); err != nil {
		return c, err
	}
	if forPage {
		c.working = workingOn(r, c.vehicles)
	}
	if item != nil {
		return c, nil
	}
	q := r.URL.Query()
	id := vehicleParam(q)
	c.general = q.Get("general") == "1"
	if c.working != 0 && (id != c.working || !c.general) {
		id, c.general, c.defaulted = c.working, true, true
	}
	for _, v := range c.vehicles {
		if v.ID == id {
			c.id, c.name = id, v.Name // a vehicle that doesn't exist isn't chosen
		}
	}
	return c, nil
}

func (s *Server) activity(w http.ResponseWriter, r *http.Request) error {
	item, err := s.activityItem(r)
	if err != nil {
		return err
	}
	c, err := s.activityVehicle(r, item, true)
	if err != nil {
		return err
	}
	vid := c.id
	p := activityPage{Kind: string(activityKind(r)), Kinds: activityKinds, Year: yearParam(r), Item: item, Page: parsePage(r),
		Sort: activitySorts.parse(r.URL.Query()), VehicleID: vid, General: c.general, VehicleName: c.name, Working: c.working,
		Vehicles: activeVehicles(c.vehicles, vid)}
	if c.defaulted {
		// From the first page: the vehicle's list may be shorter.
		http.Redirect(w, r, joinQuery("/activity", p.PageQuery(1)), http.StatusSeeOther)
		return nil
	}
	var itemID int64
	if item != nil {
		itemID = item.ID
	}
	if p.Years, err = s.store.MovementYears(r.Context(), store.MovementFilter{ItemID: itemID, Kind: stock.MovementKind(p.Kind), VehicleID: vid, General: p.General}); err != nil {
		return err
	}
	// A year with nothing in it yet (this year's first days) still gets
	// its chip, so the filter shows.
	if p.Year != 0 && !slices.Contains(p.Years, p.Year) {
		p.Years = append(p.Years, p.Year)
		slices.SortFunc(p.Years, func(a, b int) int { return b - a })
	}
	activityPageSize := stock.Current().ActivityPageSize
	f := store.MovementFilter{Kind: stock.MovementKind(p.Kind), Year: p.Year, Limit: activityPageSize + 1, Offset: (p.Page - 1) * activityPageSize,
		Sort: p.Sort.Key, Desc: p.Sort.Desc, VehicleID: vid, General: p.General}
	if item != nil {
		f.ItemID = item.ID
	}
	if p.Movements, err = s.store.ListMovements(r.Context(), f); err != nil {
		return err
	}
	if len(p.Movements) > activityPageSize {
		p.Movements, p.More = p.Movements[:activityPageSize], true
	}
	if p.Any = len(p.Movements) > 0; !p.Any && p.Page > 1 {
		// Past the end: the earlier pages may have some.
		f.Limit, f.Offset = 1, 0
		first, err := s.store.ListMovements(r.Context(), f)
		if err != nil {
			return err
		}
		p.Any = len(first) > 0
	}
	title := "Activity"
	if item != nil {
		title = item.DisplayName() + " activity"
	} else if c.name != "" {
		if vid != c.working {
			p.TitleName = c.name
			title = c.name + " activity"
		}
	} else if p.General {
		title = "General activity"
	}
	s.render(w, r, http.StatusOK, "activity", View{Title: title, Nav: "activity", Data: p})
	return nil
}

// activityExportCSV downloads every stock change (of the chosen kind, year
// and item), in the order the page shows them.
func (s *Server) activityExportCSV(w http.ResponseWriter, r *http.Request) error {
	item, err := s.activityItem(r)
	if err != nil {
		return err
	}
	c, err := s.activityVehicle(r, item, false)
	if err != nil {
		return err
	}
	order := activitySorts.parse(r.URL.Query())
	f := store.MovementFilter{Kind: activityKind(r), Year: yearParam(r), Sort: order.Key, Desc: order.Desc, VehicleID: c.id, General: c.general}
	if item != nil {
		f.ItemID = item.ID
	}
	moves, err := s.store.ListMovements(r.Context(), f)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := stock.WriteMovementsCSV(&buf, moves); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="activity-`+s.now().Format("2006-01-02")+`.csv"`)
	_, err = buf.WriteTo(w)
	return err
}
