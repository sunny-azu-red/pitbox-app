package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// ItemFilter narrows ListItems. The zero value returns everything.
type ItemFilter struct {
	IDs        []int64
	VehicleIDs []int64
	// MatchAll requires every vehicle in VehicleIDs (default: any of them).
	MatchAll bool
	// General includes untagged items. On its own it returns only untagged
	// items; with VehicleIDs it adds them to the result.
	General  bool
	Query    string
	Category string
	LowStock bool
	Expiring bool // with stock left and expired or expiring within Settings.ExpiringDays
	InStock  bool // quantity > 0
	// Sort is one of the Sort* keys (anything else sorts by name), and
	// Desc reverses it. See itemOrder.
	Sort string
	Desc bool
	// Today is the date "expiring" is counted from (default: today in the
	// app's zone).
	Today time.Time
	// Archived chooses between active items ("", the default), archived
	// ones (ArchivedOnly) or both (ArchivedAll). Lookups by IDs always
	// include archived items.
	Archived string
}

// Values of ItemFilter.Archived.
const (
	ArchivedOnly = "only"
	ArchivedAll  = "all"
)

// Sort orders understood by ListItems.
const (
	SortName     = "name"
	SortCategory = "category"
	SortLocation = "location"
	SortQuantity = "quantity"
	SortExpiry   = "expiry"
	SortRecent   = "recent"
)

const itemSelect = `
SELECT i.id, i.version, i.name, i.brand, i.category, i.unit, COALESCE(i.shown_in, ''), i.quantity, i.min_quantity,
       i.expires_on, i.location,
       i.notes,
       COALESCE((SELECT json_agg(json_build_object('id', s.id, 'code', s.code, 'kind', s.kind, 'brand', s.brand,
                                                   'pack_size', s.pack_size, 'pack_unit', COALESCE(s.pack_unit, '')) ORDER BY s.id)
                 FROM item_skus s WHERE s.item_id = i.id), '[]'),
       COALESCE((SELECT array_agg(iv.vehicle_id ORDER BY iv.vehicle_id) FROM item_vehicles iv WHERE iv.item_id = i.id), '{}'),
       EXISTS (SELECT 1 FROM item_photos p WHERE p.item_id = i.id),
       i.created_at, i.updated_at, i.archived_at
FROM items i`

func scanItem(row pgx.CollectableRow) (stock.Item, error) {
	var it stock.Item
	err := row.Scan(&it.ID, &it.Version, &it.Name, &it.Brand, &it.Category, &it.Unit, &it.ShownIn, &it.Quantity, &it.MinQuantity,
		&it.ExpiresOn, &it.Location, &it.Notes, &it.SKUs, &it.VehicleIDs, &it.HasPhoto, &it.CreatedAt, &it.UpdatedAt, &it.ArchivedAt)
	return it, err
}

// ListItems returns the items matching f.
func (s *Store) ListItems(ctx context.Context, f ItemFilter) ([]stock.Item, error) {
	var args sqlArgs
	var where []string

	if len(f.IDs) > 0 {
		where = append(where, "i.id = ANY("+args.add(f.IDs)+")")
	}
	untagged := "NOT EXISTS (SELECT 1 FROM item_vehicles iv WHERE iv.item_id = i.id)"
	switch {
	case len(f.VehicleIDs) > 0 && f.MatchAll:
		p := args.add(f.VehicleIDs)
		cond := "(SELECT count(*) FROM item_vehicles iv WHERE iv.item_id = i.id AND iv.vehicle_id = ANY(" + p + ")) = cardinality(" + p + "::bigint[])"
		if f.General {
			cond = "(" + cond + " OR " + untagged + ")"
		}
		where = append(where, cond)
	case len(f.VehicleIDs) > 0:
		cond := "EXISTS (SELECT 1 FROM item_vehicles iv WHERE iv.item_id = i.id AND iv.vehicle_id = ANY(" + args.add(f.VehicleIDs) + "))"
		if f.General {
			cond = "(" + cond + " OR " + untagged + ")"
		}
		where = append(where, cond)
	case f.General:
		where = append(where, untagged)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		p := args.add(likePattern(q))
		cond := "i.name ILIKE " + p + " OR i.brand ILIKE " + p + " OR i.category ILIKE " + p +
			" OR i.location ILIKE " + p + " OR i.notes ILIKE " + p +
			" OR (i.brand || ' ' || i.name) ILIKE " + p +
			" OR EXISTS (SELECT 1 FROM item_skus s WHERE s.item_id = i.id AND (s.code ILIKE " + p + " OR s.brand ILIKE " + p
		if norm := normalizeCode(q); norm != "" {
			cond += " OR regexp_replace(lower(s.code), '[^a-z0-9]', '', 'g') LIKE " + args.add("%"+norm+"%")
		}
		if code := strings.Join(strings.Fields(q), ""); stock.ValidGTIN(code) {
			// A scanner may type a UPC-A as the EAN-13 it is, with a 0 more.
			cond += " OR (s.kind = " + args.add(stock.SKUBarcode) + " AND lpad(s.code, 14, '0') = lpad(" + args.add(code) + ", 14, '0'))"
		}
		where = append(where, "("+cond+")))")
	}
	if c := strings.TrimSpace(f.Category); c != "" {
		where = append(where, "lower(i.category) = lower("+args.add(c)+")")
	}
	if f.LowStock {
		// As stock.Item.IsLow: an archived item isn't kept in stock.
		where = append(where, "i.archived_at IS NULL AND i.min_quantity IS NOT NULL AND i.quantity < i.min_quantity")
	}
	if f.Expiring {
		today := f.Today
		if today.IsZero() {
			today = appToday()
		}
		where = append(where, "i.archived_at IS NULL AND i.quantity > 0 AND i.expires_on IS NOT NULL AND i.expires_on <= "+
			args.add(stock.DateOnly(today))+"::date + "+args.add(stock.Current().ExpiringDays)+"::int")
	}
	if f.InStock {
		where = append(where, "i.quantity > 0")
	}
	switch {
	case f.Archived == ArchivedOnly:
		where = append(where, "i.archived_at IS NOT NULL")
	case f.Archived == ArchivedAll || len(f.IDs) > 0:
	default:
		where = append(where, "i.archived_at IS NULL")
	}

	sql := itemSelect
	if len(where) > 0 {
		sql += " WHERE " + strings.Join(where, " AND ")
	}
	sql += " ORDER BY " + itemOrder(f.Sort, f.Desc)

	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanItem)
}

// amountOrder is stock.SortKey in SQL for an amount column of an item's
// unit column: pieces, then volumes, then weights, then the amount in ml
// or g; the caller adds the direction, which applies to the amount only.
// fl oz and oz are in ml and g for the order only: nothing is converted or
// stored.
func amountOrder(unit, amount string) string {
	return fmt.Sprintf("CASE %[1]s WHEN 'piece' THEN 0 WHEN 'ml' THEN 1 WHEN 'fl_oz' THEN 1 ELSE 2 END, "+
		"%[2]s * CASE %[1]s WHEN 'fl_oz' THEN %[3]s WHEN 'oz' THEN %[4]s ELSE 1 END",
		unit, amount, strconv.FormatFloat(stock.MlPerFlOz, 'f', -1, 64), strconv.FormatFloat(stock.GramsPerOz, 'f', -1, 64))
}

// itemNameOrder is the name an item i is shown by (stock.Item.DisplayName:
// the brand first, unless the name starts with it), to sort by.
const itemNameOrder = `lower(CASE WHEN starts_with(lower(btrim(i.name)), lower(btrim(i.brand))) THEN btrim(i.name)
	ELSE btrim(i.brand) || ' ' || btrim(i.name) END)`

// itemOrder is the ORDER BY of ListItems for a sort key, whitelisted: an
// unknown key sorts by name, and nothing from the request reaches the SQL.
// Blanks (no category, location or best-before date) come last in both
// directions, and ties go by name, then id, so the order is stable.
func itemOrder(key string, desc bool) string {
	dir := " ASC"
	if desc {
		dir = " DESC"
	}
	name := itemNameOrder
	byName := name + ", i.id"
	switch key {
	case SortCategory:
		return "i.category = '', lower(i.category)" + dir + ", " + byName
	case SortLocation:
		return "i.location = '', lower(i.location)" + dir + ", " + byName
	case SortQuantity:
		// Pieces, then volumes, then weights, each by how much there really
		// is, metric and US together (stock.SortKey).
		return amountOrder("i.unit", "i.quantity") + dir + ", " + byName
	case SortExpiry:
		return "i.expires_on" + dir + " NULLS LAST, " + byName
	case SortRecent:
		return "i.updated_at" + dir + ", i.id" + dir
	default:
		return name + dir + ", i.id" + dir
	}
}

// GetItem returns one item with its SKUs and vehicle tags.
func (s *Store) GetItem(ctx context.Context, id int64) (stock.Item, error) {
	items, err := s.ListItems(ctx, ItemFilter{IDs: []int64{id}})
	if err != nil {
		return stock.Item{}, err
	}
	if len(items) == 0 {
		return stock.Item{}, ErrNotFound
	}
	return items[0], nil
}

// CreateItem stores a new item. Its starting quantity is recorded as a
// purchase or as starting stock (see stock.ItemInput.StartMovement).
func (s *Store) CreateItem(ctx context.Context, in stock.ItemInput) (int64, error) {
	var id int64
	err := s.inFormTx(ctx, in.FormKey, WhatItem, &id, func(tx pgx.Tx) error {
		if err := lockBarcodes(ctx, tx, in.SKUs); err != nil {
			return err
		}
		var err error
		id, err = createItem(ctx, tx, in)
		return err
	})
	return id, err
}

// CreateItemFromShopping stores a new item bought from a free-text
// shopping list entry and removes that entry, in one transaction. The entry
// goes to the trash (trashID), so Undo can put it back on the list; the
// item stays.
// It returns ErrNotFound when the entry is gone or is linked to an existing
// item, and a *StaleError when it changed since version.
func (s *Store) CreateItemFromShopping(ctx context.Context, entryID int64, version int, in stock.ItemInput) (id, trashID int64, err error) {
	err = s.inFormTx(ctx, in.FormKey, WhatItem, &id, func(tx pgx.Tx) error {
		if err := lockBarcodes(ctx, tx, in.SKUs); err != nil {
			return err
		}
		var itemID *int64
		var have int
		err := tx.QueryRow(ctx, `SELECT version, item_id FROM shopping_entries WHERE id = $1 FOR UPDATE`, entryID).Scan(&have, &itemID)
		if err == nil && itemID != nil {
			return ErrNotFound
		}
		if err := lockedVersion(ctx, tx, err, have, version, WhatShopping, entryID); err != nil {
			return err
		}
		if id, err = createItem(ctx, tx, in); err != nil {
			return err
		}
		if trashID, err = trashShopping(ctx, tx, entryID, stock.TrashAddedToStock); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM shopping_entries WHERE id = $1`, entryID)
		return err
	})
	return id, trashID, err
}

// createItem inserts an item with its starting stock, SKUs and tags.
func createItem(ctx context.Context, tx pgx.Tx, in stock.ItemInput) (int64, error) {
	if err := spellItem(ctx, tx, 0, &in, itemWas{}); err != nil {
		return 0, err
	}
	if err := checkBarcodes(ctx, tx, 0, in.SKUs); err != nil {
		return 0, err
	}
	var id int64
	err := tx.QueryRow(ctx, `
		INSERT INTO items (name, brand, category, unit, shown_in, min_quantity, expires_on, location, notes)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8, $9) RETURNING id`,
		in.Name, in.Brand, in.Category, in.Unit, in.ShownIn, in.MinQuantity, in.ExpiresOn, in.Location, in.Notes,
	).Scan(&id)
	if err != nil {
		return 0, err
	}
	if in.Quantity > 0 {
		if _, err := applyMovement(ctx, tx, in.StartMovement(id)); err != nil {
			return 0, err
		}
	}
	return id, replaceSKUsAndTags(ctx, tx, id, in)
}

// UpdateItem replaces an item's fields, SKUs and tags. A changed quantity
// is recorded as an adjustment; when in.QuantityWas says the
// quantity field was left as it was, the stock is not touched (it may have
// changed since the form was opened). Changing the unit is refused once the
// item has history or is used in a kit or on the shopping list, as those
// amounts would no longer make sense, and so is a change while any of
// those is in the trash, as it would come back in the old unit. An
// adjustment is dated on. An item changed since in.Version fails with a
// *StaleError.
func (s *Store) UpdateItem(ctx context.Context, id int64, in stock.ItemInput, on time.Time) error {
	return s.inFormTx(ctx, in.FormKey, WhatItem, &id, func(tx pgx.Tx) error {
		if err := lockBarcodes(ctx, tx, in.SKUs); err != nil {
			return err
		}
		var qty float64
		var unit stock.Unit
		var archived bool
		var version int
		var brand, name string
		err := tx.QueryRow(ctx, `SELECT version, brand, name, unit, quantity, archived_at IS NOT NULL FROM items WHERE id = $1 FOR NO KEY UPDATE`, id).
			Scan(&version, &brand, &name, &unit, &qty, &archived)
		if err := lockedVersion(ctx, tx, err, version, in.Version, WhatItem, id); err != nil {
			return err
		}
		quantityEdited := in.QuantityWas == nil || in.Quantity != *in.QuantityWas
		if archived && quantityEdited {
			return &ConflictError{Field: "quantity", Message: displayName(brand, name) + " is archived; restore it first"}
		}
		if unit != in.Unit {
			var used bool
			err := tx.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM stock_movements WHERE item_id = $1)
				    OR EXISTS (SELECT 1 FROM service_kit_lines WHERE item_id = $1)
				    OR EXISTS (SELECT 1 FROM shopping_entries WHERE item_id = $1 AND quantity IS NOT NULL)
				    -- What is in the trash comes back in the unit it was recorded in.
				    OR EXISTS (SELECT 1 FROM trash t WHERE t.payload @> jsonb_build_object('stock_movements', jsonb_build_array(jsonb_build_object('item_id', $1::bigint)))
				                                     OR t.payload @> jsonb_build_object('service_kit_lines', jsonb_build_array(jsonb_build_object('item_id', $1::bigint))))
				    OR EXISTS (SELECT 1 FROM trash t, jsonb_array_elements(t.payload -> 'shopping_entries') e
				               WHERE t.payload @> jsonb_build_object('shopping_entries', jsonb_build_array(jsonb_build_object('item_id', $1::bigint)))
				                 AND (e ->> 'item_id')::bigint = $1 AND e -> 'quantity' <> 'null'::jsonb)`, id).Scan(&used)
			if err != nil {
				return err
			}
			if used {
				// Counted in, or for the same kind its system, which the
				// unit beside In stock says (ml to fl oz).
				field, what := "unit", "Counted in"
				if unit.Kind() == in.Unit.Kind() {
					field, what = "quantity", "This item is counted in "+unit.Short()+", which"
				}
				return &ConflictError{Field: field, Message: what + " can't be changed once the item has stock changes or is used in a kit or on the shopping list, including in the trash"}
			}
		}
		var was itemWas
		err = tx.QueryRow(ctx, `SELECT brand, category, location, ARRAY(SELECT brand FROM item_skus WHERE item_id = $1) FROM items WHERE id = $1`, id).
			Scan(&was.Brand, &was.Category, &was.Location, &was.SKUBrands)
		if err != nil {
			return err
		}
		if err := spellItem(ctx, tx, id, &in, was); err != nil {
			return err
		}
		if err := checkBarcodes(ctx, tx, id, in.SKUs); err != nil {
			return err
		}
		// A new version: a form opened before this save is stale now.
		_, err = tx.Exec(ctx, `
			UPDATE items SET version = version + 1, name = $2, brand = $3, category = $4, unit = $5,
			       shown_in = NULLIF($6, ''), min_quantity = $7, expires_on = $8, location = $9, notes = $10, updated_at = now()
			WHERE id = $1`,
			id, in.Name, in.Brand, in.Category, in.Unit, in.ShownIn, in.MinQuantity, in.ExpiresOn, in.Location, in.Notes)
		if err != nil {
			return err
		}
		if quantityEdited {
			if _, err := adjustTo(ctx, tx, id, qty, in.Quantity, "Edited quantity", on); err != nil {
				return err
			}
		}
		return replaceSKUsAndTags(ctx, tx, id, in)
	})
}

// itemWas is what an item had of the fields spellItem spells.
type itemWas struct {
	Brand, Category, Location string
	SKUBrands                 []string
}

// spellItem spells an item's brand, category and location, and its SKUs'
// brands, as their suggestion lists do (spell), leaving out the item self
// (0 for a new one) and what it had (was) unchanged. A SKU's brand that is
// the item's or an earlier SKU's takes that spelling.
func spellItem(ctx context.Context, q queryRower, self int64, in *stock.ItemInput, was itemWas) error {
	err := spellFields(ctx, q, self, spelledField{&in.Brand, brandSpellings, was.Brand},
		spelledField{&in.Category, categorySpellings, was.Category}, spelledField{&in.Location, locationSpellings, was.Location})
	if err != nil {
		return err
	}
	in.SKUs = slices.Clone(in.SKUs) // the caller's stay as they were
	seen := []string{in.Brand}
	for i := range in.SKUs {
		b := &in.SKUs[i].Brand
		if *b == "" {
			continue
		}
		if self != 0 && (*b == was.Brand || slices.Contains(was.SKUBrands, *b)) {
			// Unchanged: as it was.
		} else if j := slices.IndexFunc(seen, func(s string) bool { return strings.EqualFold(s, *b) }); j >= 0 {
			*b = seen[j]
		} else if *b, err = spell(ctx, q, brandSpellings, self, "", *b); err != nil {
			return err
		}
		seen = append(seen, *b)
	}
	return nil
}

// lockBarcodes takes a lock on each barcode in skus, so two saves that
// add the same one take turns and the second finds it (checkBarcodes).
// The locks are advisory, one per barcode (as a GTIN-14) in this schema,
// taken in key order as a save's first locks, after its form key and
// before any row.
func lockBarcodes(ctx context.Context, tx pgx.Tx, skus []stock.SKU) error {
	var codes []string
	for _, s := range skus {
		if s.Kind == stock.SKUBarcode {
			codes = append(codes, s.Code)
		}
	}
	if len(codes) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT hashtextextended(current_schema() || ' barcode ' || lpad(c, 14, '0'), 0) AS k FROM unnest($1::text[]) c ORDER BY k`, codes)
	if err != nil {
		return err
	}
	keys, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, k := range keys {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, k); err != nil {
			return err
		}
	}
	return nil
}

// checkBarcodes refuses a barcode in skus that another item has, archived
// too, so a scan finds one item. Barcodes compare as GTIN-14s (a UPC-A
// and its EAN-13 are one product). A barcode the item self (0 for a new
// one) had already stays: two items may share one from before this rule,
// or because Undo put one back. Call lockBarcodes first.
func checkBarcodes(ctx context.Context, tx pgx.Tx, self int64, skus []stock.SKU) error {
	var had []string
	if self != 0 {
		rows, err := tx.Query(ctx, `SELECT lpad(code, 14, '0') FROM item_skus WHERE item_id = $1 AND kind = $2`, self, stock.SKUBarcode)
		if err != nil {
			return err
		}
		if had, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
	}
	errs := stock.Errors{}
	for i, s := range skus {
		if s.Kind != stock.SKUBarcode || slices.Contains(had, stock.GTIN14(s.Code)) {
			continue
		}
		var brand, name string
		var archived bool
		err := tx.QueryRow(ctx, `
			SELECT i.brand, i.name, i.archived_at IS NOT NULL FROM item_skus k JOIN items i ON i.id = k.item_id
			WHERE k.kind = $1 AND lpad(k.code, 14, '0') = lpad($2, 14, '0') AND k.item_id <> $3 ORDER BY i.id LIMIT 1`, stock.SKUBarcode, s.Code, self).
			Scan(&brand, &name, &archived)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		on := displayName(brand, name)
		if archived {
			on += " (archived)"
		}
		errs.Add(fmt.Sprintf("sku_%d", i), "Already on "+on+". A barcode belongs to one item.")
	}
	if errs.Any() {
		return errs
	}
	return nil
}

// ItemsWithBarcode returns the items, archived too, that have the barcode
// code (compared as GTIN-14s, as checkBarcodes does), in id order: one,
// as a save keeps it, unless Undo put back an item whose barcode another
// had taken meanwhile.
func (s *Store) ItemsWithBarcode(ctx context.Context, code string) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT item_id FROM item_skus WHERE kind = $1 AND lpad(code, 14, '0') = lpad($2, 14, '0') ORDER BY item_id`,
		stock.SKUBarcode, code)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

func replaceSKUsAndTags(ctx context.Context, tx pgx.Tx, id int64, in stock.ItemInput) error {
	if _, err := tx.Exec(ctx, `DELETE FROM item_skus WHERE item_id = $1`, id); err != nil {
		return err
	}
	for _, sku := range in.SKUs {
		_, err := tx.Exec(ctx, `INSERT INTO item_skus (item_id, code, kind, brand, pack_size, pack_unit) VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''))`,
			id, sku.Code, sku.Kind, sku.Brand, sku.PackSize, sku.PackUnit)
		if isUniqueViolation(err) {
			return &ConflictError{Field: "skus", Message: "SKU " + sku.Code + " is listed twice"}
		}
		if err != nil {
			return err
		}
	}
	if err := checkNewTags(ctx, tx, id, in.VehicleIDs); err != nil {
		return err
	}
	// The vehicles, those it had and those picked, before their tags, in id
	// order: a vehicle being deleted holds its row and waits for the tags.
	if _, err := tx.Exec(ctx, `
		SELECT id FROM vehicles WHERE id = ANY($2) OR id IN (SELECT vehicle_id FROM item_vehicles WHERE item_id = $1)
		ORDER BY id FOR KEY SHARE`, id, in.VehicleIDs); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM item_vehicles WHERE item_id = $1`, id); err != nil {
		return err
	}
	if len(in.VehicleIDs) > 0 {
		picked := slices.Compact(slices.Sorted(slices.Values(in.VehicleIDs)))
		tag, err := tx.Exec(ctx, `
			INSERT INTO item_vehicles (item_id, vehicle_id)
			SELECT $1, v.id FROM vehicles v WHERE v.id = ANY($2)`, id, picked)
		// Deleted before this statement, so it isn't there to tag (without
		// this, the item would quietly be General), or after it saw the
		// vehicle: the tag's key check waited for the delete.
		if isForeignKeyViolation(err) || err == nil && tag.RowsAffected() < int64(len(picked)) {
			return &ConflictError{Field: "form", Message: "A vehicle you picked was deleted meanwhile. Check the vehicles and save again."}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// checkNewTags refuses to tag item id with an archived vehicle: archived
// means nothing new. The tags the item has stay. No lock: a vehicle archived
// while this saves reads as archived right after it.
func checkNewTags(ctx context.Context, tx pgx.Tx, id int64, vehicles []int64) error {
	var name string
	err := tx.QueryRow(ctx, `
		SELECT v.name FROM vehicles v WHERE v.id = ANY($2) AND v.archived_at IS NOT NULL
		  AND NOT EXISTS (SELECT 1 FROM item_vehicles iv WHERE iv.item_id = $1 AND iv.vehicle_id = v.id)
		ORDER BY v.id LIMIT 1`, id, vehicles).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return &ConflictError{Field: "form", Message: name + " is archived; restore it first, or untick it."}
}

// ItemUsage counts the records that refer to an item.
func (s *Store) ItemUsage(ctx context.Context, id int64) (stock.ItemUsage, error) {
	return itemUsage(ctx, s.pool, id)
}

type queryRower interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// querier is a pool or a transaction, for reads either can run.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func itemUsage(ctx context.Context, q queryRower, id int64) (stock.ItemUsage, error) {
	var u stock.ItemUsage
	err := q.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM stock_movements WHERE item_id = $1 AND kind = 'bought'),
		       (SELECT count(DISTINCT service_record_id) FROM stock_movements WHERE item_id = $1 AND kind = 'service'),
		       (SELECT count(DISTINCT kit_id) FROM service_kit_lines WHERE item_id = $1)`, id).
		Scan(&u.Purchases, &u.Services, &u.Kits)
	return u, err
}

// DeleteItem removes an item with its own history (starting stock, uses,
// adjustments), SKUs, tags and photo. An item that other records refer to
// (purchases, services, kits) is not deleted, as that would change them;
// it fails with a *ConflictError and should be archived instead. An item
// changed since version fails with a *StaleError.
func (s *Store) DeleteItem(ctx context.Context, id int64, version int) (trashID int64, err error) {
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		// The shopping list entry the delete cascades to before the item, like
		// MarkBought, so the two can't deadlock.
		if _, err := tx.Exec(ctx, `SELECT id FROM shopping_entries WHERE item_id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		var name, brand string
		var have int
		// The item before the stock changes the delete cascades to, as
		// editing or deleting one of them locks (lockMovement).
		err := tx.QueryRow(ctx, `SELECT version, name, brand FROM items WHERE id = $1 FOR UPDATE`, id).Scan(&have, &name, &brand)
		if err := lockedVersion(ctx, tx, err, have, version, WhatItem, id); err != nil {
			return err
		}
		u, err := itemUsage(ctx, tx, id)
		if err != nil {
			return err
		}
		if u.InUse() {
			return &ConflictError{Field: "form", Message: displayName(brand, name) + " is used in " + u.String() + ". Archive it instead."}
		}
		p, err := snapshot(ctx, tx, id, [2]string{"items", "id"}, [2]string{"item_skus", "item_id"},
			[2]string{"item_vehicles", "item_id"}, [2]string{"item_photos", "item_id"},
			[2]string{"stock_movements", "item_id"}, [2]string{"shopping_entries", "item_id"})
		if err != nil {
			return err
		}
		if trashID, err = putTrash(ctx, tx, TrashItem, trashLabel("Item", displayName(brand, name)), p); err != nil {
			return err
		}
		return checkAffected(tx.Exec(ctx, `DELETE FROM items WHERE id = $1`, id))
	})
	return trashID, err
}

// ArchiveItem hides an item from stock, pickers and suggestions while
// keeping its history, services, kits and spending. Its shopping list
// entry, if any, goes to the trash; listTrashID is that trash entry (0
// when it wasn't on the list). An item changed since version fails with
// a *StaleError.
func (s *Store) ArchiveItem(ctx context.Context, id int64, version int) (listTrashID int64, err error) {
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		// An entry put on the list after the first look can only be locked
		// after the item, against the order (MarkBought locks the entry,
		// then the item). When someone holds it, step back (the savepoint
		// lets go of the item) and start over, taking it first this time.
		for range 5 {
			sp, err := tx.Begin(ctx)
			if err != nil {
				return err
			}
			listTrashID, err = archiveItem(ctx, sp, id, version)
			if errors.Is(err, errEntryBusy) {
				if err := sp.Rollback(ctx); err != nil {
					return err
				}
				continue
			}
			if err != nil {
				return err
			}
			return sp.Commit(ctx)
		}
		return &ConflictError{Field: "form", Message: "Its shopping list entry is being changed right now. Try again."}
	})
	return listTrashID, err
}

// errEntryBusy says the item's shopping list entry appeared after the
// archive's first look and is locked by someone else.
var errEntryBusy = errors.New("shopping list entry busy")

func archiveItem(ctx context.Context, tx pgx.Tx, id int64, version int) (int64, error) {
	// The entry before the item, like MarkBought, so the two can't deadlock.
	var locked int64
	err := tx.QueryRow(ctx, `SELECT id FROM shopping_entries WHERE item_id = $1 FOR UPDATE`, id).Scan(&locked)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	// Archiving changes the item's page: a new version.
	tag, err := tx.Exec(ctx, `UPDATE items SET version = version + 1, updated_at = now(), archived_at = COALESCE(archived_at, now())
		WHERE id = $1 AND version = $2`, id, version)
	if err := versionedUpdate(ctx, tx, tag, err, WhatItem, id); err != nil {
		return 0, err
	}
	// Looked up again under the item's lock: an AddShopping that held the
	// item has committed its entry by now, and none can be added until
	// this commits. NOWAIT: a new entry comes after the item, and one being
	// ticked off right now waits for the item (see ArchiveItem).
	var entryID int64
	err = tx.QueryRow(ctx, `SELECT id FROM shopping_entries WHERE item_id = $1 FOR UPDATE NOWAIT`, id).Scan(&entryID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return 0, nil
	case isLockNotAvailable(err):
		return 0, errEntryBusy
	case err != nil:
		return 0, err
	}
	listTrashID, err := trashShopping(ctx, tx, entryID, "")
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM shopping_entries WHERE id = $1`, entryID)
	return listTrashID, err
}

// RestoreItem brings an archived item back. An item changed since
// version fails with a *StaleError.
func (s *Store) RestoreItem(ctx context.Context, id int64, version int) error {
	// Restoring changes the item's page: a new version.
	tag, err := s.pool.Exec(ctx, `UPDATE items SET version = version + 1, updated_at = now(), archived_at = NULL WHERE id = $1 AND version = $2`, id, version)
	return versionedUpdate(ctx, s.pool, tag, err, WhatItem, id)
}

// Categories returns the distinct categories in use, plus common defaults.
func (s *Store) Categories(ctx context.Context) ([]string, error) {
	return s.suggestions(ctx, categorySpellings)
}

// Brands returns the distinct brands in use across items and SKUs.
func (s *Store) Brands(ctx context.Context) ([]string, error) {
	return s.suggestions(ctx, brandSpellings)
}

// Locations returns the distinct storage locations in use.
func (s *Store) Locations(ctx context.Context) ([]string, error) {
	return s.suggestions(ctx, locationSpellings)
}
