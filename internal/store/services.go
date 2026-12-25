package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// ServiceFilter narrows ListServices, ListVisits, CountServices and
// LaborTotal.
type ServiceFilter struct {
	// VehicleID is the vehicle whose services to list. Without one, every
	// vehicle's own, never the service book's (Side is then ignored):
	// their dates mix in with the others' and mean another owner's work.
	VehicleID int64
	Side      Side
	Limit     int
	Offset    int // skip this many, for paging
}

// Side picks a vehicle's services by the side of its purchase they are on.
type Side int

const (
	// BothSides is every service of the vehicle.
	BothSides Side = iota
	// OwnSide is the user's own: on the purchase day or after.
	OwnSide
	// BookSide is the previous owners' (the service book): before the
	// purchase day.
	BookSide
)

// where is the filter's WHERE clause, over service_records sr joined to
// vehicles v.
func (f ServiceFilter) where(args *sqlArgs) string {
	if f.VehicleID == 0 {
		return "sr.performed_on >= v.purchased_on"
	}
	sql := "sr.vehicle_id = " + args.add(f.VehicleID)
	switch f.Side {
	case OwnSide:
		sql += " AND sr.performed_on >= v.purchased_on"
	case BookSide:
		sql += " AND sr.performed_on < v.purchased_on"
	}
	return sql
}

const serviceSelect = `
SELECT sr.id, sr.version, sr.vehicle_id, v.name, v.distance_unit, v.color, v.purchased_on, sr.kit_id, COALESCE(k.name, ''), sr.kit_tier, sr.performed_on,
       sr.odometer, sr.workshop, sr.title, sr.labor_cost::float8, sr.notes,
       (SELECT count(*) FROM stock_movements m WHERE m.service_record_id = sr.id),
       sr.created_at
FROM service_records sr
JOIN vehicles v ON v.id = sr.vehicle_id
LEFT JOIN service_kits k ON k.id = sr.kit_id`

func scanService(row pgx.Row) (stock.ServiceRecord, error) {
	var r stock.ServiceRecord
	err := row.Scan(&r.ID, &r.Version, &r.VehicleID, &r.VehicleName, &r.VehicleDistanceUnit, &r.VehicleColor, &r.VehiclePurchasedOn, &r.KitID, &r.KitName, &r.KitTier, &r.PerformedOn,
		&r.Odometer, &r.Workshop, &r.Title, &r.LaborCost, &r.Notes, &r.PartCount, &r.CreatedAt)
	return r, err
}

// ListServices returns the service log, newest first.
func (s *Store) ListServices(ctx context.Context, f ServiceFilter) ([]stock.ServiceRecord, error) {
	var args sqlArgs
	sql := serviceSelect + " WHERE " + f.where(&args) + " ORDER BY sr.performed_on DESC, sr.id DESC"
	if f.Limit > 0 {
		sql += " LIMIT " + args.add(f.Limit)
	}
	if f.Offset > 0 {
		sql += " OFFSET " + args.add(f.Offset)
	}
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (stock.ServiceRecord, error) { return scanService(r) })
}

// CountServices counts the services ListServices lists for f (its Limit
// and Offset aside).
func (s *Store) CountServices(ctx context.Context, f ServiceFilter) (int, error) {
	var args sqlArgs
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM service_records sr JOIN vehicles v ON v.id = sr.vehicle_id WHERE `+f.where(&args), args...).Scan(&n)
	return n, err
}

// LaborTotal sums the labour cost of the services ListServices lists for
// f (its Limit and Offset aside).
func (s *Store) LaborTotal(ctx context.Context, f ServiceFilter) (float64, error) {
	var args sqlArgs
	var total float64
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(sum(sr.labor_cost), 0)::float8 FROM service_records sr JOIN vehicles v ON v.id = sr.vehicle_id
		WHERE `+f.where(&args), args...).Scan(&total)
	return total, err
}

// ListVisits returns the services of f grouped into visits
// (stock.GroupVisits): newest first by day, then by the visit's highest
// reading, then the visit logged last; each visit's services in the order
// they were logged. f's Limit and Offset count visits, so a page never
// splits one.
func (s *Store) ListVisits(ctx context.Context, f ServiceFilter) ([]stock.Visit, error) {
	var args sqlArgs
	// The last id tells two visits apart where day and reading are the
	// same, so every visit has a rank of its own.
	sql := `WITH s AS (
		SELECT sr.id, sr.performed_on, max(sr.odometer) OVER w AS odometer, max(sr.id) OVER w AS last
		FROM service_records sr JOIN vehicles v ON v.id = sr.vehicle_id
		WHERE ` + f.where(&args) + `
		WINDOW w AS (PARTITION BY sr.vehicle_id, sr.performed_on, sr.workshop)
	), visit AS (
		SELECT id, dense_rank() OVER (ORDER BY performed_on DESC, odometer DESC, last DESC) AS n FROM s
	)` +
		serviceSelect + `
JOIN visit ON visit.id = sr.id
WHERE visit.n > ` + args.add(f.Offset)
	if f.Limit > 0 {
		sql += " AND visit.n <= " + args.add(f.Offset+f.Limit)
	}
	sql += " ORDER BY visit.n, sr.id"
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (stock.ServiceRecord, error) { return scanService(r) })
	if err != nil {
		return nil, err
	}
	return stock.GroupVisits(list), nil
}

// GetService returns one service record with the parts it used.
func (s *Store) GetService(ctx context.Context, id int64) (stock.ServiceRecord, error) {
	r, err := scanService(s.pool.QueryRow(ctx, serviceSelect+" WHERE sr.id = $1", id))
	if err != nil {
		return r, notFound(err)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT m.item_id, i.brand, i.name, i.unit, COALESCE(i.shown_in, ''), -m.delta
		FROM stock_movements m JOIN items i ON i.id = m.item_id
		WHERE m.service_record_id = $1 ORDER BY m.id`, id)
	if err != nil {
		return r, err
	}
	r.Parts, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (stock.ServicePart, error) {
		var p stock.ServicePart
		var brand, name string
		err := row.Scan(&p.ItemID, &brand, &name, &p.Unit, &p.Shown, &p.Quantity)
		p.ItemName = displayName(brand, name)
		return p, err
	})
	return r, err
}

// CreateService logs a performed service. Every part is taken from stock
// (failing with *InsufficientStockError if there is not enough), and the
// vehicle's odometer is moved forward to the service reading. The reading
// it had before is kept, so DeleteService can put it back.
func (s *Store) CreateService(ctx context.Context, in stock.ServiceInput) (int64, error) {
	in.KitTier = serviceTier(in)
	var id int64
	err := s.inFormTx(ctx, in.FormKey, WhatService, &id, func(tx pgx.Tx) error {
		if err := checkActiveVehicle(ctx, tx, in.VehicleID); err != nil {
			return err
		}
		// Its side of the purchase first: the kit's kinds depend on it (a
		// break-in from the service book), so its refusals would mislead.
		if err := checkServiceOdometer(ctx, tx, in, 0); err != nil {
			return err
		}
		if err := checkServiceKit(ctx, tx, in, 0, ""); err != nil {
			return err
		}
		// The vehicle is locked (checkActiveVehicle); then the parts, in id
		// order, before checking whether any is archived.
		if err := lockItems(ctx, tx, partIDs(in.Parts)); err != nil {
			return err
		}
		if err := checkPartUnits(ctx, tx, in.Parts); err != nil {
			return err
		}
		if err := checkArchivedParts(ctx, tx, 0, in.Parts); err != nil {
			return err
		}
		title, err := spell(ctx, tx, serviceTitleSpellings, 0, "", in.Title)
		if err != nil {
			return err
		}
		in.Title = title
		if in.Workshop, err = spell(ctx, tx, serviceWorkshopSpellings, 0, "", in.Workshop); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO service_records (vehicle_id, kit_id, kit_tier, performed_on, odometer, workshop, title, labor_cost, notes)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			RETURNING id`,
			in.VehicleID, in.KitID, in.KitTier, in.PerformedOn, in.Odometer, in.Workshop, in.Title, in.LaborCost, in.Notes).Scan(&id)
		if isForeignKeyViolation(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := takeServiceParts(ctx, tx, id, in); err != nil {
			return err
		}
		return moveOdometer(ctx, tx, id, in.VehicleID, *in.Odometer)
	})
	return id, err
}

// partIDs lists the items of a service's parts.
func partIDs(parts []stock.KitLineInput) []int64 {
	ids := make([]int64, 0, len(parts))
	for _, p := range parts {
		ids = append(ids, p.ItemID)
	}
	return ids
}

// UpdateService changes a logged service. Its vehicle stays; everything
// else may change. The old parts go back in stock and the new ones are
// taken, and the odometer change is redone, all in one transaction, so a
// part that is short leaves the service as it was. Like DeleteService it
// rewrites recorded movements together with their effect, so the ledger
// still adds up. A service changed or deleted since in.Version fails with
// a *StaleError.
func (s *Store) UpdateService(ctx context.Context, id int64, in stock.ServiceInput) error {
	in.KitTier = serviceTier(in)
	return s.inFormTx(ctx, in.FormKey, WhatService, &id, func(tx pgx.Tx) error {
		var kitWas *int64
		var tierWas stock.KitTier
		var version int
		var workshopWas, titleWas string
		err := tx.QueryRow(ctx, `SELECT version, vehicle_id, kit_id, kit_tier, workshop, title FROM service_records WHERE id = $1 FOR UPDATE`, id).
			Scan(&version, &in.VehicleID, &kitWas, &tierWas, &workshopWas, &titleWas)
		if err := lockedVersion(ctx, tx, err, version, in.Version, WhatService, id); err != nil {
			return err
		}
		// The service, its vehicle, then its parts: the order every service
		// change locks in, so none can deadlock with another.
		if _, _, err := lockVehicle(ctx, tx, in.VehicleID); err != nil {
			return err
		}
		// Its side of the purchase first, as CreateService.
		if err := checkServiceOdometer(ctx, tx, in, id); err != nil {
			return err
		}
		// The service keeps its kit even if the kit has moved to another
		// vehicle since; only a newly chosen kit must fit the vehicle.
		if in.KitID == nil || kitWas == nil || *in.KitID != *kitWas {
			if err := checkServiceKit(ctx, tx, in, id, ""); err != nil {
				return err
			}
		} else if err := checkKitTier(ctx, tx, in, id, tierWas); err != nil {
			return err
		}
		// Lock the old and new parts together in id order, like CreateService.
		rows, err := tx.Query(ctx, `
			SELECT id FROM items
			WHERE id = ANY($2) OR id IN (SELECT item_id FROM stock_movements WHERE service_record_id = $1)
			ORDER BY id FOR NO KEY UPDATE`, id, partIDs(in.Parts))
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		if err := checkPartUnits(ctx, tx, in.Parts); err != nil {
			return err
		}
		if err := checkArchivedParts(ctx, tx, id, in.Parts); err != nil {
			return err
		}
		if err := returnServiceParts(ctx, tx, id); err != nil {
			return err
		}
		if err := restoreOdometer(ctx, tx, id); err != nil {
			return err
		}
		// A new version (its parts count as part of the service, and get new
		// movement ids): a form opened before this save is stale now.
		if in.Workshop, err = spell(ctx, tx, serviceWorkshopSpellings, id, workshopWas, in.Workshop); err != nil {
			return err
		}
		if in.Title, err = spell(ctx, tx, serviceTitleSpellings, id, titleWas, in.Title); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE service_records SET version = version + 1, kit_id = $2, kit_tier = $3, performed_on = $4, odometer = $5,
			       workshop = $6, title = $7, labor_cost = $8, notes = $9
			WHERE id = $1`, id, in.KitID, in.KitTier, in.PerformedOn, in.Odometer, in.Workshop, in.Title, in.LaborCost, in.Notes)
		if isForeignKeyViolation(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := takeServiceParts(ctx, tx, id, in); err != nil {
			return err
		}
		// A part the service now takes less of gets the rest back.
		if err := refuseOverMax(ctx, tx, ids); err != nil {
			return err
		}
		return moveOdometer(ctx, tx, id, in.VehicleID, *in.Odometer)
	})
}

// checkServiceKit refuses a kit that belongs to another vehicle or is
// archived. It holds the kit FOR SHARE, so it can't be archived or moved
// before the service commits (inserting the service only takes a KEY
// SHARE lock, which archiving doesn't wait for). The caller holds the
// vehicle; the kit comes after it and before the parts, the order UpdateKit
// locks in too.
func checkServiceKit(ctx context.Context, tx pgx.Tx, in stock.ServiceInput, serviceID int64, tierWas stock.KitTier) error {
	if in.KitID == nil {
		return nil
	}
	var kitVehicle int64
	var name string
	var archived bool
	err := tx.QueryRow(ctx, `SELECT vehicle_id, name, archived_at IS NOT NULL FROM service_kits WHERE id = $1 FOR SHARE`, *in.KitID).
		Scan(&kitVehicle, &name, &archived)
	if err != nil {
		return notFound(err)
	}
	if kitVehicle != in.VehicleID {
		return &ConflictError{Field: "kit_id", Message: "This kit belongs to another vehicle"}
	}
	if archived {
		return &ConflictError{Field: "form", Message: name + " is archived; restore it first."}
	}
	return checkKitTier(ctx, tx, in, serviceID, tierWas)
}

// serviceTier is the tier a service is saved with: Full without a kit, or
// when none is given (stock.ServiceInput.Normalize does the same).
func serviceTier(in stock.ServiceInput) stock.KitTier {
	if in.KitID == nil || in.KitTier == "" {
		return stock.TierFull
	}
	return in.KitTier
}

// checkKitTier checks what a service with a kit needs from it (the kit is
// locked FOR SHARE, as checkServiceKit does). A tier it takes now (tierWas
// is the one it had with this kit, "" for a new service or kit) must fit
// the kit: a halfway service needs the kit to have one, and a
// break-in needs the kit to have one on the vehicle (stock.Kit.HasBreakIn,
// with this service saved: a Break-in at above the purchase reading, or
// the kit's first service from before the purchase and read by it and the
// grace) and is the kit's first service on this vehicle (none
// earlier by date, reading and id, the order ListKits keeps) and its only
// break-in there (serviceID is the service being saved, 0 for a new one; a
// partial unique index keeps it to one too). An inspection needs the kit to
// have them, and nothing else: to the other rules it is a service with no
// kit. A tier it keeps stays, so an old service saves unchanged.
func checkKitTier(ctx context.Context, tx pgx.Tx, in stock.ServiceInput, serviceID int64, tierWas stock.KitTier) error {
	if in.KitID == nil {
		return nil
	}
	// A new service comes after one of the same day and reading, as its id
	// will.
	idKey := serviceID
	if idKey == 0 {
		idKey = math.MaxInt64
	}
	var halfway, otherBreakIn, earlier, laterBreakIn bool
	var inspections int
	var breakInAt, breakInMonths, intervalMonths, odometerWas, firstOdo *int
	var dateWas, firstDate, registeredOn *time.Time
	var firstTier *stock.KitTier
	var purchasedOn time.Time
	var purchasedOdo int
	var unit stock.DistanceUnit
	err := tx.QueryRow(ctx, `
		SELECT halfway, inspections, break_in_at, break_in_months, interval_months, (SELECT odometer FROM service_records WHERE id = $2),
		       (SELECT performed_on FROM service_records WHERE id = $2),
		       v.distance_unit, v.first_registered_on, v.purchased_on, v.odometer_at_purchase,
		       -- The kit's first other service (stock.Kit.FirstServiceID). Here
		       -- an inspection is as a service with no kit, as in ListKits.
		       f.performed_on, f.odometer, f.kit_tier,
		       EXISTS (SELECT 1 FROM service_records
		               WHERE kit_id = $1 AND vehicle_id = $3 AND kit_tier = 'break_in' AND id <> $2),
		       EXISTS (SELECT 1 FROM service_records
		               WHERE kit_id = $1 AND vehicle_id = $3 AND id <> $2 AND kit_tier <> 'inspection'
		                 AND (performed_on, odometer, id) < ($4::date, $5::integer, $6::bigint)),
		       -- The kit's break-in, after this service.
		       EXISTS (SELECT 1 FROM service_records
		               WHERE kit_id = $1 AND vehicle_id = $3 AND kit_tier = 'break_in' AND id <> $2
		                 AND (performed_on, odometer, id) > ($4::date, $5::integer, $6::bigint))
		FROM service_kits k
		JOIN vehicles v ON v.id = $3
		LEFT JOIN LATERAL (
			SELECT performed_on, odometer, kit_tier FROM service_records
			WHERE kit_id = $1 AND vehicle_id = $3 AND id <> $2 AND kit_tier <> 'inspection'
			ORDER BY performed_on, odometer, id LIMIT 1
		) f ON true
		WHERE k.id = $1 FOR SHARE OF k`, *in.KitID, serviceID, in.VehicleID, in.PerformedOn, in.Odometer, idKey).
		Scan(&halfway, &inspections, &breakInAt, &breakInMonths, &intervalMonths, &odometerWas, &dateWas, &unit, &registeredOn, &purchasedOn, &purchasedOdo,
			&firstDate, &firstOdo, &firstTier,
			&otherBreakIn, &earlier, &laterBreakIn)
	if err != nil {
		return notFound(err)
	}
	if in.KitTier == stock.TierInspection {
		// An inspection is as a service with no kit to every other rule:
		// nothing about where it stands among the kit's services.
		if in.KitTier != tierWas && inspections == 0 {
			return &ConflictError{Field: "kit_id", Message: "This kit has no inspections"}
		}
		return nil
	}
	// The kit's first service with this one saved: this, unless another is
	// earlier. This one has no kind yet: whether the kit has a break-in
	// decides which kinds it can be.
	odo := 0 // every service has a reading (stock.ServiceInput.Validate)
	if in.Odometer != nil {
		odo = *in.Odometer
	}
	first := &stock.ServiceRef{PerformedOn: in.PerformedOn, Odometer: odo}
	if earlier {
		first = &stock.ServiceRef{PerformedOn: *firstDate, Odometer: *firstOdo, Tier: *firstTier}
	}
	k := stock.Kit{BreakInAt: breakInAt, BreakInMonths: breakInMonths, IntervalMonths: intervalMonths, VehicleFirstRegisteredOn: registeredOn,
		VehiclePurchasedOn: purchasedOn, VehicleOdometerAtPurchase: purchasedOdo, VehicleDistanceUnit: unit, FirstService: first}
	breakIn := k.HasBreakIn()
	// This service inside the break-in window: read by Break-in at and done
	// by the break-in's day, each with its grace (stock.Kit.InBreakInWindow).
	inWindow := k.InBreakInWindow(stock.ServiceRef{PerformedOn: in.PerformedOn, Odometer: odo})
	// A break-in from the service book past the window: the kit has none on
	// the vehicle, as it would be a Full on a new one, so it says so.
	bookOverdue := breakInAt != nil && !earlier && stock.DateOnly(in.PerformedOn).Before(stock.DateOnly(purchasedOn)) && !inWindow
	// The messages name the limit, never the grace: it is what to aim at
	// (stock.WarrantyMiss). The reading first, as the form reads it first.
	overdue := func() error {
		if odo > *breakInAt+stock.WarrantyGrace(*breakInAt) {
			return &ConflictError{Field: "odometer", Message: fmt.Sprintf("The break-in was due by %s, and this one is %s overdue: log it as Full",
				stock.FormatDistance(*breakInAt, unit), stock.FormatDistance(odo-*breakInAt, unit))}
		}
		day := *k.BreakInDate() // past the window by its day, so it has one
		days := int(stock.DateOnly(in.PerformedOn).Sub(day).Hours() / 24)
		return &ConflictError{Field: "performed_on", Message: fmt.Sprintf("The break-in was due by %s, and this one is %s overdue: log it as Full",
			stock.FormatDate(day), stock.FormatDays(days))}
	}
	changed := in.KitTier != tierWas
	// moved says the service is new, or changes its kind, day or reading:
	// the checks of where it stands among the kit's services (its order, and
	// whether the kit has a break-in with it first) apply then, so one saved
	// before them still saves unchanged. Its day decides those too: one
	// moved before the purchase is from the service book.
	moved := changed || odometerWas == nil || in.Odometer == nil || *odometerWas != *in.Odometer ||
		dateWas == nil || !stock.DateOnly(*dateWas).Equal(stock.DateOnly(in.PerformedOn))
	switch {
	case changed && in.KitTier == stock.TierHalfway && !halfway:
		return &ConflictError{Field: "kit_id", Message: "This kit has no halfway service"}
	case in.KitTier == stock.TierBreakIn && !breakIn && bookOverdue && moved:
		return overdue()
	case moved && in.KitTier == stock.TierBreakIn && !breakIn:
		return &ConflictError{Field: "kit_tier", Message: "This kit has no break-in on this vehicle"}
	case moved && in.KitTier == stock.TierBreakIn && earlier:
		return &ConflictError{Field: "kit_tier", Message: "This kit has an earlier service: only its first is the break-in"}
	case moved && in.KitTier != stock.TierBreakIn && laterBreakIn:
		// The break-in is the kit's first service: nothing with the kit
		// comes before it (a stamp from before it is a service with no kit).
		return &ConflictError{Field: "performed_on", Message: "This kit's first service is its break-in: date this one after it"}
	case changed && in.KitTier == stock.TierBreakIn && otherBreakIn:
		return &ConflictError{Field: "kit_tier", Message: "This kit has a break-in already"}
	case moved && in.KitTier == stock.TierHalfway && breakIn && !earlier:
		// A new vehicle's first service with the kit is its break-in, or a
		// full one in its place (stock.WarrantyKit counts it as the
		// break-in); a halfway one first would leave the break-in
		// unloggable and the warranty lost without a reminder.
		return &ConflictError{Field: "kit_tier", Message: "This kit's first service is its break-in: log it as Break-in or Full"}
	case moved && in.KitTier == stock.TierFull && breakIn && !earlier && !otherBreakIn && inWindow:
		// The kit's first service inside the break-in window is its
		// break-in: a light rider's, done when the year is close, counts as
		// the first full service too (stock.BreakInIsFull). Past the window,
		// by reading or by day, the break-in was missed and a Full takes its
		// place. Checked when it becomes a full service or its day or
		// reading changes (moved), so one saved before this rule still
		// saves unchanged.
		return &ConflictError{Field: "kit_tier", Message: fmt.Sprintf("This close to %s, the kit's first service is its break-in: log it as Break-in",
			stock.FormatDistance(*breakInAt, unit))}
	case in.KitTier == stock.TierBreakIn && breakIn && moved && !inWindow:
		// A break-in this overdue, by reading or by day, is a full service
		// (the warranty counts it missed, stock.WarrantyKit), so it is
		// logged as one: then the schedules count from it. Checked when it
		// becomes a break-in or its day or reading changes, so one saved
		// before this rule still saves unchanged.
		return overdue()
	}
	return nil
}

// checkActiveVehicle locks a vehicle (see lockVehicle) and refuses to log
// services or add kits for it if it is archived, as lists and reminders no
// longer show it. The lock keeps it from being archived meanwhile.
func checkActiveVehicle(ctx context.Context, tx pgx.Tx, id int64) error {
	name, archived, err := lockVehicle(ctx, tx, id)
	if err != nil {
		return err
	}
	if archived {
		return &ConflictError{Field: "form", Message: name + " is archived; restore it first."}
	}
	return nil
}

// lockVehicle locks a vehicle FOR NO KEY UPDATE (inserting a service or kit
// holds a KEY SHARE lock on it, which FOR UPDATE would conflict with).
// Service changes lock the vehicle before any parts, so they can't
// deadlock with each other over the odometer.
func lockVehicle(ctx context.Context, tx pgx.Tx, id int64) (name string, archived bool, err error) {
	err = tx.QueryRow(ctx, `SELECT name, archived_at IS NOT NULL FROM vehicles WHERE id = $1 FOR NO KEY UPDATE`, id).
		Scan(&name, &archived)
	return name, archived, notFound(err)
}

// checkPartUnits refuses a part read in another unit than its item has
// now, like replaceKitLines. The caller holds the items' locks.
func checkPartUnits(ctx context.Context, tx pgx.Tx, parts []stock.KitLineInput) error {
	if len(parts) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT id, brand, name, unit FROM items WHERE id = ANY($1)`, partIDs(parts))
	if err != nil {
		return err
	}
	type itemInfo struct {
		brand, name string
		unit        stock.Unit
	}
	byID := make(map[int64]itemInfo, len(parts))
	for rows.Next() {
		var id int64
		var info itemInfo
		if err := rows.Scan(&id, &info.brand, &info.name, &info.unit); err != nil {
			rows.Close()
			return err
		}
		byID[id] = info
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range parts {
		if p.Unit == "" {
			continue
		}
		if info, ok := byID[p.ItemID]; ok && info.unit != p.Unit {
			return &ConflictError{Field: "parts", Message: displayName(info.brand, info.name) + " is counted in " + info.unit.Short() +
				" now (its unit was changed meanwhile). Check its amount and save again."}
		}
	}
	return nil
}

// checkArchivedParts refuses to take an archived item for a service, or a
// different amount of one than the service took before (serviceID 0 for
// a new service): editing an old service whose part was archived since
// still works as long as that part stays as it was.
func checkArchivedParts(ctx context.Context, tx pgx.Tx, serviceID int64, parts []stock.KitLineInput) error {
	want := map[int64]float64{}
	ids := make([]int64, 0, len(parts))
	for _, p := range parts {
		want[p.ItemID] += p.Quantity
		ids = append(ids, p.ItemID)
	}
	rows, err := tx.Query(ctx, `
		SELECT i.id, i.brand, i.name, COALESCE(-old.total, 0)::float8
		FROM items i
		LEFT JOIN (SELECT item_id, sum(delta) AS total FROM stock_movements WHERE service_record_id = $1 GROUP BY item_id) old
		       ON old.item_id = i.id
		WHERE i.archived_at IS NOT NULL AND (i.id = ANY($2) OR old.item_id IS NOT NULL)
		ORDER BY i.id`, serviceID, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var brand, name string
		var had float64
		if err := rows.Scan(&id, &brand, &name, &had); err != nil {
			return err
		}
		if stock.RoundQty(want[id]) != stock.RoundQty(had) {
			return archivedError(brand, name)
		}
	}
	return rows.Err()
}

// takeServiceParts takes a service's parts from stock, in item id order
// so two services sharing parts can't deadlock. Parts that are short are
// all reported in one *ShortPartsError; the caller rolls back.
func takeServiceParts(ctx context.Context, tx pgx.Tx, serviceID int64, in stock.ServiceInput) error {
	parts := slices.Clone(in.Parts)
	slices.SortFunc(parts, func(a, b stock.KitLineInput) int { return cmp.Compare(a.ItemID, b.ItemID) })
	var shorts ShortPartsError
	for _, p := range parts {
		_, err := applyMovement(ctx, tx, stock.MovementInput{
			ItemID: p.ItemID, Kind: stock.MoveService, Delta: -p.Quantity,
			Note: in.Title, OccurredOn: &in.PerformedOn, ServiceRecordID: &serviceID,
		})
		var short *InsufficientStockError
		if errors.As(err, &short) {
			shorts.Parts = append(shorts.Parts, short)
			continue
		}
		if err != nil {
			return err
		}
	}
	if len(shorts.Parts) > 0 {
		return &shorts
	}
	return nil
}

// returnServiceParts puts a service's parts back in stock and deletes
// their movements. The caller holds the item locks, and checks the
// maximum in stock once it is done (refuseOverMax).
func returnServiceParts(ctx context.Context, tx pgx.Tx, serviceID int64) error {
	// No new version for the items: stock changes don't stale their forms
	// (see applyMovement).
	if _, err := tx.Exec(ctx, `
		UPDATE items i SET quantity = i.quantity - m.total, updated_at = now()
		FROM (SELECT item_id, sum(delta) AS total FROM stock_movements WHERE service_record_id = $1 GROUP BY item_id) m
		WHERE i.id = m.item_id`, serviceID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM stock_movements WHERE service_record_id = $1`, serviceID)
	return err
}

// refuseOverMax fails if any of the items has more than the maximum on
// stock, like adjustStock: after parts came back from a service.
func refuseOverMax(ctx context.Context, tx pgx.Tx, ids []int64) error {
	var brand, name string
	var unit stock.Unit
	err := tx.QueryRow(ctx, `SELECT brand, name, unit FROM items WHERE id = ANY($1) AND quantity > $2 ORDER BY id LIMIT 1`,
		ids, stock.MaxQuantity).Scan(&brand, &name, &unit)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return &ConflictError{Field: "form", Message: displayName(brand, name) + " would have more than " + stock.FormatQuantity(stock.MaxQuantity, unit) + "."}
}

// moveOdometer moves the vehicle's odometer forward to a service's
// reading and records on the service the reading it moved from
// (odometer_before; NULL when it didn't move it).
func moveOdometer(ctx context.Context, tx pgx.Tx, serviceID, vehicleID int64, reading int) error {
	// NO KEY UPDATE: inserting the service already holds a KEY SHARE lock
	// on the vehicle (the foreign key), which FOR UPDATE would conflict
	// with, deadlocking two services logged at once.
	var current int
	err := tx.QueryRow(ctx, `SELECT odometer FROM vehicles WHERE id = $1 FOR NO KEY UPDATE`, vehicleID).Scan(&current)
	if err != nil {
		return notFound(err)
	}
	var before *int
	if current < reading {
		// No new version for the vehicle (as SetOdometer): logging a
		// service leaves its open edit form good.
		if _, err := tx.Exec(ctx, `UPDATE vehicles SET odometer = $2, updated_at = now() WHERE id = $1`, vehicleID, reading); err != nil {
			return err
		}
		before = &current
	}
	_, err = tx.Exec(ctx, `UPDATE service_records SET odometer_before = $2 WHERE id = $1`, serviceID, before)
	return err
}

// restoreOdometer undoes moveOdometer for a service that is being deleted
// or changed: if the service moved the odometer and nothing changed it
// since, it goes back to the highest of its earlier reading, the readings
// of the vehicle's other services and the purchase reading.
//
// The reading it moved from is handed on, or deleting another service later
// would leave a reading no record has: to a service that moved the odometer
// on from this one's reading, and to the one whose reading the odometer now
// falls back to (or shares). One being changed at this moment is left out:
// its transaction holds it and waits for the vehicle, held here, so waiting
// for it would be a deadlock.
func restoreOdometer(ctx context.Context, tx pgx.Tx, serviceID int64) error {
	if _, err := tx.Exec(ctx, `
		WITH later AS (
			SELECT o.id, sr.odometer_before FROM service_records sr
			JOIN service_records o ON o.vehicle_id = sr.vehicle_id AND o.id <> sr.id AND o.odometer_before = sr.odometer
			WHERE sr.id = $1 AND sr.odometer_before IS NOT NULL
			FOR NO KEY UPDATE OF o SKIP LOCKED)
		UPDATE service_records o SET odometer_before = later.odometer_before FROM later WHERE o.id = later.id`, serviceID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		WITH next AS (
			SELECT o.id, sr.odometer_before FROM service_records sr
			JOIN vehicles v ON v.id = sr.vehicle_id AND v.odometer = sr.odometer
			JOIN service_records o ON o.vehicle_id = sr.vehicle_id AND o.id <> sr.id AND o.odometer > sr.odometer_before
			WHERE sr.id = $1
			  AND o.odometer = (SELECT max(m.odometer) FROM service_records m WHERE m.vehicle_id = sr.vehicle_id AND m.id <> sr.id)
			FOR NO KEY UPDATE OF o SKIP LOCKED)
		UPDATE service_records o SET odometer_before = GREATEST(o.odometer_before, next.odometer_before) FROM next WHERE o.id = next.id`, serviceID); err != nil {
		return err
	}
	// No new version, like moveOdometer.
	_, err := tx.Exec(ctx, `
		UPDATE vehicles v SET odometer = GREATEST(back.odo, v.odometer_at_purchase), updated_at = now()
		FROM service_records sr,
		     LATERAL (SELECT GREATEST(sr.odometer_before,
		                              (SELECT max(o.odometer) FROM service_records o
		                               WHERE o.vehicle_id = sr.vehicle_id AND o.id <> sr.id)) AS odo) back
		WHERE sr.id = $1 AND v.id = sr.vehicle_id AND sr.odometer_before IS NOT NULL
		  AND v.odometer = sr.odometer
		  AND GREATEST(back.odo, v.odometer_at_purchase) < sr.odometer`, serviceID)
	return err
}

// DeleteService removes a service record and puts its parts back in stock.
// It is a deliberate exception to "every change goes through
// applyMovement": it undoes a mistaken entry by deleting its movements
// together with their effect, so the ledger still adds up. The odometer
// change it made is undone too (see restoreOdometer). A service changed
// since version fails with a *StaleError.
func (s *Store) DeleteService(ctx context.Context, id int64, version int) (trashID int64, err error) {
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		var title, vehicle string
		var vehicleID int64
		var on time.Time
		var have int
		// Lock the service, its vehicle, then its items, like UpdateService.
		err := tx.QueryRow(ctx, `
			SELECT sr.version, sr.vehicle_id, v.name, sr.performed_on, sr.title FROM service_records sr JOIN vehicles v ON v.id = sr.vehicle_id
			WHERE sr.id = $1 FOR UPDATE OF sr`, id).Scan(&have, &vehicleID, &vehicle, &on, &title)
		if err := lockedVersion(ctx, tx, err, have, version, WhatService, id); err != nil {
			return err
		}
		if _, _, err := lockVehicle(ctx, tx, vehicleID); err != nil {
			return err
		}
		p, err := snapshot(ctx, tx, id, [2]string{"service_records", "id"}, [2]string{"stock_movements", "service_record_id"})
		if err != nil {
			return err
		}
		if trashID, err = putTrash(ctx, tx, TrashService, trashLabel("Service", title, vehicle, day(on)), p); err != nil {
			return err
		}
		// Lock the items in id order, like CreateService.
		rows, err := tx.Query(ctx, `
			SELECT id FROM items WHERE id IN (SELECT item_id FROM stock_movements WHERE service_record_id = $1)
			ORDER BY id FOR NO KEY UPDATE`, id)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		if err := returnServiceParts(ctx, tx, id); err != nil {
			return err
		}
		if err := refuseOverMax(ctx, tx, ids); err != nil {
			return err
		}
		if err := restoreOdometer(ctx, tx, id); err != nil {
			return err
		}
		return checkAffected(tx.Exec(ctx, `DELETE FROM service_records WHERE id = $1`, id))
	})
	return trashID, err
}
