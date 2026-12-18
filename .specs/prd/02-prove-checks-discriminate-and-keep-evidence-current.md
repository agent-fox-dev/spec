<!-- Generated from 02-prove-checks-discriminate-and-keep-evidence-current.prd.json. Do not edit: change that file, or run specp 02-prove-checks-discriminate-and-keep-evidence-current.prd.json --render. -->

# Make the checks tell a wrong implementation from a right one, and keep done true

## Intent

A package promises that every criterion is checked, and a closed task promises that its tests failed before the change and pass after it. An audit of a repository built entirely with the kit found both promises weaker than they read. About one criterion in five had a test that a wrong implementation also passes: a default asserted against a value the test chose, one side of a limit, one alternative of an "A or B" condition, an absence asserted with no case where the thing is present, a `same_as` whose named check asserts something else. And "done" decayed after the close: later packages renamed, rewrote and deleted the tests an earlier package's evidence names, nothing noticed, and the recorded failing runs could not be found again. This makes the plan review ask of every check whether a wrong implementation passes it, has `speca` flag the check shapes that most often let one through, checks the evidence of every package at once and at every landing, lets a later package say which earlier criteria it changes, and records the checks the gate cannot run, and the failing runs, so that they can be checked again later.

## Goals

- Every finding of the plan review's `discrimination` rubric names an implementation that passes the check and violates its criterion.
- `speca --validate` reports, in `result.hints`, a check that cannot tell both sides of a limit, a `for any` criterion with no property check, an `unwanted` criterion checked only through `same_as`, and a package whose criteria are mostly checked through `same_as`.
- One call, `speca --verify-evidence --all`, runs the recorded tests of every package that requires evidence and answers one verdict, so a project can run it in CI.
- `specrun` records a package landed only when the evidence of every package that requires evidence still passes on the base branch, not only the package's own.
- A package that changes behaviour an earlier package specified says which criteria it amends, and the earlier package's tests for them are then reported `amended`, not `fail`.
- A recorded test that fails and then passes when run again alone is reported `flaky` and counted, not mistaken for a regression or hidden as a pass.
- A check the gate cannot run names the environment it needs, and its evidence, recorded there with the commit, expires when a file its task touches changes.
- A recorded failing run names the commit it was made on and can be run again later: `speca` answers whether it still fails.

## Non-goals

- **The mutation measure.** Mutating the code a task touched at the close, and storing the share of mutants its tests kill, is the second part of PRD 01, `evidence_adequacy`. This PRD neither builds nor gates on it.
- **A tool judging meaning.** `speca` does not judge whether a test asserts its criterion's `contract`. That stays the review's; the hints read only the shape of a check.
- **Detecting a test that returns early.** A test that returns before its assertions reports a pass to every runner. Telling it apart from a real pass is left to the mutation measure, which finds it as surviving mutants; `skipped` already never counts as a pass.
- **The reviewer's model.** Which model reviews, and whether a reviewer on a different model from the author is required, is recommendation 4 of the critical review and not settled here.
- **The contract hash and the task lock.** What activation fixes in the frontmatter (issue #184) and a lock for task moves (issue #185).
- **Configuring a project's CI.** `speca` gives a project the command and its exit code; writing a project's CI configuration is the project's.
- **Running out-of-gate checks itself.** `speca` does not reach a cluster, a device or a tool it lacks. A check that needs one is run by a caller who is there; `speca` records what that caller ran.
- **Rewriting existing packages.** Packages already sealed or archived gain no `environment` on their checks and no `amends`; their evidence is verified as it is.

## Background

- **The plan review.** The plan review (`spec --adversarial-plan`, and the af-spec skill's review in a session) has three rubrics, `zero_decision`, `grounding` and `steering`. Rubric 5 of `zero_decision` asks whether two coders could write code one check passes and another fails; none asks whether a wrong implementation passes the check. Findings are triaged four ways (ADR 16) and the review blocks nothing.
- **The authoring hints.** `speca --validate` reports authoring hints in `result.hints` beside the verdict, never in it (ADR 20): today `vague_language`, `line_reference` and the foreign test command.
- **The check.** A criterion's `check` is its own (`kind` unit, integration or property; `setup`; `pseudocode`) or `same_as` another criterion or a path's smoke check. A smoke check names its `real_components`. Nothing in a check says where it can run.
- **The verify form.** `speca <package> --verify-evidence` runs every recorded test of every done task of one package on the tree as it is and answers `pass`, `fail` or `not_run`, writing nothing; with no package it is a usage error. `specrun` runs it for the landing package only, on the base branch (package 37). `skipped` is never a pass, at the close or in the verify.
- **The failing run.** The evidence call records each failing run with its time and the git tree id of the working tree. The tree's objects are written to a temporary directory and removed, so the tree cannot be read back, and nothing names the commit it was made on.
- **Supersession and handoffs.** A whole package can be superseded (`speca <old> --status superseded --by <new>`), and the new one lists it in `supersedes`. A package that changes part of what an earlier one specified has no way to say so; handoffs (ADR 24) connect packages in the other direction.
- **What the audit found.** The audit read every criterion of 22 packages against its test and the code, and mutated a sample. Of 549 criteria, 440 were verified; 44 were partly tested, 39 tested against something other than the criterion, 41 had tests that never run in the gate (they need a booted system or a tool), 12 had none. Of 66 sampled criteria, 3 had a test that the mutant survived and 3 had no runnable test. Of 590 recorded evidence tests, 319 pass under the project's runner today: 174 were renamed with a crate and about 50 deleted with a package's code, by later packages, and nothing reported it. None of the 154 recorded tree ids could be found.

## Requirements

### The plan review asks whether a wrong implementation passes

The plan review gains a fourth rubric, `discrimination`, in `spec --adversarial-plan` and in the af-spec skill's review. For every criterion and its check, the reviewer tries to name an implementation that passes the check and violates the criterion.

The rubric asks, of each check: (1) a value the criterion states (a default, a limit, a constant, a message): is it asserted against the value the production code uses, not one the test sets itself? (2) a limit: are both sides asserted, at the limit and one past it? (3) a condition with alternatives ("A or B", a list): is each alternative exercised? (4) an assertion that something is absent, refused or not called: does the same setup also show it present where the criterion says it is? (5) a `same_as`: does the named check assert this criterion's `contract`? (6) does the check assert what a caller sees, or an exact invocation (arguments, call order) the criterion does not require? (7) a stand-in for an external program or service: is the stand-in held to the real program's recorded output? (8) a smoke check: do its `real_components` go through the production wiring and defaults?

Every finding of the rubric carries `counterexample`: the implementation, in 1 to 300 characters, that passes the check and violates the criterion. A finding without one is dropped before triage and counted as dropped in the review's result.

A finding on an `unwanted` criterion is `critical`; on any other criterion `major`. Findings are triaged as today (ADR 16).

The rubric reads every `unwanted` criterion and every criterion with a `same_as` check. Of the others it reads all in a package of at most 20 criteria, and otherwise 20 chosen at random, with the seed in the review's result.

An unresolved `critical` finding of the rubric is reported in the review's result and counted there; it does not block activation.

### speca flags the check shapes that let a wrong implementation through

`speca --validate` reports four new authoring hints in `result.hints`. Like the others they are never findings of the verdict and never block an activation.

`check_limit_one_side`: a criterion whose `condition` or `action` states a whole number after one of *at most*, *at least*, *more than*, *fewer than*, *less than*, *up to*, *exceeds*, *within*, whose own check's `pseudocode` names fewer than two of that number, the number less one and the number plus one. The message names the number.

`check_for_any_not_property`: a criterion whose `action` begins *for any* or *for every* and whose own check's `kind` is not `property` (recommendation 5 of the critical review).

`check_unwanted_shared`: an `unwanted` criterion whose check is `same_as`. The message says that the failure's `contract` is asserted only if the named check asserts it.

`checks_mostly_shared`: a package in which more than half of the criteria have a `same_as` check. The message gives the count.

`spec` sends the four hints back to the plan phase once, as it does `vague_language`, and does not refuse the plan for them.

### The evidence of every package is checked at once

`speca --verify-evidence --all` runs the recorded tests of every done task of every package under the spec root that requires evidence, archived ones included, and answers one verdict. It writes nothing.

The result holds one entry per package with the verdict and the counts of its one-package form, and the overall verdict: `fail` when any package is `fail`, else `not_run` when any is `not_run`, else `pass`. The exit code is that of the one-package form for the overall verdict.

A test identifier recorded by several tasks or packages runs once, and its result counts for each.

A superseded package is listed with the verdict `superseded` and its tests are not run. A test of an amended criterion is not run and is listed `amended` (see the amends area).

`--timeout` bounds each call of the evidence runner. A package with no runner (no `go.mod` and no `evidence_tests`) is `not_run` with the reason.

`docs/speca.md` shows the call as the step a project adds to its CI, with the exit codes.

### Flow: Flow: A landing checks every package's evidence

`specrun` checks, before it records a package landed, that the package did not break the evidence of the packages before it.

Where it runs `speca <package> --verify-evidence` today, `specrun` runs `speca --verify-evidence --all` on the base branch.

On `fail` the loop stops with the reason `evidence_failed`, as today, and names each package and test that is not `pass`; a failing test of another package is named with that package.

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

### A check the gate cannot run says what it needs

A check and a smoke check may name `environment`, a slug of 1 to 40 characters (`cluster`, `device`, `kubectl`), for a check that the gate cannot run. A check without one runs in the gate, as every check does today.

`speca <package>` and `speca --list` report, per package, the criteria by environment and, for each environment, how many have current evidence.

`speca <package> --verify-evidence --environment <name>`, run by a caller in that environment, runs only the recorded tests of entries whose criterion's check names it, and records with each test its status, the time, the commit `HEAD` names and whether the tree differed from it. This is the one verify call that writes, and it writes only those records into `progress.json`.

At `--state done`, an entry whose check names an environment needs its failing run as any entry does, and no passing run. Until an environment record of a pass exists for each of its tests, both verify forms list the task `unverified` for that environment.

A record is `stale` when a file the task `touches` differs between its commit and the tree being verified. The verify forms without `--environment` do not run environment tests; they list each as `current`, `stale` or `missing` and count them per environment. They change the verdict to `fail` only under `--strict-environments`.

A test that the runner reports `skipped` in the environment is not a pass and is recorded as `skipped`.

### A failing run can be made again

The evidence call records, with each failing run, the commit `HEAD` names and the changes of the working tree against it, so that the failing run can be made again.

The changes are kept as a patch file beside the package, committed with it, at most 1 MiB per failing run. Above that the patch is not stored, the run records the commit alone, and a low warning `evidence_red_not_stored` says so.

`speca <package> --replay-red --task N` rebuilds the tree of each failing run of the task in a temporary work tree, runs the tests recorded on it, and answers `reproduced` (each still fails), `not_reproduced` (naming the tests that pass) or `not_run` (the commit or the changes cannot be found, or no runner). It writes nothing in `--dir` and removes the work tree.

A failing run recorded before this change has no commit; `--replay-red` answers `not_run` for it with that reason.

### Constraint: Constraint: The format stays version 3

Every addition is an optional field of format version 3: `environment` on a check and a smoke check, `amends` and `amends_reason` on a criterion, and the environment record and the commit on an evidence run. A package written before them validates unchanged.

## Design Decisions

1. **Is check adequacy judged by a tool or by the review?** (provisional) By the review, with a counterexample required, plus four hints that read only the shape of a check. Why: Whether a check asserts a contract is a judgement of meaning (ADR 18 keeps word checks out of the verdict); the shapes the hints read are the ones the audit found most often.
2. **Does the rubric read every criterion?** (provisional) Every `unwanted` criterion and every criterion with a `same_as` check; of the rest, every one in a package of up to 20 criteria, else a sample of 20. Why: Most surviving defects in the audit were on failure contracts and shared checks; a review of every criterion of a large package costs more than it finds.
3. **Does an unresolved critical `discrimination` finding block activation?** (provisional) No in this PRD: it is reported in the review's result and in the package report, and counted. Why: The review has no record yet of how often its critical findings are right; gate once there is one, as PRD 01 did for the mutation score.
4. **Which packages' evidence does a landing check?** (provisional) Every package that requires evidence. Why: The audit's decayed evidence was broken by later packages that did not depend on the earlier ones; the evidence tests are a subset of the suite, so the cost is bounded.
5. **Is there a flaky budget?** (provisional) Yes: the overall verdict is `fail` when more than 3 tests are flaky in one call. Why: A few flaky tests should not stop the loop; many mean the evidence no longer says anything.
6. **What does the close of an environment entry need?** (provisional) The failing run only; the entry's pass comes from an environment record, and until there is one the task is listed `unverified` by the verify forms. Why: The implementer is usually not in the environment; refusing the close would push them to `--force`, which tells a later reader less.
7. **Does a stale or missing environment record fail the verdict?** (provisional) It is reported only, counted per environment, and fails the verdict only with `--strict-environments`. Why: The gate cannot make the record current itself; failing every landing on it would stop the loop for something it cannot fix.
8. **Where are a failing run's changes kept?** (provisional) As a patch file committed beside the package, at most 1 MiB; above that the patch is not stored and a low warning `evidence_red_not_stored` says so. Why: A git ref is lost unless someone pushes refs; a committed patch travels with the package and can be read in review. Test-first changes are small.
9. **One package or several?** (provisional) Three, in order: the review and the hints; the evidence of every package with amends and flaky tests; the environments and the replayed failing run. Why: The first changes only the authoring side and can land alone; the third builds on the verify forms the second changes.

## Sequencing

1. **check_discrimination**: The `discrimination` rubric and the four authoring hints.
2. **evidence_across_packages**: `--verify-evidence --all`, the landing check over every package, `amends`, and flaky tests.
3. **evidence_beyond_gate**: The `environment` of a check with its records, and `--replay-red`. After: evidence_across_packages.

## Dependencies

- Package 37 (active, every task done) made `specrun` run the verify form at a landing and keeps forced closes and `no_red` visible; this widens that check to every package.
- Package 28 (active, every task done) delivered the evidence form, the close and `--verify-evidence`, which gain the environment record, the commit of a failing run and `--all`.
- Package 20 (active, every task done) delivered `specrun` and its ledger, which gains the flaky count.
- Package 26 (active, every task done) delivered handoffs and the cross-spec direction rule that `amends` follows.
- The plan review of ADR 17 and ADR 21, which gains its fourth rubric in `specgen` and in the af-spec skill.
- PRD 01's second part, `evidence_adequacy`, is not yet a package. This PRD does not depend on it; the two together cover what the critical review's first recommendation asks.

## Glossary

- **counterexample**: an implementation that passes a check and violates the check's criterion.
- **positive control**: in a check that asserts something is absent, a case in the same setup where it must be present, so that the absence is not the check's own blind spot.
- **amend**: a later criterion's declaration that it changes a criterion of an earlier package, whose tests then no longer have to pass.
- **environment**: what a check needs that the gate does not have (a cluster, a device, a tool), by name.
- **environment record**: the result of a test run in its environment, with the commit and the time; `stale` once a file its task touches has changed since that commit.
- **flaky**: a recorded test that did not pass and then passed when run again alone in the same call.
