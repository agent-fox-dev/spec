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
