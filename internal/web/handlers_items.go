package web

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

// ---- Item form ----

type skuRow struct {
	Code, Kind, Brand, Pack, PackUnit string
	Error                             string
	WrongPack                         bool // Error is about the pack size, not the code
	// n is the row's place among the SKUs saved (stock.ItemInput.SKUs),
	// whose errors are keyed sku_<n>; -1 for an empty row, not saved.
	n int
}

type itemForm struct {
	ID                          int64
	Name, Brand, Category, Unit string
	Quantity, QuantityUnit      string
	QuantityWas                 string // base units, as the edit form was opened
	// ShownIn is Shown in: "" is Auto (stock.Item.ShownIn).
	ShownIn                    string
	MinQuantity, MinUnit       string
	ExpiresOn, Location, Notes string
	// How the starting stock of a new item was bought (create only), and
	// the free-text shopping list entry it was bought from, if any.
	TotalPrice, Supplier, BoughtOn, BoughtNote string
	ShoppingID                                 int64
	ShoppingV                                  int64 // the shopping list's vehicle it was bought from (v), 0 for the whole list
	CopyOf                                     int64 // the item it is a copy of, when that is for archived vehicles too (copyNote)
	VehicleIDs                                 []int64
	SKUs                                       []skuRow
	Errors                                     stock.Errors
	// Stored is the saved name while editing, for the heading: what is
	// typed may be blank.
	Stored string
	// StoredVehicles are the ones it is tagged with while editing: an
	// archived one stays on offer though it was unticked.
	StoredVehicles []int64
	Back           string // a new item's Cancel (formBack)
	// Version is the item's version as the edit form was opened, posted
	// back unchanged; Stale is set when saving was refused for it.
	Version int
	Stale   *staleNote
	FormKey string // the form's one-time key, kept when it comes back with errors
}

// UnitKind is what Counted in shows checked: the item's unit as its kind
// (a volume in fl oz is Volume, as one in ml).
func (f itemForm) UnitKind() string { return string(stock.Unit(f.Unit).Kind()) }

// ShownFollows reports whether Shown in is still what In stock's unit starts
// it as (stock.DefaultShown), so it goes on following it; not once another
// was picked.
func (f itemForm) ShownFollows() bool {
	return f.ShownIn == stock.DefaultShown(itemUnit(f.Unit, f.Quantity, f.QuantityUnit), f.QuantityUnit)
}

type itemFormPage struct {
	Form            itemForm
	IsNew           bool
	Vehicles        []stock.Vehicle
	OnlyArchived    bool // with no Vehicles: there are archived ones
	Brands          []string
	Categories      []string
	Locations       []string
	Suppliers       []string
	Units           []stock.Unit
	SubUnits        []stock.SubUnit
	ShownUnits      []stock.SubUnit // Shown in's, after Auto: no pcs
	SKUKinds        []stock.SKUKind
	Matches         []matchRow // for a new item from the shopping list: items with its name
	MatchVehicles   map[int64]stock.Vehicle
	ShoppingVersion int // for its Matches buttons
}

func itemFormFromItem(it stock.Item) itemForm {
	f := itemForm{
		ID: it.ID, Name: it.Name, Brand: it.Brand, Category: it.Category, Unit: string(it.Unit),
		Location: it.Location, Notes: it.Notes, VehicleIDs: it.VehicleIDs, Stored: it.DisplayName(), Version: it.Version,
	}
	f.Quantity, f.QuantityUnit = stock.SplitIn(it.Quantity, it.Unit, it.ShownIn)
	f.QuantityWas = stock.FormatNumber(it.Quantity)
	f.ShownIn = it.ShownIn
	if it.MinQuantity != nil {
		f.MinQuantity, f.MinUnit = stock.SplitIn(*it.MinQuantity, it.Unit, it.ShownIn)
	} else {
		_, f.MinUnit = stock.SplitIn(0, it.Unit, it.ShownIn)
	}
	if it.ExpiresOn != nil {
		f.ExpiresOn = it.ExpiresOn.Format("2006-01-02")
	}
	for _, s := range it.FormSKUs() {
		row := skuRow{Code: s.Code, Kind: string(s.Kind), Brand: s.Brand}
		if s.PackSize != nil {
			row.Pack, row.PackUnit = stock.SplitIn(*s.PackSize, it.Unit, s.PackUnit)
		}
		f.SKUs = append(f.SKUs, row)
	}
	return f
}

// shownUnits are the units Shown in offers after Auto: every sub unit
// but pcs (pieces are always Auto). app.js shows the item's own.
func shownUnits() []stock.SubUnit {
	var out []stock.SubUnit
	for _, su := range stock.SubUnits {
		if su.Base != stock.UnitPiece {
			su.SepBefore = false // it offers one system, In stock's
			out = append(out, su)
		}
	}
	return out
}

// parseItemForm reads the posted item form. Problems are recorded in
// form.Errors; the returned input is only meaningful without errors. The
// purchase fields are only read for a new item (isNew); dates are checked
// against today.
func parseItemForm(r *http.Request, isNew bool, today time.Time) (itemForm, stock.ItemInput) {
	f := itemForm{
		Name: formText(r, "name"), Brand: formText(r, "brand"), Category: formText(r, "category"),
		Unit: formText(r, "unit"), Quantity: formText(r, "quantity"), QuantityUnit: formText(r, "quantity_unit"),
		QuantityWas: formText(r, "quantity_was"), ShownIn: formText(r, "shown_in"),
		MinQuantity: formText(r, "min_quantity"), MinUnit: formText(r, "min_unit"), ExpiresOn: formText(r, "expires_on"),
		Location: formText(r, "location"), Notes: formText(r, "notes"), VehicleIDs: parseIDs(r.PostForm["vehicle"]),
		Version: parseVersion(r), FormKey: parseFormKey(r), Back: postedBack(r, "/stock"), Errors: stock.Errors{},
	}
	checkFormKey(f.Errors, f.FormKey)
	in := stock.ItemInput{
		Name: f.Name, Brand: f.Brand, Category: f.Category, Unit: itemUnit(f.Unit, f.Quantity, f.QuantityUnit),
		ShownIn:  f.ShownIn,
		Location: f.Location, Notes: f.Notes, VehicleIDs: append([]int64(nil), f.VehicleIDs...), Version: f.Version,
		FormKey: f.FormKey,
	}
	unit := unitOrDefault(string(in.Unit))
	if q, err := parseOptAmount(f.Quantity, unit, f.QuantityUnit); err != nil {
		f.Errors.Add("quantity", err.Error())
	} else if q != nil {
		in.Quantity = *q
	} else if !isNew {
		// Blank would mean 0 and silently empty the stock.
		f.Errors.Add("quantity", "Enter the amount in stock (0 if none)")
	}
	if isNew {
		f.TotalPrice, f.Supplier, f.BoughtOn, f.BoughtNote = formText(r, "total_price"), formText(r, "supplier"), formText(r, "bought_on"), formText(r, "bought_note")
		in.Supplier = f.Supplier
		in.BoughtNote = f.BoughtNote
		if id := parseOptID(formText(r, "shopping_id")); id != nil {
			f.ShoppingID, f.ShoppingV = *id, listVehicle(r)
		}
		if id := parseOptID(formText(r, "copy_of")); id != nil {
			f.CopyOf = *id
		}
		if p, err := parseOptMoney(f.TotalPrice); err != nil {
			f.Errors.Add("total_price", err.Error())
		} else {
			in.TotalPrice = p
		}
		if d, err := parseEventDate(f.BoughtOn, today); err != nil {
			f.Errors.Add("bought_on", err.Error())
		} else {
			in.BoughtOn = d
		}
		if f.ShoppingID != 0 && in.Quantity == 0 && f.Errors["quantity"] == "" {
			// Ticking the entry off with nothing in stock would lose it.
			f.Errors.Add("quantity", "Enter how much you bought")
		}
	}
	if was, err := strconv.ParseFloat(f.QuantityWas, 64); err == nil {
		in.QuantityWas = &was
	}
	if q, err := parseOptAmount(f.MinQuantity, unit, f.MinUnit); err != nil {
		f.Errors.Add("min_quantity", err.Error())
	} else {
		in.MinQuantity = q
	}
	if d, err := parseBestBefore(f.ExpiresOn); err != nil {
		f.Errors.Add("expires_on", err.Error())
	} else {
		in.ExpiresOn = d
	}

	codes, kinds := r.PostForm["sku_code"], r.PostForm["sku_kind"]
	brands := r.PostForm["sku_brand"]
	packs, packUnits := r.PostForm["sku_pack"], r.PostForm["sku_pack_unit"]
	at := func(vals []string, i int) string {
		if i < len(vals) {
			return vals[i]
		}
		return ""
	}
	n := 0 // the next row Normalize keeps
	for i := range codes {
		row := skuRow{Code: at(codes, i), Kind: at(kinds, i), Brand: at(brands, i), Pack: at(packs, i), PackUnit: at(packUnits, i)}
		if strings.TrimSpace(row.Code) == "" && strings.TrimSpace(row.Brand) == "" && strings.TrimSpace(row.Pack) == "" {
			continue // empty row: its type and unit are a select's default, not typed
		}
		sku := stock.SKU{Code: row.Code, Kind: stock.SKUKind(row.Kind), Brand: row.Brand}
		if p, err := parseOptAmount(row.Pack, unit, row.PackUnit); err != nil {
			row.Error, row.WrongPack = "Pack size: "+err.Error(), true
			f.Errors.Add("skus", "Check the highlighted rows")
		} else if p != nil {
			// The unit typed after the number, else the one picked: the
			// pack reads as its label does (1 L), not in the item's unit.
			sku.PackSize, sku.PackUnit = p, stock.ShownOf(unit.Kind(), row.Pack, row.PackUnit)
		}
		row.n = -1
		if strings.TrimSpace(sku.Code) != "" || strings.TrimSpace(sku.Brand) != "" || sku.PackSize != nil {
			row.n = n
			n++
		}
		f.SKUs = append(f.SKUs, row)
		in.SKUs = append(in.SKUs, sku)
	}

	in.Normalize()
	for k, v := range in.Validate() {
		f.Errors.Add(k, v)
	}
	f.markSKUErrors()
	return f, in
}

// markSKUErrors puts each SKU's error (sku_<n>, from Validate or the
// store) on its row.
func (f *itemForm) markSKUErrors() {
	for i, row := range f.SKUs {
		if row.n < 0 || row.Error != "" {
			continue
		}
		if msg, ok := f.Errors[fmt.Sprintf("sku_%d", row.n)]; ok {
			f.SKUs[i].Error, f.SKUs[i].WrongPack = msg, strings.HasPrefix(msg, "Pack size")
			f.Errors.Add("skus", "Check the highlighted rows")
		}
	}
}

func (s *Server) itemFormPage(r *http.Request, f itemForm, isNew bool) (itemFormPage, error) {
	ctx := r.Context()
	vehicles, err := s.store.ListVehicles(ctx)
	if err != nil {
		return itemFormPage{}, err
	}
	brands, err := s.store.Brands(ctx)
	if err != nil {
		return itemFormPage{}, err
	}
	cats, err := s.store.Categories(ctx)
	if err != nil {
		return itemFormPage{}, err
	}
	locs, err := s.store.Locations(ctx)
	if err != nil {
		return itemFormPage{}, err
	}
	suppliers, err := s.store.Suppliers(ctx)
	if err != nil {
		return itemFormPage{}, err
	}
	// One empty SKU row to type into, as in every repeating list (withEmptyRow).
	f.SKUs = append(f.SKUs, skuRow{Kind: string(stock.SKUOEM)})
	return itemFormPage{
		Form: f, IsNew: isNew, Vehicles: activeVehicles(vehicles, append(f.StoredVehicles, f.VehicleIDs...)...), OnlyArchived: len(vehicles) > 0, Brands: brands, Categories: cats, Locations: locs,
		Suppliers: suppliers, Units: stock.Units, SubUnits: stock.SubUnits, ShownUnits: shownUnits(), SKUKinds: stock.SKUKinds,
	}, nil
}

func (s *Server) itemNew(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	if done, err := s.refuseArchived(w, r, parseIDs(q["vehicle"])...); done || err != nil {
		return err
	}
	back := "/stock"
	if ids := parseIDs(q["vehicle"]); len(ids) == 1 {
		back = vehiclePath(ids[0])
	}
	f := itemForm{
		Unit: string(stock.UnitPiece), QuantityUnit: "pcs", MinUnit: "pcs", VehicleIDs: parseIDs(q["vehicle"]),
		BoughtOn: s.now().Format("2006-01-02"),
	}
	if u := stock.Unit(q.Get("unit")); u.Valid() {
		f.Unit = string(u)
		_, f.QuantityUnit = stock.SplitForInput(0, u)
		if sub := q.Get("quantity_unit"); sub != "" && stock.ValidShown(u, sub) {
			f.QuantityUnit = sub // Save and add another: the one picked
		}
		f.MinUnit = f.QuantityUnit
		f.ShownIn = stock.DefaultShown(u, f.QuantityUnit)
	}
	f.Category = q.Get("category")
	f.Location = q.Get("location")
	if !q.Has("vehicle") && !q.Has("from") && !q.Has("shopping") {
		// It starts with the vehicle being worked on; something new from the
		// shopping list starts with none, like its entry. (An item isn't
		// work on a vehicle: it may fit several, so its vehicles stay a
		// choice on the form, also while one is worked on.)
		wid, err := s.working(r)
		if err != nil {
			return err
		}
		if wid != 0 {
			f.VehicleIDs = []int64{wid}
		}
	}
	var shoppingVersion int
	var note *Flash
	if id := parseOptID(q.Get("from")); id != nil {
		// Duplicate: start from another item's fields; nothing is saved yet.
		it, err := s.store.GetItem(r.Context(), *id)
		if err != nil {
			return err
		}
		f = duplicateForm(it, f.BoughtOn)
		// Not for an archived vehicle: that would be new work for it.
		vehicles, err := s.store.ListVehicles(r.Context())
		if err != nil {
			return err
		}
		f.VehicleIDs = slices.DeleteFunc(slices.Clone(f.VehicleIDs), func(id int64) bool {
			return slices.ContainsFunc(vehicles, func(v stock.Vehicle) bool { return v.ID == id && v.Archived() })
		})
		if note = copyNote(it, vehicles, f.VehicleIDs); note != nil {
			f.CopyOf = it.ID
		}
		back = itemPath(it.ID)
	}
	if code := strings.Join(strings.Fields(q.Get("barcode")), ""); stock.ValidGTIN(code) {
		// A scanned barcode nothing in stock has (the stock's empty state).
		f.SKUs = []skuRow{{Code: code, Kind: string(stock.SKUBarcode)}}
	}
	if id := parseOptID(q.Get("shopping")); id != nil {
		// Something new bought from the shopping list.
		e, err := s.store.GetShopping(r.Context(), *id)
		if errors.Is(err, store.ErrNotFound) { // Back, once it was ticked off
			s.shoppingGone(w, r, "")
			return nil
		}
		if err != nil {
			return err
		}
		if e.ItemID != nil { // linked to an item since
			s.redirect(w, r, boughtPath(r, e.ID), "")
			return nil
		}
		f.ShoppingID, f.ShoppingV, f.Name, f.Notes, f.Unit = e.ID, vehicleParam(q), e.FreeText, e.Note, string(e.ItemUnit)
		// The form carries the entry's version: saving ticks it off.
		f.Version, shoppingVersion = e.Version, e.Version
		// In the unit it was typed in: "5 qt" of oil makes an item shown
		// in qt, "1 L" of coolant one on Auto (DefaultShown).
		f.ShownIn = stock.DefaultShown(e.ItemUnit, e.ItemShown)
		_, f.MinUnit = stock.SplitIn(0, e.ItemUnit, e.ItemShown)
		f.QuantityUnit = f.MinUnit
		if e.Quantity != nil {
			f.Quantity, f.QuantityUnit = stock.SplitIn(*e.Quantity, e.ItemUnit, e.ItemShown)
		}
		f.Back = shoppingListPath(r) // the list, not the Bought page
	} else {
		f.Back = s.formBack(r, back)
	}
	page, err := s.itemFormPage(r, f, true)
	if err != nil {
		return err
	}
	if f.ShoppingID != 0 {
		if page.Matches, page.MatchVehicles, err = s.shoppingMatches(r.Context(), f.Name, f.ShoppingV); err != nil {
			return err
		}
		page.ShoppingVersion = shoppingVersion
	}
	s.render(w, r, http.StatusOK, "item_form", View{Title: "Add item", Nav: "stock", Flash: note, Data: page})
	return nil
}

// copyNote is what the form of a copy of it says of the archived vehicles
// the copy isn't for (leftOut), nil without any; picked are the vehicles the
// form has now.
func copyNote(it stock.Item, vehicles []stock.Vehicle, picked []int64) *Flash {
	var left []string
	for _, v := range vehicles {
		if v.Archived() && slices.Contains(it.VehicleIDs, v.ID) {
			left = append(left, v.Name)
		}
	}
	if len(left) == 0 {
		return nil
	}
	return &Flash{Kind: "info", Message: leftOut(left, len(picked) > 0, len(activeVehicles(vehicles)) > 0)}
}

// leftOut says why a copy (Duplicate) starts without the archived vehicles
// its item is for, named here, and, when it starts with none, what saving it
// like that makes it. canPick: there are active ones to pick instead.
func leftOut(archived []string, others, canPick bool) string {
	msg := andList(archived) + pluralWord(len(archived), " is archived, so this copy isn't for it.", " are archived, so this copy isn't for them.")
	switch {
	case others:
		return msg
	case canPick:
		return msg + " Pick a vehicle, or the item will be General."
	}
	return msg + " The item will be General."
}

func (s *Server) itemCreate(w http.ResponseWriter, r *http.Request) error {
	if err := parseForm(w, r); err != nil {
		return err
	}
	// A repeat goes to the item, whatever the first save changed since.
	if done, err := s.savedBefore(w, r, parseFormKey(r), store.WhatItem, itemPath, "/stock"); done || err != nil {
		return err
	}
	f, in := parseItemForm(r, true, s.now())
	if in.BoughtOn == nil {
		in.BoughtOn = s.today()
	}
	if !f.Errors.Any() {
		var id, trashID int64
		var err error
		if f.ShoppingID != 0 {
			id, trashID, err = s.store.CreateItemFromShopping(r.Context(), f.ShoppingID, f.Version, in)
		} else {
			id, err = s.store.CreateItem(r.Context(), in)
		}
		if s.savedAlready(w, r, err, itemPath, "/stock") {
			return nil
		}
		if f.ShoppingID != 0 && errors.Is(err, store.ErrNotFound) {
			// Ticked off elsewhere, or this form was saved already. Keep what
			// was typed, and let the next save add it as a plain new item.
			f.ShoppingID = 0
			f.Errors.Add("form", "The shopping list entry is gone (ticked off, or this item was saved already). Check your stock, or save again to add it anyway.")
		} else if err == nil {
			if f.ShoppingID != 0 {
				// Undo puts the entry back on the list; the item stays.
				// Back to the list's part it came from (v).
				s.redirectUndo(w, r, shoppingListPath(r), "Added "+displayInput(in)+" to stock", trashID)
				return nil
			}
			if r.PostFormValue("next") == "new" {
				q := url.Values{"unit": {string(in.Unit)}, "quantity_unit": {stock.ShownOf(in.Unit, f.Quantity, f.QuantityUnit)}, "category": {in.Category}, "location": {in.Location}}
				for _, v := range in.VehicleIDs {
					q.Add("vehicle", strconv.FormatInt(v, 10))
				}
				if len(in.VehicleIDs) == 0 {
					q.Set("vehicle", "") // General: not the vehicle worked on
				}
				q.Set("back", f.Back)
				s.redirect(w, r, "/items/new?"+q.Encode(), "Added "+displayInput(in)+". Add the next one.")
				return nil
			}
			s.redirect(w, r, itemPath(id), "Added "+displayInput(in))
			return nil
		} else if f.Stale = staleForm(err, itemFromListPath(f.ShoppingID, f.ShoppingV)); f.Stale == nil && !formConflict(f.Errors, err) {
			// An entry changed meanwhile (put back from the trash) gets the
			// banner, keeping what was typed.
			return err
		}
		f.markSKUErrors() // a barcode on another item
	}
	page, err := s.itemFormPage(r, f, true)
	if err != nil {
		return err
	}
	if f.ShoppingID != 0 {
		if page.Matches, page.MatchVehicles, err = s.shoppingMatches(r.Context(), f.Name, f.ShoppingV); err != nil {
			return err
		}
		e, err := s.store.GetShopping(r.Context(), f.ShoppingID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		page.ShoppingVersion = e.Version
	}
	var note *Flash
	if f.CopyOf != 0 {
		// Still a copy, so it still says whom it isn't for; one of an item
		// deleted meanwhile has nothing to say.
		it, err := s.store.GetItem(r.Context(), f.CopyOf)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		vehicles, err := s.store.ListVehicles(r.Context())
		if err != nil {
			return err
		}
		note = copyNote(it, vehicles, f.VehicleIDs)
	}
	s.render(w, r, http.StatusUnprocessableEntity, "item_form", View{Title: "Add item", Nav: "stock", Flash: note, Data: page})
	return nil
}

// duplicateForm is a new-item form that starts from it: the same fields,
// SKUs and vehicles, but no stock and no best-before date. Its barcodes
// come along to be changed: saving refuses one that is on another item.
func duplicateForm(it stock.Item, boughtOn string) itemForm {
	f := itemFormFromItem(it)
	f.ID, f.QuantityWas, f.ExpiresOn, f.BoughtOn = 0, "", "", boughtOn
	f.Quantity = ""
	_, f.QuantityUnit = stock.SplitIn(0, it.Unit, it.ShownIn)
	f.Name = it.Name + " (copy)"
	if utf8.RuneCountInString(f.Name) > 200 {
		f.Name = it.Name
	}
	return f
}

func (s *Server) itemEdit(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	it, err := s.store.GetItem(r.Context(), id)
	if err != nil {
		return err
	}
	page, err := s.itemFormPage(r, itemFormFromItem(it), false)
	if err != nil {
		return err
	}
	s.render(w, r, http.StatusOK, "item_form", View{Title: "Edit " + page.Form.Stored, Nav: "stock", Data: page})
	return nil
}

func (s *Server) itemUpdate(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	// Saved already comes first: the first save moved the version on.
	if done, err := s.savedBefore(w, r, parseFormKey(r), store.WhatItem, itemPath, "/stock"); done || err != nil {
		return err
	}
	f, in := parseItemForm(r, false, s.now())
	f.ID = id
	if !f.Errors.Any() {
		err := s.store.UpdateItem(r.Context(), id, in, *s.today())
		if err == nil {
			s.redirect(w, r, itemPath(id), "Saved "+displayInput(in))
			return nil
		}
		if s.savedAlready(w, r, err, itemPath, "/stock") {
			return nil
		}
		// Changed or deleted meanwhile: say so, and keep what was typed.
		if f.Stale = staleForm(err, itemPath(id)+"/edit"); f.Stale == nil && !formConflict(f.Errors, err) {
			return err
		}
		f.markSKUErrors() // a barcode on another item
	}
	// Deleted meanwhile, the form still shows what was typed.
	f.Stored = cmp.Or(strings.TrimSpace(f.Brand+" "+f.Name), "item")
	if it, err := s.store.GetItem(r.Context(), id); err == nil {
		f.Stored, f.StoredVehicles = it.DisplayName(), it.VehicleIDs
	}
	page, err := s.itemFormPage(r, f, false)
	if err != nil {
		return err
	}
	s.render(w, r, http.StatusUnprocessableEntity, "item_form", View{Title: "Edit " + f.Stored, Nav: "stock", Data: page})
	return nil
}

// formConflict copies store errors that belong to a form field into errs.
func formConflict(errs stock.Errors, err error) bool {
	var conflict *store.ConflictError
	var short *store.InsufficientStockError
	var stale *store.StaleError
	switch {
	case errors.As(err, &stale):
		// Forms that carry a version show it as a banner (staleForm); this
		// is for any other form, so it never reads as a missing reference.
		errs.Add("form", stale.Error())
		return true
	case errors.As(err, &conflict):
		errs.Add(conflict.Field, conflict.Message)
		return true
	case errors.As(err, &short):
		errs.Add("parts", short.Error())
		return true
	case errors.Is(err, store.ErrNotFound):
		errs.Add("form", "Something referenced here no longer exists. Reload and try again.")
		return true
	}
	var verrs stock.Errors
	if errors.As(err, &verrs) {
		for k, v := range verrs {
			errs.Add(k, v)
		}
		return true
	}
	return false
}

func displayInput(in stock.ItemInput) string {
	return stock.Item{Brand: in.Brand, Name: in.Name}.DisplayName()
}

func (s *Server) itemDelete(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	it, err := s.store.GetItem(r.Context(), id)
	if s.staleDelete(w, r, s.gone(r, err, store.WhatItem, id), itemPath(id), "/stock") {
		return nil
	} else if err != nil {
		return err
	}
	var conflict *store.ConflictError
	trashID, err := s.store.DeleteItem(r.Context(), id, parseVersion(r))
	if s.staleDelete(w, r, err, itemPath(id), "/stock") {
		return nil
	} else if errors.As(err, &conflict) {
		// Used since the page was opened: keep it and say why.
		s.setFlash(w, "error", conflict.Message)
		s.redirect(w, r, itemPath(id), "")
		return nil
	} else if err != nil {
		return err
	}
	s.redirectUndo(w, r, "/stock", "Deleted "+it.DisplayName(), trashID)
	return nil
}

// itemArchive hides an item that other records refer to.
func (s *Server) itemArchive(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	it, err := s.store.GetItem(r.Context(), id)
	if s.staleButton(w, r, s.gone(r, err, store.WhatItem, id), itemPath(id), "/stock") {
		return nil
	} else if err != nil {
		return err
	}
	now := func() (string, bool, error) {
		v, err := s.store.GetItem(r.Context(), id)
		return v.DisplayName(), v.Archived(), err
	}
	listTrash, err := s.store.ArchiveItem(r.Context(), id, parseVersion(r))
	if s.staleArchive(w, r, err, true, now, itemPath(id), "/stock") {
		return nil
	} else if err != nil {
		return err
	}
	moves, err := s.store.ListMovements(r.Context(), store.MovementFilter{ItemID: id, Limit: 1})
	if err != nil {
		return err
	}
	msg := "Archived " + it.DisplayName() + ". Restore it any time."
	if len(moves) > 0 {
		msg = "Archived " + it.DisplayName() + ". Its stock changes stay; restore it any time."
	}
	if listTrash != 0 {
		msg += " Its shopping list entry is in the trash."
	}
	s.redirect(w, r, itemPath(id), msg)
	return nil
}

func (s *Server) itemRestore(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	it, err := s.store.GetItem(r.Context(), id)
	if s.staleButton(w, r, s.gone(r, err, store.WhatItem, id), itemPath(id), "/stock") {
		return nil
	} else if err != nil {
		return err
	}
	now := func() (string, bool, error) {
		v, err := s.store.GetItem(r.Context(), id)
		return v.DisplayName(), v.Archived(), err
	}
	err = s.store.RestoreItem(r.Context(), id, parseVersion(r))
	if s.staleArchive(w, r, err, false, now, itemPath(id), "/stock") {
		return nil
	} else if err != nil {
		return err
	}
	s.redirect(w, r, itemPath(id), "Restored "+it.DisplayName())
	return nil
}

// ---- Item detail ----

type movementForm struct {
	Kind, Amount, AmountUnit, TotalPrice, Supplier, OccurredOn, Note string
	ExpiresOn                                                        string // purchases only
	Errors                                                           stock.Errors
	// The shopping list entry's version and a refusal for it, on the Bought
	// form (see itemForm); the item page's stock changes don't have one.
	Version int
	Stale   *staleNote
	FormKey string // see itemForm
}

type itemPage struct {
	Item       stock.Item
	Vehicles   []stock.Vehicle
	VehicleMap map[int64]stock.Vehicle
	Movements  []stock.Movement
	Kits       []kitView
	Prices     *stock.Prices // nil for one never paid for
	PricesView string        // how this device shows them (pricesView)
	StockValue *float64
	Move       movementForm
	OnShopping bool
	// ShoppingElsewhere: on another vehicle's part of the list than the one
	// worked on.
	ShoppingElsewhere bool
	SubUnits          []stock.SubUnit
	Suppliers         []string
	ExpiryState       string
	Usage             stock.ItemUsage
	Page              int    // of Movements, 1 the newest
	Changes           int    // how many stock changes there are, on every page
	Today             string // yyyy-mm-dd, the default date of a stock change
	History           sortHeads
}

// Newer and Older are where the Activity card's pager leads, in the same
// order; "" for none.
func (p itemPage) Newer() template.URL {
	if p.Page == 1 {
		return ""
	}
	return p.pageHref(p.Page - 1)
}

// Older: see Newer.
func (p itemPage) Older() template.URL {
	if p.Page*stock.Current().ItemPageSize >= p.Changes {
		return ""
	}
	return p.pageHref(p.Page + 1)
}

func (p itemPage) pageHref(n int) template.URL {
	q := p.History.Order.Values()
	if n > 1 {
		q.Set("page", strconv.Itoa(n))
	}
	return template.URL(joinQuery(itemPath(p.Item.ID), q.Encode()) + "#history") //nolint:gosec // our own path and a url.Values query
}

func (s *Server) loadItemPage(r *http.Request, id int64, move movementForm) (itemPage, error) {
	ctx := r.Context()
	it, err := s.store.GetItem(ctx, id)
	if err != nil {
		return itemPage{}, err
	}
	vehicles, err := s.store.ListVehicles(ctx)
	if err != nil {
		return itemPage{}, err
	}
	order := historySorts.parse(r.URL.Query())
	f := store.MovementFilter{ItemID: id, Sort: order.Key, Desc: order.Desc, Limit: stock.Current().ItemPageSize}
	changes, err := s.store.CountMovements(ctx, f)
	if err != nil {
		return itemPage{}, err
	}
	// Past the end (the last one of a page deleted), the last page.
	page := min(parsePage(r), max(1, (changes+f.Limit-1)/f.Limit))
	f.Offset = (page - 1) * f.Limit
	moves, err := s.store.ListMovements(ctx, f)
	if err != nil {
		return itemPage{}, err
	}
	kits, err := s.store.ListKits(ctx, store.KitFilter{ItemID: id, IncludeArchived: true})
	if err != nil {
		return itemPage{}, err
	}
	purchases, err := s.store.Purchases(ctx, id)
	if err != nil {
		return itemPage{}, err
	}
	usage, err := s.store.ItemUsage(ctx, id)
	if err != nil {
		return itemPage{}, err
	}
	shopping, err := s.store.ListShopping(ctx)
	if err != nil {
		return itemPage{}, err
	}
	suppliers, err := s.store.Suppliers(ctx)
	if err != nil {
		return itemPage{}, err
	}
	p := itemPage{
		Item: it, Vehicles: vehicles, VehicleMap: vehicleMap(vehicles), Movements: moves, Kits: s.kitViews(kits, vehicles),
		Prices: stock.PricesOf(purchases, it.Unit, it.ShownIn), PricesView: pricesView.usual, Move: move, SubUnits: stock.SubUnitsFor(it.Unit), Suppliers: suppliers,
		ExpiryState: it.ExpiryState(s.now(), stock.Current().ExpiringDays), Usage: usage,
		Page: page, Changes: changes, Today: s.now().Format("2006-01-02"),
		History: sortHeads{Order: order, Path: itemPath(id), Anchor: "history"},
	}
	// The header names the item's vehicle; with none, the only active one
	// is the scope.
	if len(it.VehicleIDs) == 1 {
		scopeKits(p.Kits, it.VehicleIDs[0])
	} else if len(it.VehicleIDs) == 0 {
		scopeKits(p.Kits, soleVehicle(vehicles))
	}
	// With one shop there is nothing to switch to, whatever the device chose.
	if p.Prices != nil && p.Prices.ByShop() {
		p.PricesView = pricesView.from(r)
	}
	if n := len(purchases); n > 0 && !it.IsOut() {
		v := purchases[n-1].Unit * it.Quantity
		p.StockValue = &v
	}
	working := workingOn(r, vehicles)
	for _, e := range shopping {
		if e.ItemID != nil && *e.ItemID == id {
			p.OnShopping = true
			// Another vehicle's part of the list is out of view while one
			// is worked on: the badge says so, without a link to a list
			// that doesn't show it.
			p.ShoppingElsewhere = working != 0 && !e.For(working)
		}
	}
	if p.Move.Kind == "" {
		p.Move.Kind = string(stock.MoveBought)
	}
	if p.Move.AmountUnit == "" {
		_, p.Move.AmountUnit = stock.SplitIn(0, it.Unit, it.ShownIn)
	}
	if p.Move.OccurredOn == "" {
		p.Move.OccurredOn = s.now().Format("2006-01-02")
	}
	return p, nil
}

func (s *Server) itemShow(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	p, err := s.loadItemPage(r, id, movementForm{})
	if err != nil {
		return err
	}
	s.render(w, r, http.StatusOK, "item_show", View{Title: p.Item.DisplayName(), Nav: "stock", Data: p})
	return nil
}

// itemMovement records a purchase, a use or an adjustment from the item page.
func (s *Server) itemMovement(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	if done, err := s.savedBefore(w, r, parseFormKey(r), store.WhatItem, itemPath, "/stock"); done || err != nil {
		return err
	}
	it, err := s.store.GetItem(r.Context(), id)
	if err != nil {
		return s.gone(r, err, store.WhatItem, id) // deleted in another tab: not a 404
	}
	if it.Archived() {
		s.setFlash(w, "error", it.DisplayName()+" is archived; restore it first.")
		s.redirect(w, r, itemPath(id), "")
		return nil
	}
	f := movementForm{
		Kind: formText(r, "kind"), Amount: formText(r, "amount"), AmountUnit: formText(r, "amount_unit"),
		TotalPrice: formText(r, "total_price"), Supplier: formText(r, "supplier"), OccurredOn: formText(r, "occurred_on"),
		Note: formText(r, "note"), ExpiresOn: formText(r, "expires_on"), FormKey: parseFormKey(r), Errors: stock.Errors{},
	}
	checkFormKey(f.Errors, f.FormKey)
	kind, _ := stock.ParseMovementKind(f.Kind)
	in := stock.MovementInput{ItemID: id, Kind: kind, Note: f.Note, FormKey: f.FormKey}
	f.Kind = string(kind)
	switch in.Kind {
	case stock.MoveBought, stock.MoveUsed, stock.MoveAdjusted:
	default:
		// Only these three have a form; starting stock and service parts
		// are recorded by the app itself.
		in.Kind, f.Kind = stock.MoveBought, string(stock.MoveBought)
		f.Errors.Add("kind", "Unknown type of stock change")
	}
	amount, err := stock.ParseAmount(f.Amount, it.Unit, f.AmountUnit)
	if err != nil {
		f.Errors.Add("amount", amountError(err, it.Unit, "Enter an amount"))
	}
	switch in.Kind {
	case stock.MoveUsed:
		in.Delta = -amount
	case stock.MoveAdjusted:
		// An adjustment sets the stock to the amount on the shelf; the store works
		// out the change under a row lock.
		in.Delta = amount
	default:
		in.Delta = amount
	}
	if d, err := parseEventDate(f.OccurredOn, s.now()); err != nil {
		f.Errors.Add("occurred_on", err.Error())
	} else if d != nil {
		in.OccurredOn = d
	} else {
		in.OccurredOn = s.today()
	}
	// Only the Bought form has a price, shop and best-before date.
	if in.Kind == stock.MoveBought {
		in.Supplier = f.Supplier
		if p, err := parseOptMoney(f.TotalPrice); err != nil {
			f.Errors.Add("total_price", err.Error())
		} else {
			in.TotalPrice = p
		}
		if d, err := parseBestBefore(f.ExpiresOn); err != nil {
			f.Errors.Add("expires_on", err.Error())
		} else {
			in.ExpiresOn = d
		}
	}
	if !f.Errors.Any() {
		var err error
		if in.Kind == stock.MoveAdjusted {
			var delta float64
			delta, err = s.store.SetStock(r.Context(), id, amount, in.Note, *in.OccurredOn, f.FormKey)
			if err == nil && delta == 0 {
				s.redirectInfo(w, r, itemPath(id), "Stock already matches that amount")
				return nil
			}
		} else {
			err = s.store.AddMovement(r.Context(), in)
		}
		if err == nil {
			msg := map[stock.MovementKind]string{
				stock.MoveBought:   "Bought " + it.Qty(in.Delta) + " of " + it.DisplayName(),
				stock.MoveUsed:     "Used " + it.Qty(-in.Delta) + " of " + it.DisplayName(),
				stock.MoveAdjusted: "Adjusted " + it.DisplayName() + ": " + it.Qty(amount) + " in stock",
			}[in.Kind]
			s.redirect(w, r, itemPath(id), msg)
			return nil
		}
		if s.savedAlready(w, r, err, itemPath, "/stock") {
			return nil
		}
		var short *store.InsufficientStockError
		if errors.As(err, &short) {
			f.Errors.Add("amount", "Only "+short.Qty(short.Have)+" in stock")
		} else if !formConflict(f.Errors, err) {
			return err
		}
	}
	p, err := s.loadItemPage(r, id, f)
	if err != nil {
		return err
	}
	s.render(w, r, http.StatusUnprocessableEntity, "item_show", View{Title: p.Item.DisplayName(), Nav: "stock", Data: p})
	return nil
}

// amountError explains why an amount was refused: the parser's reason
// ("pieces must be a whole number"), or for a blank or zero amount, the
// prompt with an example of what to type.
func amountError(err error, u stock.Unit, prompt string) string {
	if err == nil || errors.Is(err, stock.ErrEmpty) {
		return prompt + ", e.g. " + examplesFor(u)
	}
	return stock.Sentence(err.Error())
}

// shownTip is the item form's "?" at Shown in, its examples a volume's
// and a weight's: app.css shows the ones Counted in says (.volume-only,
// .weight-only), and a hidden one is left out of what a screen reader
// reads too.
func shownTip() template.HTML {
	d := func(v string) string { return template.HTMLEscapeString(stock.DecimalExample(v)) }
	return template.HTML(`Auto reads an amount in the largest unit that fits it: ` + //nolint:gosec // fixed text; the decimals are escaped
		`<span class="volume-only">640 ml, then ` + d("1.64") + ` L</span><span class="weight-only">400 g, then ` + d("1.4") + ` kg</span>. ` +
		`A unit picked here is kept, as on a US label: ` +
		`<span class="volume-only">32 fl oz stays 32 fl oz, not 1 qt</span><span class="weight-only">16 oz stays 16 oz, not 1 lb</span>.`)
}

func examplesFor(u stock.Unit) string {
	switch u {
	case stock.UnitML:
		return "500 ml or " + stock.DecimalExample("1.5") + " L"
	case stock.UnitGram:
		return "400 g or 1 kg"
	case stock.UnitFlOz:
		return "16 fl oz or 1 qt"
	case stock.UnitOz:
		return "8 oz or 1 lb"
	}
	return "2"
}

// rowExampleFor is a part row's example quantity of it, in the unit that
// choosing the item picks beside it: the one it is shown in, else L, kg, qt
// or lb (app.js followItemUnits).
func rowExampleFor(it stock.Item) string {
	unit := it.ShownIn
	if !stock.ValidShown(it.Unit, unit) || unit == "" {
		unit = map[stock.Unit]string{stock.UnitML: "l", stock.UnitGram: "kg", stock.UnitFlOz: "qt", stock.UnitOz: "lb"}[it.Unit]
	}
	switch unit {
	case "l":
		return stock.DecimalExample("1.5") + " L"
	case "kg", "qt", "gal", "lb":
		return "1 " + unit
	case "ml":
		return "500 ml"
	case "g":
		return "400 g"
	case "floz":
		return "16 fl oz"
	case "oz":
		return "8 oz"
	}
	return "2"
}

// boxExamples are the item form's example amounts, by what the item is
// counted in: In stock (a stock change's amount too), Keep at least and a
// SKU's Pack size. Each has its unit, which can be typed; a decimal is
// written with a point.
var boxExamples = map[string]map[stock.Unit]string{
	"stock": {stock.UnitPiece: "4", stock.UnitML: "1.5 L", stock.UnitGram: "400 g", stock.UnitFlOz: "5 qt", stock.UnitOz: "1 lb"},
	"min":   {stock.UnitPiece: "1", stock.UnitML: "500 ml", stock.UnitGram: "200 g", stock.UnitFlOz: "1 qt", stock.UnitOz: "8 oz"},
	"pack":  {stock.UnitPiece: "1", stock.UnitML: "1 L", stock.UnitGram: "400 g", stock.UnitFlOz: "1 qt", stock.UnitOz: "1 lb"},
}

// boxExample is the placeholder of one of boxExamples' boxes for an item
// counted in unit, with subUnit picked beside the box.
func boxExample(box string, unit, subUnit any) string {
	sub, _ := subUnit.(string)
	return "e.g. " + stock.DecimalExample(boxExamples[box][itemUnit(fmt.Sprint(unit), "", sub)])
}

// boxExamplesJSON is a box's placeholders by unit, for app.js to follow
// Counted in and the unit picked (syncUnits).
func boxExamplesJSON(box string) (string, error) {
	out := map[stock.Unit]string{}
	for u, v := range boxExamples[box] {
		out[u] = "e.g. " + stock.DecimalExample(v)
	}
	b, err := json.Marshal(out)
	return string(b), err
}

// itemAdjust is the quick -/+ in stock rows.
func (s *Server) itemAdjust(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	ctx := r.Context()
	it, err := s.store.GetItem(ctx, id)
	if err != nil {
		// Deleted in another tab. htmx wouldn't swap a 404 page into the
		// row, so like any button, say so where the item went.
		return s.gone(r, err, store.WhatItem, id)
	}
	if it.Archived() {
		return s.adjustDone(w, r, it, "error", it.DisplayName()+" is archived; restore it first.")
	}
	step := stock.QuickStep(it.Unit)
	var in stock.MovementInput
	if r.PostFormValue("dir") == "down" {
		if it.Quantity <= 0 {
			return s.adjustDone(w, r, it, "error", "Nothing left to take")
		}
		in = stock.MovementInput{ItemID: id, Kind: stock.MoveUsed, Delta: -min(step, it.Quantity), Note: stock.NoteQuickUse}
	} else {
		in = stock.MovementInput{ItemID: id, Kind: stock.MoveAdjusted, Delta: step, Note: stock.NoteQuickAdd}
	}
	in.OccurredOn = s.today()
	if err := s.store.AddMovement(ctx, in); err != nil {
		var short *store.InsufficientStockError
		var conflict *store.ConflictError
		var verrs stock.Errors
		switch {
		case errors.As(err, &short):
			return s.adjustDone(w, r, it, "error", short.Error())
		case errors.As(err, &conflict):
			return s.adjustDone(w, r, it, "error", conflict.Message)
		case errors.As(err, &verrs):
			return s.adjustDone(w, r, it, "error", verrs["amount"])
		}
		return s.gone(r, err, store.WhatItem, id)
	}
	if it, err = s.store.GetItem(ctx, id); err != nil {
		return s.gone(r, err, store.WhatItem, id)
	}
	have := it.Qty(it.Quantity) + " in stock"
	msg := "Adjusted " + it.DisplayName() + ": " + have
	if in.Kind == stock.MoveUsed {
		msg = "Used " + it.Qty(-in.Delta) + " of " + it.DisplayName() + ": " + have
	}
	return s.adjustDone(w, r, it, "success", msg)
}

func (s *Server) adjustDone(w http.ResponseWriter, r *http.Request, it stock.Item, kind, msg string) error {
	if !isHTMX(r) {
		s.setFlash(w, kind, msg)
		http.Redirect(w, r, s.back(r, "/stock"), http.StatusSeeOther) //nolint:gosec // back returns only local paths
		return nil
	}
	vehicles, err := s.store.ListVehicles(r.Context())
	if err != nil {
		return err
	}
	toast(w, kind, msg, "stock-changed")
	row := rowData{Item: it, Vehicles: vehicleMap(vehicles), Flash: kind == "success",
		HideChips: r.PostFormValue("hide_chips") == "1", Working: workingOn(r, vehicles)}
	if here := parseOptID(r.PostFormValue("here")); here != nil {
		row.Here = *here
	}
	s.renderPartial(w, r, "item-row", row)
	return nil
}

func (s *Server) itemToShopping(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	back := s.back(r, itemPath(id))
	key := parseFormKey(r)
	if done, err := s.savedBefore(w, r, key, "", nil, back); done || err != nil {
		return err
	}
	it, err := s.store.GetItem(r.Context(), id)
	if err != nil {
		return s.gone(r, err, store.WhatItem, id) // deleted in another tab: not a 404
	}
	if key == "" {
		s.setFlash(w, "error", noFormKey)
		s.redirect(w, r, back, "")
		return nil
	}
	in := stock.ShoppingInput{ItemID: &id, Unit: it.Unit, FormKey: key}
	if q, err := parseOptAmount(formText(r, "quantity"), it.Unit, formText(r, "quantity_unit")); err == nil && q != nil && *q > 0 {
		in.Quantity = q
	}
	if in.Quantity == nil {
		// What the item needs, for its minimum or any kit, like the suggestions.
		kits, err := s.store.ListKits(r.Context(), store.KitFilter{ItemID: id})
		if err != nil {
			return err
		}
		if sugg, ok := stock.SuggestForItem(it, kits, *s.today()); ok {
			in.Quantity, in.Note = &sugg.Quantity, strings.Join(sugg.Reasons, stock.NoteSep)
		}
	}
	was, err := s.listedNote(r, &id)
	if err != nil {
		return err
	}
	entry, err := s.store.AddShopping(r.Context(), in)
	if s.savedAlready(w, r, err, nil, back) {
		return nil
	} else if errors.Is(err, store.ErrNotFound) {
		msg, err := s.notListable(r, id, it.DisplayName())
		if err != nil {
			return err
		}
		s.setFlash(w, "error", msg)
		s.redirect(w, r, back, "")
		return nil
	} else if invalid := stock.Errors(nil); errors.As(err, &invalid) {
		// Its unit changed since the page was shown.
		s.setFlash(w, "error", invalid["quantity"])
		s.redirect(w, r, back, "")
		return nil
	} else if err != nil {
		return err
	}
	if done := s.toppedUp(w, r, entry, in, was, it.DisplayName(), back); done {
		return nil
	}
	msg := "Added " + it.DisplayName() + " to the shopping list"
	if in.Quantity != nil {
		msg = "Added " + it.DisplayName() + " (" + it.Qty(*in.Quantity) + ") to the shopping list"
	}
	s.redirect(w, r, back, msg)
	return nil
}

// ---- Shared helpers ----

// rowData feeds the "item-row" partial.
type rowData struct {
	Item      stock.Item
	Vehicles  map[int64]stock.Vehicle
	HideChips bool
	// Here is the vehicle the page names once at the top (the one the list
	// is filtered to, or the only active one); 0 for none.
	Here int64
	// Working is the vehicle worked on (0 for none): the chips are labels.
	Working int64
	Flash   bool
}

// ShowChips reports whether the row shows vehicle chips: not in a section
// (its heading names the vehicles), and not when the item fits Here and
// nothing else. A row that fits several shows them all, so a shared item
// never reads as one of the others' alone; an item with no vehicle shows
// the General chip.
func (d rowData) ShowChips() bool {
	ids := d.Item.VehicleIDs
	return !d.HideChips && (d.Here == 0 || len(ids) != 1 || ids[0] != d.Here)
}

func vehicleMap(vs []stock.Vehicle) map[int64]stock.Vehicle {
	m := make(map[int64]stock.Vehicle, len(vs))
	for _, v := range vs {
		m[v.ID] = v
	}
	return m
}
