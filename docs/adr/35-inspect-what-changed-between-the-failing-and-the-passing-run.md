# 35. Inspect what changed between the failing and the passing run

**Status:** accepted
**Date:** 2026-12-11
**Related:** [ADR 26](26-close-a-task-on-evidence.md), [ADR 22](22-run-the-gate-with-speca.md), [ADR 23](23-drive-the-implementation-loop-with-specrun.md)

## Context

[ADR 26](26-close-a-task-on-evidence.md) closes a task on evidence: each
test that covers a criterion was seen failing by `speca` before the task was
implemented, and passing when it closed. What that bound was a test's
*identifier*. Nothing looked at what happened between the two runs
([critical review](../critical-review.md), "Evidence binds a test name"):

- the test under that identifier could be rewritten, down to an assertion
  that cannot fail, and the close still saw "the test" pass;
- both runs recorded a tree id, and nothing compared them, so a test that is
  not deterministic could fail and pass on one tree;
- a task could close having changed its tests and no other file;
- a close with `--force` raised a warning in that one call's envelope and
  left nothing in the package: afterwards a forced task and a verified one
  read the same, `--verify-evidence` skipped a done task without evidence,
  and a package could be sealed with either;
- `specrun` recorded a package as landed on four checks of the repository,
  none of which asked whether its evidence still held on the base branch.

## Decision

- **An evidence entry may name the files that hold its tests.** `files`, 1 to
  20 paths from the repository's top level. `speca` records the SHA-256 of
  each when it records the failing run (`red`), and hashes them again at the
  close. A file that changed or is gone refuses the close, naming the file.
  There are two ways on, and the refusal names both: record the evidence
  again, which judges the tests of that file afresh, so they must fail on the
  file as it is; or declare the change on the entry, `changed_after_red` with
  a reason, which keeps the failing run, stores the hash at the close beside
  the first (`green`), and raises a medium `evidence_test_changed` warning
  with the reason. A legitimate correction of a test is therefore possible,
  and visible.
- **A `red` is the hash a test was seen failing on.** A later evidence call
  keeps a test's failing run only while every entry that lists it names the
  files it named before, unchanged or with a declared change. An entry that
  names a file for the first time, or no longer names one, has its tests
  judged again: otherwise a test edited before its file was first named, or
  after the file was dropped from the entry, would close as untouched. Each
  entry keeps its own hash of a file, since one entry may declare a change
  another does not. A symbolic link is not a file an entry may name, and is
  not followed among the files a task touches: it could stand for a file
  outside the repository.
- **Naming files is asked for, not required.** An entry of an implement task
  without `files` is a low `evidence_files_unnamed` warning at the close, and
  is counted. Requiring them would have invalidated every evidence file
  written before, and a runner whose identifiers are not files has none to
  name.
- **The two runs must be on two trees.** The close refuses a test that passes
  on the tree its failing run was on: nothing changed, so the test is not
  deterministic. The tree id of an evidence run is the gate's, **with the
  package's own `progress.json` left out**: `speca` writes that file between
  the two runs, so the id of the whole tree could never repeat and the rule
  would be vacuous. Tree ids recorded before this decision include the file;
  they never equal a new one, so the rule does not apply to them.
- **A task that changed only tests does not close**, where that can be told.
  The evidence call of an implement task records `touched`: what the task's
  `touches` name, each file with its SHA-256, a path that names nothing as
  absent, a directory as the files in it that git lists as tracked or as
  untracked and not ignored. A call that keeps a failing run keeps the files
  recorded with it, and so does one that records no failing run for a task
  that has them. At the close, when every entry names its `files` and
  `touched` holds a file that is none of them, one of those other files must
  have changed, appeared or disappeared. The rule is skipped when either side
  is unknown: an entry without `files`, a task without `touches`, or more
  than 200 touched files, which are not hashed (a low
  `evidence_touches_unhashed` warning). It is a floor, not a proof: a task
  that touches one unrelated line passes it.
- **Outside a git work tree neither rule applies**, and the close says so
  with a low `evidence_no_tree` warning, instead of refusing work in a
  directory that is not a repository.
- **A forced close is in the record.** `--state done --force` in a package
  that requires evidence stores the time as the task's `forced`; a move to
  `pending` removes it with the evidence. The report and `--list` carry
  `evidence_summary`, six counts of what the record holds and what weakens
  it. `--verify-evidence` lists a done task that was forced, or has no
  evidence, as `unverified`, and answers `fail`. Sealing a package with a
  forced task is refused unless `--force` is given, which warns. **Unverified
  applies only where evidence is required**: a package activated before the
  contract hash keeps its old answers, a done task without evidence being
  left out and `not_run` when none has any.
- **`specrun` verifies the evidence before it records a landing.** After the
  four landing checks, for a package that requires evidence, it runs `speca
  <package> --verify-evidence` and records the package as landed only on
  `pass`. It calls the `speca` on its `PATH`, as
  [ADR 23](23-drive-the-implementation-loop-with-specrun.md) has
  it call every tool, in a process group of its own, for at most 30 minutes;
  at the limit or an interrupt it ends that group and the group of every
  process below it, since `speca` runs a package's tests in groups of their
  own.
  `fail` stops the loop with `evidence failed`; no verdict (speca absent, a
  non-zero exit, no envelope, `not_run`, the limit) stops it with `evidence
  not run`. A landing found on restart is held to the same call.
- **All four fields are optional in `progress.v3`.** `files` and
  `changed_after_red` on an evidence entry, `touched` and `forced` on a task
  entry. A package written before validates as it did. An empty `files` list
  is an error the library reports itself, because the schema run works on an
  encoding that leaves an empty list out.

## Consequences

- A `progress.json` that holds one of the new fields is refused by a `speca`
  or `specr` built before this decision, as a key the schema does not allow.
  The tools are installed together.
- An implementer who edits a test after recording its failing run meets a
  refusal at the close. That is the point; the two ways on cost one call.
- The measure of whether a passing test would notice a wrong implementation
  (mutation of the lines a task touched) is not part of this decision. It is
  the second part of the same PRD, a package of its own.
- `speca` gains the warning codes `evidence_test_changed`,
  `evidence_files_unnamed`, `evidence_touches_unhashed` and
  `evidence_no_tree`; `task_evidence_forced` is also raised by a forced seal.
  `specrun`'s ledger line gains `evidence`, its stop `detail`, and a dry
  run's next step `verifies`.
