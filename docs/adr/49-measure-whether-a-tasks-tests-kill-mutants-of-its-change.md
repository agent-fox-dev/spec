# 49. Measure whether a task's tests kill mutants of its change

**Status:** accepted
**Date:** 2026-12-22
**Related:** [ADR 41](41-check-the-evidence-of-every-package-at-a-landing.md), [ADR 47](47-open-and-close-a-task-with-one-call-each.md)

## Context

The evidence of a task shows that its tests failed before the implementation
and pass after it. A test that asserts little passes both checks: one that
fails because a function is missing passes as soon as the function exists,
whatever it returns. Nothing in the record tells such a test from one that
checks the behaviour.

A mutation tool does. It changes a line of the code, runs the tests and says
whether one of them failed. Tools differ by language, and a run over a whole
module takes longer than a close should.

## Decision

- **The project names the command.** `test_commands.mutation_tests` in
  `tasks.json` is optional and holds `{files}` and `{tests}` once each, as
  arguments of their own. `speca` starts it once per task, without a shell,
  in `--dir`, under `--timeout`. It ships no mutation tool.
- **The command speaks one line per mutant.** A line of its stdout that is a
  JSON object with `file` (a path it was given), `line` (1 or more) and
  `status` (`killed`, `survived`, `timeout` or `invalid`) is a mutant. Every
  other line is ignored. The exit code decides nothing once a mutant was
  reported, because mutation tools exit non-zero when one survives.
- **The change is measured from the earliest failing run.** That run records a
  commit and a patch, so its tree can be rebuilt, and it is the last state
  known to precede the implementation. The files are those the task's
  `touches` name that differ from that tree, less the files its evidence names
  as tests and the package's own `progress.json` and `red/`. More than 200
  touched files are not compared, as they are not hashed at the evidence.
- **Only mutants on added or replaced lines count.** Old code in the same file
  is not the task's to test. `killed` and `timeout` count as killed,
  `survived` as not, and `invalid` is left out.
- **The run follows every check of the close.** A refused close starts
  nothing. Neither does a forced one, nor the integration task's, whose tests
  cover paths and not a change of its own.
- **A low score is a warning.** Under 60 % of 5 mutants or more is a medium
  `evidence_mutation_low` with the first 20 survivors. Fewer than 5 mutants
  say too little for a percentage.
- **A missing measure is said.** A command that times out, cannot start or
  reports no mutant, and a change that cannot be determined, are a low
  `evidence_mutation_not_run` with the reason. No count is stored, so none
  can be mistaken for a good one.
- **The score never refuses the close.** Some mutants change nothing a test
  could observe, and no tool can tell which. A refusal would be answered with
  tests written for the tool, or with `--force`, which drops the other checks
  as well.
- **The two trees are compared as git stores them.** The failing run's patch
  is applied to its commit in a temporary index, and the work tree is read as
  the gate reads one. A repository that converts line endings would otherwise
  show every line of every file as changed.
- **A work tree the command changed refuses the close.** `speca` reads the
  tree before and after the run, ignored files left out. A tool that mutates in
  place and is ended at the timeout leaves a mutant behind, and one that
  writes its output into the repository leaves files the tests never ran
  with. `--finish` would commit either as the task's work.

## Consequences

- `progress.json` holds `mutation {killed, total}` for a measured task, the
  report shows it, and a move to `pending` removes it with the evidence.
- A close takes as long as the mutation command does. A project that finds it
  too long mutates only the files it is given, or raises `--timeout`.
- The command should mutate a copy of the tree and write its output to an
  ignored directory. One that works in place must restore every file, also
  when it is ended.
- Interrupting `speca` does not end the command, which runs in a process group
  of its own, as the evidence and the gate commands do. A tool that works in
  place can then still be changing files.
- A package without `mutation_tests` closes as before.
