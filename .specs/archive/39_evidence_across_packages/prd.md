---
spec_id: "39"
spec_name: "evidence_across_packages"
title: "Check the evidence of every package at once, and let a later package amend an earlier one"
status: "archived"
created_at: "2026-12-18T09:57:48Z"
intent_hash: "e914dafa9d01ce6406d5970c6fa2aa48dbb2324351b972ad3cf12923d5c19df7"
contract_hash:
  requirements.json: "e9dcc13ead2973c196302c230989fe332117fffa11c95d72eb174ce9a18863de"
  tasks.json: "b99cd6ec1ee9442cea58addf8b12202611e61f572064a368ce127c93fa6cd3ba"
schema_version: 3
source: ".specs/prd/02-prove-checks-discriminate-and-keep-evidence-current.prd.json"
---

# Check the evidence of every package at once, and let a later package amend an earlier one

## Intent

A package promises that every criterion is checked, and a closed task promises that its tests failed before the change and pass after it. An audit of a repository built entirely with the kit found both promises weaker than they read. About one criterion in five had a test that a wrong implementation also passes: a default asserted against a value the test chose, one side of a limit, one alternative of an "A or B" condition, an absence asserted with no case where the thing is present, a `same_as` whose named check asserts something else. And "done" decayed after the close: later packages renamed, rewrote and deleted the tests an earlier package's evidence names, nothing noticed, and the recorded failing runs could not be found again. This makes the plan review ask of every check whether a wrong implementation passes it, has `speca` flag the check shapes that most often let one through, checks the evidence of every package at once and at every landing, lets a later package say which earlier criteria it changes, and records the checks the gate cannot run, and the failing runs, so that they can be checked again later.

## Goals

- One call, `speca --verify-evidence --all`, runs the recorded tests of every package that requires evidence and answers one verdict, so a project can run it in CI.
- `specrun` records a package landed only when the evidence of every package that requires evidence still passes on the base branch, not only the package's own.
- A package that changes behaviour an earlier package specified says which criteria it amends, and the earlier package's tests for them are then reported `amended`, not `fail`.
- A recorded test that fails and then passes when run again alone is reported `flaky` and counted, not mistaken for a regression or hidden as a pass.

## Non-goals

- **The plan review's rubric and the check-shape hints.** They are the first part of this PRD's split, package 38, `check_discrimination`.
- **Checks beyond the gate and replayed failing runs.** The `environment` of a check with its records, and `--replay-red`, are the third part, `evidence_beyond_gate`, a package of its own after this one.
- **The mutation measure.** Mutating the code a task touched at the close is the second part of PRD 01, `evidence_adequacy`.
- **Detecting a test that returns early.** Left to the mutation measure; `skipped` already never counts as a pass.
- **The contract hash and the task lock.** What activation fixes in the frontmatter (issue #184) and a lock for task moves (issue #185).
- **Configuring a project's CI.** `speca` gives a project the command and its result; writing a project's CI configuration is the project's.
- **Rewriting existing packages.** Packages already sealed or archived gain no `amends`; their evidence is verified as it is.

## Background

- **The verify form.** `speca <package> --verify-evidence` (`cmd/speca/verify.go`) runs every recorded test of every done task of one package once, on the tree as it is, through the package's `evidence_tests` command or, in a Go module, the built-in Go runner, and answers in `result.evidence_check`: `pass`, `fail` or `not_run`, each done task with its entries and each test's status (`pass`, `fail`, `error`, `missing`, `skipped`). A done task closed with `--force` or holding no evidence is listed `unverified` and makes the verdict `fail`. It writes nothing and exits 0 for every verdict; with no package it is a usage error. `skipped` is never a pass, at the close or in the verify.
- **The landing.** `specrun` (`internal/specrun/land.go`) runs `speca <package> --verify-evidence` from the `PATH`, in the repository's root, after a session's landing checks hold and only for a package that requires evidence (package 37). `pass` records the landing with `evidence: "pass"` on its ledger line; `fail` stops the loop with the reason `evidence failed`, naming each test that is not `pass` and each unverified task; anything else stops it with `evidence not run`. A resumed run applies the same check to a landing it finds (`internal/specrun/state.go`), and a dry run names the call.
- **Supersession and handoffs.** A whole package can be superseded (`speca <old> --status superseded --by <new>`), and the new one lists it in `supersedes`. A package that changes part of what an earlier one specified has no way to say so; handoffs (ADR 24) connect packages in the other direction. The cross-spec rules (`afspec.ValidateCrossSpec`, applied by `internal/specpkg`) read the packages of the spec root.
- **What the audit found.** Of 590 recorded evidence tests, 319 pass under the project's runner today: 174 were renamed with a crate and about 50 deleted with a package's code, by later packages, and nothing reported it.

## Requirements

### The evidence of every package is checked at once

`speca --verify-evidence --all` runs the recorded tests of every done task of every package under the spec root that requires evidence, archived ones included, and answers one verdict. It writes nothing.

The result holds one entry per package with the verdict and the counts of its one-package form, and the overall verdict: `fail` when any package is `fail`, else `not_run` when any is `not_run`, else `pass`. The exit code is that of the one-package form for the overall verdict.

A test identifier recorded by several tasks or packages runs once, and its result counts for each.

A superseded package is listed with the verdict `superseded` and its tests are not run. A test of an amended criterion is not run and is listed `amended` (see the amends area).

`--timeout` bounds each call of the evidence runner. A package with no runner (no `go.mod` and no `evidence_tests`) is `not_run` with the reason.

`docs/speca.md` shows the call as the step a project adds to its CI, with the exit codes.

### Flow: A landing checks every package's evidence

`specrun` checks, before it records a package landed, that the package did not break the evidence of the packages before it.

Where it runs `speca <package> --verify-evidence` today, `specrun` runs `speca --verify-evidence --all` on the base branch.

On `fail` the loop stops with the reason `evidence failed`, as today, and names each package and test that is not `pass`; a failing test of another package is named with that package.

The operator runs `specrun`; the session implements package NN and merges it; `specrun` runs `speca --verify-evidence --all` on the base branch; every recorded test of every package that requires evidence runs; on `pass` the ledger records NN landed, on `fail` the loop stops naming the earlier package whose test NN broke.

### A later package says which earlier criteria it changes

A criterion may declare that it amends a criterion of an earlier package: `amends`, a list of `"<spec id>:REQ-N.M"`, with `amends_reason`, 1 to 500 characters. Both are optional fields of format version 3.

The named criterion must exist, in a package that this one depends on directly or transitively, or one under `archive/`. Anything else is the cross-spec error `cross_spec_amends_target`, of the amending package.

A test that the earlier package's evidence maps only to amended criteria is not run by either verify form and is listed `amended`, naming the amending criterion. A test also mapped to a criterion that is not amended still runs.

`speca <earlier package>` reports `amended_by`: each of its amended criteria with the criteria that amend it. The committed render of the earlier package does not change.

A package that only moves or renames tests declares the same: its criterion restates the earlier one and `amends` it, and its own evidence records the tests under their new names.

Adding `amends` to an active package is contract drift, as any change to `requirements.json` is.

### A test that fails and then passes is reported as flaky

In both verify forms a recorded test that does not pass is run once more, alone. When it passes the second time it is `flaky`, not `fail`.

The result lists each flaky test with its package, and counts them. A flaky test does not make its package `fail`.

The overall verdict is `fail` when more than 3 tests are flaky in one call, naming them.

`specrun` writes the count of flaky tests and their identifiers into the ledger line of the landing, so the count across runs can be read back.

The close is unchanged: a test that does not pass at `--state done` refuses the close, whether it would pass again or not.

### Constraint: The format stays version 3

Every addition is an optional field of format version 3: `amends` and `amends_reason` on a criterion. A package written before them validates unchanged.

## Design Decisions

1. **Which packages' evidence does a landing check?** Every package that requires evidence, at every landing, whether or not the landing package requires evidence itself. Why: the audit's decayed evidence was broken by later packages that did not depend on the earlier ones; the evidence tests are a subset of the suite, so the cost is bounded.
2. **Is there a flaky budget?** Yes: the verdict is `fail` when more than 3 tests are flaky in one call, of either form, and the reason names them. Why: a few flaky tests should not stop the loop; many mean the evidence no longer says anything.
3. **One package or several?** Three, in order: the review and the hints (package 38); this package; the environments and the replayed failing run. Why: the third builds on the verify forms this one changes.
4. **The result of `--all`.** `result.evidence_check_all`: `verdict`, `reason` (for `not_run` and for a `fail` the flaky budget caused), `flaky` (each flaky test with its package's `spec_dir`), and `packages`, one entry per package in the order of `speca --list --all`, each holding `spec_dir`, `spec_id`, and the one-package form's `verdict`, `reason`, `counts` and `tasks`. Both forms gain `counts`: how many tests were `pass`, `fail`, `error`, `missing`, `skipped`, `flaky` and `amended`. Why: one shape for a package checked alone or with the others, so `specrun` names faults the same way for both.
5. **What makes the overall verdict `not_run`?** A package that could not be read, or whose tests could not be run (no runner, a command that could not start, the `--timeout`), is `not_run` and counts. A package whose done tasks hold no evidence to check is listed with the verdict `nothing_to_check` and does not count, nor does a `superseded` one. With no package that requires evidence the overall verdict is `not_run` with the reason "no package requires evidence". Why: a package that has not started its work has nothing that can have decayed; counting it would stop every landing before the last package's first task.
6. **The exit code.** 0 for every verdict, as the one-package form; `--all` with a package, or with any form other than `--verify-evidence`, is a usage error, exit 2. `docs/speca.md` shows the CI step reading `.result.evidence_check_all.verdict`. Why: the PRD keeps the one-package form's exit codes; a CI step that wants a failing exit tests the verdict.
7. **What runs once.** Tests are grouped by the runner that runs them: each distinct `evidence_tests` command is one group, and every package of a Go module without one shares the built-in Go runner. A test identifier runs once in its group, with one runner call per group, and its status counts for every task and package that recorded it. Why: two packages' commands can give one identifier different meanings; the same command cannot.
8. **Whose `amends` count.** Those of a package that is `active` or `sealed`, or under `archive/`. A `draft` or `superseded` package's `amends` silence nothing. `amends` and `amends_reason` require each other. An entry of `amends` names the package by its spec id alone, matches `^[0-9]{2,3}:REQ-[0-9]+\.[0-9]+$`, and the list holds 1 to 20 entries with no repeat. Why: a test should stop counting only once the package that replaces its criterion is committed to.
9. **How an amended test is shown.** Its status is `amended`, with `amended_by`, the amending criteria as `"<spec id>:REQ-N.M"`. `speca <package>` reports `amended_by`: one entry per amended criterion of this package, in criterion order, with its amending criteria in spec order; absent when none. Why: a reader of the earlier package sees which later package took the behaviour over.
10. **The cross-spec rule reads the archive.** `cross_spec_amends_target` reads `archive/` beside the spec root, so an archived target resolves; the other cross-spec rules read what they read today. A criterion of the package itself is not a valid target. Why: the PRD allows an archived target, and only this rule needs one.
11. **The flaky re-run.** Every test whose first status is not `pass` is run once more, alone: one runner call per test. If it passes, its status is `flaky`; otherwise it keeps the status of its first run. Why: "alone" removes the other tests as a cause; the second failure says nothing the first did not.
12. **The ledger.** A landed line gains `flaky`, the number of flaky tests of the landing's check, and `flaky_tests`, each `{spec_dir, test}`; both are left out when there are none. Why: the count across runs is read back from the ledger, and an identifier alone does not say which package recorded it.
13. **A landing with no package that requires evidence.** When the overall verdict is `not_run` because no package requires evidence, `specrun` records the landing without `evidence`, as it does today for a package that requires none; any other `not_run` stops the loop with `evidence not run`, as today. Why: running the check at every landing must not stop a repository that uses no evidence.
14. **Dependencies.** Packages 37 (the landing check), 28 (the evidence form, the close and the verify form), 20 (`specrun` and its ledger) and 26 (the cross-spec direction rule `amends` follows), all active with every task done. Why: each is extended here.

## Sequencing

1. **check_discrimination**: The `discrimination` rubric and the four authoring hints. Package 38.
2. **evidence_across_packages**: `--verify-evidence --all`, the landing check over every package, `amends`, and flaky tests. This package.
3. **evidence_beyond_gate**: The `environment` of a check with its records, and `--replay-red`. After: evidence_across_packages.

## Dependencies

- Package 37 (active, every task done) made `specrun` run the verify form at a landing and keeps forced closes and `no_red` visible; this widens that check to every package.
- Package 28 (active, every task done) delivered the evidence form, the close and `--verify-evidence`, which gain `--all`, `amended` and `flaky`.
- Package 20 (active, every task done) delivered `specrun` and its ledger, which gains the flaky count.
- Package 26 (active, every task done) delivered handoffs and the cross-spec direction rule that `amends` follows.

## Glossary

- **amend**: a later criterion's declaration that it changes a criterion of an earlier package, whose tests then no longer have to pass.
- **flaky**: a recorded test that did not pass and then passed when run again alone in the same call.
