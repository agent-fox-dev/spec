---
spec_id: "41"
spec_name: "evidence_adequacy"
title: "Bind a task's evidence to the test that failed and the change that passed it"
status: "archived"
created_at: "2026-12-18T16:52:47Z"
intent_hash: "035046348b27f6f1601f34f184061dadd8992575621e766cbf84527d4b83b738"
contract_hash:
  requirements.json: "f7895e10f6e405617c1f82cfe8479a18b6d92c1a336177c55cc1b7d751933d69"
  tasks.json: "6af54a2df385fdc365a57a686316b1535079348b24c755d542da34cbdf0f0ecc"
schema_version: 3
source: ".specs/prd/01-bind-evidence-to-test-and-change.prd.json"
---

# Bind a task's evidence to the test that failed and the change that passed it

## Intent

A task that closes on evidence should mean that the tests which now pass are the tests that were seen failing, that they pass because of the task's change, and that they would notice if that change were wrong. Today the close proves only that a test of a given name failed once and passes now. This makes the record say what happened between the two runs, keeps every exemption and forced close where a later reader finds it, has the implementation loop check the evidence itself, and measures whether the tests can tell a wrong implementation from a right one.

## Goals

- A close reports, for a project that names a mutation command, how many of the mutants of the lines the task changed its tests killed, and stores the two numbers with the task.
- `speca <package>` shows the two numbers on the task after the close has returned.
- A close whose tests kill fewer than 60 % of at least 5 mutants says so in a medium warning, with the surviving lines, and still closes.
- A close whose measure could not be taken says why in a low warning, stores nothing, and still closes.
- A package that names no mutation command closes as it does today: nothing is run and nothing is warned.

## Non-goals

- **The same test, the different tree, the durable record and the landing check.** They are the first part of this PRD's split, package 37, `evidence_binding`.
- **Refusing a close on its score.** A low score warns; the close is not refused. There is no data yet on what this kit's tests score.
- **A mutation engine in `speca`.** `speca` mutates no code itself; the project's tool does, through a line protocol, as `evidence_tests` runs the tests.
- **Mutating for the integration task.** Its paths were made live by the tasks before it; it runs no mutation.
- **Measuring again later.** `--verify-evidence`, `--verify-evidence --all` and `specrun` run no mutation and read no score.
- **Judging what a test asserts.** That stays a review.
- **Evidence already recorded.** Tasks closed before a package names `mutation_tests` gain no record.

## Background

ADR 26 made a task of an active package with a `contract_hash` close on evidence; ADR 35 had the close inspect what changed between the failing and the passing run; package 37 made the test the same test and the tree a different tree; package 40 (ADR 42) recorded with each failing run the commit `HEAD` named and the patch, under the package's `red/`, that rebuilds the run's tree from it, and `speca <package> --replay-red --task N` rebuilds that tree in a temporary directory.

- **The close.** `cmd/speca/close.go`, `closeOnEvidence`: after the state machine's checks, every owned criterion needs an entry, every test of an implement task a failing run or `no_red`, every test a pass now (`runEvidenceTests`, through `internal/evidence`), the entries' `files` their recorded hashes, no test may pass on the tree it failed on, and a task that names its test files may not have changed only tests. Then each passing run is recorded and the states and evidence are written in one write. `--dry-run` runs the tests and the checks and writes nothing; `--force` runs nothing and records `forced`.
- **The evidence runner.** `internal/evidence`: `Runner.Run` splits the `evidence_tests` command as the gate splits one, puts one argument per test in place of `{tests}`, starts it with no shell in a process group of its own under `--timeout`, ends the group at the timeout, and reads one JSON line per test from stdout. Without the command, a `--dir` with a `go.mod` uses the runner built into `speca`.
- **The task's files.** `touchedFiles` in `cmd/speca/evidence.go` lists the files a task's `touches` name, a directory standing for the files in it git lists as tracked or untracked and not ignored, at most 200; the evidence call records them as `touched`.
- **The rebuilt tree.** `cmd/speca/replay.go` writes a commit's files into a temporary directory through an index of its own (`exportCommit`), applies the stored patch with `git apply --binary`, and removes the directory however the call ends.
- **The validation of a command.** `afspec/validate.go` holds `evidence_tests_placeholder`: the command, split as the gate splits it, has `{tests}` exactly once as an argument of its own.
- **What the research says.** Requirements coverage does not imply fault finding (Staats, Whalen, Rajan, Heimdahl); LLM-written oracles reach a mutation score near 43 %; agents edit assertions to pass at rates up to about 12 % (ImpossibleBench). The sources are listed in the critical review.

## Requirements

### The tests can tell a wrong change from a right one

A project may name `test_commands.mutation_tests`: a command holding `{files}` and `{tests}`, each exactly once as an argument of its own, that mutates the given files, runs the given tests against each mutant and prints one JSON line per mutant on stdout, `{"file": …, "line": …, "status": "killed" | "survived" | "timeout" | "invalid"}`.

At `--state done` of an implement task, after its tests pass, `speca` calls the command with the files of the task's `touches` that changed since the failing run and are not among the entries' `files`, and with the task's tests. It counts the mutants on lines that changed, `killed` and `timeout` as killed, `invalid` as not counted.

The close stores `mutation: {killed, total}` with the task, and `speca <package>` shows it. The lines of the survivors, at most 20, are in the call's result.

Below 60 % killed, with at least 5 mutants counted, the close adds a medium warning `evidence_mutation_low` with the survivors. The close is not refused.

The command runs under the call's `--timeout`. When it times out, or prints no line, or exits non-zero with no line, the close goes on with a low warning `evidence_mutation_not_run` and the reason, and stores nothing.

Without `mutation_tests` nothing is run and nothing is warned. A command without its two placeholders is the validation error `mutation_tests_placeholder`.

The integration task runs no mutation.

The implementer records the task's tests failing, writes the code, and runs `speca NN --task N --state done`; `speca` runs the tests through the evidence runner and sees them pass; it rebuilds the tree of the failing run, finds the files and lines the task changed outside its tests, and runs the project's mutation command on them with the task's tests; it stores `mutation: {killed, total}` with the task in `progress.json`, warns when the share killed is low, and `speca NN` shows the numbers on the task.

### Constraint: the format stays version 3

The additions are optional fields of format version 3: `mutation_tests` in `test_commands` and `mutation` on a progress task entry. A package written before them validates unchanged, and adding `mutation_tests` to an active package is contract drift, as any change to `tasks.json` is. Linux and macOS; `git` as today.

## Design Decisions

1. **Does `speca` mutate code itself or call a project command?** A project command, `test_commands.mutation_tests`, with a line protocol like that of `evidence_tests`. No built-in mutator. Why: any language through one protocol; an engine is a package of its own.
2. **Does a low mutation score refuse the close?** No: a medium warning below 60 % with at least 5 mutants, and the numbers are stored. Why: there is no data yet on what this kit's tests score; measure before gating.
3. **One package or several?** Two, in order: the binding (package 37), then this adequacy measure. Why: the mutation protocol is independent and the riskiest part.
4. **What "since the failing run" is measured from.** The tree of the task's earliest failing run, by its time, ties broken by the order the entries name the tests, rebuilt from its commit and its stored patch as the replay form rebuilds it, in a temporary directory removed however the call ends. Why: it is the last state before the task's implementation that the record can rebuild; the touched hashes say that a file changed, not which lines.
5. **Which files are given.** The files the task's `touches` name, listed as the evidence call lists them for `touched` (a directory as the files git lists in it, tracked or untracked and not ignored, at most 200), less every file an entry of the task names in `files`, whose bytes at the close differ from that path in the rebuilt tree or which that tree does not hold. A file gone at the close is not given. They are given as paths from the repository's top level, with forward slashes, in path order. Why: the code the task changed, and not its tests, is what a mutant should be made of.
6. **Which lines changed.** A line of a given file, as it is at the close, counted from 1, that a line diff from the same path in the rebuilt tree marks as added or replaced; every line of a file the rebuilt tree does not hold. Why: a mutant of a line the task did not write measures somebody else's tests.
7. **Which tests are given.** Every test of the task's evidence entries that the close ran, each once, in the order the entries name them; a test whose entries all cover a criterion whose check runs in an environment is not given. Why: they are the tests the close just saw pass on this tree.
8. **How the command is run.** As the evidence command is: split as the gate splits a command, `{files}` and `{tests}` each replaced by one argument per file or test, started with no shell in `--dir`, in a process group of its own, under `--timeout` (a budget of its own, the same length as the tests' run), every process it started ended at the timeout. Why: one way to run a project's command, with the limits the gate already proved.
9. **How the lines are read.** A line of stdout that is a JSON object with `file` equal to a path given, `line` a positive integer and `status` one of `killed`, `survived`, `timeout`, `invalid` is a mutant line; every other line is ignored. A mutant line on a changed line counts: `killed` and `timeout` as killed, `survived` as counted and not killed, `invalid` not at all. A command that exits non-zero after printing a mutant line is read as one that exits 0, mutation tools ending in failure when a mutant survives. Why: the same tolerance as the evidence runner's protocol, and a non-zero exit is not a broken tool.
10. **When the measure is not taken.** The close still goes on, stores no `mutation`, and warns low `evidence_mutation_not_run` with one reason: the command did not end within `--timeout`, could not start, or printed no mutant line; the task changed no file outside its tests; the tree of its earliest failing run cannot be rebuilt (no failing run with a commit, which includes outside a git work tree and a task whose every test is exempt; a commit the repository does not hold; a patch file that is missing or was not stored). Why: a measure that could not be taken is said, not guessed.
11. **A run that counts nothing.** Mutant lines that all fall on unchanged lines store `mutation: {killed: 0, total: 0}` and warn of nothing. Why: the command ran and found no mutant of the change, which is a record; fewer than 5 mutants never warns.
12. **The call's result.** `result.mutation` lists each task the call measured, in task order: `{task, killed, total, survivors}`, `survivors` the `{file, line}` of the surviving mutants that were counted, in file then line order, at most the first 20. A task whose measure was not taken is not listed. Why: the survivors say where to look, and 20 keep the result readable.
13. **The dry run.** `--state done --dry-run` runs the mutation command as it runs the tests, reports `result.mutation` and its warnings, and writes nothing. Why: a dry run runs every check of the call.
14. **When nothing is run.** A close of the integration task, a close with `--force`, a close that is refused, and a close in a package whose `test_commands` names no `mutation_tests` run no mutation command, store no `mutation` and warn of nothing about it. Why: the measure belongs to a close on evidence that passed.
15. **A move to `pending`.** Removes the task's `mutation`, as it removes its evidence, `touched` and `forced`. Why: the task's work is to be done again.
16. **The placeholder rule.** `mutation_tests_placeholder` is an error when the command cannot be split, or has not exactly one argument that is `{files}` and exactly one that is `{tests}`, or holds either placeholder inside another argument. Why: the rule of `evidence_tests_placeholder`, for two placeholders.
17. **Profile and dependencies.** `full`, with one execution path. Package 28 (the evidence form, the close, the evidence runner), package 37 (the entries' `files`, the touched files and the close's checks) and package 40 (the commit and the patch of a failing run, and the rebuild the replay form uses). Why: each is extended or reused here.

## Sequencing

1. **evidence_binding**: The same test, the different tree, the durable record and the landing check. Package 37.
2. **evidence_adequacy**: The `mutation_tests` command, its run at the close and its record. This package.

## Dependencies

- Package 28 (active, every task done) delivered the evidence form, the close and the evidence runner, which the mutation run follows.
- Package 37 (active, every task done) delivered the entries' `files`, the touched files and the close's checks, after which the mutation runs.
- Package 40 (active, every task done) delivered the commit and the patch of a failing run and the rebuild of its tree, from which the changed lines are read.
- ADR 26, ADR 35 and ADR 42 record the close on evidence, what it inspects between the two runs, and the record of a failing run's tree; a new ADR records the measure.

## Glossary

- **failing run**: the run of a test recorded by the evidence call, before the task's implementation; also called the red run.
- **mutant**: a copy of the code with one small change (an operator, a constant, a removed statement). A test suite kills a mutant when a test fails on it.
- **changed line**: a line of a file at the close that a line diff from the tree of the task's earliest failing run marks as added or replaced.
- **requires evidence**: said of a package that is active and has a `contract_hash` (ADR 26).
