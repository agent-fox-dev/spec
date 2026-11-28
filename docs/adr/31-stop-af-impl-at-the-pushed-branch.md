# 31. Stop af-impl at the pushed branch

**Status:** accepted
**Date:** 2026-11-28
**Spec:** `30_af_impl_no_merge`
**Related:** [ADR 12](12-render-the-skills-for-every-agent-from-one-source.md), [ADR 22](22-run-the-gate-with-speca.md), [ADR 26](26-close-a-task-on-evidence.md)

## Context

`af-impl` ends by merging into the base branch and opening forge issues. A
controller such as nightshift lands the work itself through a hub: its
implementer session can fetch and push one work branch and nothing else, has
no forge token, and the hub refuses a merge commit. The session needs a mode
that stops at the pushed branch and tells the caller, in a file, how it ended
and what it left open.

## Decision

1. **`--no-merge` ends at the push of the checked-out branch.** The run
   creates no branch and switches to none; it refuses the base branch
   (`refused_branch`). After the conformance pass it takes `speca <package>
   --gate full` on the tip, and `--verify-evidence` in a package that requires
   evidence, then pushes the work branch and stops. It never checks out,
   merges into or pushes the base branch, and calls no forge command. Its
   rules on branches, merging and pushing outrank the repository's agent
   instructions on those points, which usually say to merge and push the base
   branch.
2. **The result is a file at the caller's path, with a published schema,
   `specification/schemas/af-impl-result.v1.json`**, as af-spec's is. A
   refusal writes it too. The record a merge commit would have held goes into
   `summary` (Markdown) and `run` (the `AF-Run:` trailer's object); the
   open items a landing would file go into `open_items`, each with its kind.
3. **The `gate` member is speca's answer, copied, and open.** Its `verdict`
   and `commands` (each with `name`, `exit_code` and `seconds`) are required;
   the gate and its command entries allow any other member, so a new member
   of speca's answer does not make a result invalid. The count maps of
   `run.open_items` are keyed by kind; every other object is closed.
4. **A parked or gate-failed branch is pushed.** Unfinished work is lost with
   the clone unless it is.
5. **The base branch is fetched, never checked out.** `--base` (by default
   origin's default branch) tells the work branch from it and is where the
   conformance diff starts. Each task gate keeps `--base <the commit the task
   started from>`, as [ADR 22](22-run-the-gate-with-speca.md)'s gate does,
   because that is what scopes `affected_tests` to the task; the baseline
   full gate runs on the work branch as it was checked out, and its commit is
   the gate report's `--since`.
6. **A pushed `wip:` commit is reverted, not dropped, when the run
   continues.** A run without the mode drops a `wip:` tip by a reset; under
   `--no-merge` that commit is on `origin`, so dropping it would need a
   force-push, which the skill never does. `git revert --no-edit HEAD` undoes
   it, returning the task to `pending`, and the task is claimed again. A
   `wip:` commit not on `origin` (a push that failed) is dropped as before.
7. **`refused_package` covers every check about the package**, the check that
   its `linter` and `all_tests` are commands the project has included, so a
   run always ends with an outcome; so is a blocker the survey finds. A
   `speca` refusal of a claim or a `done` in the middle of the run is
   `parked` at that task, with speca's message as `output`. On
   `refused_dependency`, `package` is the package the run was given, and
   `reason` names the dependency.
8. **The skill's text for the mode is a reference file,
   `skills/af-impl/references/no-merge.md`.** The `SKILL.md` body is at its
   ceiling ([ADR 12](12-render-the-skills-for-every-agent-from-one-source.md));
   room for the mode's few clauses in the body came from passages whose rules
   a reference file already carried in full.

## Consequences

- A controller reads one file and validates it with its own JSON Schema
  validator; the repository ships no command for it.
- `specrun` is unchanged: it calls `af-impl --unattended` without the mode.
- speca leaves `exit_code` out of a command that timed out, and the schema
  requires `exit_code` in every gate command, so a `gate_failed` result from a
  timed-out gate does not validate. It is an open item of
  `30_af_impl_no_merge`, tracked as an issue; changing it means changing that
  rule of the schema.
