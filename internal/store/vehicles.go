package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

const vehicleSelect = `
SELECT v.id, v.version, v.name, v.kind, v.make, v.model, v.year, v.plate, v.vin, v.distance_unit, v.color, v.odometer,
       v.first_registered_on, v.purchased_on, v.odometer_at_purchase, v.warranty_ends_on, v.warranty_ends_at, v.notes,
       (SELECT count(*) FROM item_vehicles iv JOIN items i ON i.id = iv.item_id
        WHERE iv.vehicle_id = v.id AND i.archived_at IS NULL),
       v.created_at, v.updated_at, v.archived_at
FROM vehicles v`

func scanVehicle(row pgx.Row) (stock.Vehicle, error) {
	var v stock.Vehicle
	err := row.Scan(&v.ID, &v.Version, &v.Name, &v.Kind, &v.Make, &v.Model, &v.Year, &v.Plate, &v.VIN, &v.DistanceUnit, &v.Color,
		&v.Odometer, &v.FirstRegisteredOn, &v.PurchasedOn, &v.OdometerAtPurchase, &v.WarrantyEndsOn, &v.WarrantyEndsAt, &v.Notes, &v.ItemCount, &v.CreatedAt, &v.UpdatedAt, &v.ArchivedAt)
	return v, err
}

// ListVehicles returns all vehicles, archived ones included (see
// stock.Vehicle.Archived), in the order they were added.
func (s *Store) ListVehicles(ctx context.Context) ([]stock.Vehicle, error) {
	rows, err := s.pool.Query(ctx, vehicleSelect+` ORDER BY v.id`)
	if err != nil {
		return nil, err
	}
	vehicles, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (stock.Vehicle, error) { return scanVehicle(r) })
	if err != nil {
		return nil, err
	}
	return vehicles, withWarrantyKits(ctx, s.pool, vehicles)
}

// GetVehicle returns one vehicle.
func (s *Store) GetVehicle(ctx context.Context, id int64) (stock.Vehicle, error) {
	v, err := scanVehicle(s.pool.QueryRow(ctx, vehicleSelect+` WHERE v.id = $1`, id))
	if err != nil {
		return v, notFound(err)
	}
	vs := []stock.Vehicle{v}
	err = withWarrantyKits(ctx, s.pool, vs)
	return vs[0], err
}

// withWarrantyKits fills in the vehicles' WarrantyKits (loadWarrantyKits),
// which their warranty is worked out from.
func withWarrantyKits(ctx context.Context, q querier, vehicles []stock.Vehicle) error {
	ids := make([]int64, len(vehicles))
	for i, v := range vehicles {
		ids[i] = v.ID
	}
	kits, err := loadWarrantyKits(ctx, q, ids)
	if err != nil {
		return err
	}
	for i := range vehicles {
		vehicles[i].WarrantyKits = kits[vehicles[i].ID]
	}
	return nil
}

func vehicleConflict(err error) error {
	switch {
	case isUniqueViolationOf(err, "vehicles_vin_key"):
		// Another save took it since checkVIN looked.
		return &ConflictError{Field: "vin", Message: "Another vehicle has this VIN"}
	case isUniqueViolation(err):
		return &ConflictError{Field: "name", Message: "A vehicle with this name already exists"}
	case isCheckViolation(err, "vehicles_bought_new_at_0_check"):
		// stock.VehicleInput.Validate refuses it first.
		return &ConflictError{Field: "first_registered_on", Message: "First registered on is required"}
	}
	return err
}

// checkVIN refuses a VIN another vehicle has, archived or not, naming it:
// a VIN finds one vehicle (Pitbox Tap's readings go by it). The unique
// index vehicles_vin_key catches two saves at once (vehicleConflict).
func checkVIN(ctx context.Context, tx pgx.Tx, id int64, vin string) error {
	if vin == "" {
		return nil
	}
	var name string
	err := tx.QueryRow(ctx, `SELECT name FROM vehicles WHERE vin = $1 AND id <> $2 ORDER BY id LIMIT 1`, vin, id).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return &ConflictError{Field: "vin", Message: name + " has this VIN already"}
}

// CreateVehicle stores a new vehicle and returns its id.
func (s *Store) CreateVehicle(ctx context.Context, in stock.VehicleInput) (int64, error) {
	var id int64
	err := s.inFormTx(ctx, in.FormKey, WhatVehicle, &id, func(tx pgx.Tx) error {
		if err := checkVIN(ctx, tx, 0, in.VIN); err != nil {
			return err
		}
		if err := spellFields(ctx, tx, 0, spelledField{&in.Make, makeSpellings, ""}, spelledField{&in.Model, modelSpellings, ""}); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `
			INSERT INTO vehicles (name, kind, make, model, year, plate, vin, distance_unit, color, odometer, first_registered_on, purchased_on,
			                      odometer_at_purchase, warranty_ends_on, warranty_ends_at, notes)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16) RETURNING id`,
			in.Name, in.Kind, in.Make, in.Model, in.Year, in.Plate, in.VIN, in.DistanceUnit, in.Color, in.Odometer, in.FirstRegisteredOn, in.PurchasedOn,
			in.OdometerAtPurchase, in.WarrantyEndsOn, in.WarrantyEndsAt, in.Notes,
		).Scan(&id)
		return vehicleConflict(err)
	})
	return id, err
}

// UpdateVehicle replaces a vehicle's fields, all but its odometer (see
// SetOdometer). Its purchase keeps every service on its side
// (checkVehiclePurchase) and may not be above the odometer. A vehicle changed since in.Version fails with a *StaleError.
// Call in.Validate first.
func (s *Store) UpdateVehicle(ctx context.Context, id int64, in stock.VehicleInput) error {
	return s.inFormTx(ctx, in.FormKey, WhatVehicle, &id, func(tx pgx.Tx) error {
		// The lock the update takes anyway, first.
		var version, currentOdo int
		var makeWas, modelWas string
		err := tx.QueryRow(ctx, `SELECT version, odometer, make, model FROM vehicles WHERE id = $1 FOR NO KEY UPDATE`, id).
			Scan(&version, &currentOdo, &makeWas, &modelWas)
		if err := lockedVersion(ctx, tx, err, version, in.Version, WhatVehicle, id); err != nil {
			return err
		}
		if *in.OdometerAtPurchase > currentOdo {
			return &ConflictError{Field: "odometer_at_purchase", Message: fmt.Sprintf(
				"Higher than the current odometer (%s). Change that on the vehicle's page first.", stock.FormatDistance(currentOdo, in.DistanceUnit))}
		}
		if err := checkVehiclePurchase(ctx, tx, id, *in.PurchasedOn, *in.OdometerAtPurchase, in.FirstRegisteredOn, in.DistanceUnit); err != nil {
			return err
		}
		if err := checkVIN(ctx, tx, id, in.VIN); err != nil {
			return err
		}
		if err := spellFields(ctx, tx, id, spelledField{&in.Make, makeSpellings, makeWas}, spelledField{&in.Model, modelSpellings, modelWas}); err != nil {
			return err
		}
		// A new version: a form opened before this save is stale now.
		tag, err := tx.Exec(ctx, `
			UPDATE vehicles SET version = version + 1,
			       name = $2, kind = $3, make = $4, model = $5, year = $6, plate = $7, vin = $8, distance_unit = $16,
			       color = $9, first_registered_on = $10, purchased_on = $11, odometer_at_purchase = $12,
			       warranty_ends_on = $13, warranty_ends_at = $14,
			       notes = $15, updated_at = now()
			WHERE id = $1`,
			id, in.Name, in.Kind, in.Make, in.Model, in.Year, in.Plate, in.VIN, in.Color,
			in.FirstRegisteredOn, in.PurchasedOn, in.OdometerAtPurchase, in.WarrantyEndsOn, in.WarrantyEndsAt, in.Notes,
			in.DistanceUnit)
		return checkAffected(tag, vehicleConflict(err))
	})
}

// SetOdometer records the current odometer reading of a vehicle. It may
// not be lower than a service's reading or the vehicle's purchase reading.
// An archived vehicle's can't be set (correcting a past service still moves
// it).
func (s *Store) SetOdometer(ctx context.Context, id int64, odo int) error {
	return s.inTx(ctx, func(tx pgx.Tx) error {
		var current, purchasedOdo int
		var unit stock.DistanceUnit
		var name string
		var archived bool
		if err := tx.QueryRow(ctx, `
			SELECT name, odometer, odometer_at_purchase, distance_unit, archived_at IS NOT NULL
			FROM vehicles WHERE id = $1 FOR NO KEY UPDATE`, id).
			Scan(&name, &current, &purchasedOdo, &unit, &archived); err != nil {
			return notFound(err)
		}
		if archived {
			return &ConflictError{Field: "form", Message: name + " is archived; restore it first."}
		}
		if odo < purchasedOdo {
			return &ConflictError{Field: "odometer", Message: fmt.Sprintf(
				"Odometer can't be lower than at purchase (%s)", stock.FormatDistance(purchasedOdo, unit))}
		}
		if err := checkVehicleOdometer(ctx, tx, id, current, odo, unit); err != nil {
			return err
		}
		// No new version: the odometer isn't on the edit form, so setting it
		// here (or by a service) leaves an open form good.
		tag, err := tx.Exec(ctx, `UPDATE vehicles SET odometer = $2, updated_at = now() WHERE id = $1`, id, odo)
		return checkAffected(tag, err)
	})
}

// checkVehicleOdometer refuses to change a vehicle's odometer to less than
// the highest reading of its services: that reading is wrong, or this one.
// An unchanged reading is let through.
func checkVehicleOdometer(ctx context.Context, tx pgx.Tx, id int64, current, odo int, unit stock.DistanceUnit) error {
	if current == odo {
		return nil
	}
	var top int
	var on time.Time
	err := tx.QueryRow(ctx, `
		SELECT odometer, performed_on FROM service_records
		WHERE vehicle_id = $1 ORDER BY odometer DESC LIMIT 1`, id).Scan(&top, &on)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if odo < top {
		return &ConflictError{Field: "odometer", Message: fmt.Sprintf(
			"The service on %s logged %s. Fix or delete that service first.", stock.FormatDate(on), stock.FormatDistance(top, unit))}
	}
	return nil
}

// checkVehiclePurchase keeps every service of the vehicle on its side of
// the purchase, as the purchase's date (purchasedOn), reading (odo) and
// first registration (registered, nil bought new) change: a service of the
// user's own (on the purchase day or after) not before the new purchase
// nor below its reading, and one from before it (the service book) still
// before it, at or below its reading and not before the first registration.
// A vehicle with services from before its purchase can't become one bought
// new. The caller holds the vehicle's lock, which every service change
// takes first.
func checkVehiclePurchase(ctx context.Context, tx pgx.Tx, id int64, purchasedOn time.Time, odo int, registered *time.Time, unit stock.DistanceUnit) error {
	var was time.Time
	if err := tx.QueryRow(ctx, `SELECT purchased_on FROM vehicles WHERE id = $1`, id).Scan(&was); err != nil {
		return notFound(err)
	}
	// One query a rule: the service it names, on its side of the purchase
	// as it was.
	first := func(where, order string) (int, time.Time, bool, error) {
		var reading int
		var on time.Time
		err := tx.QueryRow(ctx, `SELECT odometer, performed_on FROM service_records WHERE vehicle_id = $1 AND `+where+`
			ORDER BY `+order+`, id LIMIT 1`, id, stock.DateOnly(was)).Scan(&reading, &on)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, time.Time{}, false, nil
		}
		return reading, on, err == nil, err
	}
	own, book := "performed_on >= $2::date", "performed_on < $2::date"
	if reading, on, ok, err := first(own, "odometer"); err != nil || ok && odo > reading {
		if err != nil {
			return err
		}
		return &ConflictError{Field: "odometer_at_purchase", Message: fmt.Sprintf(
			"Higher than the %s logged on %s. Fix or delete that service first.", stock.FormatDistance(reading, unit), stock.FormatDate(on))}
	}
	if _, on, ok, err := first(own, "performed_on"); err != nil || ok && stock.DateOnly(purchasedOn).After(stock.DateOnly(on)) {
		if err != nil {
			return err
		}
		return &ConflictError{Field: "purchased_on", Message: fmt.Sprintf(
			"Later than the service logged on %s. Fix or delete that service first.", stock.FormatDate(on))}
	}
	_, earliest, ok, err := first(book, "performed_on")
	if err != nil || !ok {
		return err
	}
	if registered == nil {
		return &ConflictError{Field: "bought", Message: fmt.Sprintf(
			"It has services from before you bought it, the first on %s. Delete them first.", stock.FormatDate(earliest))}
	}
	if stock.DateOnly(*registered).After(stock.DateOnly(earliest)) {
		return &ConflictError{Field: "first_registered_on", Message: fmt.Sprintf(
			"Later than the service logged on %s. Fix or delete that service first.", stock.FormatDate(earliest))}
	}
	if reading, on, ok, err := first(book, "odometer DESC"); err != nil || ok && odo < reading {
		if err != nil {
			return err
		}
		return &ConflictError{Field: "odometer_at_purchase", Message: fmt.Sprintf(
			"Lower than the %s logged on %s, before you bought it. Fix or delete that service first.", stock.FormatDistance(reading, unit), stock.FormatDate(on))}
	}
	if _, on, ok, err := first(book, "performed_on DESC"); err != nil || ok && !stock.DateOnly(purchasedOn).After(stock.DateOnly(on)) {
		if err != nil {
			return err
		}
		return &ConflictError{Field: "purchased_on", Message: fmt.Sprintf(
			"Not after the service logged on %s, before you bought it. Fix or delete that service first.", stock.FormatDate(on))}
	}
	return nil
}

// checkServiceOdometer refuses a service reading lower than one logged on
// an earlier day, or higher than one logged on a later day. Services of the
// same day aren't compared; except skips the service being edited. A
// service on the purchase day or after (the user's own) is read at or above
// the purchase reading; one before it is from the service book: not before
// the first registration (so never on a vehicle bought new) and read at or
// below the purchase reading. Its parts and labour (from the previous
// owner's invoice) are as on the user's own.
// The caller holds the vehicle's lock (lockVehicle), so two services saved
// at once take turns and can't both pass.
func checkServiceOdometer(ctx context.Context, tx pgx.Tx, in stock.ServiceInput, except int64) error {
	var purchasedOn time.Time
	var registered *time.Time
	var purchasedOdo int
	var unit stock.DistanceUnit
	if err := tx.QueryRow(ctx, `SELECT purchased_on, first_registered_on, odometer_at_purchase, distance_unit FROM vehicles WHERE id = $1`, in.VehicleID).
		Scan(&purchasedOn, &registered, &purchasedOdo, &unit); err != nil {
		return notFound(err)
	}
	day := stock.DateOnly(in.PerformedOn)
	odo := *in.Odometer
	if day.Before(stock.DateOnly(purchasedOn)) {
		switch {
		case registered == nil:
			return &ConflictError{Field: "performed_on", Message: fmt.Sprintf(
				"Earlier than %s, when the vehicle was bought new", stock.FormatDate(purchasedOn))}
		case day.Before(stock.DateOnly(*registered)):
			return &ConflictError{Field: "performed_on", Message: fmt.Sprintf(
				"Earlier than %s, when the vehicle was first registered", stock.FormatDate(*registered))}
		case odo > purchasedOdo:
			return &ConflictError{Field: "odometer", Message: fmt.Sprintf(
				"Higher than %s, the vehicle's purchase odometer, for a service before you bought it", stock.FormatDistance(purchasedOdo, unit))}
		}
	} else if odo < purchasedOdo {
		return &ConflictError{Field: "odometer", Message: fmt.Sprintf(
			"Lower than %s, the vehicle's purchase odometer", stock.FormatDistance(purchasedOdo, unit))}
	}
	var other int
	var on time.Time
	err := tx.QueryRow(ctx, `
		SELECT odometer, performed_on FROM service_records
		WHERE vehicle_id = $1 AND id <> $2 AND performed_on < $3 AND odometer > $4
		ORDER BY odometer DESC LIMIT 1`, in.VehicleID, except, day, odo).Scan(&other, &on)
	if err == nil {
		return &ConflictError{Field: "odometer", Message: fmt.Sprintf(
			"Lower than the %s logged on %s, before this service", stock.FormatDistance(other, unit), stock.FormatDate(on))}
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	err = tx.QueryRow(ctx, `
		SELECT odometer, performed_on FROM service_records
		WHERE vehicle_id = $1 AND id <> $2 AND performed_on > $3 AND odometer < $4
		ORDER BY odometer LIMIT 1`, in.VehicleID, except, day, odo).Scan(&other, &on)
	if err == nil {
		return &ConflictError{Field: "odometer", Message: fmt.Sprintf(
			"Higher than the %s logged on %s, after this service", stock.FormatDistance(other, unit), stock.FormatDate(on))}
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	return nil
}

// VehicleUsage counts what a vehicle keeps: one with any of it is archived
// instead of deleted.
func (s *Store) VehicleUsage(ctx context.Context, id int64) (stock.VehicleUsage, error) {
	return vehicleUsage(ctx, s.pool, id)
}

func vehicleUsage(ctx context.Context, q queryRower, id int64) (stock.VehicleUsage, error) {
	var u stock.VehicleUsage
	err := q.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM service_records WHERE vehicle_id = $1),
		       (SELECT count(*) FROM service_kits WHERE vehicle_id = $1),
		       (SELECT count(*) FROM item_vehicles iv WHERE iv.vehicle_id = $1 AND EXISTS (
		           SELECT 1 FROM stock_movements m
		           WHERE m.item_id = iv.item_id AND m.kind = 'bought' AND m.total_price > 0))`, id).
		Scan(&u.Services, &u.Kits, &u.PaidItems)
	return u, err
}

// DeleteVehicle removes a vehicle that has no services, no kits and no
// items paid for; its items stay but lose this tag. Another fails with a
// *ConflictError and should be archived instead, which keeps its services,
// kits, labour costs and tags: without the tag, what was paid for an item
// would count for another vehicle, or for Shared & General (Spent). A
// vehicle changed since version fails with a *StaleError.
func (s *Store) DeleteVehicle(ctx context.Context, id int64, version int) (trashID int64, err error) {
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		// The vehicle before the tags the delete cascades to, as saving an
		// item locks them (replaceSKUsAndTags).
		var name string
		var have int
		err := tx.QueryRow(ctx, `SELECT version, name FROM vehicles WHERE id = $1 FOR UPDATE`, id).Scan(&have, &name)
		if err := lockedVersion(ctx, tx, err, have, version, WhatVehicle, id); err != nil {
			return err
		}
		u, err := vehicleUsage(ctx, tx, id)
		if err != nil {
			return err
		}
		switch {
		case u.Services+u.Kits > 0:
			return &ConflictError{Field: "form", Message: name + " has services or kits. Archive it instead."}
		case u.PaidItems > 0:
			return &ConflictError{Field: "form", Message: name + " has items you paid for. Archive it instead."}
		}
		p, err := snapshot(ctx, tx, id, [2]string{"vehicles", "id"}, [2]string{"item_vehicles", "vehicle_id"})
		if err != nil {
			return err
		}
		if trashID, err = putTrash(ctx, tx, TrashVehicle, trashLabel("Vehicle", name), p); err != nil {
			return err
		}
		return checkAffected(tx.Exec(ctx, `DELETE FROM vehicles WHERE id = $1`, id))
	})
	return trashID, err
}

// ArchiveVehicle hides a vehicle from lists, pickers and reminders while
// keeping its services, kits and item tags. A vehicle changed since
// version fails with a *StaleError.
func (s *Store) ArchiveVehicle(ctx context.Context, id int64, version int) error {
	// Archiving changes the vehicle's page: a new version.
	tag, err := s.pool.Exec(ctx, `UPDATE vehicles SET version = version + 1, updated_at = now(), archived_at = COALESCE(archived_at, now())
		WHERE id = $1 AND version = $2`, id, version)
	return versionedUpdate(ctx, s.pool, tag, err, WhatVehicle, id)
}

// RestoreVehicle brings an archived vehicle back. A vehicle changed since
// version fails with a *StaleError.
func (s *Store) RestoreVehicle(ctx context.Context, id int64, version int) error {
	tag, err := s.pool.Exec(ctx, `UPDATE vehicles SET version = version + 1, updated_at = now(), archived_at = NULL WHERE id = $1 AND version = $2`, id, version)
	return versionedUpdate(ctx, s.pool, tag, err, WhatVehicle, id)
}

// Makes returns the distinct vehicle makes in use.
func (s *Store) Makes(ctx context.Context) ([]string, error) {
	return s.suggestions(ctx, makeSpellings)
}

// Models returns the distinct vehicle models in use.
func (s *Store) Models(ctx context.Context) ([]string, error) {
	return s.suggestions(ctx, modelSpellings)
}
