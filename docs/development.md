# Development

## Setup

1. Install Go 1.27.5 or newer (the version in `go.mod`). Without root access, unpack the official tarball into `~/.local/go` and add `~/.local/go/bin` to `PATH`.
2. Install the libvips command line tools, which process photos: `sudo apt install libvips-tools` (Debian/Ubuntu; it brings the JPEG, PNG, WebP, GIF and HEIC loaders). Without them the app starts with a warning, photo uploads are refused, and the photo tests skip (in CI they fail instead).
3. `cp .env.example .env` and point it at a Postgres database. The user needs to be able to create schemas in that database. It does not need to create databases. Change `DB_SCHEMA` to `dev`: the example's `public` is for deploying (the real app's data), and a development build refuses to start on it (see below).
4. Optional: [golangci-lint](https://golangci-lint.run/) v2 (the version CI pins in `ci.yml`: `go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0`, into `~/go/bin`, which must be on `PATH`; again with the new version when CI's moves), which `scripts/check.sh` runs when it is on `PATH` (otherwise it runs staticcheck), and gcc, which the race detector needs (`sudo apt install gcc`; without it `check.sh` runs the tests without `-race`).
5. `git config core.hooksPath .githooks`: the hooks refuse a commit that holds real data ([below](#never-the-owners-data)).
6. `go run ./cmd/pitbox` starts the app on `http://localhost:8080`.
7. For the browser tests: Node 26 (the version CI uses, in `ci.yml`), then `cd e2e && npm ci && npx playwright install chromium`.
8. For CSS, HTML and browser JavaScript: the [Modern Web Guidance](https://developer.chrome.com/docs/modern-web-guidance) skill. In Claude Code it is the plugin `modern-web-guidance@googlechrome` (`claude plugin marketplace add GoogleChrome/modern-web-guidance`, then `claude plugin install modern-web-guidance@googlechrome`; `claude plugin marketplace update googlechrome` and `claude plugin update modern-web-guidance@googlechrome` bring it up to date); any agent or person can use its CLI instead (below). The repository's `.claude/settings.json` enables it and leaves out what this project never uses, so it isn't in every request an agent sends: the claude.ai connectors and the account's `engineering` and `productivity` plugins.
9. Optional, for the sister project: clone [Pitbox Tap](https://github.com/sunny-azu-red/pitbox-tap) beside it as `~/pitbox-tap`, and list it under `permissions.additionalDirectories` in `.claude/settings.local.json` (a machine's own file, not committed).

Everything an agent needs to know is in the repository: the AGENTS.md files and these docs, not an agent's private memory, so a new machine or checkout starts with the same context.

Useful flags:

| Flag | Effect |
|---|---|
| `-migrate-only` | apply migrations and exit |
| `-debug` | log static file and health check requests too |
| `-reset-schema` | drop `DB_SCHEMA` before starting. Only allowed for `test_*` / `e2e_*` schemas; used by the e2e tests. |
| `-healthcheck` | ask the server on `HOST`:`PORT` for `/healthz` and exit 0 or 1; the Docker image's `HEALTHCHECK` |

The real data lives in `public`, and starting the app applies new migrations to its schema. So a development build (`go run`, `go build` without `-ldflags "-X main.version=…"`, or a version ending in `-dirty`, as `git describe --dirty` gives with uncommitted changes) refuses to start with `DB_SCHEMA=public` unless `APP_ALLOW_PUBLIC_SCHEMA=1` is set. Develop on `dev`, a copy of the real data made from a backup (`pg_dump --no-owner --no-privileges -n public`, restored into a scratch database, `ALTER SCHEMA public RENAME TO dev`, dumped with `pg_dump --no-owner --no-privileges -n dev` and restored as `DB_USERNAME` so the app user owns the tables and can run migrations). Refresh it the same way when you need newer data.

The operator scripts in `scripts/db-server/` automate this on the Postgres host. They belong to the database server and coding agents never run them (AGENTS.md); what they do, for reference:

- `sync_pitbox_app_public_to_dev.sh` and `sync_pitbox_app_dev_to_public.sh` call `sync_schema.sh SOURCE TARGET` (keep the files together; run them in tmux); `sync_schema.sh --from-backup FILE TARGET` puts back a backup it made. Its header lists how it keeps the data safe. In short: no code from the database runs as the superuser (whatever restores data logs in as `stock`, so root's `~/.pgpass` needs both users); the source is copied into a staging database, and the checks and the summary you confirm describe that copy; before asking it refuses, changing nothing, on anything it can't vouch for (for `public` also while `stock` is connected, so stop the Portainer stack first, and when the applied migrations differ: a backup may be older, never newer; you confirm with `OVERWRITE public`); the target is backed up (`pg_dump -Fc` into `~/backups/pitbox-app/sync`, next to the nightly dumps, read back completely) and then replaced in one transaction that commits only if the result matches the copy exactly; any error, a long lock wait, Ctrl-C, a hang-up or a kill rolls it back, and only after a commit does it print the command that puts the backup back. A backup from before v0.1.0 is restored with `pg_restore` instead ([deployment](deployment.md#backups)).
- `scripts/test-db-server.sh` tests all of this against a throwaway Postgres 18 in Docker (needs `docker`, `psql`, `pg_dump`, `setpriv`, Go): copies, both wrappers, restoring backups, every refusal and rollback (each against a target that differs from the source, so a wrong commit would show), interrupts and kills mid-transaction, writes racing the sync, and attempts to run code as the superuser. A change to the scripts is checked with it, never on the server.
- A sync copies the `settings` row with everything else: dev → public carries dev's currency, formats and thresholds into the real data. A running app keeps the settings it read at start, so restart it after a sync.

To experiment without touching even that, run with a throwaway schema:

```bash
DB_SCHEMA=e2e_playground PORT=8090 go run ./cmd/pitbox
```

### Leftover schemas

A test run that is killed leaves its `test_*` schemas behind, and the e2e tests, playgrounds and worktrees leave their `e2e_*` ones. Anything but Postgres's own schemas (`pg_*`, `information_schema`), `dev` and `public` may be dropped, by anyone, once nothing uses it: no test run or server on it, here or in another session. To see what is there, and drop what the tests left (with the credentials from `.env`):

```bash
set -a; . ./.env; set +a; export PGPASSWORD="$DB_PASSWORD"
db() { psql -X -h "$DB_HOST" -p "${DB_PORT:-5432}" -U "$DB_USERNAME" "$DB_DATABASE" "$@"; }
db -c "SELECT nspname FROM pg_namespace WHERE nspname !~ '^pg_' AND nspname NOT IN ('information_schema', 'dev', 'public') ORDER BY 1"
db -c "SELECT pid, state, left(query, 80) FROM pg_stat_activity WHERE usename = current_user AND pid <> pg_backend_pid()"
db -c 'DROP SCHEMA "test_0123456789ab" CASCADE'   # one at a time, by its name
```

## Tests

| Layer | Where | Needs DB | Run |
|---|---|---|---|
| Domain rules (units, grouping, export, due dates…) | `internal/stock/*_test.go` | no | `go test ./internal/stock/` |
| Deployment config (env, `.env`), the `public` guard, health check | `internal/config/*_test.go`, `cmd/pitbox/main_test.go` | no | `go test ./internal/config/ ./cmd/...` |
| Settings: defaults, validation, formats, each rule with another value; the row and its columns; the page over HTTP (`TestSettingsComplete`) | `internal/stock/settings_test.go`, `internal/store/settings_test.go`, `internal/web/settings_test.go` | store and web | `go test -run Settings ./internal/...` |
| Migration files: numbering, names, goose markers | `internal/db/migrations_order_test.go` | no | `go test -run TestMigrationFiles ./internal/db/` |
| Schema rules the database enforces, Down then Up, UTC sessions | `internal/db/migrations_test.go` | yes | `go test ./internal/db/` |
| Store (SQL, transactions, ledger invariant, lock order, SQL without zones) | `internal/store/*_test.go` | yes | `go test ./internal/store/` |
| HTTP handlers and templates (versions, form keys, sorting, the trash round trip of every kind) | `internal/web/*_test.go` | yes | `go test ./internal/web/` |
| Words: no retired term in the templates, Go code, `app.js`, the user guide or the README ([conventions](conventions.md#words)) | `internal/web/vocabulary_test.go` | no | `go test -run TestVocabulary ./internal/web/` |
| Photo processing (formats, rotation, limits, vips failures, the vips child's peak memory) | `internal/web/photo_test.go` | no, but libvips-tools | `go test -run Photo ./internal/web/` (`-short` skips the memory test, which makes 50-100 MP images) |
| Browser end-to-end in Chrome, on a 2K screen, a laptop window and a phone, including every page on whole pixels with its text lined up, and every form keeping the Forms rules (also at 1100px and 900px) | `e2e/tests/*.spec.ts` | yes | `cd e2e && npx playwright test` |

- Tests live next to the code they test, one file per feature (`items_test.go`, `trash_test.go`, …), as is usual in Go; shared helpers are in `store_test.go` and `web_test.go`. The store's are in the package `store_test` (they use only what the package exports); the web tests are in `web` itself.
- Each DB test gets a fresh, migrated schema `test_<random>` that is dropped when the test ends. Without `DB_HOST` (and no `.env`) these tests are skipped.
- The e2e suite runs three Playwright projects in Chrome, each with its own server and schema: `desktop` (2560×1440, `e2e_desktop`), `laptop` (1360×900, the window Pitbox is mostly used in, `e2e_laptop`) and `mobile` (a Pixel 9 Pro, `e2e_mobile`). The schemas are reset at the start of each run and left in place afterwards so you can inspect them ([Leftover schemas](#leftover-schemas)). Run one with `--project=laptop`. A test has 30 s locally and 60 s in CI (`CI` set), whose runner takes two to three times as long: a test that nears 30 s here is one to make faster (the sweeps of every form split their extra widths, 1100px on `desktop` and 900px on `laptop`, rather than both checking both).
- **Measure what moves until it holds, never once.** A popup, hint or menu can turn visible a frame before its box can be read, or still be sliding in, and CI's slower runner hits that gap where a development machine doesn't. Keep every check as exact as it is; only wait for it: a block of checks on a popup goes in `await expect(async () => { … }).toPass({ timeout: 5_000 })`, which runs them all again until they hold, and one number in `expect.poll`. `expect.poll` calls its function outside its retry, so the function must not throw: return `NaN` while a box is `null` (never `boundingBox())!` there). A fixed `waitForTimeout` is only for checking that something does *not* happen (a hint stays hidden, a page doesn't scroll).
- The e2e tests use a pinned `@playwright/test` (Dependabot proposes updates). After each upgrade is merged, run `cd e2e && npm ci && npx playwright install chromium`, as the first time: CI installs the version `package-lock.json` pins, so a stale `node_modules` tests in an older Chrome than CI's, and a test can pass here and fail there (Chrome 159 re-placing a popup on scroll did).
- `scripts/check.sh` checks formatting, `go mod tidy` and `go mod verify`, vet, lint (golangci-lint, or staticcheck without it), and runs the tests with `-race` (when gcc is there) and coverage (`coverage.out`; `go tool cover -html=coverage.out` shows it). CI runs it and the rest ([below](#ci)).
- The forced-interleaving lock tests must stay in `internal/store/locks_test.go`: CI runs every test in that file with `-race -count=5`. Locally: `go test -count=5 -run "$(grep -oP '^func \KTest\w+' internal/store/locks_test.go | paste -sd'|')" ./internal/store/`.

## Never the owner's data

The repository is public, so it holds none of the owner's data: tests, e2e, docs, the kit scans and the matrix use real makes, models, products and shops (KTM 390 Adventure, Motorex, Moto24) and may use the stock's own names (an item's name and category, its SKUs, the shops, a shopping list line), which anyone could have, but made-up vehicle names, readings and days, and nothing else copied from `dev` or `public` (a plate, a VIN, a service or kit, a location, a note).

`tools/leakcheck` enforces it. It reads both schemas in a read-only transaction: every text column of every table and the trash's snapshots (a column added later is read too), the vehicles' and services' readings, and the vehicles' registration, purchase and warranty days. It leaves out the app's own words (kinds, units, colours), makes and brands, the stock's names, categories, SKUs, shops and shopping list text and the trash's labels of stock (`stockColumns`, `stockTrash`; locations and every note are still read), short values, round hundreds and the built-in lists, and `tools/leakcheck/generic.txt` lists the real models, products and shops and the common words that are in the data too. Then it looks for each value in the files however it could be written: any case, a reading as `23457`, `23 457`, `23\u202f457` or `23,457`, a day as `2023-05-06`, `6 May 2023` or `d(2023, 5, 6)`. It prints what it finds (file:line, the column, the text) and exits 1. One file is not checked for days: `docs/kit-matrix/data.json`, which `tools/kitscan` writes from its sample vehicles day by day over years, so it holds almost every day, the owner's too, by chance; its names, readings and codes are checked.

- The hooks in `.githooks` run it on every commit (the staged files) and commit message: `git config core.hooksPath .githooks` once per clone (worktrees share it, and find the main checkout's `.env`). Without the database (the VPN off) they refuse the commit: nothing was checked.
- `scripts/check.sh` runs it on every tracked file, and fails when the hooks are off. CI can't reach the database, so there it is skipped.
- `go run ./tools/leakcheck -history` checks every file and message in the history.

## CI

[`.github/workflows/ci.yml`](../.github/workflows/ci.yml) runs on pull requests, pushes to `master` and `v*` tags, and by hand (Actions → CI → Run workflow: the test job only, without the migrations check):

1. **test:** points apt at Ubuntu's own archive (the runner's Azure mirror stalled), with retries, and refuses any change to a committed migration (adding one is fine; a squash only with its `Squashes-migrations: 00002-000NN` trailer), on a pull request against its base and on a push against the commit before it. Then installs `libvips-tools` (with `libheif-plugin-libde265`, for HEIC photos) and runs `scripts/check.sh` against a Postgres 18 service initialized with `--locale=C.UTF-8`, as Debian's (the coverage total goes in the run's summary, `coverage.out` is kept as an artifact), the lock tests with `-race -count=5`, govulncheck (fails on a known vulnerability in Go or a dependency that the code reaches; its version is pinned in the workflow, and it is fetched there, not a module dependency), golangci-lint ([`.golangci.yml`](../.golangci.yml)), the Docker smoke test (vips makes and shrinks a photo in a read-only container, then the app starts read-only on the schema `e2e_docker` and turns healthy), then the Playwright suite. Each step has its own time limit, so a stalled download fails in minutes instead of using up the job's 25. To run govulncheck locally: `go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...`.
2. **image** (pushes only, after **test** passes): builds `linux/amd64` (the only platform the image is for) with an SBOM and provenance, pushes it to `ghcr.io/sunny-azu-red/pitbox` by its digest alone, scans it with Trivy (fails on a HIGH or CRITICAL vulnerability that has a fix), and only then tags it, so a failing scan leaves `latest` where it was. Each run passes a new `APT_REFRESH` build argument, so the Dockerfile's `apt-get upgrade` layer is rebuilt rather than taken from the build cache and the image always has Debian's current security fixes. Tags: `latest` and `sha-<commit>` from `master`; `1.2.3` and `1.2` from an optional `v1.2.3` tag, which never moves `latest` and never rebuilds the commit's `sha-` image. [Deployment](deployment.md#updates-and-versions) uses these images.
3. **release** (optional `v*` tags only, after **image**): builds static `linux-amd64` and `linux-arm64` binaries and creates the GitHub Release "Pitbox App v1.2.3" with notes from `scripts/release-notes.sh` (the image, the binaries, the commits since the last tag), the binaries and `SHA256SUMS`.

Actions are pinned to commit SHAs and the base images to digests; [Dependabot](../.github/dependabot.yml) proposes monthly updates for them, Go modules and the e2e's npm packages.

## The web platform: Modern Web Guidance

Pitbox targets current Chrome ([AGENTS.md](../AGENTS.md#browser-support-and-the-web-platform)): no fallbacks, and HTML and CSS before JavaScript. Before writing CSS, HTML or browser JavaScript, look up the current way to do it:

```bash
npx -y modern-web-guidance@latest search "popover sheet"       # 2–5 words; lists guide ids
npx -y modern-web-guidance@latest retrieve "precise-text-alignment"
npx -y modern-web-guidance@latest legacy-scan internal/web    # old patterns the guides replace
```

Run it inside the repository: it reads the committed `.mwgrc` (found by walking up to `.git`), which sets
- `"allowVolatileFeatures": true`: guides for features only one engine has shipped, in the last three months, open instead of asking first. Chrome-only is what Pitbox targets.
- `"allowOriginTrials": false`: Origin Trials need a token and aren't in stable Chrome.
- `"telemetry": false`: no usage data (the agent's search queries, the guides read) is sent to Google.

A guide's browser support notes can be wrong (one gives anchor positioning as Chrome 157): check a feature in Chrome itself, `CSS.supports("…")` in the e2e's Chromium and the release it shipped in on chromestatus.com, against the three Chromes Pitbox supports ([AGENTS.md](../AGENTS.md#browser-support-and-the-web-platform)), and check the result with the e2e tests. Its fallbacks, `@supports` gates and polyfills don't apply here. Where a guide and a hard rule in AGENTS.md disagree, the rule wins. `legacy-scan` is for a broad modernisation sweep only, not for a change to one feature, and is not part of `check.sh` or CI, since `@latest` over the network would make them change on their own.

## htmx

`static/vendor/htmx.min.js` is htmx 4, copied from the npm package's `dist/htmx.min.js` with its `LICENSE` as `htmx.LICENSE`. The package also ships skills for coding agents (`dist/skills/`); two of them are in `.claude/skills/` as `SKILL.md`, verbatim: `htmx-guidance` and `htmx-debugging`. To update htmx, fetch the package (`npm pack htmx.org@<version>` in a scratch folder), copy the file, the licence and the two skills, read what the release notes and the new skills change, and run `go test ./internal/web/` and the e2e tests. What the pages ask of htmx is in [internal/web/AGENTS.md](../internal/web/AGENTS.md).

## Adding a feature (checklist)

1. **Schema change?** Add a new migration file. Don't edit old ones.
2. **A number, list, label or format someone could want different?** It's a setting, not a constant: a column of `settings` through a migration, on the Settings page ([conventions.md](conventions.md#settings)).
3. **Rules** go in `internal/stock` with table-driven tests.
4. **Queries** go in `internal/store`. Keep multi-row writes inside `inTx` (`inFormTx` for a form's save), route stock changes through `applyMovement`, and take row locks in the order [internal/store/AGENTS.md](../internal/store/AGENTS.md) gives (items in id order, `FOR NO KEY UPDATE`, as `CreateService` does). Refuse archived things in the store, not just in the page.
5. **Handler** goes in `internal/web/handlers_*.go`: parse into a form struct, validate, call the store, redirect with a flash message.
6. **Template:** a page in `templates/pages`, plus a reusable block in `templates/partials/common.html` if needed. The page header comes from the layout: define `head-title` and, if the page has them, `head-line`, `head-actions` ([design.md](design.md#7-page-headers)). Use the existing partials (`empty`, `filter-chip`, `price-field`, `bought-fields`, `tip`, `field-err` with `invalid`, `expiry-badge`, `stock-badge`, `req`, …), native elements before JavaScript, the [words](conventions.md#words), [Design](design.md) and the whole-pixel rule for any CSS. A form follows the [Forms rules](design.md#6-layout). A new page goes in the e2e pixel, header and spacing tests' lists; a new form also in the forms tests' lists ("every form follows the Forms rules", "a form's gaps are 10px or 17px as you see them", and "a form's rows keep its columns" when it has SKU or part rows).
7. Test it over HTTP in the feature's test file in `internal/web` (and in `versions_test.go` and `formkeys_test.go` for a new form or button, and in `trash_matrix_test.go` for a new kind of trash entry), and in the e2e spec for anything interactive.
8. Run the checks it needs (AGENTS.md, "Run the checks the change needs").

## Kit schedule scans

```bash
SCAN_SHAPE=break-in SCAN_INSP=4-19 SCAN_VEH=new SCAN_MONTHS=0-60 \
  scripts/kitscan.sh run quick -mode insp -no-books       # a quick run: what a change reaches, minutes
scripts/kitscan.sh diff                                   # kits without inspections unchanged since b66292d
nohup scripts/kitscan.sh run insp -mode insp -no-books &  # a long run, in the background
scripts/kitscan.sh status                                 # each run's last progress line
```

**Two tiers** ([kit-schedules.md](kit-schedules.md#decisions)): a quick run of the shapes, vehicles and riders a change can reach, filtered as below, for every change to what is next or due, while it is being made; the full runs (the differential, then every shape) only when a change reaches every kit, and for the matrix. A change confined to some shapes gets their full run instead. Breaks are weighed by the dealer principle ([kit-schedules.md](kit-schedules.md#the-dealer-principle)): a rule that must hold is fixed, a counted one broken only in rare combinations is written down and kept.

**Later scans** (decided 2026-12-16): a change to the rules gets a quick run of what it reaches, then the full runs of only the parts it reaches: the inspection scan's five (`SCAN_INSP` 1, 2, 3, 4-6, 7-19) and books1's and books3's by the kit's months (`SCAN_MONTHS`, [kit-matrix/README.md](kit-matrix/README.md)), each merged again with the parts it doesn't reach, kept from the last runs in `.kitscan/`. A change that reaches every kit gets every run. Checking a build against the one before it with `-mode same` is only for a change that makes the scanner faster, never for a rule change, which is meant to change answers.

**The fast scanner and the old scanner:** the **fast scanner** is `tools/kitscan` as committed, with the speed-ups of a16d700 (about twice as fast); every run and the matrix use it. The **old scanner** (legacy, slow) was the same with 0c4be73's `internal/stock`, before the speed-ups: it redid every run but books1 and books3 from 2026-12-16 to 2026-12-20 and gave the same answers on each (`-mode same`), which proved the fast scanner. It isn't kept or run again: 0c4be73 is in the history. A later speed-up is proven the same way, against the fast scanner as it was just before it. On 2026-12-21 the fast scanner gained three more, inside `tools/kitscan` only (the previous owner's book ridden once per kit shape and vehicle instead of once per book profile, a kit rebuilt only when a service is logged, the day's keys written without `fmt`): about 1.33× faster in all (`scan` 1.5×, `insp -no-books` 1.26×, the books 1.36–1.39×). They were proven against the build just before them on slices of every run: rules, icases, sims and samples byte for byte, and `scan`, `insp -no-books` and the three books for new vehicles and used ones below and above the break-in (every kit shape, rider and book profile, 6.2 million scenarios), all SAME.

`tools/kitscan` follows every kit shape the kit form accepts × vehicles × riders (× service books) through `internal/stock` every day for four years and checks the rules of [kit-schedules.md](kit-schedules.md) (`-mode rules` lists them). Its results are the kit schedule matrix, whose page source is in `docs/kit-matrix/`. It isn't part of the app, but it is built, vetted and linted with the rest, and `go test ./tools/kitscan/` (in CI too) runs a small scan to check that every rule it checks is counted and has its text, and that I3 holds the pace rule whole.

- **Modes:** `diff` (digests of every day's answers, for comparing two builds; `scripts/kitscan.sh difflist` then names each scenario that differs and the change that explains it, and fails on any it can't), `scan` (R, N and H rules), `insp` (every rule on kits with inspections; `-no-books` and `-books-only` split it), `sims` and `samples` (riders' timelines), `icases` (the inspection cases I1–I15), `rules`, `page` (the matrix page's data from the runs: [docs/kit-matrix/README.md](kit-matrix/README.md)), `merge` (one run from runs over parts of its grid, split by a filter: `.kitscan/kitscan -mode merge -out .kitscan/insp.json .kitscan/insp1.json .kitscan/insp2.json …`; the parts must not overlap). A run's JSON doesn't depend on the order its scenarios finish in (each rule keeps its six least examples), so two builds that judge alike give the same results, and so do a whole run and the merge of its parts. `same` compares two runs, the build aside (`.kitscan/kitscan -mode same a.json b.json`: SAME, or each part that differs and exit 1): how a faster scanner is shown to judge exactly as the one before it, on the whole grid (the fast scanner against the old one, above). `-cpuprofile FILE` writes a CPU profile (`go tool pprof`). `-years N` shortens a run or lengthens it (13 for a long kit's second cycle). Filters, in the environment, for `scan` and `insp`: `SCAN_SHAPE=<part of a shape's name>` (`break-in`, or `or ` for a Break-in by: "10k / 12mo · break-in 1k or 3mo"), `SCAN_VEH=<part of a vehicle's name>`, `SCAN_INSP=<lo>-<hi>` (inspections; `4-` for 4 and more), `SCAN_MONTHS=<lo>-<hi>` (the kit's months; `0` for a distance only), `SCAN_RATES=10,60` (riders by km a day), `SCAN_BELOW=<reading>` (vehicles bought below it: only those can wait for a break-in), and `SCAN_OLD=1` adds used vehicles registered 6 to 15 years before the purchase (a long kit's Start). The scan prints its scenarios first (`insp: 121 shapes × 58 vehicles × 18 riders`), and does about 450 a second on 16 threads (`scan` about 950): size a run before starting it.
- **Progress:** every 30 seconds a long run writes a line ("insp: 120000 of 696204 done (17.2%), 38m0s elapsed, about 3h2m0s left") to its log and to `.kitscan/<name>.json.progress`; `status` shows them all. Each long mode uses every core: run one at a time. On 16 threads `diff` takes about 9 minutes for the baseline and 5 for the current code, `scan` about 50 minutes, `insp -no-books` about 11.5 hours in its five parts by `SCAN_INSP` (1, 2, 3, 4-6, 7-19), and `insp -books-only` about 14 hours by `SCAN_SHAPE`: books1 6.4 in four parts by `SCAN_MONTHS` (0-24, 25-48, 49-72, 73-), books2 2.6, books3 5.3 in two (0-48, 49-); about 27 hours in all (the runs of 2026-12-20, 35.5 hours, with the 2026-12-21 speed-ups' measured gain; [kit-matrix/README.md](kit-matrix/README.md)).
- **The differential's baseline** is built from `git archive b66292d` (`KITSCAN_BASE` to change it) with the `kitscan_base` tag: `compat_base.go` gives the old code the names `compat.go` gives the current one. A change to `internal/stock` that renames what the harness calls goes in `compat.go` (and the old name in `compat_base.go`).
