# Reviewing a finished branch

What `af-impl <package> --review` does: it reviews the work branch that is
checked out against its package, in a session that did not write it, and
says how the review ended in a result file. A caller (`specrun`) reads the
result and lands, reworks or stops on its outcome alone. The run is the
second pair of eyes the implementing run cannot be for itself: it starts
from the package, the diff and the tests, and from nothing the implementer
decided on the way.

The run **changes nothing**: no file of the working tree, no branch, no
commit, nothing on origin and nothing on the forge. It runs no `speca`
write (no task move, no evidence, no status) and no `issue` call. It may
run the package's tests and read their output; it never edits a file to
try something. When it ends, `git status`, `HEAD` and the branch are as they
were when it started. The two files it writes, the findings and the result,
are at the paths the caller gives, outside the working tree.

## Arguments

- `--review`, after the package;
- `--findings <file>`, where the findings are written;
- `--result <file>`, where the result is written;
- `--run-result <file>`, optional: the result file of the `--no-merge` run
  that implemented the branch, whose `deviations` and `open_items` are what
  the implementer declared;
- `--base <branch>`, optional: the base branch, a branch of origin, whose
  `origin/<base>` the diff is read from; origin's default branch when not
  given, as for `--no-merge`.

The usage errors are [references/modes.md](references/modes.md)'s.

## Refusals

Each is checked in this order, before anything of the package or the branch
is read, after a `git fetch origin`:

1. `refused_open_tasks`: `speca <package>` shows a task `pending` or
   `in_progress`. The review is of finished work.
2. `refused_branch`: `HEAD` is the base branch, or is detached (`branch` is
   then written as `HEAD`), or origin's branch of the same name is not at
   `HEAD`. The review reads what was pushed, so that the caller reviews and
   lands the same commit.
3. `refused_dirty`: the working tree is not clean.
4. `refused_package`: the package does not validate
   (`speca <package> --validate`), is neither `draft` nor `active`, or has
   drifted (`intent_drift`, `contract_drift` or `activation_drift`).

A refusal writes the result with the refusal's outcome and a `reason`
naming the check, `package` where it resolved, writes no findings file and
ends.

## What the review reads

- the package's whole render, `specr <package> --markdown-file …`: the
  PRD, every criterion with its contract and check, every path with its
  smoke check, the tasks and the integration task;
- the diff from the base, `git diff origin/<base>...HEAD`, and the list of
  commits, `git log origin/<base>..HEAD`;
- the commit bodies' criterion-to-test lines (`REQ-3.2 → file:Test`), and
  the package's recorded evidence in `speca <package>` where it requires
  evidence: which test the implementer says covers each criterion;
- the run result, when `--run-result` names it: its `deviations`, each with
  its ADR, and its `open_items`;
- the tests themselves, and the production code each one exercises.

## What it answers

For every criterion of a done task, and every path of the integration task
of a `full` package, answer two things, each with `file:line`:

- **the implementation**: `implemented`, `partial`, `missing` or
  `different`, against the criterion's action and contract;
- **the test**: `asserts_contract`, `weaker`, `tautological`,
  `no_assertions` or `missing`, against the criterion's check.

`implemented` with `asserts_contract` is the answer that raises nothing.
Every other answer is a finding, unless the paragraph on declared gaps
below says it is not.

## The discrimination questions

Ask the questions of
[references/discrimination.md](references/discrimination.md) of the test the
branch wrote for each criterion read, and of the smoke test for each path,
not of the check the plan wrote. The criteria read are every `unwanted`
criterion, every criterion whose check is `same_as`, and of the others, every
one when there are at most 20 of them; with more, the 20 others whose
`sha256` of `<head>:<criterion id>` (the full commit, a colon, the id, no
newline) sorts first:

```sh
for id in REQ-1.1 REQ-1.2 …; do printf '%s %s\n' "$(printf '%s:%s' "$head" "$id" | shasum -a 256 | cut -c1-64)" "$id"; done | sort | head -20
```

The choice is the same for the same commit, whoever runs it. A test that a
wrong implementation passes is a finding, with its `counterexample`: the
wrong implementation in 1 to 300 characters. A gap you cannot name an
implementation for is not raised.

Record in the result's `discrimination` `of`, the number of criteria of the
package's done tasks, and `read`, the number of them the questions were
asked of.

## Declared gaps

A departure from a criterion that the implementing run declared as a
deviation, with the ADR that records it, is not a finding: deviations are
allowed, and a person reads them. One that was not declared is a finding.
An open item the run declared (the run result's `open_items`, or the
conformance section of the commits where there is no run result) is not
raised again, unless you show it could have been fixed in this package with
what the package and the code already hold: then it is a finding, and its
text says how.

## The findings

Every finding about a criterion or a path is binding: `binding: true` and
its `criterion` (`REQ-N.C` or `PATH-N`). A finding about anything else, a
document, a name or a comment, is `binding: false`. A binding finding is one
a rework cannot decline, and the caller does not land while one is open.

The findings file is an array valid against
`specification/schemas/af-impl-findings.v1.json`, each finding with `id`
(`r1`, `r2`, … in the order written), `source` `review`, `text` (what is
wrong and what the criterion asks), `file` and `line` where it is in the
code, `criterion` where it is about one, `binding`, and `counterexample`
for a finding of the discrimination questions. It is written when there is
at least one finding, binding or not; a review with none writes no file.

## The result

Written once, as the last thing the run does, at `--result`, valid against
`specification/schemas/af-impl-result.v1.json`:

- `skill` `af-impl`, `mode` `review`;
- `outcome`: `findings` when at least one finding is binding, else `clean`,
  or the refusal;
- `package`, from `speca <package>` as the other modes give it;
- `branch`, the checked-out branch; `head`, the commit reviewed, in full
  hex; `pushed`, whether origin's branch is at `head`, true for `clean` and
  `findings`;
- `base`, the base branch the diff was read from;
- `findings`, `binding` and `other`, the counts of the findings file;
- `discrimination`, `read` and `of`;
- `reason` for a refusal.

Then end with a short report in the session: the outcome, each finding
with its `file:line`, and the answer for every criterion and path.
