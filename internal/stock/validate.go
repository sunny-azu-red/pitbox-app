package stock

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxMoney is the largest price or cost accepted. It keeps values inside
// the numeric(12,2) columns.
const MaxMoney = 100_000_000

// Text and number limits keep fields readable and values sane.
const (
	maxShortText = 200  // names, brands, shops, notes on a stock change…
	maxLongText  = 4000 // notes on items, vehicles, kits and services
	// MaxOdometer is the largest odometer reading accepted.
	MaxOdometer         = 10_000_000
	maxIntervalDistance = 1_000_000
	maxIntervalMon      = 240
)

// limitText records an error on the form's summary when value is longer
// than max characters (most text fields have no error slot of their own).
func limitText(errs Errors, max int, label, value string) {
	if utf8.RuneCountInString(value) > max {
		errs.Add("form", fmt.Sprintf("%s is too long (max %s characters).", label, FormatInt(max)))
	}
}

// validMoney reports whether an optional amount of money is in range. NaN
// fails both comparisons, so it is rejected too.
func validMoney(p *float64) bool { return p == nil || (*p >= 0 && *p <= MaxMoney) }

// Errors maps form field names to a validation message.
type Errors map[string]string

// The value is the error, never a pointer to it: errors.As looks for Errors.
var _ error = Errors(nil)

// Add records msg for field unless the field already has an error.
func (e Errors) Add(field, msg string) {
	if _, ok := e[field]; !ok {
		e[field] = Sentence(msg)
	}
}

// Sentence starts msg with a capital, for an error string (lowercase, as
// Go's are) shown on its own: "pieces must be a whole number" reads
// "Pieces must be a whole number". A message that starts with a quote, a
// digit or a unit ("ml …") isn't changed; write those so they don't start
// with a unit.
func Sentence(msg string) string {
	if msg == "" || msg[0] < 'a' || msg[0] > 'z' {
		return msg
	}
	return strings.ToUpper(msg[:1]) + msg[1:]
}

// Any reports whether there are errors.
func (e Errors) Any() bool { return len(e) > 0 }

// Error implements error so Errors can be returned directly.
func (e Errors) Error() string {
	parts := make([]string, 0, len(e))
	for k, v := range e {
		parts = append(parts, k+": "+v)
	}
	return "validation failed: " + strings.Join(parts, "; ")
}

// ItemInput is the data needed to create or update an item.
type ItemInput struct {
	// Version is the item's version as the edit form was opened (see
	// Item.Version); unused on create.
	Version     int
	Name        string
	Brand       string
	Category    string
	Unit        Unit
	ShownIn     string // see Item.ShownIn
	Quantity    float64
	MinQuantity *float64
	ExpiresOn   *time.Time
	Location    string
	Notes       string
	SKUs        []SKU
	VehicleIDs  []int64
	// QuantityWas is the quantity the edit form was opened with. When
	// Quantity still equals it, an update leaves the stock alone.
	QuantityWas *float64
	// TotalPrice, Supplier, BoughtOn and BoughtNote describe how a new item's starting
	// stock was bought. They are only used on create; see StartMovement.
	TotalPrice *float64
	Supplier   string
	BoughtOn   *time.Time
	BoughtNote string
	// FormKey is the form's one-time key: a repeat of a save that went
	// through does nothing (see store.AlreadySavedError). "" for none.
	FormKey string
}

// Bought reports whether a price or shop was given for the starting stock.
func (in ItemInput) Bought() bool { return in.TotalPrice != nil || in.Supplier != "" }

// StartMovement is the movement recording a new item's starting stock: a
// purchase when a price or shop was given, otherwise starting stock that
// was already on the shelf.
func (in ItemInput) StartMovement(itemID int64) MovementInput {
	if !in.Bought() {
		return MovementInput{ItemID: itemID, Kind: MoveStarting, Delta: in.Quantity, Note: in.BoughtNote, OccurredOn: in.BoughtOn}
	}
	return MovementInput{
		ItemID: itemID, Kind: MoveBought, Delta: in.Quantity,
		TotalPrice: in.TotalPrice, Supplier: in.Supplier, Note: in.BoughtNote, OccurredOn: in.BoughtOn,
	}
}

// Normalize trims text fields and drops empty SKU rows / duplicate tags.
func (in *ItemInput) Normalize() {
	in.Name = strings.TrimSpace(in.Name)
	if in.Unit == UnitPiece {
		in.ShownIn = "" // pieces have one unit: Auto
	}
	in.Brand = strings.TrimSpace(in.Brand)
	in.Category = strings.TrimSpace(in.Category)
	in.Location = strings.TrimSpace(in.Location)
	in.Notes = strings.TrimSpace(in.Notes)
	in.Supplier = strings.TrimSpace(in.Supplier)
	in.BoughtNote = strings.TrimSpace(in.BoughtNote)
	skus := in.SKUs[:0]
	for _, s := range in.SKUs {
		s.Code = strings.TrimSpace(s.Code)
		s.Brand = strings.TrimSpace(s.Brand)
		if s.Code == "" && s.Brand == "" && s.PackSize == nil {
			continue
		}
		if s.Kind == "" {
			s.Kind = SKUOEM
		}
		if s.Kind == SKUBarcode {
			// Barcodes are often printed in groups: "7 611197 108900".
			s.Code = strings.Join(strings.Fields(s.Code), "")
		}
		skus = append(skus, s)
	}
	in.SKUs = skus
	in.VehicleIDs = uniqueIDs(in.VehicleIDs)
}

// Validate checks the input. Call Normalize first.
func (in ItemInput) Validate() Errors {
	errs := Errors{}
	if in.Name == "" {
		errs.Add("name", "Name is required")
	} else if utf8.RuneCountInString(in.Name) > 200 {
		errs.Add("name", "Name is too long (max 200 characters)")
	}
	if !in.Unit.Valid() {
		errs.Add("unit", "Choose how this item is counted")
	} else if !ValidShown(in.Unit, in.ShownIn) {
		errs.Add("shown_in", "Choose Auto or a unit of what the item is counted in")
	}
	if in.Quantity < 0 {
		errs.Add("quantity", "In stock can't be negative")
	} else if in.Bought() && in.Quantity == 0 {
		errs.Add("quantity", "Enter how much you bought")
	} else if in.BoughtNote != "" && in.Quantity == 0 {
		errs.Add("quantity", "Enter the starting stock for this note")
	}
	if !validMoney(in.TotalPrice) {
		errs.Add("total_price", "Enter a price between 0 and "+FormatInt(MaxMoney))
	}
	if in.MinQuantity != nil && *in.MinQuantity < 0 {
		errs.Add("min_quantity", "Keep at least can't be negative")
	}
	seen := map[string]bool{}
	for i, s := range in.SKUs {
		field := fmt.Sprintf("sku_%d", i)
		switch {
		case s.Code == "":
			errs.Add(field, "Code is required")
		case seen[strings.ToLower(s.Code)]:
			errs.Add(field, "This code is listed twice")
		}
		seen[strings.ToLower(s.Code)] = true
		if !validSKUKind(s.Kind) {
			errs.Add(field, "Unknown type")
		} else if s.Kind == SKUBarcode && s.Code != "" && !ValidGTIN(s.Code) {
			errs.Add(field, "Not a valid barcode (8, 12, 13 or 14 digits with a correct check digit). For a part number, pick OEM or Manufacturer.")
		}
		if s.PackSize != nil && *s.PackSize <= 0 {
			errs.Add(field, "Pack size must be more than 0")
		}
		if s.PackUnit != "" && (s.PackSize == nil || !ValidShown(in.Unit, s.PackUnit)) {
			errs.Add(field, "Pack size: choose a unit of what the item is counted in")
		}
	}
	limitText(errs, maxShortText, "Brand", in.Brand)
	limitText(errs, maxShortText, "Category", in.Category)
	limitText(errs, maxShortText, "Location", in.Location)
	limitText(errs, maxShortText, "Shop", in.Supplier)
	limitText(errs, maxShortText, "Note", in.BoughtNote)
	limitText(errs, maxLongText, "Notes", in.Notes)
	for i, sku := range in.SKUs {
		if utf8.RuneCountInString(sku.Code) > maxShortText || utf8.RuneCountInString(sku.Brand) > maxShortText {
			errs.Add(fmt.Sprintf("sku_%d", i), "Code and brand can have at most 200 characters")
		}
	}
	return errs
}

func validSKUKind(k SKUKind) bool {
	for _, v := range SKUKinds {
		if v == k {
			return true
		}
	}
	return false
}

// ValidGTIN reports whether code is a GTIN-8, -12 (UPC-A), -13 (EAN-13) or
// -14 with a correct GS1 check digit.
func ValidGTIN(code string) bool {
	switch len(code) {
	case 8, 12, 13, 14:
	default:
		return false
	}
	sum := 0
	for i := len(code) - 1; i >= 0; i-- {
		c := code[i]
		if c < '0' || c > '9' {
			return false
		}
		d := int(c - '0')
		// Weights alternate 1, 3, 1, ... from the right, check digit included.
		if (len(code)-1-i)%2 == 1 {
			d *= 3
		}
		sum += d
	}
	return sum%10 == 0
}

// GTIN14 is a barcode as a GTIN-14: zeros in front up to 14 digits. The
// same product reads as UPC-A 036000291452 or EAN-13 0036000291452, which
// are one GTIN-14, 00036000291452. (The store compares lpad(code, 14, '0').)
func GTIN14(code string) string {
	if len(code) >= 14 {
		return code
	}
	return strings.Repeat("0", 14-len(code)) + code
}

var colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// IsColor reports whether s is a #rrggbb colour, the only form a vehicle's
// colour is stored in.
func IsColor(s string) bool { return colorRe.MatchString(s) }

// VehicleInput is the data needed to create or update a vehicle.
type VehicleInput struct {
	Version int // as the edit form was opened; unused on create
	Name    string
	Kind    VehicleKind
	Make    string
	Model   string
	Year    *int
	Plate   string
	VIN     string
	// DistanceUnit is what its readings are in (Vehicle.DistanceUnit);
	// required, the form starts at km.
	DistanceUnit DistanceUnit
	Color        string
	// Odometer is the current reading: only Add vehicle has it
	// (ValidateNew). An update leaves the vehicle's, which changes on its
	// page (store.SetOdometer) and by logging a service.
	Odometer *int
	// Bought is the form's Bought: New or Used or demo. Bought new, the
	// vehicle was at 0 and first registered when bought: OdometerAtPurchase
	// is 0 and FirstRegisteredOn nil (the handler sets them). Bought used,
	// both are required (Vehicle.FirstRegisteredOn).
	Bought             Bought
	FirstRegisteredOn  *time.Time
	PurchasedOn        *time.Time
	OdometerAtPurchase *int
	// HasWarranty is the form's Has a warranty box: ticked, the warranty
	// needs an end date (and may have an end reading). Unticked, the
	// handler leaves both nil, which clears a warranty.
	HasWarranty    bool
	WarrantyEndsOn *time.Time
	WarrantyEndsAt *int
	Notes          string
	FormKey        string // see ItemInput.FormKey
}

// Normalize trims text fields and applies defaults.
func (in *VehicleInput) Normalize() {
	in.Name = strings.TrimSpace(in.Name)
	in.Make = strings.TrimSpace(in.Make)
	in.Model = strings.TrimSpace(in.Model)
	in.Plate = strings.TrimSpace(in.Plate)
	// A VIN is read off a plate or a paper in groups: the spaces go.
	in.VIN = strings.ToUpper(strings.Join(strings.Fields(in.VIN), ""))
	in.Notes = strings.TrimSpace(in.Notes)
	in.Color = strings.ToLower(strings.TrimSpace(in.Color))
	if in.Color == "" {
		in.Color = "#f97316"
	}
}

// vinPattern is a VIN (ISO 3779, every car and motorcycle since 1981):
// 17 letters and digits, without I, O or Q, which read as 1 and 0. The
// vehicles table's CHECK is the same (vehicles_vin_check).
var vinPattern = regexp.MustCompile(`^[A-HJ-NPR-Z0-9]{17}$`)

// Validate checks the fields of both vehicle forms (the odometer is
// ValidateNew's). Call Normalize first. The name is required, and what the
// schedules count from (the purchase); make, model, year, VIN and plate
// are only shown, so they are optional. A VIN entered must be one
// (vinPattern); that no other vehicle has it is the store's to check.
func (in VehicleInput) Validate() Errors {
	errs := Errors{}
	if in.Name == "" {
		errs.Add("name", "Name is required")
	} else if utf8.RuneCountInString(in.Name) > 80 {
		errs.Add("name", "Name is too long (max 80 characters)")
	}
	switch in.Kind {
	case KindMotorcycle, KindCar, KindOther:
	case "":
		errs.Add("kind", "Choose Motorcycle, Car or Other")
	default:
		errs.Add("kind", "Unknown vehicle type")
	}
	if !in.DistanceUnit.Valid() {
		errs.Add("distance_unit", "Choose km or mi")
	}
	if in.Year != nil && (*in.Year < 1900 || *in.Year > 2100) {
		errs.Add("year", "Year must be between 1900 and 2100")
	}
	if !IsColor(in.Color) {
		errs.Add("color", "Colour must look like #ff6600")
	}
	if in.PurchasedOn == nil {
		errs.Add("purchased_on", "Purchased on is required")
	}
	if in.OdometerAtPurchase == nil {
		errs.Add("odometer_at_purchase", "Odometer at purchase is required")
	}
	if in.PurchasedOn != nil {
		if y := in.PurchasedOn.Year(); y < 1900 || y > 2100 {
			errs.Add("purchased_on", "Purchased on must be between 1900 and 2100")
		}
	}
	switch in.Bought {
	case BoughtNew:
		// The handler writes these for a vehicle bought new: what it was at
		// and when it was registered is its purchase.
		if in.OdometerAtPurchase != nil && *in.OdometerAtPurchase != 0 {
			errs.Add("odometer_at_purchase", "A vehicle bought new was at 0 when bought")
		}
		if in.FirstRegisteredOn != nil {
			errs.Add("first_registered_on", "A vehicle bought new was first registered when bought")
		}
	case BoughtUsed:
		if in.FirstRegisteredOn == nil {
			errs.Add("first_registered_on", "First registered on is required")
		}
	default:
		errs.Add("bought", "Choose New or Used or demo")
	}
	if in.FirstRegisteredOn != nil {
		if y := in.FirstRegisteredOn.Year(); y < 1900 || y > 2100 {
			errs.Add("first_registered_on", "First registered on must be between 1900 and 2100")
		} else if in.PurchasedOn != nil && in.FirstRegisteredOn.After(*in.PurchasedOn) {
			// A vehicle is registered by the time it is sold to its owner
			// (the column's CHECK too).
			errs.Add("first_registered_on", "First registered on can't be after Purchased on")
		}
	}
	if in.OdometerAtPurchase != nil {
		if *in.OdometerAtPurchase < 0 {
			errs.Add("odometer_at_purchase", "Odometer at purchase can't be negative")
		} else if *in.OdometerAtPurchase > MaxOdometer {
			errs.Add("odometer_at_purchase", "That is more than "+FormatDistance(MaxOdometer, in.DistanceUnit))
		}
	}
	if in.HasWarranty && in.WarrantyEndsOn == nil {
		errs.Add("warranty_ends_on", "Warranty ends on is required")
	}
	// Neither end is checked against the purchase: a vehicle bought used
	// may be bought after its warranty ended, or past its reading. The
	// warranty is the vehicle's, from its first owner.
	if in.WarrantyEndsOn != nil {
		if y := in.WarrantyEndsOn.Year(); y < 1900 || y > 2100 {
			errs.Add("warranty_ends_on", "Warranty ends on must be between 1900 and 2100")
		}
	}
	if in.WarrantyEndsAt != nil {
		switch {
		case *in.WarrantyEndsAt <= 0:
			errs.Add("warranty_ends_at", "Warranty ends at must be more than 0")
		case *in.WarrantyEndsAt > MaxOdometer:
			errs.Add("warranty_ends_at", "That is more than "+FormatDistance(MaxOdometer, in.DistanceUnit))
		}
	}
	limitText(errs, maxShortText, "Make", in.Make)
	limitText(errs, maxShortText, "Model", in.Model)
	limitText(errs, maxShortText, "Plate", in.Plate)
	if in.VIN != "" && !vinPattern.MatchString(in.VIN) {
		errs.Add("vin", "A VIN is 17 letters and digits, without I, O or Q")
	}
	limitText(errs, maxLongText, "Notes", in.Notes)
	return errs
}

// ValidateNew checks a new vehicle: Validate, and its current odometer,
// which can't be below the purchase reading.
func (in VehicleInput) ValidateNew() Errors {
	errs := in.Validate()
	switch {
	case in.Odometer == nil:
		errs.Add("odometer", "Odometer is required")
	case *in.Odometer < 0:
		errs.Add("odometer", "Odometer can't be negative")
	case *in.Odometer > MaxOdometer:
		errs.Add("odometer", "That is more than "+FormatDistance(MaxOdometer, in.DistanceUnit))
	case in.OdometerAtPurchase != nil && *in.Odometer < *in.OdometerAtPurchase:
		errs.Add("odometer", "Odometer can't be lower than Odometer at purchase")
	}
	return errs
}

// MovementInput records a stock change.
type MovementInput struct {
	ItemID          int64
	Kind            MovementKind
	Delta           float64
	TotalPrice      *float64
	Supplier        string
	Note            string
	OccurredOn      *time.Time
	ServiceRecordID *int64
	// ExpiresOn is the best-before date of a purchased batch. When set, it
	// replaces the item's expiry date.
	ExpiresOn *time.Time
	FormKey   string // see ItemInput.FormKey
}

// CheckNote checks a stock change's note on its own, as MovementInput.Validate
// does: for an adjustment, whose amount is worked out as it is saved.
func CheckNote(note string) Errors {
	errs := Errors{}
	limitText(errs, maxShortText, "Note", note)
	return errs
}

// Validate checks the input.
func (in MovementInput) Validate() Errors {
	errs := Errors{}
	if in.Delta == 0 {
		errs.Add("amount", ZeroAmount(in.Kind))
	}
	switch in.Kind {
	case MoveBought, MoveStarting:
		if in.Delta < 0 {
			errs.Add("amount", "A purchase must add stock")
		}
	case MoveUsed, MoveService:
		if in.Delta > 0 {
			errs.Add("amount", "Using stock must remove stock")
		}
	case MoveAdjusted:
	default:
		errs.Add("kind", "Unknown type of stock change")
	}
	// A service's parts always belong to it, and nothing else does (a
	// CHECK constraint in the database too).
	if (in.Kind == MoveService) != (in.ServiceRecordID != nil) {
		errs.Add("kind", "Parts used by a service are recorded with the service")
	}
	if !validMoney(in.TotalPrice) {
		errs.Add("total_price", "Enter a price between 0 and "+FormatInt(MaxMoney))
	} else if (in.TotalPrice != nil || in.Supplier != "") && in.Kind != MoveBought {
		// Spending reads only purchases, so a price anywhere else would be
		// stored but never counted.
		errs.Add("total_price", "Only a purchase has a price or shop")
	}
	if in.ExpiresOn != nil && in.Kind != MoveBought {
		errs.Add("expires_on", "Only a purchase can set the best-before date")
	}
	limitText(errs, maxShortText, "Shop", in.Supplier)
	limitText(errs, maxShortText, "Note", in.Note)
	return errs
}

// ZeroAmount refuses a stock change of nothing, calling its amount what the
// form of its kind does.
func ZeroAmount(k MovementKind) string {
	name := "Amount"
	switch k {
	case MoveBought:
		name = "Amount bought"
	case MoveUsed:
		name = "Amount used"
	}
	return name + " must be more than 0"
}

// Editable reports whether a stock change can be edited or deleted on
// its own. Parts used by a service are changed through the service, which
// they always belong to (the database enforces it).
func (m Movement) Editable() bool { return m.Kind != MoveService }

// TakesPrice reports whether a stock change can carry a price and shop.
func (m Movement) TakesPrice() bool { return m.Kind == MoveBought || m.Kind == MoveStarting }

// MovementEdit is the corrected data for a recorded stock change. Amount
// is the size of the change; its sign follows the kind, except for an
// adjustment (the item page's Adjust, an edited quantity or quick -/+),
// which can go either way: Removed says it took stock away. A nil OccurredOn keeps the date.
type MovementEdit struct {
	Amount     float64
	Removed    bool
	TotalPrice *float64
	Supplier   string
	Note       string
	OccurredOn *time.Time
	Version    int    // the movement's version as the form was opened
	FormKey    string // see ItemInput.FormKey
}

// The notes the quick + and − buttons write.
const (
	NoteQuickAdd = "Quick +"
	NoteQuickUse = "Quick −"
)

// ApplyEdit returns m corrected by e. A kind without a price and shop
// (a use, a count) is saved without them. Starting stock that gets a price
// or shop becomes a purchase, as when an item is created. The note of a
// quick + or − follows an adjustment turned the other way.
func ApplyEdit(m Movement, e MovementEdit) (MovementInput, Errors) {
	errs := Errors{}
	if !m.Editable() {
		errs.Add("form", "Parts used by a service are changed by editing the service.")
		return MovementInput{}, errs
	}
	in := MovementInput{
		ItemID: m.ItemID, Kind: m.Kind, Delta: m.Delta, TotalPrice: m.TotalPrice, Supplier: m.Supplier,
		Note: strings.TrimSpace(e.Note), OccurredOn: &m.OccurredOn,
	}
	if e.OccurredOn != nil {
		in.OccurredOn = e.OccurredOn
	}
	if e.Amount <= 0 {
		errs.Add("amount", ZeroAmount(m.Kind))
	}
	in.Delta = e.Amount
	if m.Kind == MoveUsed || (m.Kind == MoveAdjusted && e.Removed) {
		in.Delta = -e.Amount
	}
	if in.Note == NoteQuickAdd || in.Note == NoteQuickUse {
		if in.Note = NoteQuickAdd; in.Delta < 0 {
			in.Note = NoteQuickUse
		}
	}
	if m.TakesPrice() {
		in.TotalPrice, in.Supplier = e.TotalPrice, strings.TrimSpace(e.Supplier)
		if in.Kind == MoveStarting && (in.TotalPrice != nil || in.Supplier != "") {
			in.Kind = MoveBought
		}
	} else {
		in.TotalPrice, in.Supplier = nil, "" // not shown on the form
	}
	for k, v := range in.Validate() {
		errs.Add(k, v)
	}
	return in, errs
}

// earliestEventDate is the oldest date accepted for a purchase, stock
// change or service. Anything earlier is almost certainly a typo.
var earliestEventDate = time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC)

// CheckEventDate returns a message when d is not a plausible date for
// something that already happened: before 1990 or after tomorrow (one day
// of slack for time zones). A nil date is fine; it means today.
func CheckEventDate(d *time.Time, today time.Time) string {
	if d == nil {
		return ""
	}
	if d.Before(earliestEventDate) {
		return "That is too far in the past"
	}
	if d.After(DateOnly(today).AddDate(0, 0, 1)) {
		return "That is in the future"
	}
	return ""
}

// CheckBestBefore returns a message when d is no plausible best-before date:
// it can be years ahead, and long past (an old tin), but a year typed as 28
// is 0028 in Chrome's date box. A nil date is fine.
func CheckBestBefore(d *time.Time) string {
	switch {
	case d == nil:
		return ""
	case d.Before(earliestEventDate):
		return "That is too far in the past"
	case d.Year() > 2100: // as a vehicle's dates
		return "That is too far in the future"
	}
	return ""
}

// KitInput is the data needed to create or update a service kit.
type KitInput struct {
	Version   int // as the edit form was opened; unused on create
	VehicleID int64
	// Unit is the vehicle's distance unit, for the messages (not posted:
	// the handler sets it from the vehicle).
	Unit             DistanceUnit
	Name             string
	IntervalDistance *int
	IntervalMonths   *int
	Halfway          bool // see Kit.Halfway
	Inspections      int  // see Kit.Inspections
	BreakInAt        *int // see Kit.BreakInAt
	BreakInMonths    *int // see Kit.BreakInMonths
	WarrantyRequired bool // see Kit.WarrantyRequired
	Notes            string
	Lines            []KitLineInput
	HalfwayLines     []KitLineInput
	FormKey          string // see ItemInput.FormKey
}

// KitLineInput is one item of a kit.
type KitLineInput struct {
	ItemID   int64
	Quantity float64
	// Unit is the item's unit the quantity was read in, so a save can
	// refuse a line whose item changed unit meanwhile ("" skips the check).
	Unit Unit
}

// Normalize trims fields and merges duplicate lines. Without an
// halfway service there are no halfway parts.
func (in *KitInput) Normalize() {
	in.Name = strings.TrimSpace(in.Name)
	in.Notes = strings.TrimSpace(in.Notes)
	in.Lines = mergeLines(in.Lines)
	in.HalfwayLines = mergeLines(in.HalfwayLines)
	if !in.Halfway {
		in.HalfwayLines = nil
	}
}

// MaxInspections is the most inspections a kit has between full services
// (Kit.Inspections): an interval splits into at most 20 equal steps, 19
// inspections and the Full, so a yearly check up to the longest interval
// (maxIntervalMon, 20 years). A validation limit matching the column's
// CHECK, and the range the kit schedule scans checked: the model's shape,
// not a setting. The Full takes over within half a step
// (Kit.inspectionClose), so the last one, a whole step before it, is never
// left out.
const MaxInspections = 19

// The shortest step between inspections (InspectionStep, InspectionMonths):
// the model's shape, the range the kit schedule scans checked, not a
// setting. No manual asks for checks closer than these, and a shorter step
// would come within due soon's own reach (Settings.DueSoonMinKm, DueSoonDays).
const (
	MinInspectionKm     = 1000
	MinInspectionMi     = 600 // as the settings pair 1 000 km with 600 mi
	MinInspectionMonths = 6
)

// minInspectionDistance is the shortest step in unit.
func minInspectionDistance(unit DistanceUnit) int {
	if unit == UnitMi {
		return MinInspectionMi
	}
	return MinInspectionKm
}

// InspectionChoice is one way to divide a kit's interval into inspections:
// Count of them, each Distance and Months apart (nil without that measure).
type InspectionChoice struct {
	Count            int
	Distance, Months *int
}

// InspectionChoices are the inspections a kit with this interval can have,
// fewest first: every count up to MaxInspections whose steps are whole and
// no shorter than the minimums, as KitInput.Validate accepts them. None
// without a distance or a time.
func InspectionChoices(distance, months *int, unit DistanceUnit) []InspectionChoice {
	if distance != nil && *distance <= 0 || months != nil && *months <= 0 || distance == nil && months == nil {
		return nil
	}
	var out []InspectionChoice
	for n := 1; n <= MaxInspections; n++ {
		c := InspectionChoice{Count: n}
		if distance != nil {
			if *distance%(n+1) != 0 || *distance/(n+1) < minInspectionDistance(unit) {
				continue
			}
			c.Distance = ptrTo(*distance / (n + 1))
		}
		if months != nil {
			if *months%(n+1) != 0 || *months/(n+1) < MinInspectionMonths {
				continue
			}
			c.Months = ptrTo(*months / (n + 1))
		}
		out = append(out, c)
	}
	return out
}

// Validate checks the input. Call Normalize first.
func (in KitInput) Validate() Errors {
	errs := Errors{}
	if in.VehicleID == 0 {
		errs.Add("vehicle_id", "Choose a vehicle")
	}
	if in.Name == "" {
		errs.Add("name", "Name is required")
	}
	if in.IntervalDistance != nil && *in.IntervalDistance <= 0 {
		errs.Add("interval_distance", "Distance must be more than 0")
	}
	if in.IntervalMonths != nil && *in.IntervalMonths <= 0 {
		errs.Add("interval_months", "Time must be more than 0")
	}
	if in.Halfway {
		switch {
		case in.IntervalDistance == nil && in.IntervalMonths == nil:
			errs.Add("interval_distance", "Enter a distance or time: Halfway divides it in two")
		case in.IntervalDistance == nil && *in.IntervalMonths%2 != 0:
			// With a time only it comes halfway through the time
			// (Kit.HalfwayMonths), in whole months.
			errs.Add("interval_months", "Enter an even number of months: Halfway divides the time in two")
		case in.IntervalDistance == nil:
			// A time only, even: nothing to check on a distance.
		case *in.IntervalDistance%2 != 0:
			// An even distance halves exactly, so a full service and the
			// halfway one always add up to it.
			errs.Add("interval_distance", "Enter an even distance: Halfway divides it in two")
		}
	}
	if in.Inspections != 0 {
		n := in.Inspections + 1
		switch {
		case in.Inspections < 0 || in.Inspections > MaxInspections:
			errs.Add("inspections", "Choose a step from the list: an interval splits into at most "+strconv.Itoa(MaxInspections+1))
		case in.Halfway:
			// Each has its own grid; a kit keeps to one (two kits for both).
			errs.Add("inspections", "Choose Halfway or inspections, not both")
		case in.IntervalDistance == nil && in.IntervalMonths == nil:
			errs.Add("interval_distance", "Enter a distance or time: the inspections divide it")
		case in.IntervalDistance != nil && *in.IntervalDistance > 0 && *in.IntervalDistance%n != 0:
			// Whole steps, so the last inspection and the full service always
			// add up to the distance.
			errs.Add("interval_distance", "Enter a distance that divides into "+strconv.Itoa(n)+" equal steps: an inspection comes at each")
		case in.IntervalMonths != nil && *in.IntervalMonths > 0 && *in.IntervalMonths%n != 0:
			errs.Add("interval_months", "Enter a number of months that divides into "+strconv.Itoa(n)+" equal steps: an inspection comes at each")
		case in.IntervalDistance != nil && *in.IntervalDistance > 0 && *in.IntervalDistance/n < minInspectionDistance(in.Unit):
			errs.Add("inspections", "Inspections come at least "+FormatDistance(minInspectionDistance(in.Unit), in.Unit)+" apart: choose fewer")
		case in.IntervalMonths != nil && *in.IntervalMonths > 0 && *in.IntervalMonths/n < MinInspectionMonths:
			errs.Add("inspections", "Inspections come at least "+strconv.Itoa(MinInspectionMonths)+" months apart: choose fewer")
		}
	}
	if in.BreakInAt != nil {
		switch {
		case *in.BreakInAt <= 0:
			errs.Add("break_in_at", "Break-in at must be more than 0")
		case in.IntervalDistance == nil:
			// The break-in comes before the full schedule's first distance.
			errs.Add("interval_distance", "Enter the distance: the break-in comes before it")
		case *in.IntervalDistance <= 0:
			// The distance has its own error; nothing comes before it.
		case in.Halfway && *in.BreakInAt >= *in.IntervalDistance/2:
			// The halfway service counts from new too (stock.Start),
			// so a break-in past it would leave it overdue.
			errs.Add("break_in_at", "The break-in comes before the first "+FormatDistance(*in.IntervalDistance/2, in.Unit)+
				": with Halfway, the halfway service is due there")
		case in.Inspections > 0 && in.Inspections <= MaxInspections && *in.BreakInAt >= *in.IntervalDistance/(in.Inspections+1):
			// The inspections count from new too (stock.Start), so a break-in
			// past the first would leave it overdue.
			errs.Add("break_in_at", "The break-in comes before the first "+FormatDistance(*in.IntervalDistance/(in.Inspections+1), in.Unit)+
				": the first inspection is due there")
		case *in.BreakInAt >= *in.IntervalDistance:
			errs.Add("break_in_at", "The break-in comes before the first "+FormatDistance(*in.IntervalDistance, in.Unit))
		}
	}
	if in.BreakInMonths != nil {
		switch {
		case *in.BreakInMonths <= 0:
			errs.Add("break_in_months", "Break-in by must be more than 0")
		case in.BreakInAt == nil:
			// The break-in is a new vehicle's first service by its reading;
			// the months only give it a time.
			errs.Add("break_in_at", "Enter Break-in at: Break-in by is its time")
		case in.IntervalMonths != nil && *in.IntervalMonths > 0 && *in.BreakInMonths >= *in.IntervalMonths:
			errs.Add("break_in_months", "The break-in comes before the first "+strconv.Itoa(*in.IntervalMonths)+" months")
		case *in.BreakInMonths > maxIntervalMon:
			errs.Add("break_in_months", "That is more than 20 years")
		}
	}
	if in.WarrantyRequired && in.IntervalDistance == nil && in.IntervalMonths == nil {
		errs.Add("interval_distance", "Enter a distance or time: the warranty asks for the job at its interval")
	}
	for i, l := range in.Lines {
		switch {
		case l.Quantity <= 0:
			errs.Add(fmt.Sprintf("line_%d", i), "Quantity must be more than 0")
		case l.Quantity > MaxQuantity:
			// Rows of the same item are added up by Normalize, so the form's
			// rows can each be fine.
			errs.Add("lines", "Together that is more than "+FormatInt(MaxQuantity)+" of one item")
		}
	}
	for i, l := range in.HalfwayLines {
		switch {
		case l.Quantity <= 0:
			errs.Add(fmt.Sprintf("halfway_line_%d", i), "Quantity must be more than 0")
		case l.Quantity > MaxQuantity:
			errs.Add("halfway_lines", "Together that is more than "+FormatInt(MaxQuantity)+" of one item")
		}
	}
	if utf8.RuneCountInString(in.Name) > maxShortText {
		errs.Add("name", "Name is too long (max 200 characters)")
	}
	if in.IntervalDistance != nil && *in.IntervalDistance > maxIntervalDistance {
		errs.Add("interval_distance", "That is more than "+FormatDistance(maxIntervalDistance, in.Unit))
	}
	if in.IntervalMonths != nil && *in.IntervalMonths > maxIntervalMon {
		errs.Add("interval_months", "That is more than 20 years")
	}
	limitText(errs, maxLongText, "Notes", in.Notes)
	return errs
}

// ServiceInput is the data needed to log a performed service.
type ServiceInput struct {
	Version     int // as the edit form was opened; unused on create
	VehicleID   int64
	Unit        DistanceUnit // the vehicle's, for the messages (see KitInput.Unit)
	KitID       *int64
	KitTier     KitTier // with a kit: which of its services; TierFull without one
	PerformedOn time.Time
	Odometer    *int
	Workshop    string // who did it (from a purchase's Shop list too); empty for your own work
	Title       string
	LaborCost   *float64
	Notes       string
	Parts       []KitLineInput
	FormKey     string // see ItemInput.FormKey
}

// Normalize trims fields and merges duplicate parts.
func (in *ServiceInput) Normalize() {
	in.Workshop = strings.TrimSpace(in.Workshop)
	in.Title = strings.TrimSpace(in.Title)
	in.Notes = strings.TrimSpace(in.Notes)
	if in.KitID == nil || in.KitTier == "" {
		in.KitTier = TierFull
	}
	// No labour is stored as none, never 0 (the column's CHECK).
	if in.LaborCost != nil && *in.LaborCost == 0 {
		in.LaborCost = nil
	}
	in.Parts = mergeLines(in.Parts)
}

// Validate checks the input. Call Normalize first.
func (in ServiceInput) Validate() Errors {
	errs := Errors{}
	if !in.KitTier.Valid() {
		errs.Add("kit_tier", "Choose Full, Halfway, Inspection or Break-in")
	}
	if in.VehicleID == 0 {
		errs.Add("vehicle_id", "Choose a vehicle")
	}
	if in.Title == "" {
		errs.Add("title", "Work performed is required")
	}
	if in.PerformedOn.IsZero() {
		errs.Add("performed_on", "Done on is required")
	}
	// Every service has a reading: the schedules count from it.
	switch {
	case in.Odometer == nil:
		errs.Add("odometer", "Odometer is required")
	case *in.Odometer < 0:
		errs.Add("odometer", "Odometer can't be negative")
	case *in.Odometer > MaxOdometer:
		errs.Add("odometer", "That is more than "+FormatDistance(MaxOdometer, in.Unit))
	}
	if !validMoney(in.LaborCost) {
		errs.Add("labor_cost", "Enter a cost between 0 and "+FormatInt(MaxMoney))
	}
	for i, l := range in.Parts {
		switch {
		case l.Quantity <= 0:
			errs.Add(fmt.Sprintf("line_%d", i), "Quantity must be more than 0")
		case l.Quantity > MaxQuantity:
			errs.Add("parts", "Together that is more than "+FormatInt(MaxQuantity)+" of one item")
		}
	}
	if utf8.RuneCountInString(in.Workshop) > maxShortText {
		errs.Add("workshop", "Workshop is too long (max 200 characters)")
	}
	if utf8.RuneCountInString(in.Title) > maxShortText {
		errs.Add("title", "Work performed is too long (max 200 characters)")
	}
	limitText(errs, maxLongText, "Notes", in.Notes)
	return errs
}

// ShoppingInput adds an entry to the shopping list.
type ShoppingInput struct {
	ItemID   *int64
	FreeText string
	Quantity *float64
	Unit     Unit // of Quantity; for a linked item, the item's unit
	// Shown is the unit a free-text entry reads in (Item.ShownIn): the US
	// unit it was typed in, else Auto (DefaultShown); "" for a linked
	// item, which reads in the item's.
	Shown   string
	Note    string
	FormKey string // see ItemInput.FormKey
}

// Normalize trims text fields and defaults the unit to pieces.
func (in *ShoppingInput) Normalize() {
	in.FreeText = strings.TrimSpace(in.FreeText)
	in.Note = strings.TrimSpace(in.Note)
	if in.Unit == "" {
		in.Unit = UnitPiece
	}
}

// Validate checks the input. Call Normalize first.
func (in ShoppingInput) Validate() Errors {
	errs := Errors{}
	if in.ItemID == nil && in.FreeText == "" {
		errs.Add("item", "Choose an item or type what to buy")
	}
	if in.Quantity != nil && *in.Quantity <= 0 {
		errs.Add("quantity", "Quantity must be more than 0")
	}
	if in.Unit != "" && !in.Unit.Valid() {
		errs.Add("quantity", "Unknown unit")
	} else if !ValidShown(in.Unit, in.Shown) {
		errs.Add("quantity", "Unknown unit")
	}
	if utf8.RuneCountInString(in.FreeText) > maxShortText {
		errs.Add("item", "That is too long (max 200 characters)")
	}
	limitText(errs, maxShortText, "Note", in.Note)
	return errs
}

func mergeLines(lines []KitLineInput) []KitLineInput {
	var out []KitLineInput
	idx := map[int64]int{}
	for _, l := range lines {
		if l.ItemID == 0 {
			continue
		}
		if i, ok := idx[l.ItemID]; ok {
			out[i].Quantity = RoundQty(out[i].Quantity + l.Quantity)
			continue
		}
		idx[l.ItemID] = len(out)
		out = append(out, l)
	}
	return out
}

func uniqueIDs(ids []int64) []int64 {
	seen := map[int64]bool{}
	out := ids[:0]
	for _, id := range ids {
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}
