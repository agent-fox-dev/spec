---
spec_id: "40"
spec_name: "evidence_beyond_gate"
title: "Record the checks the gate cannot run, and keep a failing run that can be made again"
status: "archived"
created_at: "2026-12-18T10:01:58Z"
intent_hash: "e914dafa9d01ce6406d5970c6fa2aa48dbb2324351b972ad3cf12923d5c19df7"
contract_hash:
  requirements.json: "361ad13d90b64fccb88f6f0b087e501cac72cbfe9a05c93f9f5365bd5123034b"
  tasks.json: "7e786c0ca22acb1fe43971d41463725dfd7232ea8b0f90e56be9d62612db0e7d"
schema_version: 3
source: ".specs/prd/02-prove-checks-discriminate-and-keep-evidence-current.prd.json"
---

# Record the checks the gate cannot run, and keep a failing run that can be made again

## Intent

A package promises that every criterion is checked, and a closed task promises that its tests failed before the change and pass after it. An audit of a repository built entirely with the kit found both promises weaker than they read. About one criterion in five had a test that a wrong implementation also passes: a default asserted against a value the test chose, one side of a limit, one alternative of an "A or B" condition, an absence asserted with no case where the thing is present, a `same_as` whose named check asserts something else. And "done" decayed after the close: later packages renamed, rewrote and deleted the tests an earlier package's evidence names, nothing noticed, and the recorded failing runs could not be found again. This makes the plan review ask of every check whether a wrong implementation passes it, has `speca` flag the check shapes that most often let one through, checks the evidence of every package at once and at every landing, lets a later package say which earlier criteria it changes, and records the checks the gate cannot run, and the failing runs, so that they can be checked again later.

## Goals

- A check the gate cannot run names the environment it needs, and its evidence, recorded there with the commit, expires when a file its task touches changes.
- A recorded failing run names the commit it was made on and can be run again later: `speca` answers whether it still fails.

## Non-goals

- **The plan review's rubric and the check-shape hints.** Package 38, `check_discrimination`.
- **The evidence of every package, amends and flaky tests.** Package 39, `evidence_across_packages`, which this package builds on.
- **Running out-of-gate checks itself.** `speca` does not reach a cluster, a device or a tool it lacks. A check that needs one is run by a caller who is there; `speca` records what that caller ran.
- **The mutation measure.** The second part of PRD 01, `evidence_adequacy`.
- **Configuring a project's CI.** `speca` gives a project the commands and their results.
- **Rewriting existing packages.** Packages already sealed or archived gain no `environment` on their checks; failing runs recorded before this change keep the record they have.

## Background

- **The check.** A criterion's `check` is its own (`kind`, `setup`, `pseudocode`) or `same_as` another criterion or a path's smoke check. A smoke check names its `real_components`. Nothing in a check says where it can run, so a check that needs a booted system or a tool runs nowhere: the audit found 41 of 549 criteria whose tests never run in the gate.
- **The evidence form and the close.** `speca <package> --task N --evidence <file>` (`cmd/speca/evidence.go`) runs the tests of each entry, records each test that fails as its failing run, with its time and the git tree id of the working tree (`internal/gate`'s tree: tracked and untracked files, ignored ones left out, the package's own `progress.json` left out), and writes `progress.json` and no other file. `--state done` (`cmd/speca/close.go`) runs every recorded test of the task again and closes it only when each passes, recording the passing run.
- **The verify forms.** `speca <package> --verify-evidence` and, after package 39, `speca --verify-evidence --all` run every recorded test of every done task and answer a verdict, writing nothing.
- **The failing run.** The tree's objects are written to a temporary directory and removed, so the tree cannot be read back, and nothing names the commit it was made on. None of the audit's 154 recorded tree ids could be found.

## Requirements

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

### Constraint: The format stays version 3

Every addition is an optional field of format version 3: `environment` on a check and a smoke check, and the environment record and the commit on an evidence run. A package written before them validates unchanged.

## Design Decisions

1. **What does the close of an environment entry need?** The failing run only; the entry's pass comes from an environment record, and until there is one the task is listed `unverified` for that environment by the verify forms. Why: the implementer is usually not in the environment; refusing the close would push them to `--force`, which tells a later reader less.
2. **Does a stale or missing environment record fail the verdict?** It is reported only, counted per environment, and fails the verdict only with `--strict-environments`. Why: the gate cannot make the record current itself; failing every landing on it would stop the loop for something it cannot fix.
3. **Where are a failing run's changes kept?** As a patch file committed beside the package, at most 1 MiB; above that the patch is not stored and a low warning `evidence_red_not_stored` says so. Why: a git ref is lost unless someone pushes refs; a committed patch travels with the package and can be read in review. Test-first changes are small.
4. **One package or several?** Three; this is the third, after `evidence_across_packages`, whose verify forms it extends. Why: the listing of environment tests is part of both verify forms.
5. **Which criterion names an environment.** A criterion's environment is its own check's `environment`; a criterion whose check is `same_as` another criterion or a path takes that criterion's check's or that path's smoke check's; an entry of the integration task takes its path's smoke check's. `environment` may not sit beside `same_as`. The slug matches `^[a-z0-9]+(-[a-z0-9]+)*$`, 1 to 40 characters. Why: one link, as `same_as` itself is one link; a shared check runs where the check it shares runs.
6. **The environment record.** Each recorded test gains `environment_run`: `{environment, status, at, commit, dirty}`, `status` one of the runner's five, `commit` the full id `HEAD` names, `dirty` true when the working tree differed from that commit. A later record replaces an earlier one. Only a record whose status is `pass` makes the test's evidence `current` or `stale`; any other record, or none, is `missing`. Why: the newest result in the environment is the one that says whether it still holds.
7. **When is a record stale?** When a file under a path of the task's `touches` differs between the record's commit and the working tree being verified, as the gate reads it (tracked and untracked files, ignored ones left out, the package's own `progress.json` and `red/` left out), or when this repository does not hold the record's commit. Why: the touches are what the task said it changes; a commit nobody can read can show nothing current.
8. **What the verify forms show.** Without `--environment`, an environment test is listed with the status `environment`, its `environment` and its `record`: `current`, `stale` or `missing`. Each done task lists in `unverified_environments` the environments of which a test is `stale` or `missing`. The check gains `environments`: per environment, in name order, `{name, current, stale, missing}`, counted by test. `--strict-environments` makes the verdict `fail` when a count of `stale` or `missing` is above 0. `specrun` gives neither flag and names no environment test among the faults it reports. Why: a status of its own keeps an environment test apart from the runner's `missing`, a test that does not exist.
9. **The calls an environment caller makes.** `--environment <name>` goes with `--verify-evidence` and a package alone, and `--strict-environments` with `--verify-evidence` without `--environment`; any other use is a usage error, exit 2. `--environment` writes through the library's progress save, as the evidence form does, and is refused, writing nothing, for a package that does not require evidence (stage `evidence`) or whose contract drifted (stage `status`). A name that no entry of a done task carries answers `not_run` with the reason and writes nothing. Why: the one verify call that writes is held to the rules of the other call that writes.
10. **What the report counts.** `speca <package>` and each entry of `speca --list` gain `environments`: per environment, in name order, `{name, criteria, current}`, the criteria whose check names it and those of them whose every recorded test is `current`. Absent when no check names an environment. Why: a reader sees what is left to run, and where, before calling the verify form.
11. **The failing run's record.** The evidence form records with each failing run `commit`, the full id `HEAD` names, and, when the working tree differs from it, `patch`, the SHA-256 of the patch file `<package>/red/<sha256>.patch`, or `patch_not_stored: true` when the patch was over 1 MiB. The patch is git's binary diff of the commit against the working tree as the gate reads it, untracked files included and the package's own `progress.json` and `red/` left out, so that applied to the commit it gives the recorded tree. Outside a git work tree, or before the first commit, neither is recorded. A dry run writes no patch. Patch files are never deleted by `speca`. Why: the tree id becomes checkable, and a patch named by its hash is written once however many runs share it.
12. **How the tree is rebuilt.** `--replay-red` exports the commit with `git archive` into a temporary directory, applies the patch there with `git apply --binary`, runs the tests recorded on that failing run through the package's evidence runner with that directory as its root, and removes the directory however the call ends. Nothing is written under `--dir`, `.git` included. Why: an export needs no worktree entry in the repository.
13. **The replay's answer.** `result.replay`: `verdict` and `reason`, and one entry per distinct failing run of the task, in the order its tests first name it, `{commit, patch, tree_matches, tests: [{test, status}]}`. `reproduced` when every test of every run is `fail`; else `not_reproduced` when any is `pass`, naming them; else `not_run` naming the tests with other statuses, or the run whose commit is absent, not in this repository, or whose patch file is missing or not stored, or the task's lack of failing runs, or the missing runner. `tree_matches` says whether the rebuilt tree's id is the recorded `tree`. Exit 0 for every verdict; `--replay-red` without `--task`, or with another form, is a usage error. Why: a failing run that no longer fails on its own tree is what the audit could not tell.
14. **Dependencies.** Package 39 (the verify forms with `--all`, `counts` and the faults `specrun` names), package 28 (the evidence form, the close and the progress records) and package 37 (the tree id of the working tree and the files of an entry). Why: each is extended here.
15. **The package directory.** A package may hold `red/`, the patch files of its failing runs, committed with it. It is not part of the contract and not rendered. Why: the PRD keeps the changes beside the package.

## Sequencing

1. **check_discrimination**: The `discrimination` rubric and the four authoring hints. Package 38.
2. **evidence_across_packages**: `--verify-evidence --all`, the landing check over every package, `amends`, and flaky tests. Package 39.
3. **evidence_beyond_gate**: The `environment` of a check with its records, and `--replay-red`. This package.

## Dependencies

- Package 39 (active) delivers `speca --verify-evidence --all`, the counts and the faults `specrun` names, which gain the environment tests.
- Package 28 (active, every task done) delivered the evidence form, the close and `--verify-evidence`, which gain the environment record and the commit of a failing run.
- Package 37 (active, every task done) delivered the tree id of a run and the files of an entry, which the replay checks against.

## Glossary

- **environment**: what a check needs that the gate does not have (a cluster, a device, a tool), by name.
- **environment record**: the result of a test run in its environment, with the commit and the time; `stale` once a file its task touches has changed since that commit.
- **failing run**: the run in which `speca` saw a test fail before its task's change, recorded with the test.
