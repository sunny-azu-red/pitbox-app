# Kit Schedule Matrix

The page that checks [kit-schedules.md](../kit-schedules.md): every rule the kit schedule scans (`tools/kitscan`) hold, with how many scenarios checked and broke it, every run with its size, time and result, the decisions behind what the rules allow (Q1 and the pace, FI3, B7, L13, X10), the inspection cases I1–I15 day by day, simulated riders on the sample kit, the matrix of kit shapes × vehicles, and dev's own kits.

Published as the artifact **Kit Schedule Matrix**: <https://claude.ai/artifact/CUe5MX3g8DFptHWuPQGgia> (private to the owner).

- `index.html`: the page. It reads `data.json` and draws everything from it.
- `data.json`: what the page shows, written by `tools/kitscan -mode page` from the runs in `.kitscan/`.
- `q1/`: the three subset runs behind the 2026-12-09 Q1 decision (option 1, option 2 literal, option 2 with the pace, on the 60k / 36mo · 2 insp shapes), kept because the code they ran is gone.

## Regenerating it

The runs, one at a time (each long one uses every core; [development.md](../development.md#kit-schedule-scans)), on the code as committed:

```bash
scripts/kitscan.sh run rules -mode rules
scripts/kitscan.sh run icases -mode icases
scripts/kitscan.sh run sims -mode sims
scripts/kitscan.sh run samples -mode samples
scripts/kitscan.sh export && scripts/kitscan.sh run real -mode real    # dev only, read-only
scripts/kitscan.sh diff                                                 # must print IDENTICAL
scripts/kitscan.sh run scan -mode scan
scripts/kitscan.sh run insp -mode insp -no-books                        # hours
SCAN_SHAPE=" · 1 insp" scripts/kitscan.sh run books1 -mode insp -books-only
SCAN_SHAPE=" · 2 insp" scripts/kitscan.sh run books2 -mode insp -books-only
SCAN_SHAPE=" · 3 insp" scripts/kitscan.sh run books3 -mode insp -books-only
```

Write the short runs' times into `.kitscan/times.txt` (`<run> <duration>` a line; the long ones take theirs from their progress lines). Then the page's data, and publish `index.html` and `data.json` over the artifact:

```bash
go run ./tools/kitscan -mode page -out docs/kit-matrix/data.json [-note "the subsets run instead of a whole run"]
```

A run not done yet shows as "not run" on the page. A rule broken beyond FI3's I4 is shown red with its examples: look at it before publishing.
