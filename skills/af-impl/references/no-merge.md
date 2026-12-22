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

`--external-review`, given with `--no-merge`, says the caller reviews the
branch itself, in a session that did not write it: the conformance pass
leaves its answers for every criterion and its test to that review
([conformance.md](conformance.md)) and does everything else. Its usage
error, without `--no-merge`, is [modes.md](modes.md)'s.

## The base branch

`--base <branch>` names the base branch, a branch of `origin`; without it,
the base is origin's default branch (`git symbolic-ref
refs/remotes/origin/HEAD`). The run fetches it (`git fetch origin <base>`)
and never checks it out. It uses it to tell the work branch from it, for
the diffs the conformance pass measures (`origin/<base>...HEAD`, and
`git diff origin/<base> -- <package>` for the package), and as the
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
  and earlier work of the same package. The run continues that work as
  *Continuing* below says, and `speca <package>`, run on the branch, says
  where the plan stands.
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

## The end

This takes the place of §7 and of [landing.md](landing.md): there is no
merged tree, and the caller that lands the work gates what it lands.

After the conformance pass (§6), on the tip of the work branch:

1. `speca <package> --gate full`, and, in a package that requires evidence
   (`evidence_required`), `speca <package> --verify-evidence` after it,
   which runs every recorded test of every done task again. Each verdict is
   read with the §5 table; for the evidence check, a `fail` is not
   landable, and a `not_run` is reported with its `reason`.
2. `speca <package> --gate-report --since <baseline commit>`, for the
   record (below).
3. Push the work branch: `git push -u origin <branch>`. A refused push is
   never forced.

On a landable verdict of both, the push ends the run, on the work branch,
with `complete` or `complete_with_open_items`; on one that is not, the
branch is pushed all the same and the run ends with `gate_failed`. The run
does not check out, pull, merge into or push the base branch, runs no
merge and writes no merge commit. It does not seal the package.

## The open items

What [landing.md](landing.md) would file as issues goes into the result's
`open_items`, since the run files none. Every entry of the `unmet` list of
[conformance.md](conformance.md) is one entry, as the issue would have said
it:

- `kind`: the kind the conformance pass gave it, `awaits`, `defect`,
  `untested` or `deviation`; a `defect` adds `severity`, the one it was
  given, `security`, `data-loss`, `correctness` or `minor`, and no other
  kind carries one.
- `title`: what the issue's title would say after `<NN_name>: `, in at
  most 60 characters.
- `missing` and `why`: what is missing and why, in the entry's words.
- `ids`: the ids it concerns (`REQ-3.2`, `PATH-1`, `D-3`), at least one.
- `evidence`: its `file:line` references and the checks' output, each one
  string; `[]` when it has none.
- `adr`: the path of the ADR that records the decision, where there is
  one, and left out otherwise.
- `closes`: what would close it; for an `awaits` item, it names the
  receiving package.

Entries of the list that concern one criterion may be written as one, as
they would share one issue; an entry fixed before the end is not an open
item.

## The handoffs

Each outbound handoff of the package that its receiver does not take yet is
an `awaits` entry of its own, as in a landing, written without waiting for
the conformance pass to find it: `awaits` holds the receiver's id as its
directory spells it (`"31"`), and `closes` names that package. Ask
`speca <MM>` about the receiver first: when it is sealed, or its last task
is `done`, the entry is not `awaits` but a `defect` of severity
`correctness`, with the note `handoff to a package that has already
landed` in its `why`, and it carries no `awaits`.

## What a landing does that this run leaves out

No issue is looked for, opened, reused or labelled; nothing the survey
would have listed is closed, since the survey lists nothing (*The forge*);
and nothing that awaited this package is passed on. The result's
`open_items` take the place of the issues, and whoever lands the work
files them.

The report of §8 lists the open items from the result, each with its kind,
its severity for a defect and the package an `awaits` item waits for, in
place of the issue links and the `issue --create` calls, and says that
whoever lands the work files them. It names the result file, and the work
branch with the head it pushed, in place of the merge commit and the push
of the base branch.

## The record

What the merge commit's message would have held goes into the result, since
there is no merge commit to carry it.

`summary` is that message's body, in Markdown, section by section as
[landing.md](landing.md) gives it: the open items first, under
`## Not complete: open items`, each with its kind and without an issue,
since none is opened; the deviations and how the tasks handled them; one
entry per task with its commit, files changed, test verdicts, the test each
of its criteria maps to, and any test-first deviation; the verification,
before and after, with the gate report and the evidence check's verdict;
and the conformance findings and what was done about each. It is assembled
from `git log` and from what ran, never from memory. It carries no `Spec:`
or `AF-Run:` line: `run` is the trailer.

`run` is the object of the `AF-Run:` trailer. Its `gate` is copied from
`speca <package> --gate-report --since <baseline commit>`: `full` and
`task`, each with `runs`, `seconds` and `reused`, and
`baseline_full_seconds` and `last_full_seconds`. Its `open_items.opened`
counts the result's open items by kind, a defect as `defect:<severity>`;
`closed`, `passed_on` and `reclassified` are `{}`, because the run reads
and writes no issue.

## The outcomes

- `complete`: every task is `done` or `dropped`, the full gate and the
  evidence check on the tip are landable, the branch is pushed, and no open
  item remains.
- `complete_with_open_items`: the same, with at least one open item.
- `parked`: a task failed its second attempt (§5). Its `wip:` commit stays
  at the tip of the work branch, and the branch is pushed with it, because
  unfinished work is lost with the clone unless it is. The run stays on the
  work branch instead of returning to the base branch, and `parked` holds
  the task's number and the output of the check that failed. No
  conformance pass and no full gate run.
- `gate_failed`: every task is done, and the full gate or the evidence
  check on the tip is not landable. The branch is pushed all the same, and
  `gate` holds `speca`'s answer to the full gate; when the evidence check
  failed, `summary` names each test that did not pass.
- `push_failed`: the push was refused, whatever the run would otherwise
  have ended with. `reason` is git's message, and the commits stay local.
- `refused_branch`, `refused_dirty`, `refused_package`,
  `refused_dependency`: as *The refusals* says.

The other stops the body names end with one of these too, so that every
run leaves an outcome. A blocker the survey finds (§3) is `refused_package`,
its reason the blocker with both readings; nothing has changed yet. `speca`
refusing a claim or a `done` (§5), or changing the package's content when
it writes, is `parked` at that task, `output` being speca's
`error.message`: the work of the task is committed as its `wip:` commit
and pushed, as for a second failed attempt.

## The result file

`--result <file>` is taken with `--no-merge`, `--rework` or `--review`.
Given without them, the skill says `--result needs --no-merge, --rework or
--review` and does nothing ([modes.md](modes.md)).

The run writes the document once, as the last thing it does, after a
refusal too, at the path given, outside the repository's working tree when
the path is outside it: a caller should not have to tell a refusal from a crash by a
missing file. It is one JSON object that validates against the schema the
`spec` repository publishes, `specification/schemas/af-impl-result.v1.json`;
a member the schema does not name is refused, so write no other, except
inside `gate`, which is `speca`'s answer copied as it is. Its members:

- `skill`: `af-impl`. `mode`: `no_merge`.
- `outcome`: how the run ended, one of the outcomes above.
- `reason`: why the run refused, or git's message for `push_failed`;
  required for every refusal and for `push_failed`, left out otherwise.
- `package`: the package, as `speca <package>` reports it when the run
  ends: `spec_dir`, `spec_id`, `spec_name`, `title`, `status` (`draft` or
  `active`) and `profile` (`full` or `lite`). On a refusal it names the
  package the refusal is about, whatever its status, and is left out when
  `speca` could not read one.
- `branch`: the work branch. `head`: the full hash of its `HEAD` when the
  run ends.
- `pushed`: whether `head` is on `origin`: `true` for `complete`,
  `complete_with_open_items`, `parked` and `gate_failed`; `false` for
  `push_failed`. A refusal pushes nothing and reports `head` as it stands:
  `true` when that commit is already on `origin` (`git branch -r
  --contains <head>` lists an `origin/` branch), `false` otherwise.
- `tasks`: every task `speca <package>` lists, in order, each
  `{"number", "outcome"}`: `outcome` is the task's state, `done`,
  `dropped`, `in_progress` for the parked one or `pending` for those after
  it, and a done task adds `commit`, the commit that landed it, and
  `verdict`, the row of §5's table its gate gave: `pass`,
  `pass_baseline_failing`, `regressed`, `still_failing` or `gate_failed`.
- `deviations`: every deviation the tasks declared, each
  `{"key", "reason", "adr"}`, `adr` being the path of the ADR that records
  it, or of the document the repository's instructions put decisions in.
- `open_items`: what a landing would have filed as issues, each entry as
  *The open items* and *The handoffs* say; `[]` when none is left.
- `summary` and `run`: the record (above); required for `complete`,
  `complete_with_open_items` and `gate_failed`, and written for `parked`
  and `push_failed` when the record exists.
- `parked`: for `parked`, `{"task", "output"}`.
- `gate`: `speca`'s `result.gate` of the last full gate on the tip, copied
  whole; required for `gate_failed`, and on the two `complete` outcomes its
  `verdict` is `pass`.
- `review`: `external` when the run was given `--external-review`, `self`
  otherwise; written on every outcome, refusals included.

`package`, `tasks`, `deviations` and `open_items` are present, the lists
possibly empty, on every outcome that got past the refusals, and left out
on a refusal, save `package` as above.

A path that cannot be written is said in the last message as
`result file not written: <error>`, and the work is left as it is: the
commits and the push stand.

Without `--result`, a `--no-merge` run behaves the same and reports in the
session only.

## Continuing

The same command, run again on a branch that was parked or whose push
failed, continues it as §4 continues a branch, on the checked-out branch:
tasks that are `done` are skipped, and `next_task` is where it starts.

- A `wip:` commit at the tip that is on `origin` (`git branch -r --contains
  HEAD` lists an `origin/` branch), the push of a parked run, is not dropped
  by a reset: the next push would not be a fast-forward, and the skill
  never force-pushes. `git revert --no-edit HEAD` adds one commit that
  undoes it, the task starts again from the tree of the last landed commit,
  and it is claimed as §4 says.
- A `wip:` commit that is not on `origin`, left by a push that failed, is
  dropped as §4 says.
- With every task done or dropped, §2's stop for a package with nothing to
  implement and its dry run of the first task move do not apply: the run
  goes on to §6, which keeps the `docs:` commit the branch already holds,
  and to the end, and its push carries the commits the failed push left.
