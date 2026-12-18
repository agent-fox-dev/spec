# 41. Check the evidence of every package at a landing

**Status:** accepted
**Date:** 2026-12-18
**Related:** [ADR 23](23-drive-the-implementation-loop-with-specrun.md), [ADR 26](26-close-a-task-on-evidence.md), [ADR 35](35-inspect-what-changed-between-the-failing-and-the-passing-run.md)

## Context

A task closes on evidence: the tests that cover its criteria, which `speca`
saw fail and then pass (ADR 26). `speca <package> --verify-evidence` runs
them again, and `specrun` ran it at the landing of the package that recorded
them (ADR 35). Nothing ran it after that. A later package could delete a
test an earlier package closed a task on, or change the behaviour it checks,
and land with its own evidence passing: the earlier package's record then
said something that was no longer true, and nobody was told.

Three things made checking every package at every landing hard. A package
that changes an earlier behaviour on purpose had no way to say so, so its
landing would fail on the earlier package's test for doing what it was
asked. A test renamed by a later package broke the earlier record the same
way. And a test that fails now and then would stop a landing the code did
not break.

## Decision

- **One call checks every package.** `speca --verify-evidence --all` runs
  the recorded tests of every package under the spec root and under
  `archive/` that was activated with a `contract_hash`, whatever its status
  since, and answers one verdict over them in `evidence_check_all`, beside
  each package's own. The contract hash, not the status, says a package
  closed its tasks on evidence: a sealed or archived package's record is
  still a claim about the code. A superseded package, and one with no done
  task (`nothing_to_check`), is listed, not run and left out of the
  overall verdict, so a spec root whose packages have not started passes:
  nothing of it can have decayed. A done task closed with `--force` or
  without evidence is something to check, and fails as it does in the
  one-package form (ADR 35), so that a package checked alone and with the
  others gets one answer. The tests of the packages that share a runner run
  in one call of it, each test once.
- **Every landing waits for it.** `specrun` runs it at every landing and at
  every landing a resumed run finds, whether or not the landing package
  requires evidence, and lands only on `pass`, or on `not_run` with the
  reason `no package requires evidence`. Its dry run names the call for
  every package, and a stopped step whose package landed is always taken up
  again, to be verified.
- **A later criterion can amend an earlier one.** A criterion's `amends`
  names criteria of earlier packages it changes on purpose, with an
  `amends_reason`; the cross-spec rule `cross_spec_amends_target` holds each
  to a criterion of a package it depends on, directly or transitively, or
  of a package under `archive/`. While the amending package is `active`,
  `sealed` or `archived`, wherever it is (a superseded one, moved under
  `archive/` too, amends nothing), a test the earlier package maps only to amended
  criteria is `amended` and not run. The earlier package is never edited:
  its report lists `amended_by`, its render does not change. Renaming or
  removing a recorded test is an amendment of the criteria it covers.
- **A test that fails is run again, alone.** When it then passes it is
  `flaky`: counted and listed, and its package does not fail. More than three
  in one call fail the verdict, a test several packages recorded counted
  once, since many flaky tests mean the evidence no
  longer says anything. The landed line of `specrun`'s ledger keeps them, in
  `flaky` and `flaky_tests`. The close of a task runs nothing again: a test
  that fails there refuses the close.
- **The format stays version 3.** `amends` and `amends_reason` are optional
  fields of a criterion, so every package that validated before validates
  the same; the archived packages are a trailing, variadic argument of
  `afspec.ValidateCrossSpec` and `afspec.CrossSpecFindings`, so their
  callers compile unchanged.

## Consequences

- A landing takes as long as every recorded test of every package takes to
  run, at least once, within `specrun`'s 30-minute limit. In this repository
  the call took 48 seconds over ten packages.
- A package that breaks an earlier package's evidence on purpose has to say
  which criteria it amends before it can land. One that does it by accident
  is stopped at its landing, with every failing test named with its package.
- `--all` now also goes with `--verify-evidence`; with a package, or with
  any form other than the verify form, the list, the render and the migrate
  forms, it is a usage error.
- The library's canonical encoder lists every key of a criterion; `amends`
  and `amends_reason` were added to it, so that a save keeps them.
