# 36. Record what activation fixed in the progress file

**Status:** accepted
**Date:** 2026-12-11
**Related:** [ADR 26](26-close-a-task-on-evidence.md), [ADR 35](35-inspect-what-changed-between-the-failing-and-the-passing-run.md)

## Context

Activation writes four things into the frontmatter of `prd.md`: `status`,
`intent_hash`, `contract_hash`, and, already there, the `profile`. Each of
them switches a check on, and nothing held the frontmatter itself
([critical review](../critical-review.md), defect D2). On an active package:

- `profile: lite` removed the derived integration task, and with it the smoke
  checks of every execution path, with no drift reported;
- deleting `contract_hash` made the package one that closes its tasks without
  evidence, and one whose contract files may be edited;
- `intent_hash: null` switched the intent check off;
- `status: draft` reopened the package to any edit.

The frontmatter cannot answer for itself. Packages activated before
[ADR 26](26-close-a-task-on-evidence.md) are active and have no
`contract_hash`, so a missing hash reads the same whether it was never
written or was deleted.

## Decision

- **Activation records what it fixed in `progress.json`**, the file the tools
  write and an implementer does not: an `activation` object with the
  `profile` (`full` written out for a frontmatter that names none), the
  `intent_hash` and the `contract_hash`. Every later save of the progress
  writes it back unchanged. The record's presence stands for the status: a
  package that has one was activated.
- **The frontmatter is held to the record.** `(*afspec.Spec).ActivationDrift`
  names the fields that no longer agree with it, in the order `status` (set
  back to `draft`), `profile`, `intent_hash`, `contract_hash` (gone, or
  another). While it names any, the library refuses `Save`, `SaveProgress` and
  `Transition` with a lifecycle error, and `speca` refuses every call of the
  task form and the evidence form and every `--status` call that would write
  the status, at stage `status`, `--force` or not. The report and the verdict
  carry the list as `activation_drift`, and suggest no lifecycle move.
- **Unlike the contract check, this refusal is the library's too.** A program
  that writes a package through `afspec` is held to it, because the edit it
  catches removes the other checks.
- **A package without a record is judged as before.** That is every draft,
  and every package activated before this decision. No call adds a record to
  such a package: one written later would record whatever the frontmatter
  says by then.

## Consequences

- The four edits above are refused by name, and undone by restoring the
  frontmatter the activation wrote.
- `progress.json` has a new optional key. A tool built before it refuses a
  progress file that holds it as an unknown key, so the tools are reinstalled
  together.
- The record is in a file too. Someone who edits `progress.json` by hand, or
  deletes it, gets past the check: deleting it also loses every task's state
  and evidence, which shows. What the tools hold is the difference between
  the two files; a review of the diff still holds the rest.
- The packages already active in a repository gain nothing. Each is covered
  from its successor on.
- A test that stands for a package activated before the contract hash was
  recorded drops the record with the hash.
