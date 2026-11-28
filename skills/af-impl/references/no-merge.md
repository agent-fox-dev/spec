# Stopping at the pushed branch

What `{{invoke af-impl}} <package> --no-merge` changes: the run implements
the package on the branch that is checked out, pushes that branch and ends
there. It merges nothing, does not touch the base branch and calls no forge.
A controller asks for it: it checked out a work branch for this work, lands
what the run pushed itself, and files what the run left open. The mode
combines with `--unattended` ([unattended.md](unattended.md)), which it does
not change. Without `--no-merge`, af-impl runs as it always does, and
nothing in this file applies.

Everything the body says still holds, except where this file says what
takes the place of a check, a branch or a forge call.

## The base branch

`--base <branch>` names the base branch, a branch of `origin`; without it,
the base is origin's default branch (`git symbolic-ref
refs/remotes/origin/HEAD`). The run fetches it (`git fetch origin <base>`)
and never checks it out. It uses it to tell the work branch from it, for
the diff the conformance pass measures (`origin/<base>...HEAD`), and as the
base the gate counts from: the baseline full gate (§2) runs on the work
branch as it was checked out, before the first claim, and its commit is the
`--since` of the gate report. Each task gate still takes `--base <the commit
the task started from>`, as [gate.md](gate.md) says, since that is what
scopes the tests the task can affect.

## The work branch

This takes the place of §2's check of the branch and of all of §4.

- The checked-out branch is the work branch. It must not be the base
  branch: the run refuses with `refused_branch`, and the reason
  `checked out on the base branch <name>`.
- The package must resolve with `speca <package>` in the checked-out tree:
  a package that is on another branch, or on none, is not on this one.
- The branch may already hold commits ahead of the base: the package's own,
  and earlier work of the same package. The run continues that work as §4
  describes for a branch that exists: a `wip:` commit at the tip is dropped,
  and `speca <package>`, run on the branch, says where the plan stands.
- The run creates no branch and switches to none: the controller made this
  one for the work, and a branch of the run's own would leave the
  controller's empty.

## The refusals

Each is checked before anything is changed, in place of the stop or the
question §1 and §2 give for it, and each has a reason that says which
check refused. A refusal changes nothing, commits nothing and pushes
nothing; with `--result`, the run ends with the refusal as its outcome.

- `refused_branch`: the checked-out branch is the base branch (above).
- `refused_dirty`: the working tree is not clean.
- `refused_package`: a required file of the package is missing; `speca`
  cannot resolve the package on the branch, or it does not validate
  (`speca <package> --validate`); its status is neither `draft` nor
  `active`; its intent or its contract has drifted; its
  `test_commands.linter` or `all_tests` is not a command the project has;
  or the dry run of the first task move (§2) is refused. The result's
  `package` names the package where `speca` could read it, with whatever
  status it holds.
- `refused_dependency`: a package the dependencies name is neither sealed
  nor has its last task `done`, judged with `speca <id>` on the work
  branch. The reason names that dependency; the result's `package` is the
  package the run was given, whose dependencies it read.

## The forge

The run calls no forge command: neither `issue`, nor `gh`, nor `glab`. No
issue is opened, closed, commented on or relabelled. The survey reads no
open items: where [survey.md](survey.md) lists the open items for this
package, its brief says that this run reads none, because it runs under
`--no-merge`.

## The repository's instructions

The rules of this file on branches, merging and pushing take the place of
the repository's agent instructions on those points, which commonly say to
branch, merge into the base branch and push it, which is what the caller
asked the run not to do. Every other instruction of the repository still
holds: the steering, where documents live, the tests, the commit style. A
run without `--no-merge` is unchanged.
