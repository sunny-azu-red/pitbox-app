# Architecture

Pitbox is a classic server-rendered web application. The browser asks for HTML pages and submits forms. There is no separate JSON API and no single-page app. A small amount of [htmx](https://htmx.org) makes a few interactions feel instant: live filtering and quick −/+ in stock rows, and adding the service form's short parts to the shopping list without leaving it.

```
browser ──HTTP──▶ internal/web ──▶ internal/store ──SQL──▶ PostgreSQL
                     │                  │
                     └──── internal/stock (pure rules) ◀───┘
```

## Packages

| Package | Responsibility | Depends on |
|---|---|---|
| `cmd/pitbox` | Flags, logging, config, DB, migrations, HTTP server with graceful shutdown, `-healthcheck` probe for Docker, the guard that keeps development builds (no version, or `-dirty`) off the `public` schema | everything |
| `internal/config` | Reads the deployment's env vars (database, listen address, `TZ`) and the `.env` file in the working directory (in a source checkout, the module's); what a user sets is in the database (`settings`) | `godotenv` |
| `internal/db` | Opens the pgx pool (sessions in UTC, with optional `search_path`), runs goose migrations embedded from `migrations/`, guarded `DropSchema` for tests | `pgx`, `goose` |
| `internal/stock` | Domain types and **pure** business rules (pure but for the settings in use, `stock.Current()`: below): unit parsing and formatting, validation, grouping items by vehicle set, text and CSV export (stock and activity), kit readiness, service due dates, inspections and the warranty ([kit-schedules.md](kit-schedules.md)), what a kit's page says of them (how much is used, the Schedule, the History graph's marks), grouping services into visits, purchase suggestions and which vehicles a shopping list entry is for, stock levels (out, short, low) for the stock badge, starting stock (bought vs starting), editing recorded stock changes, item usage (archive vs delete), date sanity checks | stdlib only |
| `internal/store` | All SQL. Each method is one use case. Multi-row writes run in a single transaction (`inTx`; `inFormTx` for a form's save) | `pgx`, `stock` |
| `internal/web` | Routes, middleware, handlers, form parsing, template rendering, photo processing (runs the libvips tools) | `store`, `stock` |
| `internal/testdb` | Creates a migrated throwaway schema per test | `db`, `config` |

## Request flow

1. `http.ServeMux` routes using Go 1.22+ patterns (`POST /items/{id}/adjust`).
2. Middleware (outermost first): request logging (`log/slog`) → security headers (a CSP allowing only our own scripts and stylesheets, inline styles only as `style=""` attributes; `nosniff`, frame denial, a same-origin referrer policy, a permissions policy allowing only the camera, same-origin opener and resource policies) → panic recovery (inside those two, so the 500 page of a panic is logged with its status and has the headers) → `http.CrossOriginProtection` (CSRF protection based on `Sec-Fetch-Site` / `Origin`).
3. Handlers are `func(w, r) error`. `Server.wrap` turns `store.ErrNotFound` or a bad id into a 404 page, an unreadable form into a 400 page, a form over the size limit into a 413 page, a `store.ConflictError` or `store.StaleError` on a POST into an error message back where the user was, a `store.AlreadySavedError` into "This was saved already" there, a cancelled request into no response, and other errors into a logged 500.
4. Forms are parsed into small `*Form` structs (raw strings, to re-render exactly what was typed) and converted into `stock.*Input` values. Validation lives in `stock` (`Normalize` + `Validate`). Errors re-render the page with status 422. Versions and form keys: [below](#key-design-decisions).
5. Success means **POST → 303 redirect → GET**, with a one-time flash message in a cookie. htmx requests get `HX-Redirect`, a partial plus an `HX-Trigger` toast, or a 204 with only the toast (the short parts); the stock filter's answer also sends `HX-Push-Url`. A 204 or an error page is never swapped in (`noSwap` in `layout.html`).

## Templates

- `templates/layout.html` is the page shell: sidebar on desktop, tab bar on phones, whose More opens the same sidebar as a sheet (a popover), and the Working on bar. `web/working.go` holds the working-on rules: which list pages follow the vehicle, and what of other vehicles' is out of view meanwhile.
- `templates/partials/common.html` defines the shared blocks, such as the stock row (`item-row`), stock sections, the row of figures that open lists (`tiles`), kit rows with their circle (`ring`), the History graph of a kit and of a vehicle (`history-card`, `history-graph`), chips, badges (among them the stock badge, `stock-badge`), and the movement table; `icons.html` is the icon sprite. Every piece of a page is written one way: the `empty` state, `filter-chip`, `price-field`, the "?" hint (`tip`), a field's error (`field-err`, with the `invalid` helper on its control), and the trash's `confirm-dialog`.
- **Native HTML first** ([internal/web/AGENTS.md](../internal/web/AGENTS.md#the-web-platform)): the More sheet, Appearance panel and hints are popovers (a hint shows on hover with `interestfor`, and hangs from its "?" by anchor positioning); the trash's confirmations are `<dialog>`s opened with invoker commands (`commandfor`); a kit's stock per part is a `<meter>`; the kit form shows Break-in at and by once the kit has a distance, what comes between full services once it has an interval, and Inspection every once Inspections is picked, all with `:has()`. None needs JavaScript (Inspection every's chips follow the interval as it is typed with it).
- The part rows of the kit and service forms keep their stock badges up to date in `app.js` as the item, amount or unit changes, copying them from a `<template id="stock-badges">` the page renders once, so their markup and wording stay in the Go template.
- `templates/pages/*.html` define `content` for each page. Each page is parsed together with the layout and partials into its own template set at startup, so a broken template fails fast.
- Template helper functions live in `render.go` (`money`, `distance` (a value and its vehicle's unit), `perUnit`, `date`, `icon`, `withQuery`, …).

## What each page shows

**Each list has one home**, the page in the menu that can filter it by vehicle: items on Stock, services and kits on Services, the shopping list on Shopping, stock changes on Activity. No other page repeats it. **The dashboard is the only exception:** it is the front page, there to sum up the others, so it has both a tile (how many) and a card (which ones) for what is low or expiring, and its Garage card. Before showing a list on any other page, ask: *can you get to exactly these rows from the menu?*

- **You can:** the page has a tile, a count that opens the list (`tile` in `web/tiles.go`, the `tiles` partial), never the rows, nor "the latest five" of them.
- **You can't:** the page shows them, since it is their only home. An item's page has its own activity (Activity has no filter to pick an item; `/activity?item=` is only the rest of that card, opened from it) and the kits that use it; a kit's page has its services.

| Page | Answers | Shows |
|---|---|---|
| List (Stock, Services, Shopping, Activity) | "show me all of these" | the whole list, filterable by vehicle |
| Record (an item, a kit, a service, a vehicle) | "tell me about this one" | its state, its facts and its own story; tiles for its lists |
| Dashboard | "what needs me now?" | tiles, and the rows of several lists that need something or just happened, each card linking to its list |

So a vehicle's page has its state (the reading, the next service, the warranty and what lost it), its History graph, its Spending by year, and a tile for each of its lists: Services, Kits, Items, Low stock, Shopping list and Activity. It once held its kits, its stock and its latest services too, three lists that each had a page that could show the same rows. **Decided: they don't come back,** in full, shortened or as a "recent" card, and neither does another list with a home of its own. A suggestion counts as an action, not a copy: Shopping's Suggestions stay, as each has an amount and a + to add it.

A page is also built from the pieces the others use: something that looks like a tile, a list row or a card's foot is that partial, not a new design for one page.

## Static files

`internal/web/static` is embedded. URLs carry a content hash (`/static/app.css?v=…`) and are served with `Cache-Control: immutable`. htmx and the Manrope font are vendored in `static/vendor` (`app.css` asks for the fonts with a fixed `?v=`, so they are cached the same way), and the Lucide icons are an inline sprite in `templates/partials/icons.html`, so the app needs no internet access.

- **`app.css`** is one file in cascade layers (`reset, tokens, base, shell, components, pages, utilities`), one nested block per component. Colours are `light-dark()` tokens; the accent comes from a hue and an intensity the device picks in Appearance (the `accent` cookie, `theme.go`, rendered as custom properties on `<html>`). Components respond to their own width with container queries; only the phone's shell (tab bar, sheets, the sticky Working on bar) follows the window. The rules are in [design.md](design.md).
- **`app.js`** is what HTML and CSS can't do on their own: repeating form rows, unit pickers and stock badges, suggestion lists (an item list offering and heading the items for the vehicle in scope, and part rows following a form's Vehicle), photo shrinking, barcode scanning (the camera and `BarcodeDetector`), the clipboard, toasts, tabs, the Appearance panel without a reload (and its swatches kept to one row), the double-submit guard, the header's ⋯ overflow (`fitHead`), where the marks of a kit's History graph and the dots of an item's Prices go (`layGraph`, `layPrices`, `layShops`), the vehicle cards' glow under the pointer and keyboard shortcuts. The server never relies on it.

## Key design decisions

- **Go with server rendering instead of a SPA with an API.** For a single-user CRUD app this means one binary, no build step for the frontend, and fewer moving parts. Every form is a plain HTML form (POST, then a redirect); htmx and `app.js` add the rest.
- **Settings: one row, kept in memory.** Preferences and the rules' thresholds are the `settings` table's one row, not env vars or constants. `main` reads it at start and puts it in use (`stock.Use`); the Settings page saves it and puts the saved row in use (`stock.UseSaved`, which never goes back to an older version when two saves cross). The rules and formatters read `stock.Current()`, a copy, so a pure function's answer depends on its arguments and the settings in use. The app is one process, so memory is the row; a change to the row from outside the app (a dev/public sync, a restore) shows after a restart.
- **Quantities in base units** (pieces, ml, g, or US fl oz, oz: an item keeps to one system) stored as `numeric(12,2)`: at most two decimals, as the pages show them, so "1.234 g" (which reads as 1234 g) and "have 0.23 g, need 0.23 g" can't happen. Conversion happens only at the edges, and `stock.ParseAmount` refuses finer input rather than round it.
- **Days are decided in Go, in the app's zone.** Postgres keeps instants in UTC and every session is pinned to UTC, so the database server's zone never matters. Which calendar day it is (today, the day a service was logged, what is expiring, "Deleted today") is worked out in Go in the zone `TZ` names, or the machine's, and passed to SQL as a `date` parameter. One rule in one place, instead of SQL and Go disagreeing around midnight; a test fails on SQL like `current_date` or `created_at::date`.
- **Stock ledger.** Every quantity change is a row in `stock_movements`, written in the same transaction as the quantity update. History, prices, stock value and "undo a service" all come from this.
- **Items are grouped by their exact vehicle set.** "KTM 390 + KTM 1290" is one section and "KTM 390" another, which matches how people think about shared parts.
- **Row locks in one order,** so concurrent requests wait for each other instead of deadlocking (the order: [internal/store/AGENTS.md](../internal/store/AGENTS.md), [conventions.md](conventions.md#database)). Where a row can only be found after a later lock, it is locked with `NOWAIT` and the call starts over in order; checks an insert depends on hold their row `FOR SHARE`, since the insert's own foreign-key lock doesn't stop an update. `internal/store/locks_test.go` lines up each pair that once deadlocked or let wrong data in.
- **Optimistic concurrency with versions.** Two tabs (or two people) editing the same record don't overwrite each other: each record has a `version`, edit forms and record buttons carry it, and the store compares it under the row lock it takes anyway (`store.StaleError`: an edit form shows a banner with a Reload link, keeping what was typed; a button, a message on the record's page). Stock quantity and odometer readings don't change it, so a quick +/- or a logged service doesn't break an open edit form; restoring from the trash does, so a form opened before a delete can't save over the restored record.
- **One-time form keys.** A double click, a retry of a save that seems stuck, or Back and Save sends the same form again. Each create or edit form carries a random key, which the save's transaction claims in `form_submissions` as its first statement; Postgres makes a second claim of the key wait for the first transaction, then either find it taken (do nothing, go to the record: "This was saved already") or, if the first rolled back, go ahead. So the page can unlock a form that seems stuck ("Still saving… try again") without risking a second service or purchase. The key comes before the version check, since an edit's own first save moves the version on.
- **Archive instead of delete** for items, vehicles and kits that other records refer to, so history and spending never change behind the user's back.
- **Deletes go to a trash.** Each delete stores a JSON snapshot of the rows it removes in `trash`, in the same transaction, which gives every delete an Undo and a *Trash* page. Restoring re-inserts the rows with their ids and redoes their stock effect (`store/trash.go`). Permanently deleting an entry also deletes the entries that can't be restored without it.
- **Deterministic collation for suggestions, and one spelling of each name** (`internal/store/spellings.go`; the rule: [internal/store/AGENTS.md](../internal/store/AGENTS.md)). Ties are broken with `v COLLATE "C"` because in C collation ASCII uppercase comes before lowercase, so of two spellings the capitalized one wins, the same in every PostgreSQL locale.
- **Photos in Postgres** (`bytea`, a JPEG of at most 1600 px plus a 320 px thumbnail). A `pg_dump` is a complete backup. See [Photo pipeline](#photo-pipeline).

## Photo pipeline

1. **In the browser** (`app.js`), a photo over 1600 px is drawn upright on a white canvas of at most 1600 px and sent as a JPEG (quality 0.9) instead, so a phone uploads a few hundred KB. When the browser can't decode it (HEIC outside Safari) or anything fails, the original goes. Either way the upload is at most 15 MB.
2. **On the server** (`web/photo.go`), one photo is processed at a time (`photoSlot`; a waiting upload gives up when its client goes away), within 30 seconds:
   - `vipsheader` reads the size and format from a temporary copy, decoding nothing. Only JPEG, PNG, GIF, WebP and HEIC/HEIF are taken, at most 100 MP, and formats that must decode the whole image at once (HEIC, GIF, interlaced PNG) only when their estimate fits a 256 MB budget.
   - `vips thumbnail_source` reads the upload from stdin and **shrinks while it loads**: a JPEG is decoded at 1/2, 1/4 or 1/8 straight away, PNG and WebP stream. It applies the EXIF orientation, converts to sRGB, flattens transparency onto white, strips metadata and writes the 1600 px JPEG (Q85) to stdout; a second, quick run makes the 320 px centre-cropped thumbnail (Q80) from that.
   - The child runs with `VIPS_BLOCK_UNTRUSTED=1` (no risky loaders), `VIPS_CONCURRENCY=1`, no operation cache, `JPEGMEM` (libjpeg refuses a progressive JPEG whose buffer would pass the budget), a 512 MB data limit (`RLIMIT_DATA`, set before it gets its input), and none of the app's environment. What vips says goes to the log; the user gets a plain message.

   Why a subprocess: Go's decoders can't decode at a reduced size (a 50 MP JPEG took 250-320 MB in the app, a progressive CMYK one 1.36 GB). libvips's shrink-on-load needs little memory, and as a command line tool it keeps the build pure Go (`CGO_ENABLED=0`, no C compiler) while a decoder's memory, or a crash, stays in a short-lived child. Measured peaks of the vips child (`TestPhotoMemory`): 100 MP baseline JPEG about 60 MB (CMYK about 95 MB), 100 MP 16-bit PNG about 150 MB, 50 MP WebP about 50 MB, a 50 MP progressive 4:2:0 JPEG about 190 MB, and a 50 or 100 MP progressive CMYK JPEG refused at about 50-60 MB; a 48 MP HEIC takes about 260 MB, as libheif decodes it whole. The app itself allocates well under 1 MB beyond the upload.
