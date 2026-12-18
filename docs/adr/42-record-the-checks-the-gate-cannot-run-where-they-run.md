# 42. Record the checks the gate cannot run where they run

**Status:** accepted
**Date:** 2026-12-18
**Related:** [ADR 26](26-close-a-task-on-evidence.md), [ADR 35](35-inspect-what-changed-between-the-failing-and-the-passing-run.md), [ADR 41](41-check-the-evidence-of-every-package-at-a-landing.md)

## Context

A task closes on evidence: tests `speca` saw fail before the task and pass
at its close, run again at every landing (ADR 26, ADR 41). That assumes
every test can run where the gate runs. Some cannot: a test that needs a
cluster, a device or a licensed tool skips without it, and a skipped test
neither fails first nor passes at the close. Such a criterion could only be
exempted or closed with `--force`, and either way the record said nothing
about whether it held.

The failing run had a second gap. It recorded the tree id it ran on, which
proves the tree changed before the test passed, but nothing that could
rebuild that tree: once the working tree was committed, nobody could check
that the test really failed there, or still does.

## Decision

- **A check names the environment it needs.** A check and a smoke check may
  carry `environment`, a slug such as `cluster`; a shared check runs where
  the check or the path it names runs (`afspec.(*Spec).EntryEnvironment`).
  The format stays version 3: the field is optional.
- **Its tests are recorded where the environment is.** The failing run is
  required as for any test, recorded with `--evidence` where the test can
  fail. The close runs none of an environment entry's tests and records no
  passing run on it: the gate cannot. `speca --verify-evidence --environment
  <name>`, run where the environment is, runs them and records each one's
  `environment_run`, `{environment, status, at, commit, dirty}`, writing
  `progress.json` alone, and only to a package that takes a write.
- **The record is judged against the code, not the clock.** The verify forms
  do not run these tests; they list each with its record: `current` for a
  pass on a commit from which no file the task touches has changed (the
  whole tree for a task that names no `touches`), `stale` when one has or
  the repository no longer holds the commit, `missing` when there is no
  pass. A stale or missing record is reported, per task and per
  environment, and fails the verdict only under `--strict-environments`, so
  that a landing is not held up by an environment the landing machine does
  not have, and a project that wants it held can say so. `specrun` leaves
  these tests out of the faults it names.
- **A failing run can be rebuilt.** It records the commit `HEAD` names and,
  when the tree differs from it, the SHA-256 of git's binary diff of the
  commit against the tree, stored as `<package>/red/<sha256>.patch` and
  committed with `progress.json`. The tree id, the patch and the records'
  dirtiness all leave out the package's `progress.json` and `red/`, which
  `speca` writes between the runs it compares. A patch over 1 MiB is not
  stored: the run says `patch_not_stored` and a warning gives the size.
  `speca --replay-red --task N` rebuilds each run in a temporary directory
  (the commit's files, then the patch), confirms the tree id, runs the
  tests there and answers `reproduced` when every one fails again; it
  writes nothing under the repository. The commit's files are checked out
  from an index of their own (`git read-tree`, then `git checkout-index`),
  not exported with `git archive`, which applies the `export-ignore` and
  `export-subst` attributes and so rebuilds another tree in a repository
  that uses them.

## Consequences

- A package that needs an environment closes its tasks without `--force`,
  and its report says how many of those criteria are current, per
  environment. Whether they are is a call someone makes where the
  environment is, and a later change to the code the task touches marks it
  stale until it is made again.
- Every failing run on an uncommitted tree adds a patch file to the package,
  usually a few kilobytes: the test the task added and nothing else.
- A failing run recorded before this change has no commit and cannot be
  replayed; the replay says so and answers `not_run`.
- The library's canonical encoder lists every key of a check, a smoke check
  and an evidence run; `environment`, `environment_run`, `commit`, `patch`
  and `patch_not_stored` were added to it, so that a save keeps them.
