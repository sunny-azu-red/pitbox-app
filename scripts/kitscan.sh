#!/usr/bin/env bash
# Runs the kit schedule scans (tools/kitscan) behind docs/kit-schedules.md
# and the kit schedule matrix (docs/kit-matrix/README.md, Kit schedule scans).
# Everything goes to .kitscan/ (gitignored): <name>.json, its log, and
# <name>.json.progress, one line written over every 30 seconds:
#   "14:02:31 insp: 120000 of 696204 done (17.2%), 38m0s elapsed, about 3h2m0s left"
#
# Usage:
#   scripts/kitscan.sh run <name> -mode <mode> [flags…]  a run, in the foreground
#   scripts/kitscan.sh diff [flags…]                    the differential (below)
#   scripts/kitscan.sh difflist                         after a DIFFERENT diff: each scenario that differs, and why
#   scripts/kitscan.sh status                           every run's last progress line
#
# Modes: diff, difflist, scan, insp, sims, samples, icases, rules, merge, same. Flags: -years N,
# -no-books, -books-only; SCAN_SHAPE, SCAN_VEH, SCAN_INSP, SCAN_MONTHS,
# SCAN_RATES, SCAN_BELOW and SCAN_OLD filter the scenarios
# (docs/kit-matrix/README.md). Each long mode uses every core: run one at a time,
# in the background (`nohup scripts/kitscan.sh run insp -mode insp -no-books &`),
# and check on it with `scripts/kitscan.sh status`.
#
# diff runs every kit shape without inspections on the code before
# inspections (KITSCAN_BASE, default b66292d, built with the kitscan_base
# tag from `git archive`) and on the working tree, and compares the
# digests: IDENTICAL means kits without inspections schedule exactly as
# before. About 9 minutes for the baseline and 5 for this code on 16 threads
# (20 each on 8 cores). Since Break-in by and the time
# grace (2026-12-15) it is DIFFERENT, on the empty field only: difflist
# names each scenario that differs with the change that explains it (the
# break-in timed out by the kit's months, a kit under 10 months' shorter
# grace, a used vehicle bought past the break-in's day, a Required kit's
# warranty miss judged by the break-in's day too), into
# .kitscan/difflist.txt, and exits 1 on any it can't explain.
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
difflist)
  build
  echo "==> difflist (the list: $dir/difflist.txt)"
  "$dir/kitscan" -mode difflist -in "$dir" > "$dir/difflist.txt"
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
*)
  sed -n '2,30p' "$0" | sed 's/^# \{0,1\}//'
  exit 2
  ;;
esac
