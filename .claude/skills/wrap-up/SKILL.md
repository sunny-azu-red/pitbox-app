---
name: wrap-up
description: Finish a piece of work on Pitbox properly. An independent review for regressions, logic flaws and leftover code, fixes, the markdown files back in step with the code, the checks, and a commit. Use when a feature, fix or redesign is built and before it is called done, and whenever the owner says "review your work", "do a sweep", "check for regressions" or "do the usual". Not for docs-only edits, questions, mockups or work still being decided.
---

# Wrap up

What the owner asks for at the end of every build. The rules are in the AGENTS.md files; this is the order to go through them. Say in a line what you are about to review, then do it all without asking, up to the report.

## 1. What to review

- The work of this session, committed or not: `git status --short`, `git diff`, `git log origin/master..HEAD`. If the owner says "everything unpushed", all of that range.
- Uncommitted changes that aren't yours belong to another session: leave them alone.
- Work out the size, which sets how much of step 2 to do:
  - **Small** (one component, a few files, no SQL): your own pass and one reviewer.
  - **Large** (a migration, the store, a form's flow, kit schedules, several pages): two or three reviewers side by side, each with its own area, then again on the fixes until a round finds nothing real.

## 2. Review

Your own pass first, on the diff itself, then an independent agent: a fresh one that hasn't seen your reasoning. Give it the commits, what the change was meant to do and what was meant to stay the same, and tell it to read AGENTS.md, change nothing and report file:line, how to see it, and whether it is certain. Never tell it what you expect it to find.

Look for:

- **Regressions:** everything else that uses what changed (`grep` for each template, partial, class, function, column, setting). Where something was meant to stay the same, prove it by comparing old and new, not by reading.
- **Logic flaws:** empty, zero and very long values; archived, deleted and restored records; Undo; a stale form and a form sent twice; working on a vehicle and one vehicle only; km and mi, metric and US; time zones; both themes, laptop and phone.
- **Leftovers:** code, CSS, tests, settings and comments nothing uses any more, or that describe how it was.
- **Tests:** each new one fails on the old code and passes for the right reason.
- **Words:** the vocabulary in docs/conventions.md.

Check each finding yourself before acting on it: a reviewer can be wrong. Then:

- An obvious bug in this work: fix it, with a test.
- A real choice (behaviour, looks, a rule): don't pick; ask, with a recommendation.
- A problem that was there before, or a nice-to-have: list it, don't build it.

## 3. The markdown files

Search all of them for the old behaviour, name, number or look: README.md, the AGENTS.md files (root, `internal/web`, `internal/store`) and `docs/`. The code is right and the docs follow it. Each rule has one home (AGENTS.md, Where each rule lives): change it there, and look for a copy to turn into a link.

- `docs/user-guide.md`: what the owner does differently now.
- `docs/design.md`: how it looks. `docs/conventions.md`: how it is written, and its words.
- `docs/data-model.md`, `docs/architecture.md`: tables, columns, routes, flows, what `app.js` does.
- `docs/development.md`, `docs/deployment.md`: setup, tests and CI; running, updating and backing up.
- `docs/kit-schedules.md`: any change to what is next, due or loses the warranty. That also needs the scans (docs/kit-matrix/README.md, Kit schedule scans), and the decision, dated, in `docs/kit-decisions.md`.
- `docs/roadmap.md`: take out what is built.
- A preference or decision the owner gave during the work goes in the AGENTS.md or doc it belongs to, not in memory.

Correct the sentence that is there instead of adding another, and cut what is no longer true or needed: every agent reads these files.

## 4. Checks and cleaning up

- The checks the change needs, as AGENTS.md lists them ("Run the checks the change needs"), after the last fix and not before it. Run them side by side in the background.
- Read the result, not only the exit code: `… | tail` hides a failure (`set -o pipefail`), and an e2e failure leaves the tests after it "did not run".
- Stop the servers you started. Drop the leftover `test_*` and `e2e_*` schemas once nothing uses them (docs/development.md, Leftover schemas), and remove your own worktrees.
- An artifact that showed the options: bring it up to date only if something in it is still to be decided.

## 5. Commit and report

Commit in the repository's message format. Never push or tag.

Then tell the owner, briefly:

- what the review found and what you fixed, most important first (if nothing, say so);
- which docs changed;
- what the checks said, with anything skipped or not checked;
- what needs their decision, one question each with your recommendation;
- the commit.
