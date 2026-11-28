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
