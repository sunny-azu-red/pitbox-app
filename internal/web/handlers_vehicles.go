package web

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

// palette are the suggested chip colours for new vehicles.
var palette = []string{"#f26b0f", "#2563eb", "#16a34a", "#84cc16", "#dc2626", "#0891b2", "#ca8a04", "#db2777"}

type vehicleForm struct {
	ID                                 int64
	Name, Kind, Make, Model, Year      string
	Plate, VIN, Color, Odometer, Notes string
	// DistanceUnit is the Distance unit choice: km on a new vehicle, its
	// own on an edit. The form's distance labels follow it (CSS).
	DistanceUnit string
	// Bought is the Bought choice ("new", "used" or "" before one is
	// picked); OdometerAtPurchase and FirstRegisteredOn show for "used".
	Bought                          string
	FirstRegisteredOn               string
	PurchasedOn, OdometerAtPurchase string
	// ShowWarranty is the Has a warranty box; WarrantyEndsOn and
	// WarrantyEndsAt are its fields, shown while it is ticked.
	ShowWarranty                   bool
	WarrantyEndsOn, WarrantyEndsAt string
	Stored                         string // the saved name while editing, for the heading
	Version                        int    // as the edit form was opened (see itemForm)
	Stale                          *staleNote
	FormKey                        string // see itemForm
	Errors                         stock.Errors
}

type vehicleFormPage struct {
	Form    vehicleForm
	IsNew   bool
	Kinds   []stock.VehicleKind
	Units   []stock.DistanceUnit
	Palette []string
	Makes   []string
	Models  []string
}

func vehicleFormFrom(v stock.Vehicle) vehicleForm {
	day := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.Format("2006-01-02")
	}
	// Bought new: the purchase reading and registration aren't fields of
	// its own, so switching to Used or demo starts them empty.
	atPurchase := ""
	if !v.BoughtNew() {
		atPurchase = strconv.Itoa(v.OdometerAtPurchase)
	}
	return vehicleForm{
		ID: v.ID, Name: v.Name, Kind: string(v.Kind), Make: v.Make, Model: v.Model, Year: optIntString(v.Year),
		Plate: v.Plate, VIN: v.VIN, DistanceUnit: string(v.DistanceUnit), Color: v.Color, Bought: string(v.Bought()), FirstRegisteredOn: day(v.FirstRegisteredOn),
		PurchasedOn: v.PurchasedOn.Format("2006-01-02"), OdometerAtPurchase: atPurchase,
		ShowWarranty:   v.WarrantyEndsOn != nil || v.WarrantyEndsAt != nil,
		WarrantyEndsOn: day(v.WarrantyEndsOn), WarrantyEndsAt: optIntString(v.WarrantyEndsAt), Notes: v.Notes,
		Stored: v.Name, Version: v.Version,
	}
}

func parseVehicleForm(r *http.Request, now time.Time, isNew bool) (vehicleForm, stock.VehicleInput) {
	f := vehicleForm{
		Name: formText(r, "name"), Kind: formText(r, "kind"), Make: formText(r, "make"), Model: formText(r, "model"),
		Year: formText(r, "year"), Plate: formText(r, "plate"), VIN: formText(r, "vin"), DistanceUnit: formText(r, "distance_unit"),
		Color:  formText(r, "color"),
		Bought: formText(r, "bought"), FirstRegisteredOn: formText(r, "first_registered_on"),
		PurchasedOn: formText(r, "purchased_on"), OdometerAtPurchase: formText(r, "odometer_at_purchase"),
		ShowWarranty: formText(r, "has_warranty") == "1", WarrantyEndsOn: formText(r, "warranty_ends_on"), WarrantyEndsAt: formText(r, "warranty_ends_at"),
		Notes:   formText(r, "notes"),
		Version: parseVersion(r), FormKey: parseFormKey(r), Errors: stock.Errors{},
	}
	checkFormKey(f.Errors, f.FormKey)
	in := stock.VehicleInput{
		Name: f.Name, Kind: stock.VehicleKind(f.Kind), Make: f.Make, Model: f.Model, Plate: f.Plate, VIN: f.VIN,
		DistanceUnit: stock.DistanceUnit(f.DistanceUnit), Color: f.Color, Notes: f.Notes, Version: f.Version, FormKey: f.FormKey, Bought: stock.Bought(f.Bought),
	}
	var err error
	if in.Year, err = parseOptInt(f.Year); err != nil {
		f.Errors.Add("year", err.Error())
	}
	// Only Add vehicle has the odometer: the vehicle's page changes it.
	if isNew {
		f.Odometer = formText(r, "odometer")
		if in.Odometer, err = parseOptReading(f.Odometer, in.DistanceUnit); err != nil {
			f.Errors.Add("odometer", err.Error())
		}
	}
	// Bought new: at 0, and first registered when bought, whatever the
	// hidden fields hold (kept in the form, for switching back). Otherwise
	// both are read (Validate says what's missing).
	newOne := in.Bought == stock.BoughtNew
	if newOne {
		zero := 0
		in.OdometerAtPurchase = &zero
	} else if in.OdometerAtPurchase, err = parseOptReading(f.OdometerAtPurchase, in.DistanceUnit); err != nil {
		f.Errors.Add("odometer_at_purchase", err.Error())
	}
	// Not parseEventDate: a vehicle may have been bought before 1990 (its
	// Validate allows 1900 on), but not in the future.
	if in.PurchasedOn, err = parseOptDate(f.PurchasedOn); err != nil {
		f.Errors.Add("purchased_on", err.Error())
	} else if in.PurchasedOn != nil && in.PurchasedOn.After(stock.DateOnly(now).AddDate(0, 0, 1)) {
		f.Errors.Add("purchased_on", "That is in the future")
	}
	if newOne {
		in.FirstRegisteredOn = nil
	} else if in.FirstRegisteredOn, err = parseOptDate(f.FirstRegisteredOn); err != nil {
		f.Errors.Add("first_registered_on", err.Error())
	} else if in.FirstRegisteredOn != nil && in.FirstRegisteredOn.After(stock.DateOnly(now).AddDate(0, 0, 1)) {
		f.Errors.Add("first_registered_on", "That is in the future")
	}
	if f.ShowWarranty {
		in.HasWarranty = true
		if in.WarrantyEndsOn, err = parseOptDate(f.WarrantyEndsOn); err != nil {
			f.Errors.Add("warranty_ends_on", err.Error())
		}
		if in.WarrantyEndsAt, err = parseOptDistance(f.WarrantyEndsAt, in.DistanceUnit); err != nil {
			f.Errors.Add("warranty_ends_at", err.Error())
		}
		// A field typed but not understood has its own error: the box
		// doesn't also ask for an end.
		if f.Errors["warranty_ends_on"] != "" || f.Errors["warranty_ends_at"] != "" {
			in.HasWarranty = false
		}
	} else {
		// Unticked: the warranty is cleared, whatever its fields still hold.
		f.WarrantyEndsOn, f.WarrantyEndsAt = "", ""
	}
	in.Normalize()
	validate := in.Validate
	if isNew {
		validate = in.ValidateNew
	}
	for k, v := range validate() {
		f.Errors.Add(k, v)
	}
	return f, in
}

// garagePath is the Garage, the page with every vehicle; a vehicle's own
// pages are under it.
const garagePath = "/garage"

func vehiclePath(id int64) string { return fmt.Sprintf(garagePath+"/%d", id) }

func (s *Server) renderVehicleForm(w http.ResponseWriter, r *http.Request, status int, f vehicleForm, isNew bool) error {
	ctx := r.Context()
	makes, err := s.store.Makes(ctx)
	if err != nil {
		return err
	}
	models, err := s.store.Models(ctx)
	if err != nil {
		return err
	}
	title, path := "Add vehicle", ""
	if !isNew {
		// Sent back, it is at the vehicle's own address, whose page offers to
		// work on it: not from a form.
		title, path = "Edit "+f.Stored, vehiclePath(f.ID)+"/edit"
	}
	s.render(w, r, status, "vehicle_form", View{Title: title, Path: path, Nav: "garage", Data: vehicleFormPage{
		Form: f, IsNew: isNew, Kinds: stock.VehicleKinds, Units: stock.DistanceUnits, Palette: palette,
		Makes: makes, Models: models,
	}})
	return nil
}

// vehicleCard is one vehicle on the Garage page.
type vehicleCard struct {
	Vehicle stock.Vehicle
	Kits    int
	Next    *kitView
}

type garagePage struct {
	Cards        []vehicleCard
	Archived     int  // how many vehicles are archived
	ShowArchived bool // listing the archived ones
	Spent        *garageSpending
}

func (s *Server) garage(w http.ResponseWriter, r *http.Request) error {
	if done, err := s.elsewhere(w, r, 0, vehiclePath); done || err != nil {
		return err
	}
	ctx := r.Context()
	all, err := s.store.ListVehicles(ctx)
	if err != nil {
		return err
	}
	// The archived ones are listed on their own, from a link under the list.
	showArchived := r.URL.Query().Get("archived") == "1"
	var vehicles []stock.Vehicle
	archived := 0
	for _, v := range all {
		if v.Archived() {
			archived++
		}
		if v.Archived() == showArchived {
			vehicles = append(vehicles, v)
		}
	}
	kits, err := s.store.ListKits(ctx, store.KitFilter{IncludeArchived: true})
	if err != nil {
		return err
	}

	views := s.kitViews(kits, vehicles)
	cards := make([]vehicleCard, len(vehicles))
	for i, v := range vehicles {
		cards[i].Vehicle = v
		for j := range views {
			kv := &views[j]
			if kv.Kit.VehicleID != v.ID {
				continue
			}
			if !kv.Kit.Archived() || v.Archived() { // an archived vehicle's are all counted
				cards[i].Kits++
			}
		}
		cards[i].Next = nextKit(views, v.ID)
	}
	title := "Garage"
	var spending *garageSpending
	if showArchived {
		title = "Archived vehicles"
	} else {
		spent, err := s.store.Spent(ctx, s.now())
		if err != nil {
			return err
		}
		spending = vehicleSpending(spent, yearParam(r), all)
	}
	s.render(w, r, http.StatusOK, "garage", View{Title: title, Nav: "garage",
		Data: garagePage{Cards: cards, Archived: archived, ShowArchived: showArchived, Spent: spending}})
	return nil
}

func (s *Server) vehicleNew(w http.ResponseWriter, r *http.Request) error {
	if done, err := s.elsewhere(w, r, 0, vehiclePath); done || err != nil {
		return err
	}
	vehicles, err := s.store.ListVehicles(r.Context())
	if err != nil {
		return err
	}
	// Motorcycle is picked, the type most vehicles here are; a form sent
	// without one is still refused, never saved as a motorcycle.
	f := vehicleForm{Kind: string(stock.KindMotorcycle), DistanceUnit: string(stock.UnitKm), Color: palette[len(vehicles)%len(palette)]}
	return s.renderVehicleForm(w, r, http.StatusOK, f, true)
}

func (s *Server) vehicleCreate(w http.ResponseWriter, r *http.Request) error {
	if err := parseForm(w, r); err != nil {
		return err
	}
	if done, err := s.savedBefore(w, r, parseFormKey(r), store.WhatVehicle, vehiclePath, garagePath); done || err != nil {
		return err
	}
	f, in := parseVehicleForm(r, s.now(), true)
	if !f.Errors.Any() {
		id, err := s.store.CreateVehicle(r.Context(), in)
		if err == nil {
			s.redirect(w, r, vehiclePath(id), "Added "+in.Name)
			return nil
		}
		if s.savedAlready(w, r, err, vehiclePath, garagePath) {
			return nil
		}
		if !formConflict(f.Errors, err) {
			return err
		}
	}
	return s.renderVehicleForm(w, r, http.StatusUnprocessableEntity, f, true)
}

func (s *Server) vehicleEdit(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	v, err := s.store.GetVehicle(r.Context(), id)
	if err != nil {
		return err
	}
	if done, err := s.elsewhere(w, r, v.ID, vehiclePath); done || err != nil {
		return err
	}
	return s.renderVehicleForm(w, r, http.StatusOK, vehicleFormFrom(v), false)
}

func (s *Server) vehicleUpdate(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	// Saved already comes first: the first save moved the version on.
	if done, err := s.savedBefore(w, r, parseFormKey(r), store.WhatVehicle, vehiclePath, garagePath); done || err != nil {
		return err
	}
	f, in := parseVehicleForm(r, s.now(), false)
	f.ID = id
	if !f.Errors.Any() {
		err := s.store.UpdateVehicle(r.Context(), id, in)
		if err == nil {
			s.redirect(w, r, vehiclePath(id), "Saved "+in.Name)
			return nil
		}
		if s.savedAlready(w, r, err, vehiclePath, garagePath) {
			return nil
		}
		if f.Stale = staleForm(err, vehiclePath(id)+"/edit"); f.Stale == nil && !formConflict(f.Errors, err) {
			return err
		}
	}
	// Deleted meanwhile, the form still shows what was typed.
	f.Stored = cmp.Or(f.Name, "vehicle")
	if v, err := s.store.GetVehicle(r.Context(), id); err == nil {
		f.Stored = v.Name
	}
	return s.renderVehicleForm(w, r, http.StatusUnprocessableEntity, f, false)
}

func (s *Server) vehicleDelete(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	page := vehiclePath(id)
	v, err := s.store.GetVehicle(r.Context(), id)
	if s.staleDelete(w, r, s.gone(r, err, store.WhatVehicle, id), page, garagePath) {
		return nil
	} else if err != nil {
		return err
	}
	var conflict *store.ConflictError
	trashID, err := s.store.DeleteVehicle(r.Context(), id, parseVersion(r))
	if s.staleDelete(w, r, err, page, garagePath) {
		return nil
	} else if errors.As(err, &conflict) {
		s.setFlash(w, "error", conflict.Message)
		s.redirect(w, r, page, "")
		return nil
	} else if err != nil {
		return err
	}
	msg := "Deleted " + v.Name
	if v.ItemCount > 0 {
		msg += ". Its " + pluralOnly(v.ItemCount, "item") + " " + pluralWord(v.ItemCount, "stays", "stay") + " in stock."
	}
	s.redirectUndo(w, r, garagePath, msg, trashID)
	return nil
}

// vehicleArchive hides a vehicle that has services, kits or items paid for.
func (s *Server) vehicleArchive(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	page := vehiclePath(id)
	v, err := s.store.GetVehicle(r.Context(), id)
	if s.staleButton(w, r, s.gone(r, err, store.WhatVehicle, id), page, garagePath) {
		return nil
	} else if err != nil {
		return err
	}
	now := func() (string, bool, error) {
		v, err := s.store.GetVehicle(r.Context(), id)
		return v.Name, v.Archived(), err
	}
	err = s.store.ArchiveVehicle(r.Context(), id, parseVersion(r))
	if s.staleArchive(w, r, err, true, now, page, garagePath) {
		return nil
	} else if err != nil {
		return err
	}
	usage, err := s.store.VehicleUsage(r.Context(), id)
	if err != nil {
		return err
	}
	msg := "Archived " + v.Name + ". "
	if usage.InUse() {
		of, n := vehicleRecords(usage)
		msg += "Its " + of + " " + pluralWord(n, "stays", "stay") + "; restore it any time."
	} else { // the last one was deleted since the page was opened
		msg += "Restore it any time."
	}
	s.redirect(w, r, page, msg)
	return nil
}

// vehicleRecords names what a vehicle that is archived keeps: "service",
// "kits", "services and kit", or its spending when that is all it has; n is
// how many, for "stays" or "stay".
func vehicleRecords(u stock.VehicleUsage) (of string, n int) {
	if n = u.Services + u.Kits; n == 0 {
		return "spending", 1
	}
	var has []string
	if u.Services > 0 {
		has = append(has, pluralOnly(u.Services, "service"))
	}
	if u.Kits > 0 {
		has = append(has, pluralOnly(u.Kits, "kit"))
	}
	return andList(has), n
}

func (s *Server) vehicleRestore(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	page := vehiclePath(id)
	v, err := s.store.GetVehicle(r.Context(), id)
	if s.staleButton(w, r, s.gone(r, err, store.WhatVehicle, id), page, garagePath) {
		return nil
	} else if err != nil {
		return err
	}
	now := func() (string, bool, error) {
		v, err := s.store.GetVehicle(r.Context(), id)
		return v.Name, v.Archived(), err
	}
	err = s.store.RestoreVehicle(r.Context(), id, parseVersion(r))
	if s.staleArchive(w, r, err, false, now, page, garagePath) {
		return nil
	} else if err != nil {
		return err
	}
	s.redirect(w, r, page, "Restored "+v.Name)
	return nil
}

// vehicleOdometerPage leads to the vehicle's page from the address a refused
// reading leaves: opened again, or on Work on, which goes back to it.
func (s *Server) vehicleOdometerPage(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	http.Redirect(w, r, vehiclePath(id), http.StatusSeeOther)
	return nil
}

func (s *Server) vehicleOdometer(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	back := s.back(r, vehiclePath(id))
	// The vehicle's unit and name, for the messages.
	v, err := s.store.GetVehicle(r.Context(), id)
	if s.staleButton(w, r, s.gone(r, err, store.WhatVehicle, id), back, garagePath) {
		return nil
	} else if err != nil {
		return err
	}
	typed := formText(r, "odometer")
	// Refused, the page comes back with the box as typed.
	refuse := func(msg string) error {
		v, err := s.store.GetVehicle(r.Context(), id)
		if err != nil {
			return err
		}
		if v.Archived() { // meanwhile, in another tab: no box to come back to
			s.setFlash(w, "error", msg)
			s.redirect(w, r, back, "")
			return nil
		}
		return s.renderVehicle(w, r, http.StatusUnprocessableEntity, v, &Flash{Kind: "error", Message: msg}, &typed)
	}
	odo, err := parseOptReading(typed, v.DistanceUnit)
	if err != nil || odo == nil || *odo < 0 || *odo > stock.MaxOdometer {
		return refuse("Enter the odometer reading in " + string(v.DistanceUnit))
	}
	if *odo == v.Odometer {
		s.redirectInfo(w, r, back, v.Name+"'s odometer already reads "+stock.FormatDistance(*odo, v.DistanceUnit))
		return nil
	}
	var conflict *store.ConflictError
	if err := s.gone(r, s.store.SetOdometer(r.Context(), id, *odo), store.WhatVehicle, id); errors.As(err, &conflict) {
		return refuse(conflict.Message)
	} else if s.staleButton(w, r, err, back, garagePath) {
		return nil
	} else if err != nil {
		return err
	}
	s.redirect(w, r, back, "Set "+v.Name+"'s odometer to "+stock.FormatDistance(*odo, v.DistanceUnit))
	return nil
}

type vehiclePage struct {
	Vehicle stock.Vehicle
	Next    *kitView // the kit whose service is next, for the top card
	Links   []listLink
	History *stock.History     // its odometer over time, nil without a service
	Spent   *spendingTable     // by year, nil before anything was
	Usage   stock.VehicleUsage // with any, it is archived, not deleted
	Refused *string            // a reading just refused, as typed: the dial's box still holds it
}

// heroLines is how many lines of notes stand beside the top card's dial,
// and heroLine about how many letters fit on one of them where it is the
// narrowest (1060px of page, a wide text beside the dial).
const heroLines, heroLine = 8, 70

// LongNotes reports whether the notes take more lines than the dial is
// tall, so the top card sets them in two columns.
func (p vehiclePage) LongNotes() bool {
	n := 0
	for line := range strings.Lines(p.Vehicle.Notes) {
		letters := utf8.RuneCountInString(strings.TrimRight(line, "\r\n")) // a browser sends \r\n
		n += max(1, (letters+heroLine-1)/heroLine)
	}
	return n > heroLines
}

// ArchiveNote says why the vehicle is archived rather than deleted, naming
// only what there is.
func (p vehiclePage) ArchiveNote() string {
	u := p.Usage
	var has []string
	if u.Services > 0 {
		has = append(has, plural(u.Services, "service"))
	}
	if u.Kits > 0 {
		has = append(has, plural(u.Kits, "kit"))
	}
	if len(has) == 0 {
		has = append(has, plural(u.PaidItems, "item")+" you paid for")
	}
	of, _ := vehicleRecords(u)
	return "It has " + andList(has) + ", so it is archived, not deleted: it leaves the vehicle lists and reminders, keeps its " +
		of + ", and you can restore it"
}

// listLink leads from a vehicle's page to one of its lists, which it counts:
// "8 services · 11 kits · 1 due soon".
type listLink struct {
	Href, Icon, Name string
	Counts           string
	Alerts           []listAlert // what of it needs doing
}

// listAlert is a count in the colour of its state: "1 overdue".
type listAlert struct {
	State stock.DueState
	Text  string
}

// vehicleLinks are the lists of a vehicle, each on its own page: its page
// shows none of them. An archived one's have no reminders, and it has
// nothing to buy. kits are all of its kits, items its active ones and
// shopping its part of the list.
func vehicleLinks(v stock.Vehicle, services int, kits []kitView, items []stock.Item, shopping int) []listLink {
	href := func(path string) string { return path + "?v=" + strconv.FormatInt(v.ID, 10) }
	yet := " yet"
	if v.Archived() {
		yet = ""
	}

	work := listLink{Href: href("/services"), Icon: "wrench", Name: "Services", Counts: "None" + yet}
	if services > 0 {
		work.Counts = plural(services, "service")
	}
	if n := kitCount(kits, v.Archived()); n != "" {
		work.Counts += " · " + n
	}
	overdue, soon := 0, 0
	for _, k := range kits {
		switch {
		case !k.Reminds():
		case k.Due.State == stock.DueOverdue:
			overdue++
		case k.Due.State == stock.DueSoon:
			soon++
		}
	}
	if overdue > 0 {
		work.Alerts = append(work.Alerts, listAlert{stock.DueOverdue, strconv.Itoa(overdue) + " overdue"})
	}
	if soon > 0 {
		work.Alerts = append(work.Alerts, listAlert{stock.DueSoon, strconv.Itoa(soon) + " due soon"})
	}

	parts := listLink{Href: href("/stock"), Icon: "package", Name: "Stock", Counts: "No items" + yet}
	if len(items) > 0 {
		parts.Counts = plural(len(items), "item")
	}
	if v.Archived() {
		return []listLink{work, parts}
	}
	low := 0
	for _, it := range items {
		if it.IsLow() {
			low++
		}
	}
	if low > 0 {
		parts.Alerts = append(parts.Alerts, listAlert{stock.DueSoon, strconv.Itoa(low) + " low"})
	}

	buy := listLink{Href: href("/shopping"), Icon: "shopping-cart", Name: "Shopping", Counts: "Nothing to buy"}
	if shopping > 0 {
		buy.Counts = strconv.Itoa(shopping) + " to buy"
	}
	return []listLink{work, parts, buy}
}

func (s *Server) vehicleShow(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	v, err := s.store.GetVehicle(r.Context(), id)
	if err != nil {
		return err
	}
	if done, err := s.elsewhere(w, r, v.ID, vehiclePath); done || err != nil {
		return err
	}
	return s.renderVehicle(w, r, http.StatusOK, v, nil, nil)
}

// renderVehicle writes a vehicle's page: with a reading refused, the message
// that says why and what was typed.
func (s *Server) renderVehicle(w http.ResponseWriter, r *http.Request, status int, v stock.Vehicle, flash *Flash, refused *string) error {
	ctx, id := r.Context(), v.ID
	vehicles, err := s.store.ListVehicles(ctx)
	if err != nil {
		return err
	}
	kits, err := s.store.ListKits(ctx, store.KitFilter{VehicleID: id, IncludeArchived: true})
	if err != nil {
		return err
	}
	// As its Stock link opens it: with the General items while worked on.
	items, err := s.store.ListItems(ctx, store.ItemFilter{VehicleIDs: []int64{id}, General: workingOn(r, vehicles) == id})
	if err != nil {
		return err
	}
	shopping, err := s.store.ListShopping(ctx)
	if err != nil {
		return err
	}
	toBuy, _ := stock.ShoppingFor(shopping, id)
	services, err := s.store.ListServices(ctx, store.ServiceFilter{VehicleID: id})
	if err != nil {
		return err
	}
	usage, err := s.store.VehicleUsage(ctx, id)
	if err != nil {
		return err
	}
	spent, err := s.store.Spent(ctx, s.now())
	if err != nil {
		return err
	}
	views := s.kitViews(kits, vehicles)
	p := vehiclePage{
		Vehicle: v, Next: nextKit(views, id), Links: vehicleLinks(v, usage.Services, views, items, len(toBuy)),
		History: stock.VehicleHistory(v, services, s.now()),
		Spent:   yearSpending(stock.SpendingByYear(spent, id)),
		Usage:   usage, Refused: refused,
	}
	s.render(w, r, status, "vehicle_show", View{Title: v.Name, Nav: "garage", Path: vehiclePath(id), Flash: flash, Data: p})
	return nil
}

// activeVehicles leaves archived vehicles out of a list or picker, except
// the ones in keep (e.g. already chosen), so saving a form never drops them.
func activeVehicles(vehicles []stock.Vehicle, keep ...int64) []stock.Vehicle {
	var out []stock.Vehicle
	for _, v := range vehicles {
		if !v.Archived() || slices.Contains(keep, v.ID) {
			out = append(out, v)
		}
	}
	return out
}

// refuseArchived answers a form for something new for one of the vehicles
// ids when it is archived: its page, saying so (the store refuses the save
// too). It reports whether it redirected.
func (s *Server) refuseArchived(w http.ResponseWriter, r *http.Request, ids ...int64) (bool, error) {
	if len(ids) == 0 {
		return false, nil
	}
	vehicles, err := s.store.ListVehicles(r.Context())
	if err != nil {
		return false, err
	}
	for _, v := range vehicles {
		if v.Archived() && slices.Contains(ids, v.ID) {
			s.setFlash(w, "error", v.Name+" is archived; restore it first.")
			s.redirect(w, r, vehiclePath(v.ID), "")
			return true, nil
		}
	}
	return false, nil
}

// kitView is a kit with its computed readiness and due state.
// VehicleArchived hides the reminder of a kit whose vehicle is archived.
type kitView struct {
	Kit              stock.Kit
	Readiness        stock.Readiness
	FullReadiness    stock.Readiness
	HalfwayReadiness stock.Readiness
	Due              stock.Due
	Next             stock.KitTier // stock.Kit.NextTier: which service Due is
	NextHalfway      bool
	NextInsp         bool // stock.Kit.NextIsInspection
	NextBreakIn      bool // stock.Kit.NextIsBreakIn
	BreakInMissed    bool // stock.Kit.BreakInMissed: the Full is next in its place
	VehicleArchived  bool
	// Warranty is the kit's vehicle's (stock.Kit.Warranty).
	Warranty stock.Warranty
	// HideVehicle leaves out the kit's vehicle chip on a page that already
	// names that vehicle once at the top (see scopeKits).
	HideVehicle bool
}

// Reminds reports whether the kit's next service is shown: it has an
// interval, and neither it nor its vehicle is archived (nothing is due on
// a vehicle no longer kept).
func (v kitView) Reminds() bool {
	return !v.Kit.Archived() && !v.VehicleArchived && v.Due.State != stock.DueNone
}

// nextKit is the vehicle's kit whose service comes next, the most urgent of
// those reminded of (views is in kitViews' order), nil without one.
func nextKit(views []kitView, vehicleID int64) *kitView {
	for i := range views {
		if views[i].Kit.VehicleID == vehicleID && views[i].Reminds() {
			return &views[i]
		}
	}
	return nil
}

// NotDone says that nothing is logged with the kit, or for a kind of its
// service: "yet" while it still can be.
func (v kitView) NotDone() string {
	if v.Kit.Archived() || v.VehicleArchived {
		return "Never done"
	}
	return "Not done yet"
}

// NextName is the next service's name ("Halfway"), empty for a kit with one
// kind to do, which needs none: its sentence is "Due in 2 000 km".
func (v kitView) NextName() string {
	if v.Kit.Halfway || v.Kit.Inspections > 0 || v.NextBreakIn || v.BreakInMissed {
		return v.Next.Label()
	}
	return ""
}

// Sentence is what is next and when: "Halfway in 2 000 km".
func (v kitView) Sentence() string { return v.Due.Sentence(v.NextName()) }

// soleVehicle is the id of the only active vehicle, or 0 when there are
// none or several. With just one, every row would show its chip: it is the
// scope of every page, and rows leave it out (a row of an archived vehicle
// keeps its chip).
func soleVehicle(vehicles []stock.Vehicle) int64 {
	var id int64
	for _, v := range vehicles {
		if v.Archived() {
			continue
		}
		if id != 0 {
			return 0
		}
		id = v.ID
	}
	return id
}

// scopeKits hides the vehicle chip of the kits of vehicle here: the page
// says the vehicle once, its rows show only a different one. 0 is no scope.
func scopeKits(kvs []kitView, here int64) []kitView {
	for i := range kvs {
		kvs[i].HideVehicle = here != 0 && kvs[i].Kit.VehicleID == here
	}
	return kvs
}

// kitCount counts a list's kits in its heading: "6 kits · 1 archived", as
// the vehicle's card counts the active ones; "" for none. An archived
// vehicle's (whole) are counted together, there as here.
func kitCount(kits []kitView, whole bool) string {
	archived := 0
	for _, k := range kits {
		if k.Kit.Archived() && !whole {
			archived++
		}
	}
	switch {
	case len(kits) == 0:
		return ""
	case archived == 0:
		return plural(len(kits), "kit")
	case archived == len(kits):
		return plural(archived, "archived kit")
	}
	return plural(len(kits)-archived, "kit") + " · " + strconv.Itoa(archived) + " archived"
}

// kitViews computes readiness and due state, most urgent first: overdue,
// due soon, on track, no interval, and in each the most used up first (a
// kit every two months is due soon at 50%, before one on track at 90%).
func (s *Server) kitViews(kits []stock.Kit, vehicles []stock.Vehicle) []kitView {
	byVehicle := vehicleMap(vehicles)
	today := s.now()
	out := make([]kitView, len(kits))
	for i, k := range kits {
		odo := k.VehicleOdometer
		v := byVehicle[k.VehicleID]
		next := k.NextTier(odo, today)
		out[i] = kitView{
			Kit:              k,
			Readiness:        k.ReadinessAt(odo, today),
			FullReadiness:    stock.ReadinessOf(k.Lines),
			HalfwayReadiness: stock.ReadinessOf(k.HalfwayLines),
			Due:              k.Due(odo, today),
			Next:             next,
			NextHalfway:      next == stock.TierHalfway,
			NextInsp:         next == stock.TierInspection,
			NextBreakIn:      next == stock.TierBreakIn,
			BreakInMissed:    k.BreakInMissed(odo, today),
			VehicleArchived:  v.Archived(),
			Warranty:         k.Warranty(odo, today),
		}
	}
	urgency := func(v kitView) stock.Due {
		if !v.Reminds() { // an archived vehicle's shows no state
			return stock.Due{State: stock.DueNone}
		}
		return v.Due
	}
	slices.SortStableFunc(out, func(a, b kitView) int {
		x, y := urgency(a), urgency(b)
		return cmp.Or(cmp.Compare(x.State.Rank(), y.State.Rank()), cmp.Compare(y.Used(), x.Used()))
	})
	return out
}
