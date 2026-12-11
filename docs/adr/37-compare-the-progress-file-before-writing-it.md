# 37. Compare the progress file before writing it

**Status:** accepted
**Date:** 2026-12-11
**Related:** [ADR 26](26-close-a-task-on-evidence.md), [ADR 36](36-record-what-activation-fixed-in-the-progress-file.md)

## Context

A task move loads the package, checks the move against the state machine,
and writes a whole new `progress.json` over the old one. The documentation
called the claim a compare-and-set that settles a race between two agents.
It was one only for calls that follow one another
([critical review](../critical-review.md), defect D3):

- two claims that read the package at the same moment both saw the task
  pending, both wrote, and both were told the task was theirs;
- a close holds its copy of the package for as long as the task's tests run,
  up to their time limit, and then wrote it over whatever any other call had
  recorded in that package meanwhile, another task's claim or evidence
  included.

A lock held from the read to the write would close both, and would make every
other call on the package wait for a close's tests, or fail at once.

## Decision

- **A save compares before it writes.** `LoadSpec` keeps the hash of the
  bytes of `progress.json` as it read them, or that there was no such file.
  `SaveProgress`, and every full save (`Save`, `Transition`, `Supersede`, the
  move under `archive/`), reads the file again first and writes only when it
  is still that one. Otherwise it returns a `*ConflictError` and writes
  nothing.
- **The compare and the write are one step.** They run under an exclusive
  advisory lock on the package directory, taken with `flock`, held for the
  length of that step and never across a test run. It is on the directory
  itself, so no lock file appears in the package.
- **After a write the Spec holds what it wrote**, and so do the copies made of
  it, so one writer saves as often as it needs to. A Spec that is written to a
  directory other than the one it was read from, or that was built in memory,
  is not compared.
- **`speca` reports it as a conflict.** The refusal is at the stage of the
  form (`task` for a task move or an evidence call, `status` for a lifecycle
  move), in the new category `conflict`, which is retryable: the same call,
  run again, reads the package as the other call left it and is judged by the
  state machine on that. A claim of a task the other call took is then refused
  as taken.

## Consequences

- Of two claims made at the same moment exactly one writes. The claim is the
  compare-and-set the documentation said it was.
- A close that ran while another call wrote is refused after its tests have
  run, and runs them again. That is the cost of not holding a lock across
  them.
- The compare is on the whole file, so two calls on different tasks of one
  package conflict too. The file is small and written whole; a merge of two
  writes is not attempted.
- Where the platform has no `flock` on a directory, or the filesystem refuses
  it, the save goes on without the lock. The compare still catches every
  change but one made in the instant between it and the rename.
- A program that edits `progress.json` itself between a load and a save of
  the same Spec is refused like any other writer.
