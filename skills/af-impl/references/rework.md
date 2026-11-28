# Answering findings on finished work

What `{{invoke af-impl}} <package> --rework <findings file>` changes: the
run changes the finished work of a package whose tasks are all done, in
answer to findings, and answers every finding. A controller asks for it
when the work it was given back fails its gate, a reviewer objects, a
person rejects it, or landing it conflicts with the base. A rework implies
everything [no-merge.md](no-merge.md) says about the work branch, the base,
the forge and the repository's instructions, and ends, as a `--no-merge`
run does, at the push of the work branch; it takes `--base`, `--result` and
`--unattended` ([unattended.md](unattended.md)). Without `--rework`,
nothing in this file applies.

Everything the body and [no-merge.md](no-merge.md) say still holds, except
where this file says what takes the place of a step, a check or a refusal.

## The findings file

The file `--rework` names is one JSON array of findings that validates
against the schema the `spec` repository publishes,
`specification/schemas/af-impl-findings.v1.json`. Each finding holds an
`id`, a `source` (`gate`, `review`, `person`, `health` or `conflict`) and a
`text`, and may add the `file` and the `line` it is about (a line only with
its file), the `criterion` (`REQ-N.C`), the `output` it was read from and
`binding`. A member the schema does not name is refused. No two findings
share an `id`: the schema cannot say so, so the run checks it. The order
of the file is the order the findings are answered in.

## What a rework is not

A rework implements no task and moves no task state: it claims nothing,
records no evidence and closes nothing, so it writes `progress.json` not at
all. It never edits `prd.md`, `requirements.json` or `tasks.json`; a
finding that the spec is wrong is answered in the code and the reply, not
in the package. It is not how an unfinished package goes on: a package with
a task still open is continued by running
`{{invoke af-impl}} <package> --no-merge` on it again.

§2's rule that a package with no next task has nothing to implement does
not apply to a rework, whose package has none by definition, and its dry
run of the first task move is left out, since the run makes no task move.

## The refusals

Each is checked before anything is changed, and each has a reason that says
which check refused and what is wrong. A refusal changes nothing, commits
nothing and pushes nothing; with `--result`, the run ends with the refusal
as its outcome.

- `refused_findings`: the findings file does not exist, does not parse as
  JSON, is not an array of findings of the published shape (the reason
  names the entry and the member that is missing, wrong or unknown),
  repeats an `id` (the reason names it) or is empty.
- `refused_open_tasks`: a task of the package is `pending` or
  `in_progress`, as `speca <package>` lists it on the work branch. The
  reason names the task, its number and its state, and says to run
  `af-impl <package> --no-merge` to finish it.
- `refused_branch`, `refused_dirty`, `refused_package` and
  `refused_dependency`: as *The refusals* of [no-merge.md](no-merge.md)
  says, save that `refused_package` takes no dry run of a task move.

## Before the first finding

1. Read the package's render (`specr <package> --markdown-file …`, as §1
   says) in full, and the diff of the work branch from the base
   (`git log` and `git diff origin/<base>...HEAD`), as a session resumed
   after a gap does: the branch, not memory, says what the work is.
2. Take the baseline, `speca <package> --gate full`, on the tip of the work
   branch as it was checked out, before anything is changed, and note its
   commit. Every later gate of the rework is compared with it, by the table
   of §5.
3. Take the findings in the file's order, each answered before the next is
   begun, with every finding of source `conflict` before every other: the
   rest are answered on the tree the conflict leaves.

## A finding about behaviour

A finding is about behaviour when the code does something other than what
the package asks, or than the finding's text shows it should. Write that
behaviour as a test first, at the level where it lives, in the test file of
the area it exercises and named for the behaviour, as
[test-first.md](test-first.md) says, and run it on the unchanged code; keep
the command and its output.

- When the test fails, change the code until it passes: the finding is
  `fixed`, and its reply names the test.
- When the test passes on the unchanged code, change nothing else: keep the
  test as one commit of its own (*The commit*), and the finding is
  `not_reproduced`.

A test that passes before the fix proves nothing about the fix, so a
finding about behaviour is never `fixed` without a test that failed first.

## A finding that is not about behaviour

A finding about a document, a name, a structure, or a test that asserts too
little has no behaviour to fail first: fix it directly, or decline it. A
test that asserts too little is fixed by making it assert what it should,
never by weakening it; it is run once on the unchanged code, and the reply
says what it saw.

## Declining

A declined finding is answered with the reason it is not followed: what is
right instead, and where the package or the code says so. A finding of
source `person`, and one with `binding: true`, cannot be declined: a
person's answer outranks the implementer's judgement. When the run cannot
fix such a finding, it is `failed`, and its reply says what was tried and
why it did not work. A finding of any source that the run set out to fix
and could not is `failed` as well, with the same account.

## The commit

Each fix is one `fix: <subject>` commit on the work branch. Its body names
the finding's id and the test that failed first (or says the finding is not
about behaviour), and ends in the trailer `Spec: <NN_name>, rework`. The
test a `not_reproduced` finding leaves is one `test: <subject>` commit, with
the same body and trailer. Reference documentation that a fix makes wrong
is corrected in the same commit as the fix, not after it. No spec,
requirement, criterion or finding id goes into code, a test name, a test
file name or a comment: the commit body is where they go.

A declined or a failed finding leaves no commit: what a failed attempt
changed is discarded (reset to the last commit, new files removed) before
the next finding is begun.

## The reply

One reply per finding, in the file's order, each written when its finding
is answered: the finding's `id`; the `action`, `fixed`, `declined`,
`not_reproduced` or `failed`; a `text` that says what was done, or why not;
and the `commit` and the `test` where there are any. A `fixed` reply always
names its commit, and its test when the finding is about behaviour; a
`not_reproduced` reply names both. With `--result`, the replies are the
result's `replies`, in the shape
`specification/schemas/af-impl-result.v1.json` publishes.

## With --unattended

Each finding's fix runs in a subagent, one at a time, in this working tree,
as [unattended.md](unattended.md) has it for a task. This session gives it
the finding, the path of the package's render, the files the finding names
and the replies so far, and the paths of the skill's `SKILL.md` (§5 and
*Never*), this file and [test-first.md](test-first.md). The subagent
writes the test, runs it on the unchanged code and makes the fix; it does
not commit. It returns the reply, the commit's subject and body, and the
test it saw fail with the command and the failure. This session checks the
return as it checks a task's, and commits the fix with the subject and body
the subagent returned. A subagent that returns no reply, or a fix of a
finding about behaviour whose test it did not see fail, is a failed
attempt, handled as unattended.md says for a task.

## A conflict at landing

A finding of source `conflict` says the work branch no longer applies to
the base. Before any other finding, the run fetches the base
(`git fetch origin <base>`) and the work branch (`git fetch origin
<branch>`), and notes the commit `origin/<branch>` is at: the push replaces
the branch only while it is still there (*The push*). It then rebases the
work branch onto the base (`git rebase origin/<base>`), resolving each
conflict with the finding's report in view, so that every commit of the
branch applies to the base as it is now. It never merges the base branch
into the work branch: the hub this mode is written for refuses a change
that holds a merge commit.

The finding is `fixed` when the rebase completed and the gate (*The gate*)
passed; its reply's `commit` is the tip the rebase left, and it names no
test, since a conflict is not about behaviour; when the gate is still not
landable after its second try, the finding is `failed`. A rebase the run
cannot complete is aborted (`git rebase --abort`), which leaves the branch
as it was checked out, and the finding is `failed`, its reply saying which
commit and which files would not apply and what was tried.

## The gate

After the last finding, on the tip of the work branch, the run takes
`speca <package> --gate full` and, in a package that requires evidence
(`evidence_required`), `speca <package> --verify-evidence` after it: a fix
must not break a test a task was closed on. Each verdict is read with the
§5 table against the baseline (*Before the first finding*); for the
evidence check, a `fail` is not landable.

When a verdict is not landable, the run fixes what the gate names once
more, in a `fix: <subject>` commit of the form *The commit* gives, its body
naming the check that failed in place of a finding's id, and takes both
again. A second verdict that is not landable ends the run as
`rework_failed`.

## The push

On a landable verdict, with at least one finding `fixed` and none
`failed`, the run pushes the work branch: `git push -u origin <branch>`,
and after a rebase

```sh
git push --force-with-lease=<branch>:<commit fetched> origin <branch>
```

`<commit fetched>` being the commit `origin/<branch>` was at when the run
fetched it (*A conflict at landing*), so that the push replaces the branch
on `origin` only while it is still where the run fetched it, and loses
nothing someone else pushed since. This is the one case in which af-impl
rewrites commits that were pushed: those of the work branch, which the
rebase replaced, and none of the base branch, which it never pushes. A
refused push is `push_failed`, its `reason` git's message; it is not tried
again, with or without the lease, and the commits stay local.

No other outcome pushes anything.

## The outcomes

- `reworked`: at least one finding is `fixed`, none is `failed`, the
  verdicts of *The gate* are landable, and the branch is pushed.
- `nothing_changed`: every finding is `declined` or `not_reproduced`.
  Nothing is pushed: the `test:` commit a `not_reproduced` finding leaves
  stays local, since a push would record a new version of a change in
  which nothing was fixed.
- `rework_failed`: a finding is `failed`, or a verdict of *The gate* is not
  landable after the second try. The commits stay local, nothing is
  pushed, and `gate` holds `speca`'s answer to the last full gate.
- `push_failed`: the push was refused (*The push*).
- `refused_findings`, `refused_open_tasks`, `refused_branch`,
  `refused_dirty`, `refused_package`, `refused_dependency`: as *The
  refusals* says.

## The result

With `--result <file>`, the run writes the document as *The result file*
of [no-merge.md](no-merge.md) says: once, as the last thing it does, after
a refusal too. It validates against
`specification/schemas/af-impl-result.v1.json`, which holds each outcome
to its mode, and to its replies, its gate and `pushed`. Its members:

- `skill`: `af-impl`. `mode`: `rework`. `outcome`: one of *The outcomes*.
- `reason`, `package`, `branch`, `head` and `gate`, as no-merge.md gives
  them; `reason` is required for every refusal and for `push_failed`, and
  `gate` for a `rework_failed` that holds no `failed` reply.
- `pushed`: whether `head` is on `origin`: `true` for `reworked`, `false`
  for `push_failed`; for `nothing_changed` and `rework_failed`, what is
  true of the tip, `false` once the run made a local commit.
- `replies`: the replies (*The reply*), one per finding, in the file's
  order.
- `open_items`: what the rework itself leaves open, each entry in the
  shape of *The open items* of no-merge.md: a declined finding that is a
  real gap in the work, and a finding whose fix was attempted and taken
  out. Its `ids` hold the finding's `criterion` where it names one, and
  its `id` otherwise. `[]` when the rework leaves nothing open.

`package`, `replies` and `open_items` are present on every outcome past the
refusals, and left out on a refusal, save `package`, which names the
package where `speca` could read it. A rework writes no `tasks`,
`deviations`, `summary`, `run` or `parked`: no task moved, and the record of
a fix is its commit and its reply.
