package store

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sunny-azu-red/pitbox-app/internal/stock"
)

// Deleted things go to the trash: a JSON snapshot of their rows, written in
// the same transaction as the delete and kept until the trash is emptied.
// Restoring puts the rows back with their original ids, so links to them
// work again, and redoes their effect in stock (and the odometer) under the
// same rules as when they were made: it fails rather than leave less than
// nothing in stock. Like DeleteService, a restore changes movements
// together with their effect, so the ledger still adds up.

// Trash kinds.
const (
	TrashService  = "service"
	TrashKit      = "kit"
	TrashMovement = "movement"
	TrashShopping = "shopping"
	TrashItem     = "item"
	TrashVehicle  = "vehicle"
	TrashPhoto    = "photo"
	TrashBought   = "bought"
)

// trashPayload maps table names to snapshots of their rows, plus extra
// values (such as the movement a purchase created).
type trashPayload map[string]json.RawMessage

// snapshotRows returns the rows of table matching where as a JSON array.
// table and where come from this package, never from input.
func snapshotRows(ctx context.Context, tx pgx.Tx, table, where string, args ...any) (json.RawMessage, error) {
	var raw string
	err := tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(t)), '[]'::jsonb)::text FROM `+table+` t WHERE `+where, args...).Scan(&raw)
	return json.RawMessage(raw), err
}

// snapshot takes the rows of several tables matching one id, for a trash
// payload: each entry is a table and the column holding the id.
func snapshot(ctx context.Context, tx pgx.Tx, id int64, tables ...[2]string) (trashPayload, error) {
	p := trashPayload{}
	for _, t := range tables {
		rows, err := snapshotRows(ctx, tx, t[0], t[1]+" = $1", id)
		if err != nil {
			return nil, err
		}
		p[t[0]] = rows
	}
	return p, nil
}

// putTrash records a deleted thing and returns its trash id.
func putTrash(ctx context.Context, tx pgx.Tx, kind, label string, p trashPayload) (int64, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO trash (kind, label, payload) VALUES ($1, $2, $3::jsonb) RETURNING id`,
		kind, label, string(b)).Scan(&id)
	return id, err
}

// restoreRows inserts snapshot rows back into table with their ids. Only
// the columns in the snapshot are set, so columns added since get their
// defaults. A restored row of a versioned table comes back with a new
// version, so a form opened before it was deleted can't save over it, and
// its fields with a suggestion list take the spellings in use now
// (respell).
func restoreRows(ctx context.Context, tx pgx.Tx, table string, rows json.RawMessage) error {
	decoded, err := decodeRows(rows)
	if err != nil || len(decoded) == 0 {
		return err
	}
	if versioned(table) {
		for _, r := range decoded {
			r["version"] = json.Number(strconv.FormatInt(r.int64("version")+1, 10))
		}
		rows = encodeRows(decoded)
	}
	if cols := spelledColumns[table]; cols != nil {
		if err := respell(ctx, tx, decoded, cols); err != nil {
			return err
		}
		rows = encodeRows(decoded)
	}
	var cols []string
	for _, r := range decoded {
		for k := range r {
			if c := (pgx.Identifier{k}).Sanitize(); !slices.Contains(cols, c) {
				cols = append(cols, c)
			}
		}
	}
	list := strings.Join(cols, ", ")
	_, err = tx.Exec(ctx, `INSERT INTO `+table+` (`+list+`) OVERRIDING SYSTEM VALUE
		SELECT `+list+` FROM jsonb_populate_recordset(NULL::`+table+`, $1::jsonb)`, string(rows))
	return err
}

// spelledColumns are each table's columns with a suggestion list
// (spellings.go), which Undo spells as a save does.
var spelledColumns = map[string][]struct{ col, spellings string }{
	"items":           {{"brand", brandSpellings}, {"category", categorySpellings}, {"location", locationSpellings}},
	"item_skus":       {{"brand", brandSpellings}},
	"stock_movements": {{"supplier", supplierSpellings}},
	"vehicles":        {{"make", makeSpellings}, {"model", modelSpellings}},
	"service_kits":    {{"name", kitNameSpellings}},
	"service_records": {{"workshop", serviceWorkshopSpellings}, {"title", serviceTitleSpellings}},
}

// respell gives rows' spelled columns the spellings in use now, ignoring
// case (spell): a "moto24" brought back beside a "Moto24" saved since
// comes back as "Moto24", so no name is in the lists twice. Rows of one
// Undo agree with each other too (an item's SKUs, its stock changes).
// A snapshot without the column (from before it existed) is left
// to its default.
func respell(ctx context.Context, q queryRower, rows []snapshotRow, cols []struct{ col, spellings string }) error {
	for _, c := range cols {
		var seen []string
		for _, r := range rows {
			text, ok := r[c.col].(string)
			if !ok || strings.TrimSpace(text) == "" {
				continue
			}
			if j := slices.IndexFunc(seen, func(s string) bool { return strings.EqualFold(s, text) }); j >= 0 {
				r[c.col] = seen[j]
				continue
			}
			v, err := spell(ctx, q, c.spellings, 0, "", text)
			if err != nil {
				return err
			}
			r[c.col] = v
			seen = append(seen, v)
		}
	}
	return nil
}

// snapshotRow is one decoded row of a snapshot. Numbers stay json.Number,
// so nothing loses precision on the way back.
type snapshotRow map[string]any

func decodeRows(raw json.RawMessage) ([]snapshotRow, error) {
	var rows []snapshotRow
	if len(raw) == 0 {
		return nil, nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	return rows, d.Decode(&rows)
}

func encodeRows(rows []snapshotRow) json.RawMessage {
	if len(rows) == 0 {
		return json.RawMessage("[]")
	}
	b, _ := json.Marshal(rows)
	return b
}

// int64, float and string read a column, giving the zero value for a null
// or missing one.
func (r snapshotRow) int64(col string) int64 {
	n, _ := r[col].(json.Number)
	v, _ := n.Int64()
	return v
}

func (r snapshotRow) float(col string) float64 {
	n, _ := r[col].(json.Number)
	v, _ := n.Float64()
	return v
}

func (r snapshotRow) string(col string) string {
	s, _ := r[col].(string)
	return s
}

// inTrash matches a payload holding a row of table $1 whose column $2 is
// $3, in the containment form trash_payload_idx can serve.
const inTrash = `jsonb_build_object($1::text, jsonb_build_array(jsonb_build_object($2::text, $3::bigint)))`

// needRow checks that row id of table (items, vehicles or service_kits)
// exists. One that is in the trash must be restored first, so nothing is
// lost by restoring in the "wrong" order: that is a *ConflictError naming
// it. One deleted for good reports gone, for the caller to drop the link
// or refuse.
func needRow(ctx context.Context, tx pgx.Tx, table string, id int64) (gone bool, err error) {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+table+` WHERE id = $1)`, id).Scan(&exists); err != nil {
		return false, err
	}
	if exists {
		return false, nil
	}
	var label string
	err = tx.QueryRow(ctx, `
		SELECT label FROM trash WHERE payload @> `+inTrash+`
		ORDER BY id DESC LIMIT 1`, table, "id", id).Scan(&label)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	// "Item: Brake Pads" reads "its item Brake Pads …", like the other
	// reasons a restore gives ("its item is archived; restore it first.").
	what, name, _ := strings.Cut(label, ": ")
	return false, &ConflictError{Field: "form", Message: "its " + strings.ToLower(what) + " " + name + " is in the trash; restore it first."}
}

// needRows is needRow for a row everything else depends on: gone for good
// is a *ConflictError too.
func needRows(ctx context.Context, tx pgx.Tx, table string, ids []int64, what string) error {
	for _, id := range ids {
		gone, err := needRow(ctx, tx, table, id)
		if err != nil {
			return err
		}
		if gone {
			return &ConflictError{Field: "form", Message: what + " has been permanently deleted."}
		}
	}
	return nil
}

// linked keeps the rows whose col refers to a row of table. Links to rows
// deleted for good are dropped and counted in *dropped; one to a row in
// the trash stops the restore until that row is restored (see needRow).
func linked(ctx context.Context, tx pgx.Tx, rows []snapshotRow, col, table string, dropped *int) ([]snapshotRow, error) {
	var out []snapshotRow
	for _, r := range rows {
		gone, err := needRow(ctx, tx, table, r.int64(col))
		if err != nil {
			return nil, err
		}
		if gone {
			*dropped++
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

// adjustStock changes an item's quantity by delta, refusing to leave less
// than nothing or more than the maximum. The caller holds the item's lock
// and records the matching movement, so the ledger adds up.
func adjustStock(ctx context.Context, tx pgx.Tx, itemID int64, delta float64) error {
	var qty float64
	var name, brand, shown string
	var unit stock.Unit
	if err := tx.QueryRow(ctx, `SELECT name, brand, unit, COALESCE(shown_in, ''), quantity FROM items WHERE id = $1 FOR NO KEY UPDATE`, itemID).
		Scan(&name, &brand, &unit, &shown, &qty); err != nil {
		return notFound(err)
	}
	next := stock.RoundQty(qty + delta)
	if next < 0 {
		return &InsufficientStockError{ItemID: itemID, ItemName: displayName(brand, name), Unit: unit, Shown: shown, Have: qty, Need: -delta}
	}
	if next > stock.MaxQuantity {
		return &ConflictError{Field: "form", Message: displayName(brand, name) + " would have more than " + stock.FormatQuantity(stock.MaxQuantity, unit) + "."}
	}
	// No new version, like applyMovement.
	_, err := tx.Exec(ctx, `UPDATE items SET quantity = $2, updated_at = now() WHERE id = $1`, itemID, next)
	return err
}

// lockItems locks items in id order, so restores can't deadlock with
// services or each other.
func lockItems(ctx context.Context, tx pgx.Tx, ids []int64) error {
	_, err := lockedItems(ctx, tx, ids)
	return err
}

// lockedItems is lockItems returning the ids it locked: an item deleted
// meanwhile is missing.
func lockedItems(ctx context.Context, tx pgx.Tx, ids []int64) ([]int64, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM items WHERE id = ANY($1) ORDER BY id FOR NO KEY UPDATE`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// lostItems explains items that needRows found but their lock didn't:
// deleted meanwhile, they are in the trash or gone for good (a
// *ConflictError naming them), rather than make the restore look gone.
func lostItems(ctx context.Context, tx pgx.Tx, ids []int64, what string) error {
	if err := needRows(ctx, tx, "items", ids, what); err != nil {
		return err
	}
	return &ConflictError{Field: "form", Message: what + " was changed meanwhile. Try again."}
}

// refuseArchived fails if any of the items is archived: stock changes come
// back only to items in use.
func refuseArchived(ctx context.Context, tx pgx.Tx, ids []int64) error {
	var brand, name string
	err := tx.QueryRow(ctx, `SELECT brand, name FROM items WHERE id = ANY($1) AND archived_at IS NOT NULL ORDER BY id LIMIT 1`, ids).
		Scan(&brand, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return archivedError(brand, name)
}

// takeMovements applies the stock effect of snapshot movements and puts
// them back. Every item that would go below zero is reported at once.
// Archived items are refused unless ofService: a service's parts move
// with it, as when it is edited or deleted.
func takeMovements(ctx context.Context, tx pgx.Tx, moves []snapshotRow, ofService bool) error {
	var ids []int64
	for _, m := range moves {
		ids = append(ids, m.int64("item_id"))
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if err := needRows(ctx, tx, "items", ids, "an item it used"); err != nil {
		return err
	}
	locked, err := lockedItems(ctx, tx, ids)
	if err != nil {
		return err
	}
	if len(locked) < len(ids) {
		var lost []int64
		for _, id := range ids {
			if !slices.Contains(locked, id) {
				lost = append(lost, id)
			}
		}
		return lostItems(ctx, tx, lost, "an item it used")
	}
	if !ofService {
		if err := refuseArchived(ctx, tx, ids); err != nil {
			return err
		}
	}
	var shorts ShortPartsError
	for _, m := range moves {
		err := adjustStock(ctx, tx, m.int64("item_id"), m.float("delta"))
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
	return restoreRows(ctx, tx, "stock_movements", encodeRows(moves))
}

// ListTrash returns what can be restored, newest first.
func (s *Store) ListTrash(ctx context.Context) ([]stock.TrashEntry, error) {
	rows, err := s.pool.Query(ctx, `SELECT t.id, t.kind, t.deleted_at, `+labelSQL+` FROM `+labelFrom+` ORDER BY t.deleted_at DESC, t.id DESC`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (stock.TrashEntry, error) {
		var e stock.TrashEntry
		var l storedLabel
		err := r.Scan(append([]any{&e.ID, &e.Kind, &e.DeletedAt}, l.dest()...)...)
		e.Label = l.text()
		return e, err
	})
}

// TrashThumb returns the thumbnail of a photo in the trash, from its
// snapshot, so the trash page can tell several photos of one item apart.
// A trash entry never changes, so the result can be cached for good.
func (s *Store) TrashThumb(ctx context.Context, id int64) (Photo, error) {
	var p Photo
	var thumb string
	err := s.pool.QueryRow(ctx, `
		SELECT ph ->> 'content_type', ph ->> 'thumb', t.deleted_at
		FROM trash t, jsonb_array_elements(t.payload -> 'item_photos') ph
		WHERE t.id = $1 AND t.kind = $2 LIMIT 1`, id, TrashPhoto).
		Scan(&p.ContentType, &thumb, &p.UpdatedAt)
	if err != nil {
		return p, notFound(err)
	}
	// to_jsonb writes bytea as "\x" and hex digits.
	p.Data, err = decodeHexBytea(thumb)
	return p, err
}

// decodeHexBytea reads bytea in Postgres' hex output format.
func decodeHexBytea(s string) ([]byte, error) {
	if !strings.HasPrefix(s, `\x`) {
		return nil, fmt.Errorf("bytea %.10q is not in hex format", s)
	}
	return hex.DecodeString(s[2:])
}

// CountTrash counts what can be restored.
func (s *Store) CountTrash(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM trash`).Scan(&n)
	return n, err
}

// hardLinks are the columns that tie a trash entry to an item or vehicle
// it can't be restored without (kit lines and tags are dropped instead).
var hardLinks = map[string][][2]string{
	"items":    {{"stock_movements", "item_id"}, {"item_photos", "item_id"}, {"shopping_entries", "item_id"}},
	"vehicles": {{"service_records", "vehicle_id"}, {"service_kits", "vehicle_id"}},
}

// GetTrash returns a trash entry, for messages.
func (s *Store) GetTrash(ctx context.Context, id int64) (stock.TrashEntry, error) {
	var e stock.TrashEntry
	var l storedLabel
	err := s.pool.QueryRow(ctx, `SELECT t.id, t.kind, t.deleted_at, `+labelSQL+` FROM `+labelFrom+` WHERE t.id = $1`, id).
		Scan(append([]any{&e.ID, &e.Kind, &e.DeletedAt}, l.dest()...)...)
	e.Label = l.text()
	return e, notFound(err)
}

// PurgeTrash deletes one entry for good, together with the entries that
// could only be restored with it: purging an item takes its deleted stock
// changes and shopping list entries along, a vehicle its deleted services and
// kits. others counts those. Only items and vehicles are needed that way,
// so one level is all there is.
//
// The entry and those that go along are locked in id order before any is
// deleted, as EmptyTrash locks, so the two can't deadlock.
func (s *Store) PurgeTrash(ctx context.Context, id int64) (others int, err error) {
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		var raw string
		if err := tx.QueryRow(ctx, `SELECT payload::text FROM trash WHERE id = $1`, id).Scan(&raw); err != nil {
			return notFound(err)
		}
		var p trashPayload
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			return err
		}
		// What goes along: payloads holding a row that refers to the
		// purged item or vehicle (no trash row changes which rows it holds, so this holds).
		var along []string
		var args []any
		for _, parent := range []string{"items", "vehicles"} {
			rows, err := decodeRows(p[parent])
			if err != nil {
				return err
			}
			for _, r := range rows {
				for _, link := range hardLinks[parent] {
					n := len(args)
					along = append(along, fmt.Sprintf(`payload @> jsonb_build_object($%d::text, jsonb_build_array(jsonb_build_object($%d::text, $%d::bigint)))`,
						n+2, n+3, n+4))
					args = append(args, link[0], link[1], r.int64("id"))
				}
			}
		}
		where := "id = $1"
		if len(along) > 0 {
			where += " OR " + strings.Join(along, " OR ")
		}
		rows, err := tx.Query(ctx, `SELECT id FROM trash WHERE `+where+` ORDER BY id FOR UPDATE`, append([]any{id}, args...)...)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		if !slices.Contains(ids, id) {
			return ErrNotFound // restored or purged meanwhile
		}
		others = len(ids) - 1
		_, err = tx.Exec(ctx, `DELETE FROM trash WHERE id = ANY($1)`, ids)
		return err
	})
	return others, err
}

// EmptyTrash deletes everything in the trash for good. It locks the rows
// in id order first, like PurgeTrash. n is how many there were.
func (s *Store) EmptyTrash(ctx context.Context) (n int64, err error) {
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT id FROM trash ORDER BY id FOR UPDATE`); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM trash`)
		n = tag.RowsAffected()
		return err
	})
	return n, err
}

// Restored says what a restore brought back: its kind and the id of the
// page to show (the item for a stock change or photo). Dropped counts the
// links it lost to things deleted for good since: kit lines and tags, or
// a service's kit. Replaced is the trash id of the photo a restored photo
// took the place of (0 when the item had none).
type Restored struct {
	Kind     string
	ID       int64
	Label    string
	Name     string             // a restored kit's or service's; for a photo, a stock change or a shopping list entry its item's, as named now
	Movement stock.MovementKind // a restored stock change's kind
	Dropped  int
	Replaced int64
}

// RestoreTrash puts a deleted thing back and removes it from the trash.
// Conflicts with what happened since (not enough stock, a name taken, the
// thing it belonged to deleted for good) fail with a clear error and leave
// everything as it was.
func (s *Store) RestoreTrash(ctx context.Context, id int64) (Restored, error) {
	var out Restored
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		var raw string
		var l storedLabel
		if err := tx.QueryRow(ctx, `SELECT t.kind, t.payload::text, `+labelSQL+` FROM `+labelFrom+` WHERE t.id = $1 FOR UPDATE OF t`, id).
			Scan(append([]any{&out.Kind, &raw}, l.dest()...)...); err != nil {
			return notFound(err)
		}
		out.Label = l.text()
		var p trashPayload
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			return err
		}
		var err error
		switch out.Kind {
		case TrashService:
			out.ID, err = restoreService(ctx, tx, p, &out.Dropped)
		case TrashKit:
			out.ID, err = restoreKit(ctx, tx, p, &out.Dropped)
		case TrashMovement:
			out.ID, out.Movement, out.Name, err = restoreMovement(ctx, tx, p)
		case TrashShopping:
			if out.ID, err = restoreShopping(ctx, tx, p); err == nil {
				out.Name, err = shoppingTitle(ctx, tx, out.ID)
			}
		case TrashItem:
			out.ID, err = restoreItem(ctx, tx, p, &out.Dropped)
		case TrashVehicle:
			out.ID, err = restoreVehicle(ctx, tx, p, &out.Dropped)
		case TrashPhoto:
			out.ID, out.Replaced, out.Name, err = restorePhoto(ctx, tx, p)
		case TrashBought:
			if out.ID, err = undoBought(ctx, tx, p); err == nil {
				out.Name, err = shoppingTitle(ctx, tx, out.ID)
			}
		default:
			err = fmt.Errorf("unknown trash kind %q", out.Kind)
		}
		if err != nil {
			return restoreConflict(err)
		}
		// Their names as they are back (restoreRows spells them).
		switch out.Kind {
		case TrashService:
			err = tx.QueryRow(ctx, `SELECT title FROM service_records WHERE id = $1`, out.ID).Scan(&out.Name)
		case TrashKit:
			err = tx.QueryRow(ctx, `SELECT name FROM service_kits WHERE id = $1`, out.ID).Scan(&out.Name)
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM trash WHERE id = $1`, id)
		return err
	})
	return out, err
}

// restoreConflict turns database errors of a restore into messages. Like
// every reason in this file they are read after "Can't restore: ", so they
// start with a small letter (or a name) and end with a full stop.
func restoreConflict(err error) error {
	switch {
	case isForeignKeyViolation(err):
		return &ConflictError{Field: "form", Message: "something it belonged to was permanently deleted."}
	case isUniqueViolation(err):
		return &ConflictError{Field: "form", Message: "something with the same name or place exists now."}
	}
	return err
}

func one(raw json.RawMessage) (snapshotRow, error) {
	rows, err := decodeRows(raw)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, fmt.Errorf("snapshot has %d rows, want 1", len(rows))
	}
	return rows[0], nil
}

func restoreService(ctx context.Context, tx pgx.Tx, p trashPayload, dropped *int) (int64, error) {
	rec, err := one(p["service_records"])
	if err != nil {
		return 0, err
	}
	vehicleID := rec.int64("vehicle_id")
	// The vehicle's lock before the kit and the parts, like every service
	// change, and before looking for it: one deleted meanwhile is then seen
	// gone, rather than fail the insert. An archived vehicle is fine:
	// bringing back a past service isn't new work.
	if _, _, err := lockVehicle(ctx, tx, vehicleID); err != nil && !errors.Is(err, ErrNotFound) {
		return 0, err
	}
	if err := needRows(ctx, tx, "vehicles", []int64{vehicleID}, "its vehicle"); err != nil {
		return 0, err
	}
	// Its reading must still fit between the services logged since.
	performed, err := time.Parse(time.DateOnly, rec.string("performed_on"))
	if err != nil {
		return 0, err
	}
	reading := int(rec.int64("odometer")) // every service has one (NOT NULL)
	moves, err := decodeRows(p["stock_movements"])
	if err != nil {
		return 0, err
	}
	in := stock.ServiceInput{VehicleID: vehicleID, PerformedOn: performed, Odometer: &reading}
	if err := checkServiceOdometer(ctx, tx, in, 0); err != nil {
		var refused *ConflictError
		if errors.As(err, &refused) { // a form's error, read here after "Can't restore: "
			refused.Message = strings.ToLower(refused.Message[:1]) + refused.Message[1:]
		}
		return 0, err
	}
	// A kit deleted for good since: keep the service without it. The kit
	// FOR SHARE after the vehicle, like logging a service with it, and
	// before looking for it, so it can't be deleted before the service is
	// back.
	if _, ok := rec["kit_id"].(json.Number); ok {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM service_kits WHERE id = $1 FOR SHARE`, rec.int64("kit_id")); err != nil {
			return 0, err
		}
		gone, err := needRow(ctx, tx, "service_kits", rec.int64("kit_id"))
		if err != nil {
			return 0, err
		}
		if gone {
			rec["kit_id"] = nil
			rec["kit_tier"] = string(stock.TierFull)
			*dropped++
		} else if stock.KitTier(rec.string("kit_tier")) == stock.TierBreakIn {
			// A kit has one break-in on a vehicle (store.checkKitTier): one
			// logged since this was deleted keeps it.
			var other bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM service_records WHERE kit_id = $1 AND vehicle_id = $2 AND kit_tier = 'break_in')`,
				rec.int64("kit_id"), rec.int64("vehicle_id")).Scan(&other); err != nil {
				return 0, err
			}
			if other {
				return 0, &ConflictError{Field: "form", Message: "its kit has a break-in again since. Make that one a full service first, then restore this one."}
			}
		} else if stock.KitTier(rec.string("kit_tier")) != stock.TierInspection {
			// The break-in is the kit's first service (store.checkKitTier):
			// one logged since, dated after this, keeps it. An inspection
			// has no place among the kit's services.
			var later bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM service_records WHERE kit_id = $1 AND vehicle_id = $2 AND kit_tier = 'break_in'
				AND (performed_on, odometer, id) > ($3::date, $4::integer, $5::bigint))`,
				rec.int64("kit_id"), vehicleID, performed, reading, rec.int64("id")).Scan(&later); err != nil {
				return 0, err
			}
			if later {
				return 0, &ConflictError{Field: "form", Message: "its kit has a break-in dated after it since. Delete that one or date it earlier first, then restore this one."}
			}
		}
	}
	if err := restoreRows(ctx, tx, "service_records", encodeRows([]snapshotRow{rec})); err != nil {
		return 0, err
	}
	if err := takeMovements(ctx, tx, moves, true); err != nil {
		return 0, err
	}
	id := rec.int64("id")
	return id, moveOdometer(ctx, tx, id, vehicleID, reading)
}

func restoreKit(ctx context.Context, tx pgx.Tx, p trashPayload, dropped *int) (int64, error) {
	kit, err := one(p["service_kits"])
	if err != nil {
		return 0, err
	}
	// The vehicle FOR SHARE before looking for it, so it can't be deleted
	// before the kit is back. An archived vehicle is fine: the kit comes
	// back as it was, and new services for that vehicle stay refused.
	vehicleID := kit.int64("vehicle_id")
	if _, err := tx.Exec(ctx, `SELECT 1 FROM vehicles WHERE id = $1 FOR SHARE`, vehicleID); err != nil {
		return 0, err
	}
	if err := needRows(ctx, tx, "vehicles", []int64{vehicleID}, "its vehicle"); err != nil {
		return 0, err
	}
	if err := restoreRows(ctx, tx, "service_kits", encodeRows([]snapshotRow{kit})); err != nil {
		return 0, err
	}
	lines, err := decodeRows(p["service_kit_lines"])
	if err != nil {
		return 0, err
	}
	// Hold the items FOR SHARE (in id order) before looking for them, like
	// saving a kit, so none is deleted or changes unit past the lines
	// coming back. Their units can't have changed while the lines were in
	// the trash (UpdateItem checks the trash too).
	ids := make([]int64, 0, len(lines))
	for _, l := range lines {
		ids = append(ids, l.int64("item_id"))
	}
	if _, err := shareItems(ctx, tx, ids); err != nil {
		return 0, err
	}
	if lines, err = linked(ctx, tx, lines, "item_id", "items", dropped); err != nil {
		return 0, err
	}
	return kit.int64("id"), restoreRows(ctx, tx, "service_kit_lines", encodeRows(lines))
}

func restoreMovement(ctx context.Context, tx pgx.Tx, p trashPayload) (itemID int64, kind stock.MovementKind, name string, err error) {
	m, err := one(p["stock_movements"])
	if err != nil {
		return 0, "", "", err
	}
	itemID = m.int64("item_id")
	if err := needRows(ctx, tx, "items", []int64{itemID}, "its item"); err != nil {
		return 0, "", "", err
	}
	if err := takeMovements(ctx, tx, []snapshotRow{m}, false); err != nil {
		return 0, "", "", err
	}
	var brand, item string
	if err := tx.QueryRow(ctx, `SELECT brand, name FROM items WHERE id = $1`, itemID).Scan(&brand, &item); err != nil {
		return 0, "", "", err
	}
	return itemID, stock.MovementKind(m.string("kind")), displayName(brand, item), nil
}

func restoreShopping(ctx context.Context, tx pgx.Tx, p trashPayload) (int64, error) {
	e, err := one(p["shopping_entries"])
	if err != nil {
		return 0, err
	}
	if item, ok := e["item_id"].(json.Number); ok {
		if err := needRows(ctx, tx, "items", []int64{e.int64("item_id")}, "its item"); err != nil {
			return 0, err
		}
		var archived bool
		err := tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM items WHERE id = $1 FOR SHARE`, item.String()).Scan(&archived)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, lostItems(ctx, tx, []int64{e.int64("item_id")}, "its item")
		}
		if err != nil {
			return 0, err
		}
		if archived {
			return 0, &ConflictError{Field: "form", Message: "its item is archived; restore it first."}
		}
		var listed bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM shopping_entries WHERE item_id = $1)`, item.String()).Scan(&listed); err != nil {
			return 0, err
		}
		if listed {
			return 0, &ConflictError{Field: "form", Message: "it is on the shopping list again."}
		}
	}
	return e.int64("id"), restoreRows(ctx, tx, "shopping_entries", encodeRows([]snapshotRow{e}))
}

func restoreItem(ctx context.Context, tx pgx.Tx, p trashPayload, dropped *int) (int64, error) {
	it, err := one(p["items"])
	if err != nil {
		return 0, err
	}
	// The item comes back with its quantity and the movements that add up
	// to it, so the ledger holds without redoing them.
	for _, table := range []string{"items", "item_skus", "item_photos", "stock_movements"} {
		if err := restoreRows(ctx, tx, table, p[table]); err != nil {
			return 0, err
		}
	}
	tags, err := decodeRows(p["item_vehicles"])
	if err != nil {
		return 0, err
	}
	if tags, err = linked(ctx, tx, tags, "vehicle_id", "vehicles", dropped); err != nil {
		return 0, err
	}
	if err := restoreRows(ctx, tx, "item_vehicles", encodeRows(tags)); err != nil {
		return 0, err
	}
	return it.int64("id"), restoreRows(ctx, tx, "shopping_entries", p["shopping_entries"])
}

func restoreVehicle(ctx context.Context, tx pgx.Tx, p trashPayload, dropped *int) (int64, error) {
	v, err := one(p["vehicles"])
	if err != nil {
		return 0, err
	}
	// A VIN another vehicle has taken since it was deleted: say which.
	if vin, _ := v["vin"].(string); vin != "" {
		var name string
		err := tx.QueryRow(ctx, `SELECT name FROM vehicles WHERE vin = $1`, vin).Scan(&name)
		if err == nil {
			return 0, &ConflictError{Field: "form", Message: fmt.Sprintf("%s has its VIN %s now; change it there first.", name, vin)}
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
	}
	if err := restoreRows(ctx, tx, "vehicles", encodeRows([]snapshotRow{v})); err != nil {
		if isUniqueViolationOf(err, "vehicles_vin_key") {
			return 0, &ConflictError{Field: "form", Message: fmt.Sprintf("another vehicle has its VIN %v now; change it there first.", v["vin"])}
		}
		if isUniqueViolation(err) {
			return 0, &ConflictError{Field: "form", Message: fmt.Sprintf("a vehicle named %v exists now; rename it first.", v["name"])}
		}
		return 0, err
	}
	tags, err := decodeRows(p["item_vehicles"])
	if err != nil {
		return 0, err
	}
	// The tagged items after the vehicle and before looking for them, in id
	// order: none can be deleted between the look and its tag coming back.
	ids := make([]int64, 0, len(tags))
	for _, t := range tags {
		ids = append(ids, t.int64("item_id"))
	}
	slices.Sort(ids)
	if err := lockItems(ctx, tx, slices.Compact(ids)); err != nil {
		return 0, err
	}
	if tags, err = linked(ctx, tx, tags, "item_id", "items", dropped); err != nil {
		return 0, err
	}
	ids = ids[:0]
	for _, t := range tags {
		ids = append(ids, t.int64("item_id"))
	}
	// Tags belong to the item's version: a new one, so an edit form opened
	// while the vehicle was in the trash can't save over the tag.
	if _, err := tx.Exec(ctx, `UPDATE items SET version = version + 1 WHERE id = ANY($1)`, ids); err != nil {
		return 0, err
	}
	return v.int64("id"), restoreRows(ctx, tx, "item_vehicles", encodeRows(tags))
}

func restorePhoto(ctx context.Context, tx pgx.Tx, p trashPayload) (itemID, replaced int64, name string, err error) {
	ph, err := one(p["item_photos"])
	if err != nil {
		return 0, 0, "", err
	}
	itemID = ph.int64("item_id")
	if err := needRows(ctx, tx, "items", []int64{itemID}, "its item"); err != nil {
		return 0, 0, "", err
	}
	// A photo the item has now trades places with it, so neither is lost
	// (this is how replacing a photo is undone). trashPhoto locks the item.
	replaced, err = trashPhoto(ctx, tx, itemID, "replaced")
	if errors.Is(err, ErrNotFound) {
		return 0, 0, "", lostItems(ctx, tx, []int64{itemID}, "its item")
	}
	if err != nil {
		return 0, 0, "", err
	}
	var brand, item string
	if err := tx.QueryRow(ctx, `SELECT brand, name FROM items WHERE id = $1`, itemID).Scan(&brand, &item); err != nil {
		return 0, 0, "", err
	}
	return itemID, replaced, displayName(brand, item), restoreRows(ctx, tx, "item_photos", encodeRows([]snapshotRow{ph}))
}

// undoBought takes back a purchase made by ticking an entry off: the
// purchase is removed (refused if that stock was used since) and the
// entry asks for that amount again.
func undoBought(ctx context.Context, tx pgx.Tx, p trashPayload) (int64, error) {
	e, err := one(p["shopping_entries"])
	if err != nil {
		return 0, err
	}
	var movementID int64
	if err := json.Unmarshal(p["movement_id"], &movementID); err != nil {
		return 0, err
	}
	// Undone, the purchase was never made: the Bought form it came from may
	// be saved again (if still current), rather than answer "saved already".
	if raw, ok := p["form_key"]; ok {
		var key string
		if err := json.Unmarshal(raw, &key); err != nil {
			return 0, err
		}
		if err := freeFormKey(ctx, tx, key); err != nil {
			return 0, err
		}
	}
	entryID, itemID := e.int64("id"), e.int64("item_id")
	// The later purchases' trash rows, one of which may change below: before
	// the entry and the item, in id order after this one's, as every undo
	// locks them, so two can't deadlock.
	if _, err := tx.Exec(ctx, `SELECT id FROM trash WHERE kind = '`+TrashBought+`'
			AND payload #>> '{shopping_entries,0,item_id}' = $1::text AND (payload ->> 'movement_id')::bigint > $2
		ORDER BY id FOR UPDATE`, strconv.FormatInt(itemID, 10), movementID); err != nil {
		return 0, err
	}
	if err := needRows(ctx, tx, "items", []int64{itemID}, "its item"); err != nil {
		return 0, err
	}
	// The entry before the item, like MarkBought, so the two can't deadlock.
	var current int64
	err = tx.QueryRow(ctx, `SELECT id FROM shopping_entries WHERE id = $1 OR item_id = $2 FOR UPDATE`, entryID, itemID).Scan(&current)
	onList := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	var archived bool
	err = tx.QueryRow(ctx, `SELECT archived_at IS NOT NULL FROM items WHERE id = $1 FOR NO KEY UPDATE`, itemID).Scan(&archived)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, lostItems(ctx, tx, []int64{itemID}, "its item")
	}
	if err != nil {
		return 0, err
	}
	if archived {
		return 0, &ConflictError{Field: "form", Message: "its item is archived; restore it first."}
	}
	var undone *float64 // how much the purchase added, if it still exists
	m, err := lockMovement(ctx, tx, movementID)
	switch {
	case errors.Is(err, ErrNotFound):
		// The purchase was deleted meanwhile: only the entry comes back.
	case err != nil:
		return 0, err
	default:
		if err := reviseMovement(ctx, tx, m, 0); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM stock_movements WHERE id = $1`, movementID); err != nil {
			return 0, err
		}
		undone = &m.Delta
	}
	// The best-before date it set goes back to the one before, unless it was
	// changed or more was bought since: the date may be that stock's too. The
	// item's edit form shows it: a new version.
	if raw, ok := p["expires"]; ok {
		var expires boughtExpiry
		if err := json.Unmarshal(raw, &expires); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `UPDATE items SET version = version + 1, expires_on = $2, updated_at = now()
			WHERE id = $1 AND expires_on = $3 AND expires_on IS DISTINCT FROM $2
				AND NOT EXISTS (SELECT 1 FROM stock_movements WHERE item_id = $1 AND kind = 'bought' AND id > $4)`,
			itemID, expires.Was, expires.Set, movementID); err != nil {
			return 0, err
		}
		// The next purchase, if it replaced this date, goes back past it, to
		// the one before: this one's was never there. Not a later one: the
		// date it replaced is the next one's too.
		was, err := json.Marshal(expires.Was)
		if err != nil {
			return 0, err
		}
		set, err := json.Marshal(expires.Set)
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `UPDATE trash SET payload = jsonb_set(payload, '{expires,was}', $2::jsonb)
			WHERE kind = '`+TrashBought+`' AND payload #>> '{shopping_entries,0,item_id}' = $1::text
				AND payload #> '{expires,was}' = $3::jsonb
				AND (payload ->> 'movement_id')::bigint = (SELECT min(id) FROM stock_movements WHERE item_id = $5 AND kind = 'bought' AND id > $4)`,
			strconv.FormatInt(itemID, 10), string(was), string(set), movementID, itemID); err != nil {
			return 0, err
		}
	}
	// What the purchase covered of what the entry asked for, whatever became
	// of the purchase since; nil when it asked for no amount.
	var covered *float64
	if raw, ok := p["covered"]; ok {
		if err := json.Unmarshal(raw, &covered); err != nil {
			return 0, err
		}
	} else if _, ok := e["quantity"].(json.Number); ok {
		// Bought before that was kept: worked out from the purchase.
		q := e.float("quantity")
		switch {
		case undone != nil:
			q = min(q, *undone)
			covered = &q
		case !onList:
			covered = &q
		}
	}
	if onList {
		// Still listed (bought in part, or listed again): it needs what the
		// purchase covered once more (listed again without an amount, just
		// that). It asks for more again: a new version.
		if covered != nil {
			if _, err := tx.Exec(ctx, `UPDATE shopping_entries SET quantity = LEAST(COALESCE(quantity, 0) + $2, $3), version = version + 1 WHERE id = $1`,
				current, *covered, stock.MaxQuantity); err != nil {
				return 0, err
			}
		}
		note, _ := e["note"].(string)
		if current == entryID || note == "" {
			return current, nil
		}
		// Listed again: what the first entry's note said joins it, each part
		// once.
		for part := range strings.SplitSeq(note, stock.NoteSep) {
			if _, err := tx.Exec(ctx, `UPDATE shopping_entries SET version = version + 1,
					note = CASE WHEN note = '' THEN $2 ELSE note || '`+stock.NoteSep+`' || $2 END
				WHERE id = $1 AND NOT `+noteHas("note", "$2::text"), current, part); err != nil {
				return 0, err
			}
		}
		return current, tidyShoppingNote(ctx, tx, current)
	}
	// Gone from the list: it comes back asking for what this purchase
	// covered.
	if covered != nil {
		e["quantity"] = json.Number(strconv.FormatFloat(*covered, 'f', -1, 64))
	}
	// Bought in part, the entry went on with later versions, which its other
	// snapshots have (the rest removed, or bought too): it comes back newer
	// than all of them, or a form opened on the rest could save over it.
	var last int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(max((e ->> 'version')::bigint), 0) FROM trash, jsonb_array_elements(payload -> 'shopping_entries') e
		WHERE kind IN ('`+TrashBought+`', '`+TrashShopping+`') AND e ->> 'id' = $1::text`, strconv.FormatInt(entryID, 10)).Scan(&last); err != nil {
		return 0, err
	}
	// One more than its own: what a purchase leaves of it is a new version.
	e["version"] = json.Number(strconv.FormatInt(max(last, e.int64("version")+1), 10))
	return entryID, restoreRows(ctx, tx, "shopping_entries", encodeRows([]snapshotRow{e}))
}

// trashLabel formats labels like "Service: Oil service (KTM 390, 30 Oct 2026)".
func trashLabel(what, name string, details ...string) string {
	label := what + ": " + name
	var parts []string
	for _, d := range details {
		if d != "" {
			parts = append(parts, d)
		}
	}
	if len(parts) > 0 {
		label += " (" + strings.Join(parts, ", ") + ")"
	}
	return label
}

func day(t time.Time) string { return stock.FormatDate(t) }

// labelSQL reads a storedLabel. Its trash row is t.
const labelSQL = `t.label, CASE t.kind WHEN '` + TrashMovement + `' THEN t.payload #>> '{stock_movements,0,occurred_on}'
	WHEN '` + TrashService + `' THEN t.payload #>> '{service_records,0,performed_on}' END,
	CASE t.kind WHEN '` + TrashMovement + `' THEN (t.payload #>> '{stock_movements,0,delta}')::float8 END,
	COALESCE(li.unit, ''), COALESCE(li.shown_in, '')`

// labelFrom is the trash with a stock change's item, for labelSQL.
const labelFrom = `trash t LEFT JOIN items li ON t.kind = '` + TrashMovement + `' AND li.id = (t.payload #>> '{stock_movements,0,item_id}')::bigint`

// storedLabel is a trash entry's label as it was written, in the formats of
// when the entry was deleted, with what it takes to write it in today's.
type storedLabel struct {
	label string
	on    *string    // for a stock change or a service, the day it ends with (YYYY-MM-DD)
	delta *float64   // for a stock change, the amount before it
	unit  stock.Unit // its item's, empty when that is gone
	shown string
}

// dest is where labelSQL is scanned.
func (l *storedLabel) dest() []any { return []any{&l.label, &l.on, &l.delta, &l.unit, &l.shown} }

// text is the label with its day and its amount in the date and number
// formats in use now.
func (l storedLabel) text() string {
	if l.on == nil {
		return l.label
	}
	on, err := time.Parse(time.DateOnly, *l.on)
	if err != nil {
		return l.label
	}
	for _, f := range stock.DateFormats {
		if rest, ok := strings.CutSuffix(l.label, on.Format(f)+")"); ok {
			if i := strings.LastIndex(rest, "("); i >= 0 && l.delta != nil && l.unit != "" {
				rest = rest[:i+1] + stock.DeltaIn(*l.delta, l.unit, l.shown) + ", "
			}
			return rest + day(on) + ")"
		}
	}
	return l.label
}
