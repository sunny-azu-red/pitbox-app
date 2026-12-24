package web

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

// lineRow is one item + quantity row of a kit or service form: the item
// picked or named (ItemID), and Text, its name as typed or shown.
type lineRow struct {
	ItemID int64
	Text   string
	Qty    string
	Unit   string     // sub-unit chosen next to Qty; "" means the item's base unit
	Badge  stockBadge // the chosen item's stock badge (describeRows)
	// Archived: the chosen item is, so it gets a badge that says so.
	Archived bool
	Short    bool // a save was refused because there wasn't enough
	Error    string
	// QtyError: Error is about the quantity, not the item.
	QtyError bool
}

// WrongQty reports whether the quantity is what to correct.
func (r lineRow) WrongQty() bool { return r.Short || r.QtyError }

// withEmptyRow ends a repeating list of rows with one empty row to type
// into, on add and edit forms alike; typing in it adds the next (app.js).
func withEmptyRow(rows []lineRow) []lineRow {
	return append(rows, lineRow{})
}

// partRow is a prefilled row for qty (base units) of an item counted in u
// and shown in shown.
func partRow(itemID int64, qty float64, u stock.Unit, shown string) lineRow {
	row := lineRow{ItemID: itemID}
	row.Qty, row.Unit = stock.SplitIn(qty, u, shown)
	return row
}

// describeRows fills in each row's stock badge, and the name of a row's
// item where nothing was typed (a saved row). withNeed (a service's
// parts, which saving takes from stock) compares what the rows ask for
// with what is in stock: the rows of one item together, as saving takes
// them all. An amount that can't be read asks for nothing; saving says why.
func describeRows(rows []lineRow, items []stock.Item, withNeed bool) {
	byID := itemsByID(items)
	need := map[int64]float64{}
	if withNeed {
		for _, r := range rows {
			if it, ok := byID[r.ItemID]; ok {
				if q, err := stock.ParseAmount(r.Qty, it.Unit, r.Unit); err == nil {
					need[r.ItemID] = stock.RoundQty(need[r.ItemID] + q)
				}
			}
		}
	}
	for i := range rows {
		if it, ok := byID[rows[i].ItemID]; ok {
			rows[i].Badge = newStockBadge(it, need[rows[i].ItemID], true)
			rows[i].Archived = it.Archived()
			if rows[i].Text == "" {
				rows[i].Text = it.DisplayName()
			}
		}
	}
}

// pickerItems lists the items to choose from in kit and service forms:
// the active ones, plus archived items already chosen in rows, so saving
// the form never drops a line. All vehicles' items: the form's list
// follows its Vehicle field (itemPicker).
func (s *Server) pickerItems(ctx context.Context, rows []lineRow) ([]stock.Item, error) {
	items, err := s.store.ListItems(ctx, store.ItemFilter{})
	if err != nil {
		return nil, err
	}
	have := itemsByID(items)
	var missing []int64
	for _, r := range rows {
		if _, ok := have[r.ItemID]; r.ItemID != 0 && !ok {
			missing = append(missing, r.ItemID)
		}
	}
	if len(missing) == 0 {
		return items, nil
	}
	more, err := s.store.ListItems(ctx, store.ItemFilter{IDs: missing})
	return append(items, more...), err
}

// parseLines reads parallel <prefix>_item / <prefix>_item_text /
// <prefix>_qty / <prefix>_unit fields: the item picked (its id) or named
// (lineItem), and its quantity. A unit typed into the quantity wins over
// the unit select. A form from before the item text posts no text. A
// part must fit the form's vehicle (nil: none chosen yet), unless the
// record had it (had: a service's own parts; nil for none).
func parseLines(r *http.Request, prefix string, items map[int64]stock.Item, vehicle *stock.Vehicle, had map[int64]bool, errs stock.Errors) ([]lineRow, []stock.KitLineInput) {
	ids, texts := r.PostForm[prefix+"_item"], r.PostForm[prefix+"_item_text"]
	qtys, units := r.PostForm[prefix+"_qty"], r.PostForm[prefix+"_unit"]
	var rows []lineRow
	var lines []stock.KitLineInput
	for i, raw := range ids {
		row := lineRow{}
		if i < len(texts) {
			row.Text = strings.TrimSpace(texts[i])
		}
		if i < len(qtys) {
			row.Qty = qtys[i]
		}
		if i < len(units) {
			row.Unit = units[i]
		}
		id, _ := strconv.ParseInt(raw, 10, 64)
		it, msg := lineItem(id, row.Text, items, vehicle, had[id])
		row.ItemID = it.ID
		switch {
		case id == 0 && row.Text == "" && strings.TrimSpace(row.Qty) == "":
			continue // empty row (spaces are nothing typed, as on the page)
		case msg != "":
			row.Error = msg
		default:
			q, err := stock.ParseAmount(row.Qty, it.Unit, row.Unit)
			switch {
			case errors.Is(err, stock.ErrEmpty):
				row.Error = "Enter a quantity, e.g. " + examplesFor(it.Unit)
			case err != nil:
				row.Error = stock.Sentence(err.Error())
			case q <= 0:
				row.Error = "Quantity must be more than 0"
			default:
				lines = append(lines, stock.KitLineInput{ItemID: it.ID, Quantity: q, Unit: it.Unit})
			}
			row.QtyError = row.Error != ""
		}
		if row.Error != "" {
			errField := "lines"
			if prefix == "halfway_line" {
				errField = "halfway_lines"
			}
			errs.Add(errField, "Check the highlighted rows")
		}
		rows = append(rows, row)
	}
	return rows, lines
}

// lineItem is the item of a part row: the one picked (id), which the page
// clears as soon as the text no longer names it, so a posted one stands
// even when the item was renamed since (and an archived one a row has
// stays); else the one active item the text names (stock.NamesItem): an
// archived item is in the page's list only for the rows that have it, and
// isn't matched by name there either. Either way it must fit the vehicle
// (stock.Item.Fits; nil: none chosen), as the page offers only those, and
// a name counts only the items that do; a picked item the record had
// (had) stays all the same. Otherwise msg says why there is none: a part
// must be an item in stock.
func lineItem(id int64, text string, items map[int64]stock.Item, vehicle *stock.Vehicle, had bool) (it stock.Item, msg string) {
	fits := func(it stock.Item) bool { return vehicle == nil || it.Fits(vehicle.ID) }
	if it, ok := items[id]; ok {
		if !fits(it) && !had {
			return stock.Item{}, notForVehicle(it.DisplayName(), vehicle)
		}
		return it, ""
	}
	if text == "" {
		return stock.Item{}, "Choose an item"
	}
	var named []stock.Item
	others := 0 // named, but for other vehicles
	for _, it := range items {
		if it.Archived() || !stock.NamesItem(text, it.Brand, it.Name) {
			continue
		}
		if fits(it) {
			named = append(named, it)
		} else {
			others++
		}
	}
	switch {
	case len(named) == 1:
		return named[0], ""
	case len(named) == 0 && others > 0:
		return stock.Item{}, notForVehicle(text, vehicle)
	case len(named) == 0:
		return stock.Item{}, "No item is called “" + text + "”: pick one from the list"
	default:
		return stock.Item{}, strconv.Itoa(len(named)) + " items are called “" + text + "”: pick one from the list"
	}
}

func itemsByID(items []stock.Item) map[int64]stock.Item {
	m := make(map[int64]stock.Item, len(items))
	for _, it := range items {
		m[it.ID] = it
	}
	return m
}

// ---- Kit form ----

type kitForm struct {
	ID                                     int64
	VehicleID                              int64
	Name, IntervalDistance, IntervalMonths string
	Halfway                                bool // see stock.Kit.Halfway
	// Between is what comes between full services, as the form picks it:
	// "" (nothing), "halfway" (Halfway) or "inspections" (Inspections,
	// how many: "1" to stock.MaxInspections, kept while another is picked).
	Between, Inspections string
	BreakInAt            string
	BreakInMonths        string // Break-in by: see stock.Kit.BreakInMonths
	WarrantyRequired     bool   // see stock.Kit.WarrantyRequired
	Notes                string
	Lines                []lineRow
	HalfwayLines         []lineRow
	Stored               string // the saved name while editing, for the heading
	Back                 string // see itemForm
	CopyOf               int64  // the kit it is a copy of (Duplicate), when that left parts out (kitCopyNote)
	Version              int    // as the edit form was opened (see itemForm)
	Stale                *staleNote
	FormKey              string // see itemForm
	Errors               stock.Errors
}

type kitFormPage struct {
	Form         kitForm
	IsNew        bool
	Vehicles     []stock.Vehicle
	OnlyArchived bool // with no Vehicles: there are archived ones
	// Vehicle is an edited kit's: it stays with it (store.UpdateKit), so
	// the form shows it as a chip, as an edited service's form does.
	Vehicle  *stock.Vehicle
	Picker   itemPicker // the part rows' items
	KitNames []string
	// Betweens are the choices of what comes between full services, and
	// InspectionSteps the inspections the form's interval can have, each a
	// chip of Inspection every (app.js rebuilds them as the interval is
	// typed, from Steps' rules).
	Betweens        []betweenOption
	InspectionSteps []inspectionStep
	Steps           stepRules
	// CopiedUnit is the unit of the distances copied from another kit
	// (Duplicate), "" without any: with a vehicle in the other unit picked,
	// a note says to check them (copiedUnit; app.js follows a new pick).
	CopiedUnit stock.DistanceUnit
}

// inspectionStep is a chip of the kit form's Inspection every: Count
// inspections between full services, each Top over Bottom apart (the
// distance over the time, or the one the kit has, Bottom empty).
type inspectionStep struct {
	Count       int
	Top, Bottom string
}

// stepRules are stock.InspectionChoices' rules, for app.js to offer the
// same steps as the interval is typed: at most Max inspections, steps of
// at least MinKm (MinMi) and MinMonths, whole. The model's shape, not
// settings (stock.MaxInspections).
type stepRules struct{ Max, MinKm, MinMi, MinMonths, MonthsUpTo int }

// inspectionSteps are the chips for an interval as the form holds it (text
// that doesn't read as a number is no interval), in unit (km without a
// vehicle, as app.js), the fewest inspections first.
func inspectionSteps(distance, months string, unit stock.DistanceUnit) []inspectionStep {
	d, _ := parseOptDistance(distance, unit)
	m, _ := parseOptMonths(months)
	if !unit.Valid() {
		unit = stock.UnitKm
	}
	var out []inspectionStep
	for _, c := range stock.InspectionChoices(d, m, unit) {
		var lines []string
		if c.Distance != nil {
			lines = append(lines, stock.FormatDistance(*c.Distance, unit))
		}
		if c.Months != nil {
			lines = append(lines, stock.FormatMonths(*c.Months))
		}
		step := inspectionStep{Count: c.Count, Top: lines[0]}
		if len(lines) > 1 {
			step.Bottom = lines[1]
		}
		out = append(out, step)
	}
	return out
}

// betweenOption is a choice of what comes between a kit's full services
// (kitForm.Between).
type betweenOption struct{ Value, Label string }

var betweens = []betweenOption{{"", "None"}, {betweenHalfway, "Halfway"}, {betweenInspections, "Inspections"}}

const (
	betweenHalfway     = "halfway"
	betweenInspections = "inspections"
)

func (s *Server) renderKitForm(w http.ResponseWriter, r *http.Request, status int, f kitForm, isNew bool) error {
	ctx := r.Context()
	vehicles, err := s.store.ListVehicles(ctx)
	if err != nil {
		return err
	}
	items, err := s.pickerItems(ctx, append(slices.Clone(f.Lines), f.HalfwayLines...))
	if err != nil {
		return err
	}
	names, err := s.store.KitNames(ctx)
	if err != nil {
		return err
	}
	describeRows(f.Lines, items, false)
	describeRows(f.HalfwayLines, items, false)
	f.Lines = withEmptyRow(f.Lines)
	f.HalfwayLines = withEmptyRow(f.HalfwayLines)
	title := "Add kit"
	if !isNew {
		title = "Edit " + f.Stored
	}
	p := kitFormPage{Form: f, IsNew: isNew, Vehicles: activeVehicles(vehicles, f.VehicleID), OnlyArchived: len(vehicles) > 0, Picker: newItemPicker("part-items", items, vehicles, nil, true),
		KitNames: names, Betweens: betweens,
		Steps: stepRules{Max: stock.MaxInspections, MinKm: stock.MinInspectionKm, MinMi: stock.MinInspectionMi, MinMonths: stock.MinInspectionMonths,
			MonthsUpTo: stock.Current().MonthsUpTo}}
	unit := stock.UnitKm
	if v := findVehicle(vehicles, f.VehicleID); v != nil {
		unit = v.DistanceUnit
	}
	p.InspectionSteps = inspectionSteps(f.IntervalDistance, f.IntervalMonths, unit)
	if p.Form.Inspections == "" {
		p.Form.Inspections = "1" // picked while Inspections isn't, ready for it
	}
	if !isNew {
		if p.Vehicle = findVehicle(vehicles, f.VehicleID); p.Vehicle != nil {
			title += " · " + p.Vehicle.Name
		}
	}
	var note *Flash
	if isNew && f.CopyOf != 0 {
		// Also when the form comes back with something to correct: it is
		// still a copy.
		k, err := s.store.GetKit(ctx, f.CopyOf)
		switch {
		case errors.Is(err, store.ErrNotFound): // deleted meanwhile: nothing to compare with
		case err != nil:
			return err
		default:
			if k.IntervalDistance != nil || k.BreakInAt != nil {
				p.CopiedUnit = k.VehicleDistanceUnit
			}
			if note, err = s.kitCopyNote(ctx, k, f, findVehicle(vehicles, f.VehicleID)); err != nil {
				return err
			}
		}
	}
	s.render(w, r, status, "kit_form", View{Title: title, Nav: "services", Flash: note, Data: p})
	return nil
}

// kitCopyNote says which parts of the kit k it is a copy of the form f is
// without: the archived ones, and those that don't fit v, its vehicle (nil
// when none is chosen yet: then they are there), unless v has its own item
// of that name, which took the row (fittingRows). Not one in its rows, as on
// a form that came back over it or whose item was archived since. nil
// without any.
func (s *Server) kitCopyNote(ctx context.Context, k stock.Kit, f kitForm, v *stock.Vehicle) (*Flash, error) {
	rows := slices.Concat(f.Lines, f.HalfwayLines)
	// Its lines the form is without. (A refused row has only its text.)
	lines := slices.DeleteFunc(slices.Concat(k.Lines, k.HalfwayLines), func(l stock.KitLine) bool {
		return slices.ContainsFunc(rows, func(r lineRow) bool {
			return r.ItemID == l.ItemID || r.ItemID == 0 && strings.EqualFold(r.Text, l.ItemName)
		})
	})
	var says []string
	if left := archivedParts(lines); len(left) > 0 {
		says = append(says, andList(left)+pluralWord(len(left), " is archived, so it isn't in this copy.", " are archived, so they aren't in this copy."))
	}
	if v != nil {
		items, err := s.store.ListItems(ctx, store.ItemFilter{}) // the archived are named above
		if err != nil {
			return nil, err
		}
		missing := map[int64]bool{}
		for _, l := range lines {
			missing[l.ItemID] = true
		}
		// Of two of v's own, one was picked by hand: a row of that name with
		// an item the kit hasn't.
		theirs := map[int64]bool{}
		for _, l := range slices.Concat(k.Lines, k.HalfwayLines) {
			theirs[l.ItemID] = true
		}
		var left []string
		for _, it := range items {
			if !missing[it.ID] || it.Fits(v.ID) || ownItem(items, it, v.ID) != 0 {
				continue
			}
			if !slices.ContainsFunc(rows, func(r lineRow) bool { return !theirs[r.ItemID] && stock.NamesItem(r.Text, it.Brand, it.Name) }) {
				left = append(left, it.DisplayName())
			}
		}
		if len(left) > 0 {
			says = append(says, andList(left)+pluralWord(len(left), " isn't for ", " aren't for ")+v.Name+pluralWord(len(left), ", so it isn't in this copy.", ", so they aren't in this copy."))
		}
	}
	if len(says) == 0 {
		return nil, nil
	}
	return &Flash{Kind: "info", Message: strings.Join(says, " ")}, nil
}

// archivedParts names the archived items of a kit's lines, each once: new
// work leaves them out.
func archivedParts(lines []stock.KitLine) []string {
	var of []string
	for _, l := range lines {
		if l.Archived && !slices.Contains(of, l.ItemName) {
			of = append(of, l.ItemName)
		}
	}
	return of
}

func (s *Server) parseKitForm(r *http.Request) (kitForm, stock.KitInput, error) {
	items, err := s.store.ListItems(r.Context(), store.ItemFilter{Archived: store.ArchivedAll})
	if err != nil {
		return kitForm{}, stock.KitInput{}, err
	}
	f := kitForm{
		Name: formText(r, "name"), IntervalDistance: formText(r, "interval_distance"), IntervalMonths: formText(r, "interval_months"),
		Between: formText(r, "between"), Inspections: formText(r, "inspections"), BreakInAt: formText(r, "break_in_at"),
		BreakInMonths: formText(r, "break_in_months"), WarrantyRequired: formText(r, "warranty_required") == "1",
		Notes: formText(r, "notes"), Back: postedBack(r, "/services"), Version: parseVersion(r), FormKey: parseFormKey(r), Errors: stock.Errors{},
	}
	checkFormKey(f.Errors, f.FormKey)
	if id := parseOptID(formText(r, "vehicle_id")); id != nil {
		f.VehicleID = *id
	}
	if id := parseOptID(formText(r, "copy_of")); id != nil {
		f.CopyOf = *id
	}
	f.Halfway = f.Between == betweenHalfway
	in := stock.KitInput{VehicleID: f.VehicleID, Name: f.Name, Halfway: f.Halfway, WarrantyRequired: f.WarrantyRequired,
		Notes: f.Notes, Version: f.Version, FormKey: f.FormKey}
	if f.Between == betweenInspections {
		// Inspection every only with Inspections picked; otherwise it is kept for
		// the form, not saved.
		n, err := strconv.Atoi(f.Inspections)
		if err != nil || n < 1 {
			f.Errors.Add("inspections", "Choose how often")
		}
		in.Inspections = n
	}
	vehicles, err := s.store.ListVehicles(r.Context())
	if err != nil {
		return kitForm{}, stock.KitInput{}, err
	}
	unit := unitOfVehicle(vehicles, f.VehicleID)
	if in.IntervalDistance, err = parseOptDistance(f.IntervalDistance, unit); err != nil {
		f.Errors.Add("interval_distance", err.Error())
	}
	if in.IntervalMonths, err = parseOptMonths(f.IntervalMonths); err != nil {
		f.Errors.Add("interval_months", err.Error())
	}
	if in.BreakInAt, err = parseOptDistance(f.BreakInAt, unit); err != nil {
		f.Errors.Add("break_in_at", err.Error())
	}
	if in.BreakInMonths, err = parseOptMonths(f.BreakInMonths); err != nil {
		f.Errors.Add("break_in_months", err.Error())
	}
	byID, vehicle := itemsByID(items), findVehicle(vehicles, f.VehicleID)
	if vehicle != nil {
		in.Unit = vehicle.DistanceUnit // for the messages
	}
	// A kit is for jobs to come: its parts must fit its vehicle, so one
	// retagged since is flagged at its row rather than kept.
	f.Lines, in.Lines = parseLines(r, "line", byID, vehicle, nil, f.Errors)
	f.HalfwayLines, in.HalfwayLines = parseLines(r, "halfway_line", byID, vehicle, nil, f.Errors)
	if !in.Halfway {
		// No halfway service (or no longer): its parts are dropped
		// here, not only hidden by the page.
		f.HalfwayLines, in.HalfwayLines = nil, nil
		delete(f.Errors, "halfway_lines")
	}
	in.Normalize()
	for k, v := range in.Validate() {
		f.Errors.Add(k, v)
	}
	return f, in, nil
}

func kitPath(id int64) string { return fmt.Sprintf("/kits/%d", id) }

// kitBetween is what comes between kit k's full services, as its form picks
// it (kitForm.Between).
func kitBetween(k stock.Kit) string {
	switch {
	case k.Halfway:
		return betweenHalfway
	case k.Inspections > 0:
		return betweenInspections
	}
	return ""
}

func kitFormFrom(k stock.Kit) kitForm {
	f := kitForm{
		ID: k.ID, VehicleID: k.VehicleID, Name: k.Name, Stored: k.Name, IntervalDistance: optIntString(k.IntervalDistance),
		IntervalMonths: optIntString(k.IntervalMonths), Halfway: k.Halfway, BreakInAt: optIntString(k.BreakInAt),
		BreakInMonths: optIntString(k.BreakInMonths), Between: kitBetween(k), Inspections: strconv.Itoa(max(k.Inspections, 1)),
		WarrantyRequired: k.WarrantyRequired, Notes: k.Notes, Version: k.Version,
	}
	for _, l := range k.Lines {
		f.Lines = append(f.Lines, partRow(l.ItemID, l.Need, l.Unit, l.Shown))
	}
	for _, l := range k.HalfwayLines {
		f.HalfwayLines = append(f.HalfwayLines, partRow(l.ItemID, l.Need, l.Unit, l.Shown))
	}
	return f
}

func (s *Server) kitNew(w http.ResponseWriter, r *http.Request) error {
	var f kitForm
	wid, err := s.working(r)
	if err != nil {
		return err
	}
	f.VehicleID = wid
	if id := parseOptID(r.URL.Query().Get("vehicle")); id != nil {
		if wid != 0 && *id != wid {
			// While a vehicle is worked on, new work is for it.
			http.Redirect(w, r, "/kits/new", http.StatusSeeOther)
			return nil
		}
		if done, err := s.refuseArchived(w, r, *id); done || err != nil {
			return err
		}
		f.VehicleID = *id
	}
	back := "/services"
	if f.VehicleID != 0 {
		back = vehiclePath(f.VehicleID)
	}
	if id := parseOptID(r.URL.Query().Get("from")); id != nil {
		// Duplicate: start from another kit's fields; nothing is saved yet.
		k, err := s.store.GetKit(r.Context(), *id)
		if err != nil {
			return err
		}
		// Another vehicle's kit is out of view while one is worked on, as
		// its own page is.
		if done, err := s.elsewhere(w, r, k.VehicleID, vehiclePath); done || err != nil {
			return err
		}
		f = duplicateKitForm(k, f.VehicleID)
		f.CopyOf = k.ID
		back = kitPath(k.ID)
	}
	f.Back = s.formBack(r, back)
	if f.VehicleID == 0 {
		// With one vehicle, the kit is for it.
		if f.VehicleID, err = s.soleVehicleID(r.Context()); err != nil {
			return err
		}
	}
	if f.VehicleID != 0 {
		// A copy (Duplicate, often for another vehicle) has only parts
		// that fit its vehicle, as the form offers only those.
		if f.Lines, err = s.fittingRows(r.Context(), f.Lines, f.VehicleID); err != nil {
			return err
		}
		if f.HalfwayLines, err = s.fittingRows(r.Context(), f.HalfwayLines, f.VehicleID); err != nil {
			return err
		}
	}
	return s.renderKitForm(w, r, http.StatusOK, f, true)
}

// duplicateKitForm is a new kit's form holding k's name, schedule, parts
// and notes, usually for another vehicle: the one worked on, else none yet,
// so the form asks. Parts whose item is archived are left out, as new work
// doesn't use them.
func duplicateKitForm(k stock.Kit, vehicleID int64) kitForm {
	f := kitFormFrom(k)
	f.ID, f.Version, f.Stored, f.VehicleID = 0, 0, "", vehicleID
	// Another vehicle's warranty may not ask for it, and a kit ticked with
	// no services logged yet can lose that warranty at once.
	f.WarrantyRequired = false
	f.Lines, f.HalfwayLines = nil, nil
	for _, l := range k.Lines {
		if !l.Archived {
			f.Lines = append(f.Lines, partRow(l.ItemID, l.Need, l.Unit, l.Shown))
		}
	}
	for _, l := range k.HalfwayLines {
		if !l.Archived {
			f.HalfwayLines = append(f.HalfwayLines, partRow(l.ItemID, l.Need, l.Unit, l.Shown))
		}
	}
	return f
}

func (s *Server) kitCreate(w http.ResponseWriter, r *http.Request) error {
	if err := parseForm(w, r); err != nil {
		return err
	}
	if done, err := s.savedBefore(w, r, parseFormKey(r), store.WhatKit, kitPath, "/services"); done || err != nil {
		return err
	}
	f, in, err := s.parseKitForm(r)
	if err != nil {
		return err
	}
	// New work is for the vehicle worked on (a form opened before a switch).
	msg, err := s.otherWork(r, in.VehicleID, "add this kit", false)
	if err != nil {
		return err
	}
	if msg != "" {
		f.Errors.Add("vehicle_id", msg)
	}
	if !f.Errors.Any() {
		id, err := s.store.CreateKit(r.Context(), in)
		if err == nil {
			s.redirect(w, r, kitPath(id), "Added "+in.Name)
			return nil
		}
		if s.savedAlready(w, r, err, kitPath, "/services") {
			return nil
		}
		if !formConflict(f.Errors, err) {
			return err
		}
	}
	return s.renderKitForm(w, r, http.StatusUnprocessableEntity, f, true)
}

func (s *Server) kitEdit(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	k, err := s.store.GetKit(r.Context(), id)
	if err != nil {
		return err
	}
	// Kits are on their vehicle's page.
	if done, err := s.elsewhere(w, r, k.VehicleID, vehiclePath); done || err != nil {
		return err
	}
	return s.renderKitForm(w, r, http.StatusOK, kitFormFrom(k), false)
}

func (s *Server) kitUpdate(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	// Saved already comes first: the first save moved the version on.
	if done, err := s.savedBefore(w, r, parseFormKey(r), store.WhatKit, kitPath, "/services"); done || err != nil {
		return err
	}
	f, in, err := s.parseKitForm(r)
	if err != nil {
		return err
	}
	f.ID = id
	if !f.Errors.Any() {
		err := s.store.UpdateKit(r.Context(), id, in)
		if err == nil {
			s.redirect(w, r, kitPath(id), "Saved "+in.Name)
			return nil
		}
		if s.savedAlready(w, r, err, kitPath, "/services") {
			return nil
		}
		if f.Stale = staleForm(err, kitPath(id)+"/edit"); f.Stale == nil && !formConflict(f.Errors, err) {
			return err
		}
	}
	// Deleted meanwhile, the form still shows what was typed.
	f.Stored = cmp.Or(f.Name, "kit")
	if k, err := s.store.GetKit(r.Context(), id); err == nil {
		f.Stored = k.Name
	}
	return s.renderKitForm(w, r, http.StatusUnprocessableEntity, f, false)
}

func (s *Server) kitDelete(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	page := kitPath(id)
	k, err := s.store.GetKit(r.Context(), id)
	if s.staleDelete(w, r, s.gone(r, err, store.WhatKit, id), page, "/services") {
		return nil
	} else if err != nil {
		return err
	}
	var conflict *store.ConflictError
	trashID, err := s.store.DeleteKit(r.Context(), id, parseVersion(r))
	if s.staleDelete(w, r, err, page, "/services") {
		return nil
	} else if errors.As(err, &conflict) {
		s.setFlash(w, "error", conflict.Message)
		s.redirect(w, r, page, "")
		return nil
	} else if err != nil {
		return err
	}
	s.redirectUndo(w, r, vehiclePath(k.VehicleID), "Deleted "+k.Name, trashID)
	return nil
}

// kitArchive hides a kit that has logged services.
func (s *Server) kitArchive(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	page := kitPath(id)
	k, err := s.store.GetKit(r.Context(), id)
	if s.staleButton(w, r, s.gone(r, err, store.WhatKit, id), page, "/services") {
		return nil
	} else if err != nil {
		return err
	}
	var conflict *store.ConflictError
	now := func() (string, bool, error) {
		v, err := s.store.GetKit(r.Context(), id)
		return v.Name, v.Archived(), err
	}
	err = s.store.ArchiveKit(r.Context(), id, parseVersion(r))
	if s.staleArchive(w, r, err, true, now, page, "/services") {
		return nil
	} else if errors.As(err, &conflict) {
		s.setFlash(w, "error", conflict.Message)
		s.redirect(w, r, page, "")
		return nil
	} else if err != nil {
		return err
	}
	services, err := s.store.KitServices(r.Context(), id)
	if err != nil {
		return err
	}
	msg := "Archived " + k.Name + ". "
	if services > 0 {
		msg += "Its " + pluralWord(services, "service keeps", "services keep") + " it; restore it any time."
	} else { // the last one was deleted since the page was opened
		msg += "Restore it any time."
	}
	s.redirect(w, r, page, msg)
	return nil
}

func (s *Server) kitRestore(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	page := kitPath(id)
	k, err := s.store.GetKit(r.Context(), id)
	if s.staleButton(w, r, s.gone(r, err, store.WhatKit, id), page, "/services") {
		return nil
	} else if err != nil {
		return err
	}
	now := func() (string, bool, error) {
		v, err := s.store.GetKit(r.Context(), id)
		return v.Name, v.Archived(), err
	}
	err = s.store.RestoreKit(r.Context(), id, parseVersion(r))
	if s.staleArchive(w, r, err, false, now, page, "/services") {
		return nil
	} else if err != nil {
		return err
	}
	s.redirect(w, r, page, "Restored "+k.Name)
	return nil
}

type kitPage struct {
	View         kitView
	Vehicle      stock.Vehicle
	Services     []stock.ServiceRecord // the user's own logged with the kit, newest first
	Book         []stock.ServiceRecord // the previous owners' (the service book)
	ServiceCount int                   // all services logged with the kit, on any vehicle
	Lines        []stock.KitLine       // the kit's lines in the order asked for
	HalfwayLines []stock.KitLine       // the kit's halfway lines in the order asked for
	Listed       map[int64]float64     // what the shopping list asks for of each item (stock.KitLine.Listed)
	Sort         sortHeads
	NextLines    []stock.KitLine // the next service's, none for an inspection
	Schedule     []stock.ScheduleRow
	History      *stock.History // the graph, nil without anything to draw
	HistoryView  string         // how this device shows it (historyView)
}

// Schedules counts the kinds of service the kit has now, each with its
// interval, for the Schedule's heading.
func (p kitPage) Schedules() int {
	n := 0
	for _, r := range p.Schedule {
		if r.Months != nil || r.Distance != nil {
			n++
		}
	}
	return n
}

// Active reports whether the kit can be done: neither it nor its vehicle is
// archived. Only then has its page the top card, with the kit's notes; else
// they are under the Schedule.
func (p kitPage) Active() bool { return !p.View.Kit.Archived() && !p.Vehicle.Archived() }

func (s *Server) kitShow(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	k, err := s.store.GetKit(ctx, id)
	if err != nil {
		return err
	}
	if done, err := s.elsewhere(w, r, k.VehicleID, vehiclePath); done || err != nil {
		return err
	}
	v, err := s.store.GetVehicle(ctx, k.VehicleID)
	if err != nil {
		return err
	}
	all, err := s.store.ListServices(ctx, store.ServiceFilter{VehicleID: k.VehicleID})
	if err != nil {
		return err
	}
	var done, book []stock.ServiceRecord
	for _, sr := range all {
		switch {
		case sr.KitID == nil || *sr.KitID != id:
		case sr.BeforePurchase():
			book = append(book, sr)
		default:
			done = append(done, sr)
		}
	}
	count, err := s.store.KitServices(ctx, id)
	if err != nil {
		return err
	}
	shopping, err := s.store.ListShopping(ctx)
	if err != nil {
		return err
	}
	listed := map[int64]float64{}
	for _, e := range shopping {
		if e.ItemID != nil && e.Quantity != nil {
			listed[*e.ItemID] = *e.Quantity
		}
	}
	order := kitSorts.parse(r.URL.Query())
	p := kitPage{
		Listed: listed,
		View:   s.kitViews([]stock.Kit{k}, []stock.Vehicle{v})[0], Vehicle: v, Services: done, Book: book, ServiceCount: count,
		Lines:        stock.SortKitLines(k.Lines, order.Key, order.Desc),
		HalfwayLines: stock.SortKitLines(k.HalfwayLines, order.Key, order.Desc),
		Sort:         sortHeads{Order: order, Path: kitPath(id)},
	}
	services := slices.Concat(done, book)
	p.NextLines = k.ActiveLines(k.VehicleOdometer, s.now())
	p.Schedule = k.Schedule(services, k.VehicleOdometer, s.now(), v.Archived())
	due := stock.Due{State: stock.DueNone}
	if p.View.Reminds() {
		due = p.View.Due
	}
	p.History = k.History(services, due, p.View.Next, v.Odometer, s.now(), v.ArchivedAt)
	p.HistoryView = historyView.from(r)
	s.render(w, r, http.StatusOK, "kit_show", View{Title: k.Name + " · " + v.Name, Nav: "services", Data: p})
	return nil
}

// kitShortfall puts the missing parts of a kit on the shopping list: of the
// schedule a parts card posts (halfway 0 or 1), or, from a page opened
// before the cards had the button, of the schedule due next.
func (s *Server) kitShortfall(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	ctx := r.Context()
	k, err := s.store.GetKit(ctx, id)
	if err != nil {
		return s.gone(r, err, store.WhatKit, id) // deleted in another tab: not a 404
	}
	if k.Archived() {
		// Archived in another tab: no new work for it, its parts included.
		s.setFlash(w, "error", k.Name+" is archived; restore it first.")
		s.redirect(w, r, kitPath(id), "")
		return nil
	}
	if v, err := s.store.GetVehicle(ctx, k.VehicleID); err != nil {
		return err
	} else if v.Archived() {
		s.setFlash(w, "error", v.Name+" is archived; restore it first.")
		s.redirect(w, r, kitPath(id), "")
		return nil
	}
	var added []listing
	missing := 0
	addShort := func(lines []stock.KitLine) error {
		for _, l := range lines {
			if short := l.Short(); short > 0 && !l.Archived {
				change, err := s.store.EnsureShopping(ctx, l.ItemID, short, stock.ShortNote("kit", k.Name)) // the note suggestions give
				if err != nil && !errors.Is(err, store.ErrNotFound) {
					return err
				}
				if err == nil && change != store.ListUnchanged {
					added = append(added, listing{Name: l.ItemName, Total: l.Qty(short), Raised: change == store.ListRaised})
				}
				missing++
			}
		}
		return nil
	}
	switch r.FormValue("halfway") {
	case "0":
		if err := addShort(k.Lines); err != nil {
			return err
		}
	case "1":
		if err := addShort(k.HalfwayLines); err != nil {
			return err
		}
	default:
		if err := addShort(k.ActiveLines(k.VehicleOdometer, s.now())); err != nil {
			return err
		}
		// Nothing missing for the schedule due next: offer the other one's
		// (an inspection takes none: the full service's). Parts that are
		// missing but already listed don't count as nothing.
		insp := k.NextIsInspection(k.VehicleOdometer, s.now())
		if missing == 0 && (k.Halfway || insp) {
			other := k.HalfwayLines
			if insp || k.NextIsHalfway(k.VehicleOdometer, s.now()) {
				other = k.Lines
			}
			if err := addShort(other); err != nil {
				return err
			}
		}
	}
	back := s.back(r, kitPath(id))
	switch {
	case len(added) > 0:
		s.redirect(w, r, back, addedToShopping(added, "missing part"))
	case missing > 0:
		s.redirectInfo(w, r, back, "Everything missing is already on the shopping list")
	default:
		s.redirectInfo(w, r, back, "Nothing is missing for this kit")
	}
	return nil
}
