#!/usr/bin/env bash
# Runs the kit schedule scans (tools/kitscan) behind docs/kit-schedules.md
# and the kit schedule matrix (docs/development.md, Kit schedule scans).
# Everything goes to .kitscan/ (gitignored): <name>.json, its log, and
# <name>.json.progress, one line written over every 30 seconds:
#   "14:02:31 insp: 120000 of 696204 done (17.2%), 38m0s elapsed, about 3h2m0s left"
#
# Usage:
#   scripts/kitscan.sh run <name> -mode <mode> [flags…]  a run, in the foreground
#   scripts/kitscan.sh diff [flags…]                    the differential (below)
#   scripts/kitscan.sh status                           every run's last progress line
#   scripts/kitscan.sh export                           dev's kits for -mode real (read-only)
#
# Modes: diff, scan, insp, sims, samples, icases, real, rules. Flags: -years N,
# -no-books, -books-only; SCAN_SHAPE=<part of a shape's name>, SCAN_VEH=…
# filter the scenarios. Each long mode uses every core: run one at a time,
# in the background (`nohup scripts/kitscan.sh run insp -mode insp -no-books &`),
# and check on it with `scripts/kitscan.sh status`.
#
# diff runs every kit shape without inspections on the code before
# inspections (KITSCAN_BASE, default b66292d, built with the kitscan_base
# tag from `git archive`) and on the working tree, and compares the
# digests: IDENTICAL means kits without inspections schedule exactly as
# before. About 20 minutes each on 8 cores.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$HOME/.local/go/bin:$PATH"
dir=.kitscan
mkdir -p "$dir"

build() { go build -o "$dir/kitscan" ./tools/kitscan; }

run() {
  local name=$1; shift
  build
  echo "==> $name: $* (log $dir/$name.log, progress $dir/$name.json.progress)"
  "$dir/kitscan" "$@" -out "$dir/$name.json" 2>&1 | tee "$dir/$name.log"
}

case "${1:-}" in
run)
  [ $# -ge 3 ] || { echo "usage: scripts/kitscan.sh run <name> -mode <mode> [flags…]"; exit 2; }
  shift; run "$@"
  ;;
diff)
  base=${KITSCAN_BASE:-b66292d}
  src="$dir/base-src"
  rm -rf "$src" && mkdir -p "$src"
  git archive "$base" | tar -x -C "$src"
  mkdir -p "$src/tools" && cp -r tools/kitscan "$src/tools/"
  (cd "$src" && go build -tags kitscan_base -o ../kitscan-base ./tools/kitscan)
  rm -rf "$src"
  build
  echo "==> diff on $base (progress $dir/diff-base.bin.progress)"
  shift
  "$dir/kitscan-base" -mode diff "$@" -out "$dir/diff-base.bin" 2>&1 | tee "$dir/diff-base.log"
  echo "==> diff on the working tree (progress $dir/diff-now.bin.progress)"
  "$dir/kitscan" -mode diff "$@" -out "$dir/diff-now.bin" 2>&1 | tee "$dir/diff-now.log"
  if cmp -s "$dir/diff-base.bin" "$dir/diff-now.bin"; then
    echo "IDENTICAL" | tee "$dir/diff.result"
  else
    echo "DIFFERENT" | tee "$dir/diff.result"; exit 1
  fi
  ;;
status)
  shopt -s nullglob
  files=("$dir"/*.progress)
  [ ${#files[@]} -gt 0 ] || { echo "No runs yet."; exit 0; }
  for f in "${files[@]}"; do printf '%-28s %s\n' "$(basename "$f" .progress)" "$(cat "$f")"; done
  if pgrep -f '\.kitscan/kitscan' >/dev/null; then
    echo "(a run is going)"
  fi
  ;;
export)
  # dev only, in a read-only transaction: never public (AGENTS.md).
  set -a; . ./.env; set +a
  [ "${DB_SCHEMA:-}" = dev ] || { echo "export reads DB_SCHEMA=dev only (it is '${DB_SCHEMA:-public}')"; exit 1; }
  PGPASSWORD="$DB_PASSWORD" PGOPTIONS="-c default_transaction_read_only=on" \
    psql -h "$DB_HOST" -p "${DB_PORT:-5432}" -U "$DB_USERNAME" -d "$DB_DATABASE" -X -q -A -t -v ON_ERROR_STOP=1 -o "$dir/dev-export.json" <<'SQL'
SELECT json_build_object(
  'vehicles', (SELECT json_agg(json_build_object('id', id, 'name', name, 'odo', odometer, 'podo', odometer_at_purchase,
      'purchased', purchased_on, 'reg', first_registered_on, 'won', warranty_ends_on, 'wat', warranty_ends_at) ORDER BY id) FROM dev.vehicles),
  'kits', (SELECT json_agg(json_build_object('id', id, 'vehicle', vehicle_id, 'name', name, 'dist', interval_distance,
      'months', interval_months, 'bi', break_in_at, 'halfway', COALESCE(to_jsonb(k) -> 'halfway', to_jsonb(k) -> 'intermediate'), -- before 00003 too
      'insp', inspections, 'req', warranty_required, 'archived', archived_at IS NOT NULL) ORDER BY id) FROM dev.service_kits k),
  'services', (SELECT json_agg(json_build_object('id', id, 'vehicle', vehicle_id, 'kit', kit_id, 'tier', kit_tier,
      'date', performed_on, 'odo', odometer) ORDER BY id) FROM dev.service_records));
SQL
  echo "Wrote $dir/dev-export.json"
  ;;
*)
  sed -n '2,25p' "$0" | sed 's/^# \{0,1\}//'
  exit 2
  ;;
esac
