# Kit Schedule Matrix

How [kit-schedules.md](../kit-schedules.md) is checked: the [scans](#kit-schedule-scans) of `tools/kitscan`, and the matrix, the page that shows what they found: every rule the kit schedule scans (`tools/kitscan`) hold, with how many scenarios checked and broke it, every run with its size, time and result, what the scans count, the inspection cases I1–I15 day by day, simulated riders on the sample kit, and the matrix of kit shapes × vehicles. Everything on it is sample data the scans make up: no real vehicle, kit or service goes into it, here or in the artifact.

Published as the artifact **Kit Schedule Matrix**: <https://claude.ai/artifact/CUe5MX3g8DFptHWuPQGgia> (private to the owner).

- `index.html`: the page. It reads `data.json` and draws everything from it.
- `data.json`: what the page shows, written by `tools/kitscan -mode page` from the runs in `.kitscan/`.

## Regenerating it

The runs, one at a time (each long one uses every core; [Kit schedule scans](#kit-schedule-scans)), on the code as committed:

```bash
scripts/kitscan.sh run rules -mode rules
scripts/kitscan.sh run icases -mode icases
scripts/kitscan.sh run sims -mode sims
scripts/kitscan.sh run samples -mode samples
scripts/kitscan.sh diff        # not on the page (below); IDENTICAL, or DIFFERENT since Break-in by (2026-12-15): then
scripts/kitscan.sh difflist    # must explain every difference (exits 1 on one it can't)
scripts/kitscan.sh run scan -mode scan
scripts/kitscan.sh run insp -mode insp -no-books                        # a day or more: in parts, below
SCAN_SHAPE=" · 1 insp" SCAN_MONTHS=0-24 scripts/kitscan.sh run books1-0-24 -mode insp -books-only   # books1 in four parts:
SCAN_SHAPE=" · 1 insp" SCAN_MONTHS=25-48 scripts/kitscan.sh run books1-25-48 -mode insp -books-only  # by the kit's months
SCAN_SHAPE=" · 1 insp" SCAN_MONTHS=49-72 scripts/kitscan.sh run books1-49-72 -mode insp -books-only
SCAN_SHAPE=" · 1 insp" SCAN_MONTHS=73- scripts/kitscan.sh run books1-73- -mode insp -books-only
SCAN_SHAPE=" · 2 insp" scripts/kitscan.sh run books2 -mode insp -books-only
SCAN_SHAPE=" · 3 insp" SCAN_MONTHS=0-48 scripts/kitscan.sh run books3-0-48 -mode insp -books-only   # books3 in two
SCAN_SHAPE=" · 3 insp" SCAN_MONTHS=49- scripts/kitscan.sh run books3-49- -mode insp -books-only
.kitscan/kitscan -mode merge -out .kitscan/books1.json .kitscan/books1-0-24.json .kitscan/books1-25-48.json .kitscan/books1-49-72.json .kitscan/books1-73-.json
.kitscan/kitscan -mode merge -out .kitscan/books3.json .kitscan/books3-0-48.json .kitscan/books3-49-.json
```

The inspection scan is long enough to run in parts, split by `SCAN_INSP` (`SCAN_INSP=1-1 scripts/kitscan.sh run insp1 -mode insp -no-books`, then 2-2, 3-3, 4-6 and 7-19), merged into `.kitscan/insp.json` with `.kitscan/kitscan -mode merge -out .kitscan/insp.json .kitscan/insp1.json …`, as books1 and books3 are by `SCAN_MONTHS` (above); the page's runs say so.

Write every run's time into `.kitscan/times.txt` (`<run> <duration>` a line; a run in parts, the sum of its parts): a run not listed there takes its time from its progress file, which holds only its last part (the scan's books, not its scan), and a merged run has none. Then the page's data, and publish `index.html` and `data.json` over the artifact:

```bash
go run ./tools/kitscan -mode page -commit <the commit the runs were made on> -out docs/kit-matrix/data.json [-note "a line under the runs"]
```

A run not done yet shows as "not run" on the page. A counted rule broken (I4, I8, I9, I11, R10, H8: `countedRules` in tools/kitscan/scan.go) is amber, and is written down in [the decisions](../kit-decisions.md) before publishing; a rule that must hold, broken, is red with its examples: fix it, never publish it. The page shows the fast scanner's results only (2026-12-20): the differential (kits without inspections against the code before inspections) is a check for a rule change, not a result to count on, so it isn't on the page; it stands only when `scripts/kitscan.sh difflist` explains each difference, and what it found goes in the commit and the decisions.

## Kit schedule scans

```bash
SCAN_SHAPE=break-in SCAN_INSP=4-19 SCAN_VEH=new SCAN_MONTHS=0-60 \
  scripts/kitscan.sh run quick -mode insp -no-books       # a quick run: what a change reaches, minutes
scripts/kitscan.sh diff                                   # kits without inspections unchanged since b66292d
nohup scripts/kitscan.sh run insp -mode insp -no-books &  # a long run, in the background
scripts/kitscan.sh status                                 # each run's last progress line
```

**Two tiers**, for a change to what is next or due:

- **Quick, for every such change:** the shapes, vehicles and riders the change can reach, named by the filters below, in minutes (the inspections before the break-in: `SCAN_SHAPE=break-in SCAN_INSP=4-19 SCAN_VEH=new SCAN_MONTHS=0-60`, 17 424 scenarios in 3 minutes). Run it while the change is being made, as often as it takes.
- **Full, about 27 hours on 16 threads:** the differential and every kit shape (`insp` in five parts, the books by `SCAN_SHAPE`, books1 and books3 in parts by the kit's months), only when the change reaches every kit (the Full, the Start, the warranty, the pace), and for the matrix. A change confined to some shapes gets their full run instead (every vehicle and rider, still filtered by shape).

Breaks are weighed by the dealer principle ([kit-schedules.md](../kit-schedules.md#the-dealer-principle)): a rule that must hold is fixed, a counted one broken only in rare combinations is written down in [the decisions](../kit-decisions.md) and kept.

**Later scans** (decided 2026-12-16): the full runs are of only the parts a change reaches: the inspection scan's five (`SCAN_INSP` 1, 2, 3, 4-6, 7-19) and books1's and books3's by the kit's months (`SCAN_MONTHS`; [Regenerating it](#regenerating-it)), each merged again with the parts it doesn't reach, kept from the last runs in `.kitscan/`. Checking a build against the one before it with `-mode same` is only for a change that makes the scanner faster, never for a rule change, which is meant to change answers.

**The fast scanner and the old scanner:** the **fast scanner** is `tools/kitscan` as committed, with the speed-ups of a16d700 (about twice as fast); every run and the matrix use it. The **old scanner** (legacy, slow) was the same with 0c4be73's `internal/stock`, before the speed-ups: it redid every run but books1 and books3 from 2026-12-16 to 2026-12-20 and gave the same answers on each (`-mode same`), which proved the fast scanner. It isn't kept or run again: 0c4be73 is in the history. A later speed-up is proven the same way, against the fast scanner as it was just before it. On 2026-12-21 the fast scanner gained three more, inside `tools/kitscan` only (the previous owner's book ridden once per kit shape and vehicle instead of once per book profile, a kit rebuilt only when a service is logged, the day's keys written without `fmt`): about 1.33× faster in all (`scan` 1.5×, `insp -no-books` 1.26×, the books 1.36–1.39×). They were proven against the build just before them on slices of every run: rules, icases, sims and samples byte for byte, and `scan`, `insp -no-books` and the three books for new vehicles and used ones below and above the break-in (every kit shape, rider and book profile, 6.2 million scenarios), all SAME.

`tools/kitscan` follows every kit shape the kit form accepts × vehicles × riders (× service books) through `internal/stock` every day for four years and checks the rules of [kit-schedules.md](../kit-schedules.md) (`-mode rules` lists them). Its results are the kit schedule matrix, whose page source is in this folder. It isn't part of the app, but it is built, vetted and linted with the rest, and `go test ./tools/kitscan/` (in CI too) runs a small scan to check that every rule it checks is counted and has its text, and that I3 holds the pace rule whole.

- **Modes:** `diff` (digests of every day's answers, for comparing two builds; `scripts/kitscan.sh difflist` then names each scenario that differs and the change that explains it, and fails on any it can't), `scan` (R, N and H rules), `insp` (every rule on kits with inspections; `-no-books` and `-books-only` split it), `sims` and `samples` (riders' timelines), `icases` (the inspection cases I1–I15), `rules`, `page` (the matrix page's data from the runs: [Regenerating it](#regenerating-it)), `merge` (one run from runs over parts of its grid, split by a filter: `.kitscan/kitscan -mode merge -out .kitscan/insp.json .kitscan/insp1.json .kitscan/insp2.json …`; the parts must not overlap). A run's JSON doesn't depend on the order its scenarios finish in (each rule keeps its six least examples), so two builds that judge alike give the same results, and so do a whole run and the merge of its parts. `same` compares two runs, the build aside (`.kitscan/kitscan -mode same a.json b.json`: SAME, or each part that differs and exit 1): how a faster scanner is shown to judge exactly as the one before it, on the whole grid (the fast scanner against the old one, above). `-cpuprofile FILE` writes a CPU profile (`go tool pprof`). `-years N` shortens a run or lengthens it (13 for a long kit's second cycle). Filters, in the environment, for `scan` and `insp`: `SCAN_SHAPE=<part of a shape's name>` (`break-in`, or `or ` for a Break-in by: "10k / 12mo · break-in 1k or 3mo"), `SCAN_VEH=<part of a vehicle's name>`, `SCAN_INSP=<lo>-<hi>` (inspections; `4-` for 4 and more), `SCAN_MONTHS=<lo>-<hi>` (the kit's months; `0` for a distance only), `SCAN_RATES=10,60` (riders by km a day), `SCAN_BELOW=<reading>` (vehicles bought below it: only those can wait for a break-in), and `SCAN_OLD=1` adds used vehicles registered 6 to 15 years before the purchase (a long kit's Start). The scan prints its scenarios first (`insp: 121 shapes × 58 vehicles × 18 riders`), and does about 450 a second on 16 threads (`scan` about 950): size a run before starting it.
- **Progress:** every 30 seconds a long run writes a line ("insp: 120000 of 696204 done (17.2%), 38m0s elapsed, about 3h2m0s left") to its log and to `.kitscan/<name>.json.progress`; `status` shows them all. Each long mode uses every core: run one at a time. On 16 threads `diff` takes about 9 minutes for the baseline and 5 for the current code, `scan` about 50 minutes, `insp -no-books` about 11.5 hours in its five parts by `SCAN_INSP` (1, 2, 3, 4-6, 7-19), and `insp -books-only` about 14 hours by `SCAN_SHAPE`: books1 6.4 in four parts by `SCAN_MONTHS` (0-24, 25-48, 49-72, 73-), books2 2.6, books3 5.3 in two (0-48, 49-); about 27 hours in all (the runs of 2026-12-20, 35.5 hours, with the 2026-12-21 speed-ups' measured gain; the parts: [Regenerating it](#regenerating-it)).
- **The differential's baseline** is built from `git archive b66292d` (`KITSCAN_BASE` to change it) with the `kitscan_base` tag: `compat_base.go` gives the old code the names `compat.go` gives the current one. A change to `internal/stock` that renames what the harness calls goes in `compat.go` (and the old name in `compat_base.go`).
