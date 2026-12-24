package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// shoppingSelect reads an entry with the vehicles it is for: its item's
// tags, and the active vehicles whose active kits use the item (as ListKits
// lists them by default). stock.ShoppingEntry.For decides from them.
const shoppingSelect = `
SELECT e.id, e.version, e.item_id, COALESCE(i.brand, ''), COALESCE(i.name, ''), COALESCE(i.unit, e.unit),
       COALESCE(CASE WHEN e.item_id IS NULL THEN e.shown_in ELSE i.shown_in END, ''),
       ARRAY(SELECT iv.vehicle_id FROM item_vehicles iv WHERE iv.item_id = e.item_id ORDER BY 1),
       ARRAY(SELECT DISTINCT k.vehicle_id FROM service_kit_lines kl
             JOIN service_kits k ON k.id = kl.kit_id
             JOIN vehicles v ON v.id = k.vehicle_id
             WHERE kl.item_id = e.item_id AND k.archived_at IS NULL AND v.archived_at IS NULL ORDER BY 1),
       e.free_text, e.quantity, e.note, e.created_at
FROM shopping_entries e
LEFT JOIN items i ON i.id = e.item_id`

func scanShopping(row pgx.Row) (stock.ShoppingEntry, error) {
	var e stock.ShoppingEntry
	var brand, name string
	err := row.Scan(&e.ID, &e.Version, &e.ItemID, &brand, &name, &e.ItemUnit, &e.ItemShown, &e.ItemVehicleIDs, &e.KitVehicleIDs,
		&e.FreeText, &e.Quantity, &e.Note, &e.CreatedAt)
	if name != "" {
		e.ItemName = displayName(brand, name)
	}
	return e, err
}

// ListShopping returns the shopping list, oldest first.
func (s *Store) ListShopping(ctx context.Context) ([]stock.ShoppingEntry, error) {
	rows, err := s.pool.Query(ctx, shoppingSelect+" ORDER BY e.created_at, e.id")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (stock.ShoppingEntry, error) { return scanShopping(r) })
}

// GetShopping returns one shopping list entry.
func (s *Store) GetShopping(ctx context.Context, id int64) (stock.ShoppingEntry, error) {
	e, err := scanShopping(s.pool.QueryRow(ctx, shoppingSelect+" WHERE e.id = $1", id))
	return e, notFound(err)
}

// AddShopping adds an entry. Adding an item that is already on the list
// increases the quantity of the existing entry instead. Missing and
// archived items are refused with ErrNotFound. For an item, in.Unit (when
// set) is the unit its quantity was read in: one the item no longer has,
// or an amount its unit can't hold, is refused with stock.Errors.
func (s *Store) AddShopping(ctx context.Context, in stock.ShoppingInput) (int64, error) {
	var id int64
	// The list is where its forms return to, whatever became of the entry.
	err := s.inFormTx(ctx, in.FormKey, "", &id, func(tx pgx.Tx) error {
		if in.ItemID != nil {
			// The item's entry before the item, like MarkBought, so the two
			// can't deadlock.
			if _, err := tx.Exec(ctx, `SELECT id FROM shopping_entries WHERE item_id = $1 FOR UPDATE`, *in.ItemID); err != nil {
				return err
			}
			// FOR SHARE: an item being archived right now waits, or is seen
			// archived, so it can't end up back on the list; and its unit
			// can't change until this commits.
			var archived bool
			var unit stock.Unit
			err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL, unit FROM items WHERE id = $1 FOR SHARE`, *in.ItemID).Scan(&archived, &unit)
			if err != nil {
				return notFound(err)
			}
			if archived {
				return ErrNotFound
			}
			// The unit read under the lock, like EnsureShopping: the amount
			// was read in the unit the page showed.
			if in.Quantity != nil {
				if in.Unit != "" && in.Unit != unit {
					return stock.Errors{"quantity": "The item's unit was changed meanwhile. Check the amount and add it again."}
				}
				if err := stock.CheckQuantity(*in.Quantity, unit); err != nil {
					return stock.Errors{"quantity": err.Error()}
				}
			}
			in.Unit = unit
			in.Shown = "" // it reads in its item's unit
		} else if in.Unit == "" {
			in.Unit = stock.UnitPiece
		}
		// Adding to an entry changes what its Bought form shows: a new version.
		err := tx.QueryRow(ctx, `
			INSERT INTO shopping_entries (item_id, free_text, quantity, unit, shown_in, note) VALUES ($1, $2, $3, $4, NULLIF($7, ''), $5)
			ON CONFLICT (item_id) WHERE item_id IS NOT NULL DO UPDATE
			SET version = shopping_entries.version + 1,
			    quantity = CASE WHEN shopping_entries.quantity IS NULL OR excluded.quantity IS NULL
			                    THEN COALESCE(excluded.quantity, shopping_entries.quantity)
			                    ELSE LEAST(shopping_entries.quantity + excluded.quantity, $6) END,
			    note = CASE WHEN excluded.note = '' OR `+noteHas("shopping_entries.note", "excluded.note")+` THEN shopping_entries.note
			                WHEN shopping_entries.note = '' THEN excluded.note
			                ELSE shopping_entries.note || '`+stock.NoteSep+`' || excluded.note END
			RETURNING id`,
			in.ItemID, in.FreeText, in.Quantity, in.Unit, in.Note, stock.MaxQuantity, in.Shown).Scan(&id)
		if err != nil {
			return err
		}
		return tidyShoppingNote(ctx, tx, id)
	})
	return id, err
}

// ListChange is what EnsureShopping did to the shopping list.
type ListChange int

// ListChange values.
const (
	ListUnchanged ListChange = iota // the entry asks for as much already
	ListAdded                       // a new entry
	ListRaised                      // the entry there asks for more now
)

// EnsureShopping puts an item on the list with at least qty, without
// adding up (used for kit shortfalls and low stock suggestions), and
// reports what that did to the list. Missing and archived items are refused with
// ErrNotFound, and an amount the item's unit can't hold (fractional
// pieces, finer than 0.01 ml or g) with stock.Errors.
func (s *Store) EnsureShopping(ctx context.Context, itemID int64, qty float64, note string) (change ListChange, err error) {
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		// Entry, then item, like AddShopping; FOR SHARE keeps the item from
		// being archived meanwhile.
		if _, err := tx.Exec(ctx, `SELECT id FROM shopping_entries WHERE item_id = $1 FOR UPDATE`, itemID); err != nil {
			return err
		}
		var archived bool
		var unit stock.Unit
		if err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL, unit FROM items WHERE id = $1 FOR SHARE`, itemID).Scan(&archived, &unit); err != nil {
			return notFound(err)
		}
		if archived {
			return ErrNotFound
		}
		// The unit read under the lock: the amount came from a hidden field.
		if err := stock.CheckQuantity(qty, unit); err != nil {
			return stock.Errors{"quantity": err.Error()}
		}
		// A new version when the entry changes, like AddShopping.
		var id int64
		var version int
		err := tx.QueryRow(ctx, `
			INSERT INTO shopping_entries (item_id, quantity, note) VALUES ($1, $2, $3)
			ON CONFLICT (item_id) WHERE item_id IS NOT NULL DO UPDATE
			SET version = shopping_entries.version + 1,
			    quantity = excluded.quantity,
			    note = CASE WHEN excluded.note = '' OR `+noteHas("shopping_entries.note", "excluded.note")+` THEN shopping_entries.note
			                WHEN shopping_entries.note = '' THEN excluded.note
			                ELSE shopping_entries.note || '`+stock.NoteSep+`' || excluded.note END
			WHERE shopping_entries.quantity IS NULL OR shopping_entries.quantity < excluded.quantity
			RETURNING id, version`,
			itemID, qty, note).Scan(&id, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // nothing written: the entry already asks for as much
		}
		if err != nil {
			return err
		}
		if change = ListRaised; version == 1 {
			change = ListAdded
		}
		return tidyShoppingNote(ctx, tx, id)
	})
	return change, err
}

// tidyShoppingNote says once in an entry's note what it is short for, after
// a reason was added to those there (stock.TidyShortNotes). The entry was
// written in this transaction: it is locked, and has its new version.
func tidyShoppingNote(ctx context.Context, tx pgx.Tx, id int64) error {
	var note string
	if err := tx.QueryRow(ctx, `SELECT note FROM shopping_entries WHERE id = $1`, id).Scan(&note); err != nil {
		return err
	}
	if !strings.Contains(note, stock.NoteSep) {
		return nil // one reason at most
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT name FROM service_kits`)
	if err != nil {
		return err
	}
	kits, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	tidy := stock.TidyShortNotes(note, kits)
	if tidy == note {
		return nil
	}
	_, err = tx.Exec(ctx, `UPDATE shopping_entries SET note = $2 WHERE id = $1`, id, tidy)
	return err
}

// DeleteShopping removes an entry. An entry changed since version fails
// with a *StaleError.
func (s *Store) DeleteShopping(ctx context.Context, id int64, version int) (trashID int64, err error) {
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		trashID, err = trashShopping(ctx, tx, id, "")
		if errors.Is(err, ErrNotFound) {
			return goneError(ctx, tx, WhatShopping, id)
		}
		if err != nil {
			return err
		}
		// The delete locks the entry and checks its version; one changed
		// since the snapshot rolls the snapshot back too.
		tag, err := tx.Exec(ctx, `DELETE FROM shopping_entries WHERE id = $1 AND version = $2`, id, version)
		return versionedUpdate(ctx, tx, tag, err, WhatShopping, id)
	})
	return trashID, err
}

// trashShopping puts a snapshot of a shopping list entry in the trash.
// detail says why it left the list, when it wasn't removed.
func trashShopping(ctx context.Context, tx pgx.Tx, id int64, detail string) (int64, error) {
	title, err := shoppingTitle(ctx, tx, id)
	if err != nil {
		return 0, notFound(err)
	}
	p, err := snapshot(ctx, tx, id, [2]string{"shopping_entries", "id"})
	if err != nil {
		return 0, err
	}
	return putTrash(ctx, tx, TrashShopping, trashLabel("Shopping list", title, detail), p)
}

// shoppingTitle is what an entry asks for: its item's name, or its text.
func shoppingTitle(ctx context.Context, tx pgx.Tx, id int64) (string, error) {
	var brand, name string
	err := tx.QueryRow(ctx, `
		SELECT COALESCE(i.brand, ''), COALESCE(i.name, e.free_text)
		FROM shopping_entries e LEFT JOIN items i ON i.id = e.item_id WHERE e.id = $1`, id).Scan(&brand, &name)
	return displayName(brand, name), err
}

// noteHas is SQL for whether an entry's note has the note add as a whole
// part (stock.NoteSep between them), not inside another's words.
func noteHas(note, add string) string {
	const sep = "'" + stock.NoteSep + "'"
	return "strpos(" + sep + " || " + note + " || " + sep + ", " + sep + " || " + add + " || " + sep + ") > 0"
}

// MarkBought ticks an entry off the list. For entries linked to an item,
// the purchase is recorded as a stock movement in the same transaction
// (purchase.ItemID is filled in from the entry). When less was bought than
// the entry asks for, the entry stays on the list with the rest; left is
// that remaining quantity (0 when the entry was removed). An entry changed
// since version fails with a *StaleError. The purchase's FormKey is the
// Bought form's one-time key; undoing the purchase frees it.
func (s *Store) MarkBought(ctx context.Context, id int64, version int, purchase *stock.MovementInput) (left float64, trashID int64, err error) {
	var key string
	if purchase != nil {
		key = purchase.FormKey
	}
	err = s.inFormTx(ctx, key, "", nil, func(tx pgx.Tx) error {
		var itemID *int64
		var qty *float64
		var have int
		err := tx.QueryRow(ctx, `SELECT version, item_id, quantity FROM shopping_entries WHERE id = $1 FOR UPDATE`, id).Scan(&have, &itemID, &qty)
		if err := lockedVersion(ctx, tx, err, have, version, WhatShopping, id); err != nil {
			return err
		}
		// The entry as it was, so ticking it off can be undone.
		before, err := snapshotRows(ctx, tx, "shopping_entries", "id = $1", id)
		if err != nil {
			return err
		}
		if itemID != nil && purchase != nil {
			in := *purchase
			in.ItemID = *itemID
			in.Kind = stock.MoveBought
			if errs := in.Validate(); errs.Any() {
				return errs
			}
			// Rounded like applyMovement rounds it, so left matches what was
			// recorded.
			in.Delta = stock.RoundQty(in.Delta)
			// Its best-before date replaces the item's: undoing it puts the
			// one before back.
			var expires *boughtExpiry
			if in.ExpiresOn != nil {
				expires = &boughtExpiry{Set: *in.ExpiresOn}
				if err := tx.QueryRow(ctx, `SELECT expires_on FROM items WHERE id = $1 FOR NO KEY UPDATE`, in.ItemID).Scan(&expires.Was); err != nil {
					return notFound(err)
				}
			}
			movementID, err := applyStockChange(ctx, tx, in)
			if err != nil {
				return err
			}
			if qty != nil {
				left = stock.RoundQty(*qty - in.Delta)
			}
			var covered *float64
			if qty != nil {
				c := min(*qty, in.Delta)
				covered = &c
			}
			if trashID, err = putBought(ctx, tx, id, before, movementID, covered, expires, in.FormKey); err != nil {
				return err
			}
		} else if trashID, err = trashShopping(ctx, tx, id, stock.TrashTickedOff); err != nil {
			return err
		}
		if left > 0 {
			// What is left to buy is new: a new version.
			_, err := tx.Exec(ctx, `UPDATE shopping_entries SET version = version + 1, quantity = $2 WHERE id = $1`, id, left)
			return err
		}
		left = 0
		_, err = tx.Exec(ctx, `DELETE FROM shopping_entries WHERE id = $1`, id)
		return err
	})
	if err != nil {
		return 0, 0, err
	}
	return left, trashID, nil
}

// boughtExpiry is an item's best-before date before a purchase and the one
// the purchase set.
type boughtExpiry struct {
	Was *time.Time `json:"was"`
	Set time.Time  `json:"set"`
}

// putBought records a purchase made by ticking an entry off, with the
// entry as it was before, so it can be undone, how much of what the entry
// asked for it covered (nil when it asked for no amount), the
// best-before date it changed (nil for none), and the key of the form that
// made it, which undoing it frees.
func putBought(ctx context.Context, tx pgx.Tx, entryID int64, before json.RawMessage, movementID int64, covered *float64, expires *boughtExpiry, formKey string) (int64, error) {
	title, err := shoppingTitle(ctx, tx, entryID)
	if err != nil {
		return 0, err
	}
	m, _ := json.Marshal(movementID)
	c, _ := json.Marshal(covered)
	p := trashPayload{"shopping_entries": before, "movement_id": m, "covered": c}
	if expires != nil {
		p["expires"], _ = json.Marshal(expires)
	}
	if formKey != "" {
		p["form_key"], _ = json.Marshal(formKey)
	}
	return putTrash(ctx, tx, TrashBought, trashLabel("Shopping list", title, stock.TrashBoughtWhy), p)
}

// ItemsNamed returns the items, archived ones included, whose name or
// "brand name" is text (ignoring case and surrounding spaces): candidates
// for a free-text entry that is already in stock.
func (s *Store) ItemsNamed(ctx context.Context, text string) ([]stock.Item, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id FROM items
		WHERE lower(btrim(name)) = lower(btrim($1)) OR lower(btrim(brand || ' ' || name)) = lower(btrim($1))
		ORDER BY archived_at IS NOT NULL, id`, text)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return s.ListItems(ctx, ItemFilter{IDs: ids})
}

// LinkShopping turns a free-text entry into an entry for an existing item,
// restoring the item if it was archived, and returns the entry to mark
// bought. If the item is on the list already, the free-text entry is
// merged into that one. Its text joins the note, unless it is just the
// item's name. A quantity in another unit than the item's is dropped
// (dropped reports it). ErrNotFound means the entry is gone or
// already linked, or the item is gone. An entry changed since version
// fails with a *StaleError.
func (s *Store) LinkShopping(ctx context.Context, entryID int64, version int, itemID int64) (id int64, dropped bool, err error) {
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		var linked *int64
		var unit stock.Unit
		var qty *float64
		var text, note string
		var have int
		err := tx.QueryRow(ctx, `SELECT version, item_id, free_text, quantity, unit, note FROM shopping_entries WHERE id = $1 FOR UPDATE`, entryID).
			Scan(&have, &linked, &text, &qty, &unit, &note)
		if err := lockedVersion(ctx, tx, err, have, version, WhatShopping, entryID); err != nil {
			return err
		}
		if linked != nil {
			return ErrNotFound
		}
		// Lock the item's own entry before the item, like MarkBought, so the
		// two can't deadlock.
		err = tx.QueryRow(ctx, `SELECT id FROM shopping_entries WHERE item_id = $1 FOR UPDATE`, itemID).Scan(&id)
		merge := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var itemUnit stock.Unit
		var brand, name string
		if err := tx.QueryRow(ctx, `SELECT unit, brand, name FROM items WHERE id = $1 FOR NO KEY UPDATE`, itemID).Scan(&itemUnit, &brand, &name); err != nil {
			return notFound(err)
		}
		// The text said what to buy: unless it is just the item's name, keep
		// it in the note, as adding an item with text does.
		if !stock.NamesItem(text, brand, name) {
			note = strings.TrimSuffix(text+stock.NoteSep+note, stock.NoteSep)
		}
		// Looked up again under the item's lock, like ArchiveItem: locking
		// an entry that wasn't there yet locked nothing, and an AddShopping
		// or EnsureShopping that held the item has committed its entry by
		// now (it can't add one while this holds the item). NOWAIT: this
		// entry comes after the item, against the usual order, so one that
		// is being ticked off right now (MarkBought holds it and waits for
		// the item) is refused instead of deadlocking.
		if !merge {
			err = tx.QueryRow(ctx, `SELECT id FROM shopping_entries WHERE item_id = $1 FOR UPDATE NOWAIT`, itemID).Scan(&id)
			switch {
			case err == nil:
				merge = true
			case isLockNotAvailable(err):
				return &ConflictError{Field: "form", Message: "The shopping list changed meanwhile. Try again."}
			case !errors.Is(err, pgx.ErrNoRows):
				return err
			}
		}
		// Un-archiving changes the item's page: a new version, only then.
		if _, err := tx.Exec(ctx, `UPDATE items SET version = version + 1, updated_at = now(), archived_at = NULL WHERE id = $1 AND archived_at IS NOT NULL`,
			itemID); err != nil {
			return err
		}
		if itemUnit != unit && qty != nil {
			qty, dropped = nil, true
		}
		if !merge {
			id = entryID
			// It is another entry now: a new version.
			// Linked, it reads in its item's unit: its own goes.
			_, err = tx.Exec(ctx, `UPDATE shopping_entries SET version = version + 1, item_id = $2, free_text = '', quantity = $3, unit = $4,
				shown_in = NULL, note = $5
				WHERE id = $1`, entryID, itemID, qty, itemUnit, note)
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM shopping_entries WHERE id = $1`, entryID); err != nil {
			return err
		}
		// The merged entry asks for more: a new version.
		_, err = tx.Exec(ctx, `
			UPDATE shopping_entries SET
			  version = version + 1,
			  quantity = CASE WHEN quantity IS NULL OR $2::numeric IS NULL THEN COALESCE($2, quantity)
			                  ELSE LEAST(quantity + $2, $4) END,
			  note = CASE WHEN $3 = '' OR `+noteHas("note", "$3")+` THEN note WHEN note = '' THEN $3 ELSE note || '`+stock.NoteSep+`' || $3 END
			WHERE id = $1`, id, qty, note, stock.MaxQuantity)
		if err != nil {
			return err
		}
		return tidyShoppingNote(ctx, tx, id)
	})
	return id, dropped, err
}
