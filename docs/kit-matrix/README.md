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
scripts/kitscan.sh diff                                                 # must print IDENTICAL
scripts/kitscan.sh run scan -mode scan
scripts/kitscan.sh run insp -mode insp -no-books                        # hours
SCAN_SHAPE=" · 1 insp" scripts/kitscan.sh run books1 -mode insp -books-only
SCAN_SHAPE=" · 2 insp" scripts/kitscan.sh run books2 -mode insp -books-only
SCAN_SHAPE=" · 3 insp" scripts/kitscan.sh run books3 -mode insp -books-only
```

Write the short runs' times into `.kitscan/times.txt` (`<run> <duration>` a line; a run not listed there takes its time from its progress line). Then the page's data, and publish `index.html` and `data.json` over the artifact:

```bash
go run ./tools/kitscan -mode page -out docs/kit-matrix/data.json [-note "the subsets run instead of a whole run"]
```

A run not done yet shows as "not run" on the page. A rule broken beyond FI3's I4 is shown red with its examples: look at it before publishing.
