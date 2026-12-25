// Package stock holds the domain model and all pure business rules
// (units, validation, grouping, exports, kit readiness and service due
// dates). It has no database or HTTP dependencies.
package stock

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// VehicleKind is the type of a vehicle.
type VehicleKind string

const (
	KindMotorcycle VehicleKind = "motorcycle"
	KindCar        VehicleKind = "car"
	KindOther      VehicleKind = "other"
)

// VehicleKinds lists the valid kinds in display order.
var VehicleKinds = []VehicleKind{KindMotorcycle, KindCar, KindOther}

// Label is a human readable name for the kind.
func (k VehicleKind) Label() string {
	switch k {
	case KindMotorcycle:
		return "Motorcycle"
	case KindCar:
		return "Car"
	default:
		return "Other"
	}
}

// DistanceUnit is what a vehicle's distances are in: its odometer, its
// services' readings, its kits' intervals and its warranty. It is only a
// label: distances are stored and compared as typed, and changing a
// vehicle's unit converts nothing.
type DistanceUnit string

const (
	UnitKm DistanceUnit = "km"
	UnitMi DistanceUnit = "mi"
)

// DistanceUnits lists the valid units in display order.
var DistanceUnits = []DistanceUnit{UnitKm, UnitMi}

// Valid reports whether u is one of DistanceUnits.
func (u DistanceUnit) Valid() bool { return u == UnitKm || u == UnitMi }

// Icon is the sprite icon name for the kind.
func (k VehicleKind) Icon() string {
	switch k {
	case KindMotorcycle:
		return "bike"
	case KindCar:
		return "car"
	default:
		return "truck"
	}
}

// Vehicle is something items are kept in stock for.
type Vehicle struct {
	ID      int64
	Version int // see Item.Version; odometer readings don't count
	Name    string
	Kind    VehicleKind
	Make    string
	Model   string
	Year    *int
	Plate   string
	VIN     string
	// DistanceUnit is what all its distances are in (DistanceUnit).
	DistanceUnit DistanceUnit
	Color        string
	// Odometer is the current reading, and PurchasedOn and
	// OdometerAtPurchase the day and reading the vehicle was bought at: the
	// floor for its services (the columns are NOT NULL). FirstRegisteredOn
	// is the delivery certificate's Registration date (nil for a vehicle
	// bought new: the purchase day): before the first service with a kit,
	// its schedule counts from the manual's milestones from 0 and that day
	// (Start). Make, Model, Year, VIN and Plate are optional; a VIN entered is
	// a real one, and only one vehicle's (Pitbox Tap finds the vehicle by it).
	Odometer int
	// FirstRegisteredOn is nil exactly when the vehicle was bought new
	// (BoughtNew), at 0 (a CHECK).
	FirstRegisteredOn  *time.Time
	PurchasedOn        time.Time
	OdometerAtPurchase int
	// WarrantyEndsOn is the last day the warranty covers, and WarrantyEndsAt
	// the reading it ends past; whichever comes first ends it (Warranty).
	WarrantyEndsOn *time.Time
	WarrantyEndsAt *int
	Notes          string
	ItemCount      int
	// WarrantyKits are its kits the warranty asks for on time
	// (Kit.WarrantyRequired), with their services: a missed one loses the
	// warranty (Warranty).
	WarrantyKits []WarrantyKit
	CreatedAt    time.Time
	UpdatedAt    time.Time
	// ArchivedAt is set for vehicles no longer kept: they leave the lists
	// and pickers, but their services and kits stay.
	ArchivedAt *time.Time
}

// Archived reports whether the vehicle has been archived.
func (v Vehicle) Archived() bool { return v.ArchivedAt != nil }

// Subtitle is "Make Model (Year)" with empty parts left out.
func (v Vehicle) Subtitle() string {
	s := strings.TrimSpace(v.Make + " " + v.Model)
	if v.Year != nil {
		if s != "" {
			s += " "
		}
		s += "(" + itoa(*v.Year) + ")"
	}
	return s
}

// SKUKind describes where a SKU / part number comes from.
type SKUKind string

const (
	SKUOEM          SKUKind = "oem"
	SKUManufacturer SKUKind = "manufacturer"
	SKURetailer     SKUKind = "retailer"
	SKUBarcode      SKUKind = "barcode" // EAN, UPC, or GTIN-8/12/13/14 barcode
	SKUOther        SKUKind = "other"
)

// SKUKinds lists the valid SKU kinds in display order.
var SKUKinds = []SKUKind{SKUOEM, SKUManufacturer, SKUBarcode, SKURetailer, SKUOther}

// Label is a human readable name for the SKU kind.
func (k SKUKind) Label() string {
	switch k {
	case SKUOEM:
		return "OEM"
	case SKUManufacturer:
		return "Manufacturer"
	case SKURetailer:
		return "Retailer"
	case SKUBarcode:
		return "Barcode"
	default:
		return "Other"
	}
}

// SKU is one part number of an item. An item can have many (OEM number,
// manufacturer number, one per pack size, ...).
type SKU struct {
	ID       int64    `json:"id"`
	Code     string   `json:"code"`
	Kind     SKUKind  `json:"kind"`
	Brand    string   `json:"brand"`
	PackSize *float64 `json:"pack_size"`
	// PackUnit is the unit the pack size was typed in ("l" for a 1 L
	// bottle), so it reads as its label does; "" is the largest unit that
	// shows it exactly (FormatIn).
	PackUnit string `json:"pack_unit"`
}

// Pack renders the pack size of a SKU of an item counted in u, in the unit
// it was typed in: "1 L", "5 qt", "32 fl oz".
func (s SKU) Pack(u Unit) string {
	if s.PackSize == nil {
		return ""
	}
	return FormatIn(*s.PackSize, u, s.PackUnit)
}

// skuFacts is what both SKU orders know about one SKU of an item.
type skuFacts struct {
	brand   string // normalized brand, the item's for a blank Manufacturer or Barcode
	tier    int    // its brand's best kind tier: 1 OEM, 2 Manufacturer, 3 Retailer, 4 Other (skuKindTier)
	matches bool   // the brand is the item's own (or starts with it: "Motorex Racing")
	oem     bool   // an OEM SKU, or its brand has one on the item
	pack    float64
	kind    int // its place in SKUKinds
}

func skuKindTier(k SKUKind) int {
	switch k {
	case SKUOEM:
		return 1
	case SKUManufacturer:
		return 2
	case SKURetailer:
		return 3
	default:
		return 4
	}
}

// skuFactsOf works out the facts of each of skus, in order, for an item
// of brand itemBrand.
func skuFactsOf(skus []SKU, itemBrand string) []skuFacts {
	brandNorm := strings.ToLower(strings.TrimSpace(itemBrand))
	brandOf := func(s SKU) string {
		b := strings.ToLower(strings.TrimSpace(s.Brand))
		if b == "" && brandNorm != "" && brandNorm != "oem" && (s.Kind == SKUManufacturer || s.Kind == SKUBarcode) {
			b = brandNorm
		}
		return b
	}

	// A brand's SKUs (its barcodes too) share the tier of its best
	// part number, so they stay together.
	brandTier := make(map[string]int, len(skus))
	for _, s := range skus {
		b := brandOf(s)
		if s.Kind == SKUBarcode || b == "" {
			continue
		}
		t := skuKindTier(s.Kind)
		if prev, ok := brandTier[b]; !ok || t < prev {
			brandTier[b] = t
		}
	}

	out := make([]skuFacts, len(skus))
	for i, s := range skus {
		b := brandOf(s)
		tier, ok := brandTier[b]
		switch {
		case ok: // never for "": blank brands are left out above
		case s.Kind == SKUBarcode && b == "oem":
			tier = 1
		default: // no brand, or only barcodes: its own kind's tier
			tier = skuKindTier(s.Kind)
		}
		// Kind is one of SKUKinds: a CHECK on item_skus.kind and Validate.
		f := skuFacts{brand: b, tier: tier, oem: tier == 1, kind: slices.Index(SKUKinds, s.Kind)}
		if brandNorm == "oem" {
			f.matches = tier == 1 || b == "oem"
		} else if brandNorm != "" && b != "" {
			f.matches = b == brandNorm || strings.HasPrefix(b, brandNorm+" ")
		}
		if s.PackSize != nil {
			f.pack = *s.PackSize
		}
		out[i] = f
	}
	return out
}

// sortSKUsBy returns a copy of skus stably sorted by compare on their
// facts.
func sortSKUsBy(skus []SKU, itemBrand string, compare func(a, b skuFacts) int) []SKU {
	facts := skuFactsOf(skus, itemBrand)
	idx := make([]int, len(skus))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int { return compare(facts[a], facts[b]) })
	out := make([]SKU, len(skus))
	for i, j := range idx {
		out[i] = skus[j]
	}
	return out
}

// SortSKUs returns a copy of skus in the order they are read in (the item
// page, the stock list's codes, the CSV export):
//  1. SKUs of the item's own brand first. Then the other brands by their
//     best kind: OEM, Manufacturer, Retailer, Other (a barcode goes with
//     its brand's part numbers).
//  2. Grouped by brand name within each tier.
//  3. Ascending pack size (e.g. 1 L before 4 L; nil/unspecified sizes come first).
//  4. Within a pack, the order of SKUKinds: OEM, Manufacturer, Barcode,
//     Retailer, Other.
//  5. Stable order for ties.
func SortSKUs(skus []SKU, itemBrand string) []SKU {
	// The item's brands first, the exact one before those that start
	// with it ("motorex" sorts before "motorex racing").
	group := func(f skuFacts) (int, string) {
		if f.matches {
			return 0, f.brand
		}
		return f.tier, f.brand
	}
	return sortSKUsBy(skus, itemBrand, func(a, b skuFacts) int {
		ta, ba := group(a)
		tb, bb := group(b)
		return cmp.Or(cmp.Compare(ta, tb), cmp.Compare(ba, bb), cmp.Compare(a.pack, b.pack), cmp.Compare(a.kind, b.kind))
	})
}

// SortFormSKUs returns a copy of skus in the order the item form lists
// them: SortSKUs's, but with the brands of OEM SKUs above the item's own.
//  1. The brands of the OEM SKUs first (the item's own brand among them
//     before the others), then the item's own brand, then the other
//     brands by their best kind (as SortSKUs).
//  2. Grouped by brand name.
//  3. Ascending pack size (nil/unspecified sizes come first).
//  4. Within a pack, the order of SKUKinds.
//  5. Stable order for ties.
func SortFormSKUs(skus []SKU, itemBrand string) []SKU {
	rank := func(f skuFacts) int {
		switch {
		case f.oem && f.matches:
			return 0
		case f.oem:
			return 1
		case f.matches:
			return 2
		}
		return 2 + f.tier
	}
	return sortSKUsBy(skus, itemBrand, func(a, b skuFacts) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.brand, b.brand), cmp.Compare(a.pack, b.pack), cmp.Compare(a.kind, b.kind))
	})
}

// Item is a part or consumable in stock.
type Item struct {
	ID int64
	// Version counts the changes to what the item's edit form and page
	// show; forms carry it, so one opened before a change is refused
	// (store.StaleError). Stock changes don't count: they are deltas.
	Version  int
	Name     string
	Brand    string
	Category string
	Unit     Unit
	// ShownIn is the unit its amounts read in, its form's Shown in (a sub
	// unit value: "qt", "l", "floz"); "" is Auto, the largest unit that
	// fits (FormatIn). Never "pcs": pieces are always Auto.
	ShownIn     string
	Quantity    float64
	MinQuantity *float64
	ExpiresOn   *time.Time
	Location    string
	Notes       string
	SKUs        []SKU
	VehicleIDs  []int64
	HasPhoto    bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
	// ArchivedAt is set for items no longer kept: they are hidden from
	// stock, pickers and suggestions, but their history stays.
	ArchivedAt *time.Time
}

// DisplaySKUs returns the item's SKUs in the order they are read in,
// according to its current Brand (SortSKUs).
func (it Item) DisplaySKUs() []SKU {
	return SortSKUs(it.SKUs, it.Brand)
}

// FormSKUs returns the item's SKUs in the order its form lists them
// (SortFormSKUs).
func (it Item) FormSKUs() []SKU {
	return SortFormSKUs(it.SKUs, it.Brand)
}

// Archived reports whether the item has been archived.
func (it Item) Archived() bool { return it.ArchivedAt != nil }

// ItemUsage counts the records that refer to an item. An item in use is
// archived instead of deleted, so those records stay intact.
type ItemUsage struct {
	Purchases int // its purchases count in the spending figures
	Services  int // services that used it
	Kits      int // kits that list it
}

// VehicleUsage counts what keeps a vehicle from being deleted.
type VehicleUsage struct {
	Services  int
	Kits      int
	PaidItems int // items tagged with it that were paid for: what they cost is in its spending
}

// InUse reports whether the vehicle has any of it.
func (u VehicleUsage) InUse() bool { return u.Services+u.Kits+u.PaidItems > 0 }

// InUse reports whether anything refers to the item.
func (u ItemUsage) InUse() bool { return u.Purchases+u.Services+u.Kits > 0 }

// String lists the references, e.g. "2 services, 1 kit and 5 purchases".
func (u ItemUsage) String() string {
	var parts []string
	add := func(n int, one, many string) {
		switch {
		case n == 1:
			parts = append(parts, "1 "+one)
		case n > 1:
			parts = append(parts, strconv.Itoa(n)+" "+many)
		}
	}
	add(u.Services, "service", "services")
	add(u.Kits, "kit", "kits")
	add(u.Purchases, "purchase", "purchases")
	if len(parts) <= 1 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// DisplayName is "Brand Name", unless the name already starts with the brand.
func (it Item) DisplayName() string {
	n := strings.TrimSpace(it.Name)
	if b := it.BrandShown(); b != "" {
		return b + " " + n
	}
	return n
}

// BrandShown is the brand written before the name: "" without one, or when
// the name starts with it.
func (it Item) BrandShown() string {
	b := strings.TrimSpace(it.Brand)
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(it.Name)), strings.ToLower(b)) {
		return ""
	}
	return b
}

// Fits reports whether the item fits the vehicle: tagged with it, or with
// no vehicle at all (General, which fits any). The items the stock shows
// filtered to the vehicle with General.
func (it Item) Fits(vehicleID int64) bool {
	return len(it.VehicleIDs) == 0 || slices.Contains(it.VehicleIDs, vehicleID)
}

// IsLow reports whether the quantity is below the minimum stock level. An
// archived item isn't kept in stock, so it never is.
func (it Item) IsLow() bool {
	return !it.Archived() && it.MinQuantity != nil && it.Quantity < *it.MinQuantity
}

// IsOut reports whether there is nothing left.
func (it Item) IsOut() bool { return it.Quantity <= 0 }

// StockLevel is how an item's stock stands, for its stock badge.
type StockLevel string

// The stock levels, in the order LevelFor checks them.
const (
	LevelOut   StockLevel = "out"   // nothing left
	LevelShort StockLevel = "short" // less than a service's parts ask for
	LevelLow   StockLevel = "low"   // below its minimum
	LevelOK    StockLevel = "ok"
)

// LevelFor is the item's stock level when need (base units; 0 when
// nothing is asked of it) is to be taken from it. An item with nothing
// left is out, whatever is asked.
func (it Item) LevelFor(need float64) StockLevel {
	switch {
	case it.IsOut():
		return LevelOut
	case RoundQty(need) > RoundQty(it.Quantity):
		return LevelShort
	case it.IsLow():
		return LevelLow
	default:
		return LevelOK
	}
}

// ExpiryState returns "expired", "soon" (within days), or "" for an item.
// An item with nothing left has nothing to expire, and an archived one warns
// of nothing.
func (it Item) ExpiryState(today time.Time, days int) string {
	if it.ExpiresOn == nil || it.Quantity <= 0 || it.Archived() {
		return ""
	}
	t := DateOnly(today)
	switch {
	case it.ExpiresOn.Before(t):
		return "expired"
	case !it.ExpiresOn.After(t.AddDate(0, 0, days)):
		return "soon"
	}
	return ""
}

// HasVehicle reports whether the item is tagged with vehicle id.
func (it Item) HasVehicle(id int64) bool {
	for _, v := range it.VehicleIDs {
		if v == id {
			return true
		}
	}
	return false
}

// MovementKind is the reason a stock quantity changed. The stored value is
// the word the pages show, in lower case.
type MovementKind string

const (
	MoveStarting MovementKind = "starting"
	MoveBought   MovementKind = "bought"
	MoveUsed     MovementKind = "used"
	MoveAdjusted MovementKind = "adjusted"
	MoveService  MovementKind = "service"
)

// MovementKinds lists every kind of stock change.
var MovementKinds = []MovementKind{MoveStarting, MoveBought, MoveUsed, MoveAdjusted, MoveService}

// ParseMovementKind reads a kind of stock change from a form or a link.
// ok is false for anything else.
func ParseMovementKind(s string) (MovementKind, bool) {
	k := MovementKind(strings.TrimSpace(s))
	if slices.Contains(MovementKinds, k) {
		return k, true
	}
	return "", false
}

// Label is a human readable name for the movement kind.
func (k MovementKind) Label() string {
	switch k {
	case MoveStarting:
		return "Starting stock"
	case MoveBought:
		return "Bought"
	case MoveUsed:
		return "Used"
	case MoveAdjusted:
		return "Adjusted"
	case MoveService:
		return "Service"
	}
	return string(k)
}

// Movement is one entry of the stock ledger.
type Movement struct {
	ID              int64
	Version         int // see Item.Version
	ItemID          int64
	ItemName        string
	ItemUnit        Unit
	ItemShown       string // the item's ShownIn
	ItemArchived    bool   // so the change can't be edited
	Kind            MovementKind
	Delta           float64
	TotalPrice      *float64
	Supplier        string
	Note            string
	OccurredOn      time.Time
	ServiceRecordID *int64
	ServiceTitle    string
	// ServiceVehicleID is the service's vehicle, 0 for a change that isn't
	// a service's.
	ServiceVehicleID int64
	CreatedAt        time.Time
}

// Kit is a reusable list of parts for a recurring service job, with an
// optional interval used for reminders, an optional halfway service
// halfway between full ones with its own parts list, and an optional
// break-in reading.
type Kit struct {
	ID                        int64
	Version                   int // see Item.Version
	VehicleID                 int64
	VehicleName               string
	VehicleDistanceUnit       DistanceUnit // its interval and break-in are in it
	VehicleColor              string
	VehicleOdometer           int
	VehicleFirstRegisteredOn  *time.Time
	VehiclePurchasedOn        time.Time
	VehicleOdometerAtPurchase int
	VehicleWarrantyEndsOn     *time.Time
	VehicleWarrantyEndsAt     *int
	// VehicleArchived is Vehicle.Archived, for its warranty.
	VehicleArchived bool
	// VehicleWarrantyKits are the vehicle's kits the warranty asks for on
	// time (Vehicle.WarrantyKits), this one too if it is.
	VehicleWarrantyKits []WarrantyKit
	Name                string
	IntervalDistance    *int
	IntervalMonths      *int
	// Halfway says the kit has a halfway service between two full
	// ones: halfway through the distance at the full time
	// (HalfwayStep), or, with a time only, halfway through the time
	// (HalfwayMonths). It needs a distance or a time.
	Halfway bool
	// Inspections is how many inspections come between two full services
	// (0 to MaxInspections, never with Halfway): the interval's
	// distance and time divided into Inspections + 1 equal steps
	// (InspectionStep, InspectionMonths), as a manual's grid of visits.
	// They take no parts, and no other schedule or the warranty reads them
	// (InspectionDue).
	Inspections int
	// BreakInAt is the reading a new vehicle's break-in service is due at
	// (NextIsBreakIn); nil without one.
	BreakInAt *int
	// BreakInMonths is the break-in's time, months from new, when the
	// manual gives it one (1 000 km or 6 months); nil for the kit's own
	// months (breakInTime). Only with BreakInAt, and less than
	// IntervalMonths.
	BreakInMonths *int
	// WarrantyRequired says the vehicle's warranty asks for this kit's
	// break-in and full services on time: one done overdue, or not done,
	// loses it (Warranty). It doesn't change the kit's schedule.
	WarrantyRequired bool
	Notes            string
	Lines            []KitLine
	HalfwayLines     []KitLine
	// LastService and every field below but InspectionsSinceFull leave out the
	// kit's inspections: for every rule but the inspections' own schedule,
	// an inspection is as a service with no kit.
	LastService *ServiceRef
	// InspectionsSinceFull are the kit's inspections after its last full
	// service (all of them before the first), oldest first: the full
	// service is next once the kit has had its Inspections since the one
	// it counts from (NextIsInspection).
	InspectionsSinceFull []ServiceRef
	// LastFullService is the latest full service performed with this kit
	// (never a halfway one or the break-in).
	LastFullService *ServiceRef
	// HalfwaySinceFull says a halfway service was done after the last
	// full one (or before the first): the full one is next.
	HalfwaySinceFull bool
	// FirstServiceID is the kit's earliest service on its vehicle (0 with
	// none): the only one that can be its break-in.
	FirstServiceID int64
	// FirstService is the earliest service the schedules read, nil with
	// none: that one, or, once Halfway is off the kit, the first that isn't
	// a halfway one. One before the purchase (history) is where the kit's
	// schedules count from (Kit.start).
	FirstService *ServiceRef
	// BreakIn is the break-in logged with the kit on its vehicle, nil
	// before. Until then Log service offers one, to backfill a break-in
	// done before the services already logged; one that is also the first
	// full service restarts the schedules' time (Kit.breakInFull).
	BreakIn *ServiceRef
	// ArchivedAt is set for kits no longer used: they leave lists and
	// reminders, but their services keep them.
	ArchivedAt *time.Time
}

// Bought is how a vehicle was bought: new, or used (which takes a demo or
// pre-registered one too: it needs the same two facts).
type Bought string

const (
	BoughtNew  Bought = "new"
	BoughtUsed Bought = "used"
)

// BoughtNew reports whether the vehicle was bought new: at 0, and first
// registered when bought (no First registered on of its own).
func (v Vehicle) BoughtNew() bool { return v.FirstRegisteredOn == nil }

// HasBookDays reports whether services from before the purchase (the
// service book) can be dated: the vehicle was first registered before the
// day it was bought (store.checkServiceOdometer).
func (v Vehicle) HasBookDays() bool {
	return v.FirstRegisteredOn != nil && DateOnly(*v.FirstRegisteredOn).Before(DateOnly(v.PurchasedOn))
}

// Bought is how the vehicle was bought (BoughtNew).
func (v Vehicle) Bought() Bought {
	if v.BoughtNew() {
		return BoughtNew
	}
	return BoughtUsed
}

// Archived reports whether the kit has been archived.
func (k Kit) Archived() bool { return k.ArchivedAt != nil }

// HalfwayMonths is the time from one service to the next when the kit has an
// halfway service: the kit's full months on a kit with a distance (the
// halfway service comes halfway through the distance, HalfwayStep), half
// of them on a kit with a time only (Coolant every 48 months: its
// halfway service at 24), which is even (KitInput.Validate). Without
// a halfway service, the kit's months. Nil without a time.
func (k Kit) HalfwayMonths() *int {
	if !k.Halfway || k.IntervalMonths == nil || k.IntervalDistance != nil {
		return k.IntervalMonths
	}
	half := *k.IntervalMonths / 2
	return &half
}

// InspectionStep is the distance from one inspection, or the full service,
// to the next: the kit's distance divided into Inspections + 1 equal steps
// (KitInput.Validate keeps it whole). Nil without inspections or a distance.
func (k Kit) InspectionStep() *int {
	if k.Inspections == 0 || k.IntervalDistance == nil {
		return nil
	}
	step := *k.IntervalDistance / (k.Inspections + 1)
	return &step
}

// InspectionMonths is the time from one inspection, or the full service, to
// the next: the kit's months divided as InspectionStep divides its distance.
// Nil without inspections or months.
func (k Kit) InspectionMonths() *int {
	if k.Inspections == 0 || k.IntervalMonths == nil {
		return nil
	}
	m := *k.IntervalMonths / (k.Inspections + 1)
	return &m
}

// LastInspection is the kit's latest inspection since its last full
// service (InspectionsSinceFull), nil without one.
func (k Kit) LastInspection() *ServiceRef {
	if n := len(k.InspectionsSinceFull); n > 0 {
		return &k.InspectionsSinceFull[n-1]
	}
	return nil
}

// LastDone is the kit's latest service of any kind, an inspection too:
// what a list says it was last done on. (LastService leaves inspections
// out, for the schedules.)
func (k Kit) LastDone() *ServiceRef {
	last := k.LastService
	if i := k.LastInspection(); i != nil && (last == nil || last.earlier(*i)) {
		last = i
	}
	return last
}

// HalfwayStep is the distance from one service to the next when the kit has
// a halfway service: half the full distance, which is even
// (KitInput.Validate). Nil without one, or on a kit with a time only
// (HalfwayMonths halves the time instead).
func (k Kit) HalfwayStep() *int {
	if !k.Halfway || k.IntervalDistance == nil {
		return nil
	}
	step := *k.IntervalDistance / 2
	return &step
}

// VehicleChip returns a Vehicle value with the kit's vehicle chip fields.
func (k Kit) VehicleChip() Vehicle {
	return Vehicle{ID: k.VehicleID, Name: k.VehicleName, Color: k.VehicleColor}
}

// ServiceRef is the minimal information about a past service.
type ServiceRef struct {
	ID          int64
	PerformedOn time.Time
	Odometer    int
	Tier        KitTier
}

// Halfway reports whether it was a halfway service.
func (r ServiceRef) Halfway() bool { return r.Tier == TierHalfway }

// BreakIn reports whether it was the kit's break-in.
func (r ServiceRef) BreakIn() bool { return r.Tier == TierBreakIn }

// Inspection reports whether it was one of the kit's inspections.
func (r ServiceRef) Inspection() bool { return r.Tier == TierInspection }

// KitTier is which of its kit's services a service is.
type KitTier string

const (
	TierFull    KitTier = "full"
	TierHalfway KitTier = "halfway"
	// TierBreakIn is a new vehicle's first service: the full parts, but the
	// full schedule doesn't count from it (Kit.FullDue).
	TierBreakIn KitTier = "break_in"
	// TierInspection is an inspection between full services
	// (Kit.Inspections): no parts, and no other schedule or the warranty
	// reads it.
	TierInspection KitTier = "inspection"
)

// Label names the tier in a service's title and on its page.
func (t KitTier) Label() string {
	switch t {
	case TierHalfway:
		return "Halfway"
	case TierBreakIn:
		return "Break-in"
	case TierInspection:
		return "Inspection"
	}
	return "Full"
}

// Valid reports whether t is one of the tiers.
func (t KitTier) Valid() bool {
	return t == TierFull || t == TierHalfway || t == TierBreakIn || t == TierInspection
}

// KitLine is one item (and needed quantity) of a kit.
type KitLine struct {
	ItemID     int64
	ItemName   string
	Unit       Unit
	Shown      string // the item's ShownIn
	Need       float64
	Have       float64
	Archived   bool // the item is archived; the kit should be edited
	ArchivedAt *time.Time
}

// Short is how much is missing to cover this line.
func (l KitLine) Short() float64 {
	if l.Have >= l.Need {
		return 0
	}
	return RoundQty(l.Need - l.Have)
}

// ServiceRecord is a performed service job.
type ServiceRecord struct {
	ID          int64
	Version     int // see Item.Version
	VehicleID   int64
	VehicleName string
	// VehicleDistanceUnit is what its odometer reading is in.
	VehicleDistanceUnit DistanceUnit
	VehicleColor        string
	VehiclePurchasedOn  time.Time // a service before it is from the service book (BeforePurchase)
	KitID               *int64
	KitName             string
	KitTier             KitTier // with a kit; TierFull without one
	PerformedOn         time.Time
	Odometer            int
	Workshop            string // who did it; empty for your own work
	Title               string
	LaborCost           *float64
	Notes               string
	Parts               []ServicePart
	PartCount           int
	CreatedAt           time.Time
}

// BeforePurchase reports whether the service was done before its vehicle
// was bought: a previous owner's, from the service book
// (store.checkServiceOdometer).
func (r ServiceRecord) BeforePurchase() bool {
	return DateOnly(r.PerformedOn).Before(DateOnly(r.VehiclePurchasedOn))
}

// KitLabel names the service's kit beside its title. Which kind of service
// it was is in the title ("Oil Service (Break-in)"), so it is said here only
// when the title typed leaves it out: the word in the kit's own name
// ("Annual inspection") doesn't say it.
func (r ServiceRecord) KitLabel() string {
	kind := r.KitTier.Label()
	rest := strings.Replace(strings.ToLower(r.Title), strings.ToLower(r.KitName), "", 1)
	if r.KitTier == TierFull || strings.Contains(rest, strings.ToLower(kind)) {
		return r.KitName
	}
	return r.KitName + " (" + kind + ")"
}

// VehicleChip returns a Vehicle value with the service's vehicle chip fields.
func (r ServiceRecord) VehicleChip() Vehicle {
	return Vehicle{ID: r.VehicleID, Name: r.VehicleName, Color: r.VehicleColor}
}

// ServicePart is an item consumed by a service.
type ServicePart struct {
	ItemID   int64
	ItemName string
	Unit     Unit
	Shown    string // the item's ShownIn
	Quantity float64
}

// ShoppingEntry is something to buy. It is either linked to an item or is
// free text.
type ShoppingEntry struct {
	ID       int64
	Version  int // see Item.Version
	ItemID   *int64
	ItemName string
	ItemUnit Unit
	// ItemShown is the item's ShownIn, or a free-text entry's own: the
	// unit it was typed in.
	ItemShown string
	// ItemVehicleIDs are the vehicles the item is tagged with, and
	// KitVehicleIDs the active vehicles whose active kits use it: together,
	// the vehicles the entry is for (VehicleIDs). Both are empty for free
	// text.
	ItemVehicleIDs []int64
	KitVehicleIDs  []int64
	FreeText       string
	Quantity       *float64
	Note           string
	CreatedAt      time.Time
}

// Title is the item display name or the free text.
func (e ShoppingEntry) Title() string {
	if e.ItemName != "" {
		return e.ItemName
	}
	return e.FreeText
}

// VehicleIDs are the vehicles the entry is for, in id order: the item's
// tags and the vehicles whose kits use it. None for free text or a General
// item that no kit uses.
func (e ShoppingEntry) VehicleIDs() []int64 {
	ids := slices.Concat(e.ItemVehicleIDs, e.KitVehicleIDs)
	slices.Sort(ids)
	return slices.Compact(ids)
}

// For reports whether the entry is on the vehicle's part of the shopping
// list (vehicleID 0: the whole list). Free text and General items belong
// to no vehicle, so every vehicle's part has them, as its stock has the
// General items; an item a vehicle's kit uses is on it even when the item
// isn't tagged with the vehicle, so a kit's shortfall, once added, stays.
func (e ShoppingEntry) For(vehicleID int64) bool {
	if vehicleID == 0 || e.ItemID == nil || len(e.ItemVehicleIDs) == 0 {
		return true
	}
	return slices.Contains(e.ItemVehicleIDs, vehicleID) || slices.Contains(e.KitVehicleIDs, vehicleID)
}

// ShoppingFor is the vehicle's part of the shopping list (vehicleID 0: all
// of it), and how many entries it leaves out.
func ShoppingFor(entries []ShoppingEntry, vehicleID int64) (shown []ShoppingEntry, others int) {
	shown = make([]ShoppingEntry, 0, len(entries))
	for _, e := range entries {
		if e.For(vehicleID) {
			shown = append(shown, e)
		}
	}
	return shown, len(entries) - len(shown)
}

// DateOnly truncates t to midnight UTC of its calendar date in t's own
// location. That is how calendar days are kept: pgx reads a date column
// as midnight UTC, and time.Now() is in time.Local, the app's zone, so
// DateOnly(time.Now()) is today there. For an instant read from the
// database, convert it to the app's zone first (t.In(loc)).
func DateOnly(t time.Time) time.Time {
	if t.Location() == time.UTC {
		// The same, faster (the schedules call it many times over): a UTC
		// day starts on a whole multiple of 24 hours since the zero time.
		return t.Truncate(24 * time.Hour)
	}
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// TrashEntry is something deleted that can still be restored.
type TrashEntry struct {
	ID        int64
	Kind      string
	Label     string
	DeletedAt time.Time
}

// What ends the label of a trash entry that wasn't just deleted: what was
// bought, added to stock as a new item or ticked off on the shopping list, and
// a photo another took the place of.
const (
	TrashBoughtWhy    = "bought"
	TrashAddedToStock = "added to stock"
	TrashTickedOff    = "ticked off"
	TrashReplaced     = "replaced"
)

// verbs are what each of those is said as, by the entry's kind; "" is
// without any: what the message that took it away says.
var verbs = map[string]map[string]string{
	"bought":   {TrashBoughtWhy: "Bought", "": "Bought"},
	"shopping": {TrashAddedToStock: "Added to stock", TrashTickedOff: "Ticked off", "": "Removed"},
	"photo":    {TrashReplaced: "Replaced", "": "Removed"},
}

// TrashWhy cuts a trash entry's label from why it is there, if it ends in it
// ("Shopping list: Rags", "ticked off").
func TrashWhy(kind, label string) (title, why string) {
	for w := range verbs[kind] {
		if short, ok := strings.CutSuffix(label, " ("+w+")"); ok && w != "" {
			return short, w
		}
	}
	return label, ""
}

// Title is e's label without why it is there, which Verb says.
func (e TrashEntry) Title() string {
	title, _ := TrashWhy(e.Kind, e.Label)
	return title
}

// Verb says what was done to e, before how long ago: not everything in the
// trash was deleted.
func (e TrashEntry) Verb() string {
	_, why := TrashWhy(e.Kind, e.Label)
	return cmp.Or(verbs[e.Kind][why], "Deleted")
}

// Qty renders q of the item in the unit it is shown in (FormatIn).
func (it Item) Qty(q float64) string { return FormatIn(q, it.Unit, it.ShownIn) }

// DeltaText renders the change in its item's shown unit: "−1 qt".
func (m Movement) DeltaText() string { return DeltaIn(m.Delta, m.ItemUnit, m.ItemShown) }

// Qty renders q of the line's item in its shown unit.
func (l KitLine) Qty(q float64) string { return FormatIn(q, l.Unit, l.Shown) }

// QuantityText renders the part's quantity in its item's shown unit.
func (p ServicePart) QuantityText() string { return FormatIn(p.Quantity, p.Unit, p.Shown) }

// Qty renders q of the entry in its item's shown unit (a free-text
// entry's own).
func (e ShoppingEntry) Qty(q float64) string { return FormatIn(q, e.ItemUnit, e.ItemShown) }
