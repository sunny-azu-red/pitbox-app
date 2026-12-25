# Deployment

The app is a single static binary. Templates, CSS, JavaScript and migrations are embedded. It needs a reachable Postgres database, a `.env` file or environment variables, and, for photos, the libvips command line tools (`vips`, `vipsheader`) on `PATH`. The Docker image includes them; nothing to install there.

> There is no authentication. Only expose the app on a trusted home network, never directly to the internet. For remote access, use a VPN (WireGuard, Tailscale) or a reverse proxy that adds authentication.
>
> The owner's own deployment stays behind a VPN by choice: a login isn't planned. Exposing it beyond one would also need Secure cookies and HSTS, the port bound to the proxy only instead of every interface, and a limit on slow photo uploads, which can hold up the photo queue.

## Updates and versions

Push to `master`. CI tests the commit ([every step](development.md#ci)) and only if all of that passes builds the image `ghcr.io/sunny-azu-red/pitbox`, scans it for known vulnerabilities, and only then tags it `latest` and `sha-<commit>`. Then re-pull in Portainer (see [Portainer](#portainer)). A red run publishes nothing, so `latest` stays on the last good commit.

To stay on a version, set `PITBOX_TAG=sha-<commit>`. Going back to an older one is only safe if no migration came in between; otherwise restore a [backup](#backups).

Tags are optional. If you want a named version, push one (`git tag -a v1.2.3 -m v1.2.3 && git push origin v1.2.3`): CI publishes `1.2.3` and `1.2` images (never `latest`) and a [GitHub Release](https://github.com/sunny-azu-red/pitbox-app/releases), "Pitbox App v1.2.3", listing the commits since the last tag, with static `linux-amd64` and `linux-arm64` binaries and `SHA256SUMS`, for running without Docker.

## Build

To build a binary yourself:

```bash
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(git describe --tags --always --dirty)" \
  -o bin/pitbox ./cmd/pitbox
```

Pitbox runs on an amd64 Linux server (here, an LXC container on a Proxmox host). To build on another machine, such as a Mac, set `GOOS=linux GOARCH=amd64`. Build from a clean checkout: a version ending in `-dirty` counts as a development build, which refuses the `public` schema.

## Run with systemd

```bash
sudo apt install --no-install-recommends libvips-tools libheif-plugin-libde265   # photos (HEIC needs the second)
sudo useradd --system --home /opt/pitbox pitbox
sudo mkdir -p /opt/pitbox
sudo cp bin/pitbox /opt/pitbox/   # or a tagged release's binary, renamed to pitbox
sudo cp .env.example /opt/pitbox/.env && sudo chmod 600 /opt/pitbox/.env
sudo chown -R pitbox: /opt/pitbox
```

Then edit `/opt/pitbox/.env`: the database credentials (the example already uses `DB_SCHEMA=public`). Don't copy your development `.env`, which uses `dev`.

`/etc/systemd/system/pitbox.service`:

```ini
[Unit]
Description=Pitbox
# Drop postgresql.service from both lines if the database is on another machine.
After=network-online.target postgresql.service
Wants=network-online.target postgresql.service

[Service]
User=pitbox
WorkingDirectory=/opt/pitbox
ExecStart=/opt/pitbox/pitbox
Restart=on-failure
# The app gives up when the database is not reachable at start; retry slowly
# rather than hitting systemd's start limit while Postgres boots.
RestartSec=5
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now pitbox
journalctl -u pitbox -f
```

## Run with Docker

The image is Debian 13 slim (`debian:trixie-slim`) upgraded to Debian's current packages at build time, with `libvips-tools` (and libheif's HEVC decoder for HEIC photos), `ca-certificates` and `tzdata`, and runs as a non-root user (uid 65532). It is about 375 MB unpacked (92 MB to download), almost all of it libvips and its libraries. It has a `HEALTHCHECK` (the binary runs `/pitbox -healthcheck`), so `docker ps` and Portainer show it as *healthy* once it has reached the database.

CI publishes it as `ghcr.io/sunny-azu-red/pitbox` for `linux/amd64` only, with an SBOM and provenance attestation ([Updates and versions](#updates-and-versions) has the tags). [`compose.yaml`](../compose.yaml) runs it with a read-only root filesystem (photos are processed in a `tmpfs` at `/tmp`) and `no-new-privileges`.

### Portainer

1. **Stacks → Add stack**, name it `pitbox`.
2. Choose one:
   - **Repository**: URL `https://github.com/sunny-azu-red/pitbox-app`, reference `refs/heads/master`, compose path `compose.yaml`. Portainer reads the file from GitHub, so changes to it arrive with the next update.
   - **Web editor**: paste the contents of `compose.yaml`.
3. Under **Environment variables**, add:

   | Variable | Example | |
   |---|---|---|
   | `DB_HOST` | `192.168.1.10` | required: the Postgres server's LAN address |
   | `DB_PASSWORD` | | required |
   | `DB_PORT`, `DB_DATABASE`, `DB_SCHEMA`, `DB_USERNAME` | | default `5432`, `pitbox_app`, `public`, `postgres` |
   | `TZ` | `Europe/Berlin` | the app's zone: when "today" starts (form dates, reminders, spending, …) and the times pages show. Default, and when empty or unknown, the Docker host's zone (`compose.yaml` mounts its `/etc/localtime`). The database's own zone doesn't matter |
   | `PITBOX_PORT` | `3002` | port on the Docker host; default `3002` |
   | `PITBOX_TAG` | `sha-7e8f96f` | default `latest`, the newest `master` that passed CI; pin `sha-<commit>` (or a tagged version) to stay on it |

   Type values without quotes. That's all the stack needs: the currency, number and date formats, part number search and the rest are on the app's **Settings** page (the gear beside Appearance), kept in the database.
4. **Deploy the stack** and open `http://<docker-host>:3002` (or the `PITBOX_PORT` you set). Don't add `PORT`: the compose file doesn't pass it to the container, so it changes nothing.

**Updating:** after a push to `master` whose CI passed, open the stack, click **Update the stack** and turn on **Re-pull image and redeploy**. New migrations run on start, so take a [backup](#backups) first when the update adds a file to `internal/db/migrations`.

**The image is private?** GitHub makes a new package private on its first publish. Set `pitbox` to public under the package's settings on GitHub, or add `ghcr.io` with a personal access token (scope `read:packages`) under **Registries** in Portainer.

**Database access:** the container connects from the Docker host's address, or from a Docker network (`172.16.0.0/12`) when Postgres runs on the Docker host itself. Postgres has to listen on that interface (`listen_addresses`) and allow that address in `pg_hba.conf`. Inside the container `127.0.0.1` is the container itself, so never use it for `DB_HOST`.

### Docker Compose or plain Docker

With a `.env` next to `compose.yaml` (Compose reads it for the `${…}` values). Three things differ from the development `.env`:

- `DB_SCHEMA` is `public` (or left out: the compose default), not `dev`.
- `DB_HOST` must be the Postgres server's LAN address, not `127.0.0.1` as in `.env.example`: inside the container that is the container itself.
- Compose ignores `HOST` and `PORT`; the app listens on 8080 inside the container, and `PITBOX_PORT` (default 3002) picks the port on the Docker host. Plain `docker run --env-file` passes them through, so leave them out of that file (or match `-p` to `PORT`).

```bash
docker compose up -d                       # or: docker compose pull && docker compose up -d
```

To build the image yourself instead of pulling it:

```bash
docker build -t pitbox --build-arg VERSION=$(git describe --tags --always --dirty) --build-arg APT_REFRESH=$(date +%s) .
docker run -d --name pitbox --restart unless-stopped -p 3002:8080 --env-file .env \
  --read-only --tmpfs /tmp --security-opt no-new-privileges \
  -v /etc/localtime:/etc/localtime:ro pitbox
```

`APT_REFRESH` (any new value) makes the `apt-get upgrade` layer run again instead of coming from the build cache, so the image gets Debian's current security fixes, as CI does on every build. The image builds for the machine's own platform; building for another (`--platform`) needs QEMU, since the runtime stage installs packages.

Docker's `--env-file` keeps quotes as part of the value, so write `DB_PASSWORD=secret`, not `DB_PASSWORD="secret"`. Compose's `.env` handles quotes normally.

## Upgrades

New migrations are applied automatically on start, and the log names each one (`migration applied file=00005_engine_category.sql`) and the version the schema is at (`database ready … migration=5`); to apply them separately, run `pitbox -migrate-only`. With systemd, stop the service, replace the binary and start it again. With Docker, see [Portainer](#portainer).

**v0.1.0 (the squash).** The 19 migrations before v0.1.0 are one `00001_init.sql`, which builds the same schema. Image `0.1.0` moved every schema over when it started (it took 2–19 out of `goose_db_version`, without touching a row); images after it no longer do, and those with migration 00002 refuse a schema still at 0–19 (goose finds 00002 below its 19).

- **A backup from before v0.1.0** (it records 0–19) is restored with `pg_restore` ([Backups](#backups)), with the stack stopped, and started once on image `0.1.0`, which moves it over, then on `latest`. One at an earlier migration (the nightly backups before 4 Dec 2026) goes on `sha-26ae350` first, which brings it to 19. One from before 2026-11-21 (versions 0–22, the first squash's) can't be restored into this release.
- **An older image** (`sha-26ae350` or before) on a moved-over schema refuses to start and changes nothing. To go back, restore a backup taken before v0.1.0 and start the older image on it. **Never start an image from before `a756c20`**: it would run the 22 migrations of the first squash (21 Nov 2026) again.

## Health check

The running build's version shows when you hover the Pitbox logo at the top of the sidebar, and on any device (a phone too) at `/healthz`. `GET /healthz` returns `{"status":"ok","version":"…"}` (HTTP 200), or `{"status":"unavailable","database":"down"}` with HTTP 503 when the database is unreachable. `pitbox -healthcheck` asks the server on `HOST`:`PORT` for it and exits 0 or 1. The Docker image uses it, since the image has no curl. Docker only marks an unhealthy container; it doesn't restart it.

## Backups

Everything, photos and the trash included, lives in the database:

```bash
pg_dump -h <db-host> -U <db-user> -Fc --no-owner pitbox_app > pitbox_app-$(date +%F).dump
# restore: pg_restore -h <db-host> -U <db-user> -d pitbox_app --clean --no-owner pitbox_app-YYYY-MM-DD.dump
```

You can also download the current stock as CSV from the Stock page.

**A backup from before v0.1.0** holds goose versions 0–19 (or fewer): `sync_schema.sh --from-backup` refuses it (it has migrations `public` doesn't), so restore it with `pg_restore` as above and follow [v0.1.0](#upgrades).

## Copying dev and public

The operator scripts in `scripts/db-server/` copy one schema over the other on the Postgres host, which automates making `dev` ([by hand](development.md#setup)). They belong to the database server and coding agents never run them ([AGENTS.md](../AGENTS.md#hard-rules)); what they do, for reference:

- `sync_pitbox_app_public_to_dev.sh` and `sync_pitbox_app_dev_to_public.sh` call `sync_schema.sh SOURCE TARGET` (keep the files together; run them in tmux); `sync_schema.sh --from-backup FILE TARGET` puts back a backup it made. Its header lists how it keeps the data safe. In short: no code from the database runs as the superuser (whatever restores data logs in as `stock`, so root's `~/.pgpass` needs both users); the source is copied into a staging database, and the checks and the summary you confirm describe that copy; before asking it refuses, changing nothing, on anything it can't vouch for (for `public` also while `stock` is connected, so stop the Portainer stack first, and when the applied migrations differ: a backup may be older, never newer; you confirm with `OVERWRITE public`); the target is backed up (`pg_dump -Fc` into `~/backups/pitbox-app/sync`, next to the nightly dumps, read back completely) and then replaced in one transaction that commits only if the result matches the copy exactly; any error, a long lock wait, Ctrl-C, a hang-up or a kill rolls it back, and only after a commit does it print the command that puts the backup back. A backup from before v0.1.0 is restored with `pg_restore` instead ([Backups](#backups)).
- `scripts/test-db-server.sh` tests all of this against a throwaway Postgres 18 in Docker (needs `docker`, `psql`, `pg_dump`, `setpriv`, Go): copies, both wrappers, restoring backups, every refusal and rollback (each against a target that differs from the source, so a wrong commit would show), interrupts and kills mid-transaction, writes racing the sync, and attempts to run code as the superuser. A change to the scripts is checked with it, never on the server.
- A sync copies the `settings` row with everything else: dev → public carries dev's currency, formats and thresholds into the real data. A running app keeps the settings it read at start, so restart it after a sync.

## HTTPS

The app speaks plain HTTP; put it behind Caddy or nginx with a certificate (for example from your router or an internal CA). The phone's barcode scanner needs it: Chrome reads barcodes and opens the camera only on a secure site, so over plain HTTP its buttons don't show. (The photo card's **Take** works either way: it hands over to the phone's own camera app.) HTTPS also enables the browser's modern clipboard API; over plain HTTP copying works through a fallback in most browsers, and where it doesn't (Safari), the text opens to copy by hand.
