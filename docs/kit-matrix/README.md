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
scripts/kitscan.sh diff        # IDENTICAL, or DIFFERENT since Break-in by (2026-12-15): then
scripts/kitscan.sh difflist    # must explain every difference (exits 1 on one it can't)
scripts/kitscan.sh run scan -mode scan
scripts/kitscan.sh run insp -mode insp -no-books                        # a day or more: in parts, below
SCAN_SHAPE=" · 1 insp" scripts/kitscan.sh run books1 -mode insp -books-only
SCAN_SHAPE=" · 2 insp" scripts/kitscan.sh run books2 -mode insp -books-only
SCAN_SHAPE=" · 3 insp" scripts/kitscan.sh run books3 -mode insp -books-only
```

The inspection scan is long enough to run in parts, split by `SCAN_INSP` (`SCAN_INSP=1-1 scripts/kitscan.sh run insp1 -mode insp -no-books`, then 2-2, 3-3, 4-6 and 7-19), merged into `.kitscan/insp.json` with `.kitscan/kitscan -mode merge -out .kitscan/insp.json .kitscan/insp1.json …`; name the parts in `-note`.

Write every run's time into `.kitscan/times.txt` (`<run> <duration>` a line): a run not listed there takes its time from its progress file, which holds only its last part (the scan's books, not its scan), and a merged run has none. Then the page's data, and publish `index.html` and `data.json` over the artifact:

```bash
go run ./tools/kitscan -mode page -out docs/kit-matrix/data.json [-note "the subsets run instead of a whole run"]
```

A run not done yet shows as "not run" on the page. A counted rule broken (I4, I8, I9, I11, R10, H8: `countedRules` in tools/kitscan/scan.go) is amber, and is written down in docs/kit-schedules.md's Decisions before publishing; a rule that must hold, broken, is red with its examples: fix it, never publish it. The differential shows DIFFERENT as good only when `scripts/kitscan.sh difflist` explained each difference (difflist.txt).
