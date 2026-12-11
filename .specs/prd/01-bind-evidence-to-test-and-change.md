<!-- Generated from 01-bind-evidence-to-test-and-change.prd.json. Do not edit: change that file, or run specp 01-bind-evidence-to-test-and-change.prd.json --render. -->

# Bind a task's evidence to the test that failed and the change that passed it

## Intent

A task that closes on evidence should mean that the tests which now pass are the tests that were seen failing, that they pass because of the task's change, and that they would notice if that change were wrong. Today the close proves only that a test of a given name failed once and passes now. This makes the record say what happened between the two runs, keeps every exemption and forced close where a later reader finds it, has the implementation loop check the evidence itself, and measures whether the tests can tell a wrong implementation from a right one.

## Goals

- A task of a package that requires evidence closes only when each of its tests is, byte for byte, the test whose failing run was recorded, or the difference is declared and stored.
- A close on the tree the failing run was recorded on is refused.
- A task closed with `--force`, an entry exempt with `no_red` and a test changed after its failing run are each readable from `progress.json` and from `speca <package>` after the call that made them has returned.
- Sealing a package that holds a forced close is refused without `--force`.
- `specrun` calls a package that requires evidence landed only after `speca <package> --verify-evidence`, run by `specrun` itself on the base branch, answers `pass`.
- A close reports, for a project that names a mutation command, how many of the mutants of the lines the task changed its tests killed, and stores the two numbers with the task.

## Non-goals

- **Judging what a test asserts.** A check that a test asserts what its criterion's `contract` says. That is a judgement of meaning and stays a review; a rubric for the plan review is recommendation 4 of the critical review and a later PRD.
- **Signing the progress file.** `progress.json` stays unhashed and unsigned. A person with an editor can still write a state by hand; this PRD is about what an agent using the tools can leave behind.
- **Closing the contract hash.** What activation fixes in the frontmatter is issue #184.
- **Locking task moves.** A lock for task moves is issue #185.
- **Hardening the runners.** Refusing a test identifier that begins with `-` is issue #192, and the custom runner's exit code and forgeable result lines are issue #193.
- **Dropped tasks and repairs at a landing.** What `specrun` does with a package whose tasks are all `dropped`, and when a repair counts as fixed, is issue #191.
- **Evidence already recorded.** Packages 29 to 36, whose tasks are closed, are not checked again and gain no record.
- **A mutation engine in `speca`.** `speca` does not mutate code itself in this PRD; the project's tool does, as with `evidence_tests`.

## Background

ADR 26 made a task of an active package with a `contract_hash` close on evidence, and said what that does not cover: `speca` "does not judge whether the test asserts what its check says, nor inspect what changed between the failing and the passing run. Those stay reviews." The critical review found that the second half is checkable by a tool and that leaving it unchecked empties the first.

- **The evidence form.** `speca <package> --task N --evidence <file>` runs the tests the file maps to the task's criteria and records each failing run with its time and the working tree's git tree id. Its only precondition on the task is that it is `in_progress`. A recorded failing run is kept by test identifier whatever the test is later.
- **The close.** `--state done` requires an entry per owned criterion, a failing run or `no_red` per test, and a pass now; it records the passing run with its time and tree id. The two tree ids are never compared. With `--force` it closes with a high warning in that call's output and writes nothing about it.
- **The tree id.** The tree id covers tracked and untracked files and leaves ignored ones out. Its objects are written to a temporary directory that is removed, so a recorded tree id cannot be read back later.
- **The verify form.** `speca <package> --verify-evidence` runs every recorded test of every done task on the tree as it is and answers `pass`, `fail` or `not_run` in `result.evidence_check`. It leaves out a done task with no evidence. Only the af-impl skill's prose asks for it.
- **The landing checks.** `specrun` calls a package landed when the base branch is checked out, the tree is clean, `HEAD` moved and no task is `pending` or `in_progress`. It runs no test.
- **What the packages show.** In the eight packages that require evidence, 41 of 376 recorded tests have no failing run, 11 of 148 entries carry `no_red`, and every test of a task carries one red tree and one green tree.
- **What the research says.** Requirements coverage does not imply fault finding (Staats, Whalen, Rajan, Heimdahl); LLM-written oracles reach a mutation score near 43 %; agents edit assertions to pass at rates up to about 12 % (ImpossibleBench). The sources are listed in the critical review.

## Requirements

### The test that passes is the test that failed

An evidence file may name, for each entry, the files that hold its tests (`files`, repository-relative paths). At the evidence call `speca` stores a SHA-256 of each named file with the failing run.

At `--state done`, `speca` hashes the same files again. When every one is unchanged the close goes on as today.

When a named file differs from its recorded hash, the close is refused at stage `evidence` with exit code 1, nothing is written, and the message names each changed file and the two ways on: record the evidence again, or declare the change.

Recording the evidence again for a task replaces the failing run of a test whose file changed: the test is run, and it must fail, or its entry must carry `no_red`.

An entry may carry `changed_after_red`, a reason of 1 to 500 characters. With it the close goes on, stores the reason and both hashes, and adds a medium warning `evidence_test_changed` naming the entry.

A named file that does not exist at the evidence call, or is outside the repository, refuses the call as a usage error (exit code 2) that names it; nothing is written.

An entry of an implement task with no `files` closes as today with a low warning `evidence_files_unnamed` naming the entry, stored with the entry.

### The change lies between the two runs

A passing run is recorded only on a tree other than the one its failing run was recorded on.

At `--state done`, a test whose failing run carries the tree id of the working tree as it is now refuses the close at stage `evidence`, exit code 1: the message says that nothing changed since the test failed. This cannot happen for a passing test on an unchanged tree unless the test is not deterministic, and the message says so.

When the files that differ between the tree of the failing run and the tree of the close are all among the entries' `files`, the close is refused the same way: the message says that only tests changed. To make this checkable `speca` stores, at the evidence call, the hash of every file the task's `touches` names. The rule applies to a task whose every entry names its `files`; for any other it is skipped, and the warning `evidence_files_unnamed` already says so.

Outside a git work tree no tree id exists; the close goes on as today with the existing behaviour and a low warning `evidence_no_tree`.

### Exemptions and forced closes stay visible

What a close left unchecked is stored with the task in `progress.json` and shown by `speca <package>`.

A task closed with `--force` in a package that requires evidence gains `forced` in its progress entry: the time of the close. A move back to `pending` removes it.

`speca <package>` reports, for a package that requires evidence, `evidence_summary`: the number of done tasks, of forced closes, of entries with `no_red`, of entries with `changed_after_red`, of entries with no `files`, and of tests with no failing run. `speca --list` gives the same counts per package.

`speca <package> --verify-evidence` lists a done task with no evidence, and a forced one, as `unverified`, and its verdict is `fail` when any is. Today it leaves them out and can answer `pass`.

`speca <package> --status sealed` on a package with a forced close is refused at stage `status` with a `fix_hint` of `--force`, naming the tasks; with `--force` it seals and warns high.

### Flow: The loop checks the evidence itself

After a session that left a package with no open task, and before it records the package landed, `specrun` runs `speca <package> --verify-evidence` on the base branch for a package that requires evidence.

On `pass` the package is recorded landed as today, and the ledger line carries the verdict.

On `fail` the loop stops with the reason `evidence_failed`, names each test that is not `pass` and each task that is `unverified`, and records nothing as landed. A following run finds the package as the stopped step, as for the other landing checks.

On `not_run` (no runner, a timeout, `speca` not installed) the loop stops with the reason `evidence_not_run` and the reason `speca` gave.

The operator runs `specrun`; the session implements package NN and merges it; `specrun` runs `speca NN --verify-evidence` on the base branch; the tests of every done task run through the evidence runner; the ledger gains a landed line with `evidence: pass`, or the loop stops and prints the tests that failed.

Under `--dry-run` the call is named in the plan and not made.

### The tests can tell a wrong change from a right one

A project may name `test_commands.mutation_tests`: a command holding `{files}` and `{tests}`, each exactly once as an argument of its own, that mutates the given files, runs the given tests against each mutant and prints one JSON line per mutant on stdout, `{"file": …, "line": …, "status": "killed" | "survived" | "timeout" | "invalid"}`.

At `--state done` of an implement task, after its tests pass, `speca` calls the command with the files of the task's `touches` that changed since the failing run and are not among the entries' `files`, and with the task's tests. It counts the mutants on lines that changed, `killed` and `timeout` as killed, `invalid` as not counted.

The close stores `mutation: {killed, total}` with the task, and `speca <package>` shows it. The lines of the survivors, at most 20, are in the call's result.

Below 60 % killed, with at least 5 mutants counted, the close adds a medium warning `evidence_mutation_low` with the survivors. The close is not refused.

The command runs under the call's `--timeout`. When it times out, or prints no line, or exits non-zero with no line, the close goes on with a low warning `evidence_mutation_not_run` and the reason, and stores nothing.

Without `mutation_tests` nothing is run and nothing is warned. A command without its two placeholders is the validation error `mutation_tests_placeholder`.

The integration task runs no mutation.

### Constraint: Constraint: the format stays version 3

The additions are optional fields of format version 3: `files`, `changed_after_red` and file hashes on an evidence entry, `forced` and `mutation` on a progress task entry, `mutation_tests` in `test_commands`. A package written before them validates unchanged, and adding `mutation_tests` to an active package is contract drift, as any change to `tasks.json` is. Linux and macOS; `git` as today.

## Design Decisions

1. **How does `speca` learn which files hold a test?** The evidence file names them per entry (`files`). Why: One rule for every language; a custom runner cannot find them.
2. **Is an entry without `files` refused or warned?** Warned (low, stored), not refused. Why: Running implementations are not stopped; it can become an error later.
3. **Is a test changed after its failing run a refusal or a warning?** A refusal, with two ways on: record the evidence again, or declare `changed_after_red` with a reason. Why: A warning nobody reads changes nothing; the declaration leaves a record.
4. **Should a close be refused when only test files changed between red and green?** Yes, the close is refused. Why: It is the cheapest sign that a test was edited to pass.
5. **Should `no_red` be capped per task or per package?** No cap. It is counted in `evidence_summary` and stays a low warning. Why: It has legitimate uses, 11 of 148 entries today.
6. **Does a forced close block sealing?** Yes: sealing is refused without `--force`, and `--verify-evidence` lists the task as `unverified` with the verdict `fail`, so it also stops `specrun`. Why: A forced close is the one state the evidence says nothing about.
7. **Does a failing verification stop the loop or open an issue and go on?** It stops the loop, as the other landing checks do. Why: A package that fails its own evidence is not landed.
8. **Does `speca` mutate code itself or call a project command?** A project command, `test_commands.mutation_tests`, with a line protocol like that of `evidence_tests`. No built-in mutator. Why: Any language through one protocol; an engine is a package of its own.
9. **Does a low mutation score refuse the close?** No: a medium warning below 60 % with at least 5 mutants, and the numbers are stored. Why: There is no data yet on what this kit's tests score; measure before gating.
10. **One package or several?** Two, in order: the binding, then the adequacy measure. Why: The mutation protocol is independent and the riskiest part.

## Sequencing

1. **evidence_binding**: The same test, the different tree, the durable record and the landing check.
2. **evidence_adequacy**: The `mutation_tests` command, its run at the close and its record. After: evidence_binding.

## Dependencies

- Package 28 (active, every task done) delivered the evidence form, the close and `--verify-evidence`, which this changes. ADR 26 says `speca` does not inspect what changed between the failing and the passing run; a new ADR records that it now does and supersedes that sentence.
- Package 20 (active, every task done) delivered `specrun` and its landing checks, which gain one.
- Package 19 (active, every task done) delivered the tree id the runs record.
- Issue #190 (a forced close leaves no record) is closed by the durable record. Issues #191, #192 and #193 are related and stay open.

## Glossary

- **failing run**: the run of a test recorded by the evidence call, before the task's implementation; also called the red run.
- **passing run**: the run recorded by the close.
- **mutant**: a copy of the code with one small change (an operator, a constant, a removed statement). A test suite kills a mutant when a test fails on it.
- **requires evidence**: said of a package that is active and has a `contract_hash` (ADR 26).
