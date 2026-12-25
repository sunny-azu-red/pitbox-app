# internal/store/AGENTS.md

Rules for `internal/store`, where all SQL lives. They add to the [root AGENTS.md](../../AGENTS.md), which always applies (versions, form keys, trash, archiving, dates and the rest). How a transaction, a query with optional parts and a version check are written, and what a migration that adds a constraint does first, is in [docs/conventions.md](../../docs/conventions.md#database).

## Rules

- **Every change to `items.quantity` goes through `applyMovement`** in `internal/store/movements.go`, inside a transaction. The ledger must always add up. The tests assert this. The exceptions undo or fix a recorded entry together with its effect:
  - `DeleteService` and `UpdateService` return a service's parts through `returnServiceParts`; an update then takes the new ones through `applyMovement`.
  - `UpdateMovement`/`DeleteMovement` revise one stock change through `reviseMovement`, which moves the stock by the difference under the item's row lock and refuses to go below zero.
  - `RestoreTrash` puts rows back with their effect (`takeMovements`, `adjustStock`), and undoing a Bought takes its purchase back through `reviseMovement`.
- **Take row locks in one order**, so two requests wait for each other instead of deadlocking:
  1. trash rows, in id order (`RestoreTrash` locks its entry first; `PurgeTrash` and `EmptyTrash` lock all theirs before deleting);
  2. an item save's barcodes: advisory locks (`lockBarcodes`) in key order, right after the form key and before any row, so two saves of one new barcode take turns and the second is refused;
  3. a service row;
  4. its vehicle (`lockVehicle`);
  5. the kit: `FOR SHARE` when a service uses it (`checkServiceKit`); a kit's save locks its vehicle (which never changes) first, then the kit, then its line items `FOR SHARE` in id order (`shareItems`);
  6. a shopping list entry, before its item;
  7. the items, in id order;
  8. a vehicle before the tags of the items that fit it (`replaceSKUsAndTags`, `DeleteVehicle`): an item save, which has its item by then, takes its vehicles `FOR KEY SHARE`, in id order, which `lockVehicle` doesn't conflict with;
  9. an item's stock changes after it (`lockMovement` reads the item id unlocked, locks the item, then the stock change, and checks the id again), as deleting an item locks it before cascading to them; an item before its photo.
- **Lock with the right strength.** Items (and vehicles) `FOR NO KEY UPDATE` to change them, or `FOR SHARE` to only check them (`AddShopping`): inserting a kit line or a stock change holds a key-share lock on the item, which `FOR UPDATE` would conflict with, so of the items' locks only `DeleteItem` takes that. An insert holds only `KEY SHARE` on the rows its foreign keys point to, which an `UPDATE` that leaves keys alone doesn't wait for: when the insert depends on a check that must stay true until commit (the kit isn't archived, the item's unit is the one the kit line's amount was read in), lock the row `FOR SHARE` before checking.
- **A lookup that finds no row locks nothing,** so another transaction can insert it meanwhile. Look again after the lock that keeps new rows out (`ArchiveItem`, `LinkShopping`), with `NOWAIT`, since that row (the entry) now comes after the item, while `MarkBought` locks the entry, then the item. When it is held, `ArchiveItem` rolls back to a savepoint (which lets go of the item) and starts over taking the entry first; `LinkShopping` says "try again".
- **A foreign-key error from a row deleted meanwhile becomes a `ConflictError`,** not a 500.
- **Each lock fix gets a forced-interleaving test in `internal/store/locks_test.go`:** a third transaction holds a row so the two calls queue up (checked in `pg_locks`) in the order that went wrong, then lets go. It must fail (40P01, or wrong data) without the fix. CI runs every test in that file with `-race -count=5`, so keep them there.
- **Autocomplete suggestions use `COLLATE "C"` on the tie-breaker, and saving takes their spelling.**
  - **The lists** (`Suppliers`, which a service's `Workshops` share, `Makes`, `Models`, `Brands`, `Categories`, `Locations`, `KitNames`, which a service's `ServiceTitles` share) are one source each in `internal/store/spellings.go`: the spellings in use as `v` with `pref` 0, the built-in defaults with `pref` 1, listed with `SELECT DISTINCT ON (lower(v)) v … ORDER BY lower(v), pref, v COLLATE "C"`. In C collation ASCII uppercase sorts before lowercase, so the capitalized spelling wins in every Postgres locale (whatever its `LC_COLLATE`), after a user's own entry over a built-in default (`pref`) in `Categories` and `KitNames`. CI initializes its Postgres service with `POSTGRES_INITDB_ARGS: "--locale=C.UTF-8"`.
  - **Every write of such a field goes through `spell`** in its transaction: text that differs from a spelling in use only in case is saved in that spelling (`ktm` as `KTM` when another record uses that), not counting the record being saved or the built-in defaults, so the only record with a spelling can change its case. A field whose text is exactly what the record had stays as it is.
  - **Undo is a write too:** `restoreRows` spells each restored row's fields (`spelledColumns`), so a `moto24` brought back beside a `Moto24` saved since comes back as `Moto24`: no name is in a list twice, and a service joins that day's visit.
  - **A new field with suggestions** gets a source there, a `spell` on each write and its column in `spelledColumns`.
- **A service's parts always point at it; the database enforces it.** `kind = 'service'` exactly when `service_record_id` is set (a CHECK), and its foreign key is `ON DELETE RESTRICT`, so return and delete a service's parts before the service (`returnServiceParts`), never the other way round. Only non-`service` stock changes are edited on their own (`Movement.Editable`).
