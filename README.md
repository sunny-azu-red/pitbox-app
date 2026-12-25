# Pitbox App

A small, private **P**arts & **I**nventory **T**racker (the Pit in Pitbox) for your garage: the parts and fluids on the shelf, the service jobs they need and when they are due, and what to buy before the next one.

It is built for one household on a home network: no login, one binary, one Postgres database.

## Features

- **Stock by vehicle.** An item fits one vehicle, several (an O-ring for both bikes) or none ("General", such as cleaners). Filter, sort, export as CSV, or copy it as text:
  ```
  KTM 390
  ------------
  1 pcs - OEM Oil Filter
  525 ml - Silkolene 15W50 PRO 4 XP
  ```
- **Amounts as you think of them:** pieces, ml/L, g/kg or US units, typed as `1.5 L`, `5 qt`, `20k` or a sum (`2*17.36+21%`).
- **Several part numbers per item,** found with or without dashes, with a barcode scanner or the phone's camera.
- **A record of every stock change,** with prices and shops. Mistakes can be corrected, and the stock follows.
- **Service kits:** the parts a job needs, what is on the shelf and what is missing, by distance, time or both, with a halfway service or inspections between full ones, and a new vehicle's break-in.
- **Reminders and service history:** what is overdue or due soon; logging a service takes its parts from stock. A used vehicle's service book can be logged too.
- **Warranty:** when it ends, and whether a missed service lost it.
- **Shopping list** that suggests what is low and what kits are missing, and turns what you bought into stock.
- **Work on one vehicle:** pick the bike on the stand and the dashboard, stock, services, activity and shopping list are about it, on that device.
- **Spending** by vehicle and by year, items and labour, and what the stock is worth.
- **Hard to break:** every delete has an Undo and goes to a trash, what has history is archived instead, a form is never saved twice, and two tabs can't overwrite each other.
- **Suggestions as you type,** each name kept in one spelling.
- **Photos,** best-before dates, locations and notes.
- **Your way:** settings for currency, formats, thresholds and lists; light or dark and the accent colour per device.
- **On a phone in the garage** as on a desktop, in current Chrome, with keyboard shortcuts.

All of it, in detail: the [user guide](docs/user-guide.md).

## Quick start

Requirements: [Go](https://go.dev/dl/) 1.27.5+, a PostgreSQL database (tested with 18), and for photos the libvips command line tools (`sudo apt install libvips-tools`; without them the app runs, logs a warning and refuses photo uploads). The Docker image has everything.

```bash
cp .env.example .env     # then fill in your database credentials
CGO_ENABLED=0 go build -ldflags "-X main.version=$(git describe --tags --always --dirty)" -o bin/pitbox ./cmd/pitbox
./bin/pitbox             # reads .env from the working directory, migrates the database and serves http://0.0.0.0:8080
```

Open `http://<this-machine>:8080` from any device on your network. Start by adding your vehicles, then your items.

The example `.env` uses the `public` schema, where the app keeps its data. A build with a version from a clean checkout, like the one above or the Docker image, runs on it. `go run ./cmd/pitbox`, a plain `go build` and a `-dirty` version are development builds and refuse `public`: develop with `DB_SCHEMA=dev` (see [docs/development.md](docs/development.md)).

Or run the published image, e.g. as a Portainer stack from [compose.yaml](compose.yaml): every push to `master` that passes CI becomes `latest`. See [docs/deployment.md](docs/deployment.md) for Portainer, plain Docker and systemd.

## Configuration

The environment (or a `.env` file; real environment variables win) holds only what a deployment needs: the database, where to listen and the time zone. Everything else (currency, number and date formats, list sizes, the part number search, the suggestion lists, and the thresholds of the reminders and the warranty) is on the **Settings** page, the gear beside Appearance, kept in the database; a new install starts at the defaults.

| Variable | Default | Meaning |
|---|---|---|
| `DB_HOST`, `DB_PORT` | `127.0.0.1`, `5432` | Postgres server |
| `DB_DATABASE` | `pitbox_app` | Database name |
| `DB_SCHEMA` | `public` | Postgres schema (development builds refuse `public`: above) |
| `DB_USERNAME`, `DB_PASSWORD` | `postgres`, empty | Credentials |
| `HOST`, `PORT` | `0.0.0.0`, `8080` | Where the web server listens |
| `TZ` | machine's zone | The app's zone, e.g. `Europe/Berlin`: when "today" starts (form dates, date checks, expiring, reminders, spending, "Deleted today") and the times pages show. Empty or unknown also means the machine's zone (an unknown name logs a warning). Timestamps are stored in UTC and the database's own zone doesn't matter |

`.env` is git-ignored. Never commit it.

## Development

```bash
scripts/check.sh      # gofmt, go mod tidy/verify, vet, lint, the real-data check (needs the git hooks on and the database), unit + integration tests with coverage
cd e2e && npm ci && npx playwright install chromium && npx playwright test   # end-to-end in Chrome: 2K screen, laptop window, phone
```

The integration and e2e tests use throwaway schemas (`test_*`, `e2e_*`) in the configured database and never touch your data. More in [docs/development.md](docs/development.md).

## Documentation

- [User guide](docs/user-guide.md): how to use the app day to day
- [Architecture](docs/architecture.md): how the code is organised
- [Data model](docs/data-model.md): tables and rules
- [Kit schedules](docs/kit-schedules.md): which service is next, when it is due, and what loses the warranty ([the decisions](docs/kit-decisions.md) behind it, [the scans](docs/kit-matrix/README.md) that check it)
- [Development](docs/development.md): setup, tests, adding features
- [Deployment](docs/deployment.md): Portainer, Docker, systemd, backups, copying the data
- [AGENTS.md](AGENTS.md): the hard rules for contributors and coding agents, and which file owns what
- [Conventions](docs/conventions.md): how the code is written, and the app's words
- [Design](docs/design.md): the look (colour and the accent, type, spacing), component rules, link styles, whole-pixel alignment, and the browser features it relies on
- [Roadmap](docs/roadmap.md): ideas to come back to

## Related

[Pitbox Tap](https://github.com/sunny-azu-red/pitbox-tap) is a dongle that reads a motorcycle's odometer from its CAN bus and sends it over Bluetooth LE to its companion, an Android app that will keep each bike's odometer up to date here. It is a separate repository; what Pitbox will need from it is in the [roadmap](docs/roadmap.md#odometer-readings-from-pitbox-tap).

## License

MIT. See [LICENSE](LICENSE). Icons from [Lucide](https://lucide.dev) (ISC). Includes [htmx](https://htmx.org) (Zero-Clause BSD) and the [Manrope](https://github.com/googlefonts/manrope) typeface (SIL Open Font License).
