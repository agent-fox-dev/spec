# 47. Open and close a task with one call each

**Status:** accepted
**Date:** 2026-12-22
**Related:** [ADR 22](22-run-the-gate-with-speca.md), [ADR 26](26-close-a-task-on-evidence.md), [ADR 46](46-land-a-reviewed-work-branch-without-a-model.md)

## Context

An af-impl session spent about a quarter of its tool calls on bookkeeping:
claim a task, render it, note the commit it started from, run the task gate
from that commit, record the task done, check that the package changed in
`progress.json` alone, and commit with the `Spec:` trailer. Each step was a
call of its own, and each was a place to slip: a gate run from the wrong
base, a close recorded but not committed, a commit made on a close `speca`
refused, a spec file edited along with the code. The order of the steps and
the checks between them are rules, not judgement.

## Decision

- **`speca <spec> --task N --begin` opens a task.** It claims a `pending`
  task, records the commit `HEAD` names as the task's `started_from` in
  `progress.json`, and writes the task's scoped render to
  `--markdown-file`. A task already opened is answered as it stands, so a
  resumed session calls the same thing.
- **`speca <spec> --task N --finish --message <file>` closes it, and the
  close commits.** In order it checks the message file, that a file outside
  the package changed since `started_from`, that the package changed in
  `progress.json` and `red/` alone, and the task gate from `started_from`;
  then it records the task done through the same move plan and close on
  evidence as `--state done`, and commits every change of the work tree
  with the message and the `Spec: <NN_name>, task <N>` trailer, which
  `git interpret-trailers` adds where git reads the message's trailers. Every
  refusal leaves the task in progress and commits nothing; a commit git
  refuses puts `progress.json` and the index back.
- **The start commit lives in `progress.json`**, the one file a task move
  writes, as `started_from`. A move back to `pending` clears it, so a
  reopened task starts from the commit it is reopened on.
- **The scoped render is one function**, `internal/scopedrender.Task`, which
  `specr --task` and `speca --begin` both call, so the two cannot render a
  task differently.
- **A task claimed with `--state in_progress` keeps the old close.** It has
  no `started_from`, so `--finish` refuses it and names `--state done`.

## Consequences

- af-impl's §5 opens a task with one call and closes it with one; the
  claim, the render, the gate, the record, the package check and the commit
  are no longer steps a session can do in the wrong order.
- `speca` makes commits. It is the first `speca` form that writes outside
  the package: the work tree's index and history, besides the gate's record
  and logs in the state directory, and only after every check passed. Both
  forms refuse a package outside the root's work tree, whose commits would
  be another repository's.
- A message file inside the work tree is refused, since `git add -A` would
  commit it with the task.
- `--finish --dry-run` answers whether a close would pass, with the paths
  the commit would hold, at the cost of one task gate, which the real close
  then reuses from the record.
