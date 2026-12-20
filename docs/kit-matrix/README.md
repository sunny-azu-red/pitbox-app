# Kit Schedule Matrix

The page that checks [kit-schedules.md](../kit-schedules.md): every rule the kit schedule scans (`tools/kitscan`) hold, with how many scenarios checked and broke it, every run with its size, time and result, what the scans count, the inspection cases I1–I15 day by day, simulated riders on the sample kit, and the matrix of kit shapes × vehicles. Everything on it is sample data the scans make up: no real vehicle, kit or service goes into it, here or in the artifact.

Published as the artifact **Kit Schedule Matrix**: <https://claude.ai/artifact/CUe5MX3g8DFptHWuPQGgia> (private to the owner).

- `index.html`: the page. It reads `data.json` and draws everything from it.
- `data.json`: what the page shows, written by `tools/kitscan -mode page` from the runs in `.kitscan/`.

## Regenerating it

The runs, one at a time (each long one uses every core; [development.md](../development.md#kit-schedule-scans)), on the code as committed:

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

A run not done yet shows as "not run" on the page. A counted rule broken (I4, I8, I9, I11, R10, H8: `countedRules` in tools/kitscan/scan.go) is amber, and is written down in docs/kit-schedules.md's Decisions before publishing; a rule that must hold, broken, is red with its examples: fix it, never publish it. The page shows the fast scanner's results only (2026-12-20): the differential (kits without inspections against the code before inspections) is a check for a rule change, not a result to count on, so it isn't on the page; it stands only when `scripts/kitscan.sh difflist` explains each difference, and what it found goes in the commit and the Decisions.
