package web

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
	"github.com/sunny-azu-red/pitbox-app/internal/store"
)

type serviceForm struct {
	ID          int64 // set when editing a logged service
	VehicleID   int64
	KitID       int64
	KitName     string
	KitTier     stock.KitTier
	PerformedOn string
	Odometer    string
	Workshop    string
	Title       string
	Notes       string
	LaborCost   string
	LastReading int // the edited service's own saved odometer, which "+350" counts from (app.js)
	Parts       []lineRow
	ShortParts  []shortPart
	// BookParts: a new service with a kit dated before its vehicle was
	// bought (the service book). Its rows start empty, not from the kit:
	// a previous owner's parts are bought (on the invoice's day) before
	// they are logged, so none comes from the user's stock by accident.
	BookParts bool
	Back      string // see itemForm
	Version   int    // as the edit form was opened (see itemForm)
	Stale     *staleNote
	FormKey   string // see itemForm
	Errors    stock.Errors
}

// KitParts says whose parts the form's rows start from: the halfway service
// ones ("halfway"), none for an inspection ("none"), the full ones
// ("full", a break-in's too), or none for a previous owner's service
// ("book", see BookParts).
func (f serviceForm) KitParts() string {
	if f.BookParts {
		return "book"
	}
	return tierParts(f.KitTier)
}

// TierParts is what KitParts would be without the service book: the rows
// app.js brings back when the date moves after the purchase.
func (f serviceForm) TierParts() string {
	return tierParts(f.KitTier)
}

// bookDay reports whether a service of vehicle v on the form's date on
// is from the service book (before the purchase; stock.ServiceRecord.BeforePurchase).
func bookDay(v *stock.Vehicle, on string) bool {
	d, err := parseOptDate(on)
	return err == nil && d != nil && v != nil && v.HasBookDays() && d.Before(stock.DateOnly(v.PurchasedOn))
}

// tierParts is the parts a service of tier t starts from
// (serviceForm.KitParts).
func tierParts(t stock.KitTier) string {
	switch t {
	case stock.TierHalfway:
		return "halfway"
	case stock.TierInspection:
		return "none"
	}
	return "full"
}

// tierOption is a tier a service with a kit can be: its parts ("full",
// "halfway" or "none", see serviceForm.KitParts) and the title it gives the service.
// Book says it is offered only for a date before the purchase (the
// service book): a break-in on a vehicle bought past Break-in at.
type tierOption struct {
	Tier         stock.KitTier
	Label        string
	Parts, Title string
	Checked      bool
	Book         bool
}

// kitTitle is the title of a service of the kit named name in tier t:
// "Oil Service", "Oil Service (Halfway)", "Oil Service (Break-in)".
func kitTitle(name string, t stock.KitTier) string {
	if t == stock.TierFull || t == "" {
		return name
	}
	return name + " (" + t.Label() + ")"
}

// kitTiers lists the tiers a service of kit k can be: Full; Halfway
// when the kit has a halfway service; Inspection when it has
// inspections (anywhere among its services: to every other rule it is a
// service with no kit, store.checkKitTier); Break-in, for a kit with a
// break-in on its vehicle (Kit.HasBreakIn: a Break-in at, the vehicle bought
// below it): on a new service while none is logged (the store takes it only
// as the kit's first service, so one dated before the services logged
// backfills it), or the edit of its earliest (store.checkKitTier). On a
// vehicle bought used past Break-in at, Break-in is offered the same way
// for the service book only (tierOption.Book): the kit's first service
// from before the purchase, read inside the window, is its break-in. The
// tier the form holds is always among them.
func kitTiers(k stock.Kit, f serviceForm) []tierOption {
	tiers := []stock.KitTier{stock.TierFull}
	editsFirst := f.ID != 0 && f.ID == k.FirstServiceID
	// Not as the first service of a kit with a break-in (store.checkKitTier).
	first := k.HasBreakIn() && ((f.ID == 0 && k.FirstServiceID == 0) || editsFirst)
	if (k.Halfway && !first) || f.KitTier == stock.TierHalfway {
		tiers = append(tiers, stock.TierHalfway)
	}
	if k.Inspections > 0 || f.KitTier == stock.TierInspection {
		tiers = append(tiers, stock.TierInspection)
	}
	book := !k.HasBreakIn() // a break-in only from the service book
	canBook := book && k.BreakInAt != nil && stock.Vehicle{FirstRegisteredOn: k.VehicleFirstRegisteredOn, PurchasedOn: k.VehiclePurchasedOn}.HasBookDays()
	if f.KitTier == stock.TierBreakIn || ((k.HasBreakIn() || canBook) && ((f.ID == 0 && k.BreakIn == nil) || editsFirst)) {
		tiers = append(tiers, stock.TierBreakIn)
	}
	var out []tierOption
	for _, t := range tiers {
		parts := tierParts(t)
		// The saved kind of a service edited always shows: hidden, app.js
		// would check another and the save would change it.
		out = append(out, tierOption{Tier: t, Label: t.Label(), Parts: parts, Title: kitTitle(k.Name, t), Checked: t == f.KitTier,
			Book: t == stock.TierBreakIn && canBook && (f.ID == 0 || f.KitTier != stock.TierBreakIn)})
	}
	return out
}

// breakInMissedWhen says when kit k's break-in, missed (stock.Kit.BreakInMissed),
// was due: "on" its day once past it and its grace, else "at" its reading.
// The limit, never the grace, as the store's messages.
func breakInMissedWhen(k stock.Kit, now time.Time) string {
	if day := k.BreakInDate(); day != nil && !k.InBreakInWindow(stock.ServiceRef{PerformedOn: now, Odometer: 0}) {
		return "on " + stock.FormatDate(*day)
	}
	return "at " + stock.FormatDistance(*k.BreakInAt, k.VehicleDistanceUnit)
}

type serviceFormPage struct {
	Form          serviceForm
	Vehicles      []stock.Vehicle
	OnlyArchived  bool // with no Vehicles: there are archived ones
	Vehicle       *stock.Vehicle
	Picker        itemPicker // the part rows' items
	ServiceTitles []string
	Workshops     []string // a purchase's Shop list too
	// KitTiers: the tiers of its kit the service can be, when there is a
	// choice (more than Full). TiersHidden: the choice is hidden, as only
	// one of them is offered for the form's date (tierOption.Book).
	KitTiers    []tierOption
	TiersHidden bool
	Book        bool // the form's date is before its vehicle was bought (the service book): its line says so (app.js)
	// BreakInMissed: a new service's kit missed its break-in
	// (stock.Kit.BreakInMissed), when ("on 1 Jul 2025", past its day, or
	// "at 1 000 km"): a Full now takes its place, and the header says so
	// while Full is picked (app.css).
	BreakInMissed   string
	KitFullParts    []lineRow
	KitHalfwayParts []lineRow
	// Kits: for a new service without a kit, the active kits to start
	// from instead, most urgent first; the form shows the chosen vehicle's.
	Kits []kitView
}

func kitPartRows(lines []stock.KitLine) []lineRow {
	var rows []lineRow
	for _, l := range lines {
		if l.Archived {
			continue // no longer kept; the kit should be edited
		}
		rows = append(rows, partRow(l.ItemID, l.Need, l.Unit, l.Shown))
	}
	return rows
}

func (s *Server) renderServiceForm(w http.ResponseWriter, r *http.Request, status int, f serviceForm) error {
	ctx := r.Context()
	vehicles, err := s.store.ListVehicles(ctx)
	if err != nil {
		return err
	}
	items, err := s.pickerItems(ctx, f.Parts)
	if err != nil {
		return err
	}
	titles, err := s.store.ServiceTitles(ctx)
	if err != nil {
		return err
	}
	workshops, err := s.store.Workshops(ctx)
	if err != nil {
		return err
	}
	if f.ID != 0 {
		// Saving returns this service's parts first: count them as available
		// (none when the service was deleted meanwhile).
		rec, err := s.store.GetService(ctx, f.ID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		for _, p := range rec.Parts {
			for i := range items {
				if items[i].ID == p.ItemID {
					items[i].Quantity = stock.RoundQty(items[i].Quantity + p.Quantity)
				}
			}
		}
	}
	describeRows(f.Parts, items, true)
	p := serviceFormPage{Vehicles: activeVehicles(vehicles, f.VehicleID), OnlyArchived: len(vehicles) > 0, ServiceTitles: titles, Workshops: workshops}
	var notes []Flash // the kit's parts it doesn't fill in
	if f.KitID != 0 {
		k, err := s.store.GetKit(ctx, f.KitID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		if errors.Is(err, store.ErrNotFound) {
			// Deleted while the form was open: the form goes on without it
			// (its Vehicle field comes back), so a save logs the service
			// rather than failing on the kit every time.
			if f.Errors != nil {
				f.Errors["form"] = "Its kit " + f.KitName + " was deleted meanwhile. Save to log the service without it."
			}
			f.KitID, f.KitName, f.KitTier = 0, "", stock.TierFull
		}
		if err == nil {
			// The kit's own name, not what the form posted.
			f.KitName = k.Name
			if tiers := kitTiers(k, f); len(tiers) > 1 {
				p.KitTiers = tiers
			}
			if f.ID == 0 && k.BreakInMissed(k.VehicleOdometer, s.now()) {
				p.BreakInMissed = breakInMissedWhen(k, s.now())
			}
			if f.ID == 0 {
				notes = notFilledIn(k)
				// The rows of each choice, for app.js to swap in: of the
				// tiers, and when the date moves out of the service book.
				p.KitFullParts = kitPartRows(k.Lines)
				describeRows(p.KitFullParts, items, true)
				p.KitFullParts = withEmptyRow(p.KitFullParts)
				p.KitHalfwayParts = kitPartRows(k.HalfwayLines)
				describeRows(p.KitHalfwayParts, items, true)
				p.KitHalfwayParts = withEmptyRow(p.KitHalfwayParts)
			}
		}
	}
	for i := range vehicles {
		if vehicles[i].ID == f.VehicleID {
			p.Vehicle = &vehicles[i]
		}
	}
	p.Book = bookDay(p.Vehicle, f.PerformedOn)
	f.BookParts = f.ID == 0 && f.KitID != 0 && p.Book
	shown := 0
	for _, t := range p.KitTiers {
		if !t.Book || p.Book {
			shown++
		}
	}
	p.TiersHidden = shown < 2
	if f.ID == 0 && f.KitID == 0 {
		kits, err := s.store.ListKits(ctx, store.KitFilter{})
		if err != nil {
			return err
		}
		// While a vehicle is worked on, new work is for it: only its kits
		// to start from (another's would lead to its form, which goes to
		// the worked-on vehicle's and drops what was typed).
		if wid := workingOn(r, vehicles); wid != 0 {
			kits = slices.DeleteFunc(kits, func(k stock.Kit) bool { return k.VehicleID != wid })
		}
		p.Kits = s.kitViews(kits, vehicles)
	}
	f.Parts = withEmptyRow(f.Parts)
	p.Form = f
	p.Picker = newItemPicker("part-items", items, vehicles, nil, true)
	title := "Log service"
	if f.ID != 0 {
		title = "Edit service"
	}
	// The vehicle only when it can't change here, as on the page's line:
	// otherwise the form's Vehicle field still chooses it.
	if p.Vehicle != nil && (f.KitID != 0 || f.ID != 0) {
		title += " · " + p.Vehicle.Name
	}
	s.render(w, r, status, "service_form", View{Title: title, Nav: "services", Notes: notes, Data: p})
	return nil
}

// notFilledIn names the archived items among the kit's parts, which Log
// service leaves out: a note for each of its lists, shown while the form
// fills in that one (none for an inspection or a previous owner's service).
func notFilledIn(k stock.Kit) []Flash {
	var notes []Flash
	for _, set := range []struct {
		parts string
		lines []stock.KitLine
	}{{"full", k.Lines}, {"halfway", k.HalfwayLines}} {
		if left := archivedParts(set.lines); len(left) > 0 {
			notes = append(notes, Flash{Kind: "info", For: set.parts,
				Message: andList(left) + pluralWord(len(left), " is archived, so it isn't filled in from the kit.", " are archived, so they aren't filled in from the kit.")})
		}
	}
	return notes
}

func (s *Server) serviceNew(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	q := r.URL.Query()
	f := serviceForm{PerformedOn: s.now().Format("2006-01-02")}
	wid, err := s.working(r)
	if err != nil {
		return err
	}
	if id := parseOptID(q.Get("vehicle")); id != nil {
		f.VehicleID = *id
	} else if !q.Has("kit") {
		f.VehicleID = wid
	}
	back := "/services"
	if f.VehicleID != 0 {
		back = vehiclePath(f.VehicleID)
	}
	if id := parseOptID(q.Get("kit")); id != nil {
		k, err := s.store.GetKit(ctx, *id)
		if err != nil {
			return err
		}
		if k.Archived() {
			s.setFlash(w, "error", k.Name+" is archived; restore it first.")
			s.redirect(w, r, kitPath(k.ID), "")
			return nil
		}
		f.KitID, f.KitName, f.VehicleID, f.Title = k.ID, k.Name, k.VehicleID, k.Name
		back = kitPath(k.ID)
		// The service due next.
		switch {
		case k.NextIsBreakIn(k.VehicleOdometer, s.now()):
			f.KitTier = stock.TierBreakIn
		case k.NextIsInspection(k.VehicleOdometer, s.now()):
			f.KitTier = stock.TierInspection
		case k.NextIsHalfway(k.VehicleOdometer, s.now()):
			f.KitTier = stock.TierHalfway
		default:
			f.KitTier = stock.TierFull
		}
		f.Title = kitTitle(k.Name, f.KitTier)
		var lines []stock.KitLine // an inspection takes none
		switch f.KitTier {
		case stock.TierHalfway:
			lines = k.HalfwayLines
		case stock.TierFull, stock.TierBreakIn:
			lines = k.Lines
		}
		f.Parts = kitPartRows(lines)
	}
	if f.VehicleID == 0 && !q.Has("kit") {
		// With one vehicle, the service is for it.
		if f.VehicleID, err = s.soleVehicleID(ctx); err != nil {
			return err
		}
	}
	if wid != 0 && f.VehicleID != wid {
		// While a vehicle is worked on, new work is for it: an old link to
		// another vehicle's (or its kit's) service opens the worked-on one's.
		http.Redirect(w, r, "/services/new", http.StatusSeeOther)
		return nil
	}
	if done, err := s.refuseArchived(w, r, f.VehicleID); done || err != nil {
		return err
	}
	f.Back = s.formBack(r, back)
	var vehicle *stock.Vehicle
	if f.VehicleID != 0 {
		// The odometer starts empty: a reading copied from the vehicle would
		// be saved as if typed, also for a service done weeks ago. The form
		// shows the last reading as its placeholder.
		v, err := s.store.GetVehicle(ctx, f.VehicleID)
		if err != nil {
			return err
		}
		vehicle = &v
	}
	// Picking a kit on the form ("Start from a kit") keeps what was typed
	// (app.js sends only the fields changed from how the form started).
	if v := strings.TrimSpace(q.Get("workshop")); v != "" {
		f.Workshop = v
	}
	if v := strings.TrimSpace(q.Get("performed_on")); v != "" {
		f.PerformedOn = v
	}
	if v := strings.TrimSpace(q.Get("odometer")); v != "" {
		f.Odometer = v
	}
	if v := strings.TrimSpace(q.Get("labor_cost")); v != "" {
		f.LaborCost = v
	}
	if f.KitID != 0 && bookDay(vehicle, f.PerformedOn) {
		f.Parts = nil // a previous owner's: none from the kit (serviceForm.BookParts)
	}
	return s.renderServiceForm(w, r, http.StatusOK, f)
}

// parseServiceForm reads the posted service form (of service id; 0 for a
// new one). Problems are recorded in form.Errors; the returned input is only
// meaningful without errors.
func (s *Server) parseServiceForm(r *http.Request, id int64) (serviceForm, stock.ServiceInput, error) {
	items, err := s.store.ListItems(r.Context(), store.ItemFilter{Archived: store.ArchivedAll})
	if err != nil {
		return serviceForm{}, stock.ServiceInput{}, err
	}
	f := serviceForm{
		PerformedOn: formText(r, "performed_on"), Odometer: formText(r, "odometer"), Workshop: formText(r, "workshop"), Title: formText(r, "title"),
		Notes: formText(r, "notes"), LaborCost: formText(r, "labor_cost"), KitName: formText(r, "kit_name"),
		Back:    postedBack(r, "/services"),
		KitTier: stock.KitTier(cmp.Or(formText(r, "kit_tier"), string(stock.TierFull))),
		Version: parseVersion(r), FormKey: parseFormKey(r), Errors: stock.Errors{},
	}
	checkFormKey(f.Errors, f.FormKey)
	in := stock.ServiceInput{Workshop: f.Workshop, Title: f.Title, Notes: f.Notes, KitTier: f.KitTier, Version: f.Version, FormKey: f.FormKey}
	if id := parseOptID(formText(r, "vehicle_id")); id != nil {
		f.VehicleID, in.VehicleID = *id, *id
	}
	if id := parseOptID(formText(r, "kit_id")); id != nil {
		f.KitID, in.KitID = *id, id
	}
	if d, err := parseEventDate(f.PerformedOn, s.now()); err != nil {
		f.Errors.Add("performed_on", err.Error())
	} else if d != nil {
		in.PerformedOn = *d
	}
	vehicles, err := s.store.ListVehicles(r.Context())
	if err != nil {
		return serviceForm{}, stock.ServiceInput{}, err
	}
	if in.Odometer, err = parseOptReading(f.Odometer, unitOfVehicle(vehicles, f.VehicleID)); err != nil {
		f.Errors.Add("odometer", err.Error())
	}
	if in.LaborCost, err = parseOptMoney(f.LaborCost); err != nil {
		f.Errors.Add("labor_cost", err.Error())
	}
	// A service is a record of what was done: the parts it has stay, even
	// an item since retagged for another vehicle (as an archived one does).
	var had map[int64]bool
	if id != 0 {
		rec, err := s.store.GetService(r.Context(), id)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return serviceForm{}, stock.ServiceInput{}, err
		}
		f.LastReading = rec.Odometer
		had = map[int64]bool{}
		for _, p := range rec.Parts {
			had[p.ItemID] = true
		}
	}
	vehicle := findVehicle(vehicles, f.VehicleID)
	if vehicle != nil {
		in.Unit = vehicle.DistanceUnit // for the messages
	}
	f.Parts, in.Parts = parseLines(r, "part", itemsByID(items), vehicle, had, f.Errors)
	in.Normalize()
	for k, v := range in.Validate() {
		f.Errors.Add(k, v)
	}
	return f, in, nil
}

type shortPart struct {
	ItemID int64
	Qty    string
	Note   string
}

// serviceConflict maps a store error onto the service form, marking every
// part that is short on its row (its stock badge says how much there is).
func serviceConflict(f *serviceForm, err error) bool {
	var shorts *store.ShortPartsError
	if errors.As(err, &shorts) {
		for _, short := range shorts.Parts {
			for i := range f.Parts {
				if f.Parts[i].ItemID == short.ItemID {
					f.Parts[i].Short = true
				}
			}
			needed := stock.RoundQty(short.Need - short.Have)
			if needed > 0 {
				note := stock.ShortNote("service", f.Title)
				f.ShortParts = append(f.ShortParts, shortPart{
					ItemID: short.ItemID,
					Qty:    stock.FormatNumber(needed),
					Note:   note,
				})
			}
		}
		f.Errors.Add("lines", fmt.Sprintf("%d %s missing from stock", len(shorts.Parts), pluralWord(len(shorts.Parts), "part is", "parts are")))
		return true
	}
	return formConflict(f.Errors, err)
}

func (s *Server) serviceCreate(w http.ResponseWriter, r *http.Request) error {
	if err := parseForm(w, r); err != nil {
		return err
	}
	if done, err := s.savedBefore(w, r, parseFormKey(r), store.WhatService, servicePath, "/services"); done || err != nil {
		return err
	}
	f, in, err := s.parseServiceForm(r, 0)
	if err != nil {
		return err
	}
	// New work is for the vehicle worked on (a form opened before a switch).
	msg, err := s.otherWork(r, in.VehicleID, "log this service", f.KitID != 0)
	if err != nil {
		return err
	}
	if msg != "" {
		field := "vehicle_id"
		if f.KitID != 0 {
			field = "kit_id"
		}
		f.Errors.Add(field, msg)
	}
	if !f.Errors.Any() {
		id, err := s.store.CreateService(r.Context(), in)
		if err == nil {
			msg := "Logged " + in.Title
			if len(in.Parts) > 0 {
				msg += " and took its parts from stock"
			}
			s.redirect(w, r, servicePath(id), msg)
			return nil
		}
		// Saved by a click before this one: its parts were taken once.
		if s.savedAlready(w, r, err, servicePath, "/services") {
			return nil
		}
		if !serviceConflict(&f, err) {
			return err
		}
	}
	return s.renderServiceForm(w, r, http.StatusUnprocessableEntity, f)
}

func servicePath(id int64) string { return fmt.Sprintf("/services/%d", id) }

func (s *Server) serviceEdit(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	rec, err := s.store.GetService(r.Context(), id)
	if err != nil {
		return err
	}
	if done, err := s.elsewhere(w, r, rec.VehicleID, toServices); done || err != nil {
		return err
	}
	f := serviceForm{
		ID: rec.ID, VehicleID: rec.VehicleID, KitName: rec.KitName, KitTier: rec.KitTier,
		PerformedOn: rec.PerformedOn.Format("2006-01-02"), Odometer: strconv.Itoa(rec.Odometer), LastReading: rec.Odometer,
		Workshop: rec.Workshop, Title: rec.Title, Notes: rec.Notes, Version: rec.Version,
	}
	if rec.KitID != nil {
		f.KitID = *rec.KitID
	}
	if rec.LaborCost != nil {
		f.LaborCost = stock.FormatMoney(*rec.LaborCost)
	}
	for _, p := range rec.Parts {
		f.Parts = append(f.Parts, partRow(p.ItemID, p.Quantity, p.Unit, p.Shown))
	}
	return s.renderServiceForm(w, r, http.StatusOK, f)
}

func (s *Server) serviceUpdate(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	// Saved already comes first: the first save moved the version on.
	if done, err := s.savedBefore(w, r, parseFormKey(r), store.WhatService, servicePath, "/services"); done || err != nil {
		return err
	}
	f, in, err := s.parseServiceForm(r, id)
	if err != nil {
		return err
	}
	f.ID = id
	if !f.Errors.Any() {
		// The store keeps the service's vehicle, whatever was posted.
		err := s.store.UpdateService(r.Context(), id, in)
		if err == nil {
			s.redirect(w, r, servicePath(id), "Saved "+in.Title)
			return nil
		}
		if s.savedAlready(w, r, err, servicePath, "/services") {
			return nil
		}
		// Changed or deleted meanwhile: say so, and keep what was typed.
		if f.Stale = staleForm(err, servicePath(id)+"/edit"); f.Stale == nil && !serviceConflict(&f, err) {
			return err
		}
	}
	// Deleted meanwhile, the form still shows what was typed.
	if rec, err := s.store.GetService(r.Context(), id); err == nil {
		f.VehicleID = rec.VehicleID // the vehicle can't change
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	return s.renderServiceForm(w, r, http.StatusUnprocessableEntity, f)
}

func (s *Server) serviceShow(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	rec, err := s.store.GetService(r.Context(), id)
	if err != nil {
		return err
	}
	if done, err := s.elsewhere(w, r, rec.VehicleID, toServices); done || err != nil {
		return err
	}
	s.render(w, r, http.StatusOK, "service_show", View{Title: rec.Title + " · " + rec.VehicleName, Nav: "services", Data: rec})
	return nil
}

func (s *Server) serviceDelete(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := parseForm(w, r); err != nil {
		return err
	}
	page := servicePath(id)
	rec, err := s.store.GetService(r.Context(), id)
	if s.staleDelete(w, r, s.gone(r, err, store.WhatService, id), page, "/services") {
		return nil
	} else if err != nil {
		return err
	}
	trashID, err := s.store.DeleteService(r.Context(), id, parseVersion(r))
	if s.staleDelete(w, r, err, page, "/services") {
		return nil
	} else if err != nil {
		return err
	}
	msg := "Deleted " + rec.Title
	if len(rec.Parts) > 0 {
		msg += " and put its parts back in stock"
	}
	s.redirectUndo(w, r, vehiclePath(rec.VehicleID), msg, trashID)
	return nil
}

type servicesPage struct {
	Kits              []kitView
	Visits            []stock.Visit // the user's own services, by visit
	Vehicles          []stock.Vehicle
	VehicleID         int64
	VehicleName       string // the filtered vehicle's
	TitleName         string // the vehicle the title names: VehicleName, unless the bar names it (worked on)
	Sole              int64  // soleVehicle
	Working           int64  // the vehicle being worked on, see working.go
	Archived          bool   // the filtered vehicle is archived: no new services
	ShowArchivedKits  bool
	ArchivedKitsCount int
	OnlyArchived      bool    // every vehicle is archived, and they have kits
	Labor             float64 // labour cost of all the user's own services logged (for the vehicle filter), not just this page
	Total             int     // how many of the user's own services are logged (for the filter)
	Page              int
	More              bool // there are older visits
	// The previous owners' services (the service book), in a card of their
	// own with its own pages: only with a vehicle chosen.
	Book      []stock.Visit
	BookLabor float64
	BookTotal int
	BookPage  int
	BookMore  bool
}

// PageQuery is the query string for page n of the log, on the book's page
// it is on.
func (p servicesPage) PageQuery(n int) string {
	return p.pagesQuery(n, p.BookPage)
}

// BookPageQuery is the query string for page n of the book, on the log's
// page it is on.
func (p servicesPage) BookPageQuery(n int) string {
	return p.pagesQuery(p.Page, n)
}

func (p servicesPage) pagesQuery(page, bookPage int) string {
	q := url.Values{}
	setVehicleParam(q, p.VehicleID)
	if p.ShowArchivedKits {
		q.Set("archived", "1")
	}
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	}
	if bookPage > 1 {
		q.Set("book_page", strconv.Itoa(bookPage))
	}
	return q.Encode()
}

// Scope is the vehicle whose chip the rows leave out: the filtered one,
// else the only active vehicle.
func (p servicesPage) Scope() int64 {
	if p.VehicleID != 0 {
		return p.VehicleID
	}
	return p.Sole
}

// ArchivedKitsQuery toggles viewing archived kits.
func (p servicesPage) ArchivedKitsQuery(show bool) string {
	q := url.Values{}
	setVehicleParam(q, p.VehicleID)
	if show {
		q.Set("archived", "1")
	}
	return q.Encode()
}

// VehicleFilterQuery is where a vehicle's chip leads (0: All vehicles): to
// its services, or, the chosen one's, back to all. It keeps the archived
// kits view.
func (p servicesPage) VehicleFilterQuery(vehicleID int64) string {
	if vehicleID == p.VehicleID {
		vehicleID = 0
	}
	q := url.Values{}
	setVehicleParam(q, vehicleID)
	if p.ShowArchivedKits {
		q.Set("archived", "1")
	}
	return q.Encode()
}

// servicesSide reads page n of one side of a vehicle's services (all
// vehicles' own for 0), by visit: the page's visits, whether there are
// older ones, how many services there are and their labour in total.
func (s *Server) servicesSide(ctx context.Context, vehicleID int64, side store.Side, n int) ([]stock.Visit, bool, int, float64, error) {
	size := stock.Current().ServicesPageSize
	f := store.ServiceFilter{VehicleID: vehicleID, Side: side, Limit: size + 1, Offset: (n - 1) * size}
	list, err := s.store.ListVisits(ctx, f)
	if err != nil {
		return nil, false, 0, 0, err
	}
	more := len(list) > size
	if more {
		list = list[:size]
	}
	total, err := s.store.CountServices(ctx, f)
	if err != nil {
		return nil, false, 0, 0, err
	}
	labor, err := s.store.LaborTotal(ctx, f)
	return list, more, total, labor, err
}

func (s *Server) serviceList(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	p := servicesPage{Page: parsePage(r), BookPage: parsePageParam(r, "book_page")}
	p.VehicleID = vehicleParam(r.URL.Query())
	p.ShowArchivedKits = r.URL.Query().Get("archived") == "1"
	var err error
	var allVehicles []stock.Vehicle
	if allVehicles, err = s.store.ListVehicles(ctx); err != nil {
		return err
	}
	vehicleArchived := map[int64]bool{}
	for _, v := range allVehicles {
		if v.Archived() {
			vehicleArchived[v.ID] = true
		}
		if v.ID == p.VehicleID {
			p.Archived = v.Archived()
			p.VehicleName = v.Name
		}
	}
	if p.VehicleName == "" {
		p.VehicleID = 0 // a vehicle that doesn't exist isn't chosen
	}
	p.Vehicles = activeVehicles(allVehicles, p.VehicleID)
	p.Sole = soleVehicle(allVehicles)
	// While a vehicle is worked on, the page shows it, whatever the
	// address asks for.
	p.Working = workingOn(r, allVehicles)
	if p.Working != 0 && p.VehicleID != p.Working {
		p.VehicleID = p.Working
		http.Redirect(w, r, joinQuery("/services", p.ArchivedKitsQuery(p.ShowArchivedKits)), http.StatusSeeOther)
		return nil
	}
	allKits, err := s.store.ListKits(ctx, store.KitFilter{VehicleID: p.VehicleID, IncludeArchived: true})
	if err != nil {
		return err
	}
	var activeKits, archivedKits []stock.Kit
	for _, k := range allKits {
		if p.VehicleID == 0 && vehicleArchived[k.VehicleID] {
			p.OnlyArchived = len(activeVehicles(allVehicles)) == 0
			continue
		}
		if k.Archived() {
			archivedKits = append(archivedKits, k)
		} else {
			activeKits = append(activeKits, k)
		}
	}
	p.ArchivedKitsCount = len(archivedKits)
	if p.ShowArchivedKits {
		p.Kits = s.kitViews(archivedKits, allVehicles)
	} else {
		p.Kits = s.kitViews(activeKits, allVehicles)
	}
	scopeKits(p.Kits, p.Scope())
	if p.Visits, p.More, p.Total, p.Labor, err = s.servicesSide(ctx, p.VehicleID, store.OwnSide, p.Page); err != nil {
		return err
	}
	if p.VehicleID != 0 {
		if p.Book, p.BookMore, p.BookTotal, p.BookLabor, err = s.servicesSide(ctx, p.VehicleID, store.BookSide, p.BookPage); err != nil {
			return err
		}
	}
	title := "Services"
	if p.VehicleName != "" && p.VehicleID != p.Working {
		p.TitleName = p.VehicleName
		title = p.TitleName + " services"
	}
	s.render(w, r, http.StatusOK, "services", View{Title: title, Nav: "services", Data: p})
	return nil
}
