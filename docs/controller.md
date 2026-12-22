# Running the skills under a controller

A **controller** is a program that starts skill sessions, reads the file each
one leaves, and lands the work itself. nightshift
(`agent-fox-dev/nightshift`) is one: it starts each session headless, with
`claude -p "/af-spec …"`, in a clone on a work branch it checked out for
that piece of work, with nobody in the session to answer a question, or
`claude -p "/af-impl …"` for the implementation.

This page is the contract between such a caller and the skills: the
arguments that make a skill run with nobody watching, the result file it
writes, and the published JSON Schemas a caller validates that file against.
What the skill does in each mode is in its own text,
[`skills/af-spec/references/unattended.md`](../skills/af-spec/references/unattended.md),
[`skills/af-impl/references/no-merge.md`](../skills/af-impl/references/no-merge.md)
and [`skills/af-impl/references/rework.md`](../skills/af-impl/references/rework.md).

## af-spec

### Arguments

| Argument | With | What it does |
|---|---|---|
| `--unattended` | | The run goes from its input to its report without asking anything. Every open question is decided from the code and the repository's documents and recorded, numbered, in the package's `## Design Decisions`. |
| `--result <file>` | `--unattended` | Writes the result file (below) at `<file>`. Without `--unattended` the skill says `--result needs --unattended, --no-merge or --rework` and does nothing. |
| `--number <NN>` | | Writes the package under `<NN>` in place of the next free number. `<NN>` is a positive integer, with or without leading zeros; the directory pads it to two digits, three past 99. It must be above every number in the spec root and under `archive/`. |
| `--no-activate` | | Leaves a package that validates in `draft`; the report and the result's `activate_with` name the call that activates it, `speca <NN> --status active`. |
| `--defect` | `--unattended` | The input describes a fault in existing behaviour: the run writes a `lite` package of exactly one requirement, at most 8 criteria and at most 2 tasks, and writes no test and changes no source file. |
| `--findings <file>` | `--unattended`, a draft package as input | Revises the draft from the findings in `<file>` (below) and answers each one. |
| `--non-adversarial` | | Skips the adversarial review of the plan by a fresh subagent, which every run otherwise does before activation; the result's `escalated` is then `[]`. |

`--number`, `--no-activate` and `--defect` combine with `--unattended` and
with each other. `--number` and `--no-activate` also work in a watched run,
where a refusal is said in the session and no result file is written.
`--defect` and `--findings` belong to the unattended mode: given without
`--unattended`, the skill says `<argument> needs --unattended` and does
nothing. `--non-adversarial` works with every argument, in either mode.
`af-spec` run without any of these arguments writes the package in a watched
session and reviews its plan before activating it.

The input of an unattended run is a path to a text file holding the idea, a
path to a PRD, a path to a PRD document (`NN-name.prd.json`), or a draft
package.

### Branches and commits

An unattended run works on the branch that is checked out: it creates no
branch and switches to none. It commits the package as one commit,
`docs: specify <NN_name>` (a revision: `docs: revise <NN_name>`), and pushes
that branch to `origin`. It merges nothing. These rules take the place of the
repository's agent instructions on branches, merging and pushing; every other
instruction of the repository still holds.

### Outcomes

| `outcome` | Meaning | Changed anything |
|---|---|---|
| `written` | The package validates, was committed and pushed; activated, or left a draft under `--no-activate`. | yes |
| `invalid` | The package does not validate after the repair loop; committed and pushed as a draft, with `failing_rules`. | yes |
| `push_failed` | The package was committed and the push was refused; `reason` holds git's message. | yes, the commit |
| `refused_input` | The input does not exist, is empty, or is an `active` or `sealed` package; a PRD document whose checklist is not ready (`specp <file> --check` gives `ready: false`; `reason` names each failing must line with what it is about); `--defect` given a package (`--defect takes a description, not a package`); `--findings` given a package that is not a draft (`<NN> is <status>; only a draft is revised`). | no |
| `refused_dirty` | The working tree has uncommitted changes. | no |
| `refused_already_specified` | The input's intent is that of an existing `active` or `sealed` package, which `reason` names. | no |
| `refused_spec_root` | `speca` cannot read the spec root, or it is not writable. | no |
| `refused_number` | `not a package number: "<value>"`, `<NN> is not above the highest package number <MM>`, or `package is <MM>, not <NN>`. | no |
| `refused_findings` | The findings file does not exist, does not parse, is not an array of findings of the published shape, or repeats an `id` (with the parser's message); or it is empty (`no findings`). | no |

### The result file

One JSON object, written once, as the last thing the run does, after a
refusal too. A caller treats a session that left no file, or a file that does
not parse or does not validate, as failed. A path the run cannot write is said
in the session's last message, `result file not written: <error>`.

Schema: [`specification/schemas/af-spec-result.v1.json`](../specification/schemas/af-spec-result.v1.json),
`$id` `https://agent-fox.dev/schemas/af-spec-result.v1.json`. A member the
schema does not name is refused.

| Member | Type | Present |
|---|---|---|
| `skill` | `"af-spec"` | always |
| `mode` | `"unattended"` | always |
| `outcome` | one of the nine above | always |
| `reason` | non-empty string | every `refused_*` outcome and `push_failed` |
| `package` | object: `spec_dir`, `spec_id`, `spec_name`, `title`, `status`, `profile` | `written`, `invalid`, `push_failed`; on a refusal when it is about a package |
| `branch` | non-empty string | always |
| `head` | non-empty string, the full commit hash | always |
| `pushed` | boolean | always: whether `head` is on `origin`; `true` for `written` and `invalid`, `false` for `push_failed`; on a refusal, whether `head` was already there |
| `decisions` | list of `{number ≥ 1, decision, reason}` | `written`, `invalid`, `push_failed` |
| `escalated` | list of `{finding, decision}` | `written`, `invalid`, `push_failed` |
| `remaining_scopes` | list of `{name, summary, text}`, `name` matching `^[a-z][a-z0-9]*(_[a-z0-9]+)*$`, none empty | `written`, `invalid`, `push_failed` (empty when the work fitted one package) |
| `failing_rules` | non-empty list of rule names (`C5`, `json_schema`), each once | required on `invalid`, allowed on `push_failed`, refused on `written`; its package is a `draft` and names no `activate_with` |
| `activate_with` | `speca <digits> --status active` | required on `written` with a `draft` package, given on `push_failed` for a valid draft; refused on an `active` package and on a package with failing rules |
| `fault_located` | boolean | under `--defect`; only with a package of profile `lite` |
| `replies` | list of `{id, action, text}`, `action` `changed` or `unchanged`, `id` non-empty | a revision |

The `package` of a run that wrote one is `draft` or `active` (`invalid`:
`draft` only); the `package` a refusal names may hold any lifecycle status
(`draft`, `active`, `sealed`, `superseded`, `archived`). `profile` is `full`
or `lite`.

A plan written with nobody watching:

```sh
claude -p "/af-spec idea.txt --unattended --number 62 --no-activate --result plan.json"
```

```json
{
  "skill": "af-spec",
  "mode": "unattended",
  "outcome": "written",
  "package": {
    "spec_dir": ".specs/62_retry_budget",
    "spec_id": "62",
    "spec_name": "retry_budget",
    "title": "Give each call a retry budget",
    "status": "draft",
    "profile": "full"
  },
  "branch": "plan/62",
  "head": "3f1c9e2a7b4d6f8e0a1c3e5b7d9f1a3c5e7b9d0f",
  "pushed": true,
  "decisions": [
    { "number": 1, "decision": "The budget is per call, not per session.", "reason": "internal/agentrun retries per call." }
  ],
  "escalated": [],
  "remaining_scopes": [],
  "activate_with": "speca 62 --status active"
}
```

### The findings file

`af-spec <draft package> --unattended --findings <file>` takes a JSON array of
findings. Schema:
[`specification/schemas/af-spec-findings.v1.json`](../specification/schemas/af-spec-findings.v1.json),
`$id` `https://agent-fox.dev/schemas/af-spec-findings.v1.json`.

| Member | Type | Required |
|---|---|---|
| `id` | non-empty string, unique in the file | yes |
| `source` | `review` or `person` | yes |
| `text` | non-empty string | yes |
| `criterion` | `REQ-N.C` | no |
| `task` | integer ≥ 1 | no |

The array is not empty; a finding names at most one of `criterion` and
`task`, and carries no other member. That `id`s do not repeat is the skill's
check, not the schema's. A finding of source `person` is always followed,
unless following it would make the package invalid; the result's `replies`
answer every finding, in the file's order.

```json
[
  { "id": "f1", "source": "review", "text": "The retry criterion has no upper bound.", "criterion": "REQ-2.3" },
  { "id": "f2", "source": "person", "text": "Split the second task.", "task": 2 }
]
```

## af-impl

### Arguments

| Argument | With | What it does |
|---|---|---|
| `--no-merge` | a package | Implements the package on the branch that is checked out and ends when that branch is pushed. It merges nothing, does not touch the base branch and calls no forge command (`issue`, `gh`, `glab`). Combines with `--unattended`, which runs each implement task in a subagent and changes nothing else. |
| `--rework <findings file>` | a package whose tasks are all done | Changes the finished work on the checked-out branch in answer to the findings in the file ([Rework](#rework) below), moves no task state, and ends when that branch is pushed. It implies everything `--no-merge` says about the work branch, the base, the forge and the end. Combines with `--unattended`, which answers each finding in a subagent, one at a time. |
| `--review` | a package whose tasks are all done, `--findings` and `--result` | Reviews the pushed branch that is checked out against the package, in a session that did not write it, and changes nothing ([Review](#review) below). Takes none of `--no-merge`, `--rework`, `--unattended` and `--external-review`. |
| `--findings <file>` | `--review` | Where the review writes its findings. |
| `--run-result <file>` | `--review` | The result file of the `--no-merge` run that implemented the branch, whose deviations and open items the review does not raise again. Optional. |
| `--external-review` | `--no-merge` | Leaves the conformance pass's answer for every criterion and its test to the caller's review; every other measure, the documentation and the fixes stay. The result says `"review": "external"`. Without `--no-merge` the skill says `--external-review needs --no-merge` and does nothing. |
| `--base <branch>` | `--no-merge`, `--rework` or `--review` | Names the base branch, a branch of `origin`; without it, the base is origin's default branch. The run fetches it and never checks it out: it tells the work branch from it and reads the work's diff from it (`origin/<base>...HEAD`), which `--no-merge`'s conformance pass measures; a rework rebases onto it for a finding of source `conflict`. |
| `--result <file>` | `--no-merge`, `--rework` or `--review` | Writes the result file (below) at `<file>`. Given without them, the skill says `--result needs --no-merge, --rework or --review` and does nothing. |

`af-impl` run without these arguments behaves as it always has. `specrun`
is a controller: it implements a package with `--no-merge --external-review
--unattended --result`, reviews it with `--review`, reworks it with
`--rework`, and lands it itself ([specrun.md](specrun.md#the-loop)). The sections below up to [Rework](#rework)
describe `--no-merge`.

### Branches and commits

The checked-out branch is the work branch: the run creates no branch and
switches to none, and refuses to start on the base branch. The branch may
already hold commits ahead of the base, the package's own and earlier work of
the same package, which the run continues. Each task is one `feat:` commit as
in any run, the documentation a `docs:` commit, a conformance fix a `fix:`
commit. After the conformance pass the run takes `speca <package> --gate full`
on the tip of the work branch and, in a package that requires evidence,
`speca <package> --verify-evidence`, then pushes the work branch to `origin`
and stops there: no merge, no merge commit, nothing written to the base
branch, the package not sealed. A parked or gate-failed branch is pushed all
the same. These rules take the place of the repository's agent instructions on
branches, merging and pushing; every other instruction still holds.

Running the same command again on a branch that was parked, or whose push
failed, continues it. A `wip:` commit already on `origin` is undone with
`git revert`, never reset and force-pushed; one that is not is dropped. A
branch whose tasks are all done goes straight on to the conformance pass and
the push.

### Outcomes

| `outcome` | Meaning | Pushed |
|---|---|---|
| `complete` | Every task is `done` or `dropped`, the full gate (and the evidence check) on the tip is landable, the branch is pushed, and no open item remains. | yes |
| `complete_with_open_items` | The same, with at least one entry in `open_items`. | yes |
| `parked` | A task failed its second attempt, or `speca` refused its claim or its `done`; its `wip:` commit is the tip, and `parked` holds its number and the failing check's output (or speca's message). | yes |
| `gate_failed` | Every task is done and the full gate or the evidence check on the tip is not landable; `gate` holds speca's answer. | yes |
| `push_failed` | The push was refused; `reason` holds git's message, and the commits stay local. | no |
| `refused_branch` | The checked-out branch is the base branch (`checked out on the base branch <name>`). | nothing changed |
| `refused_dirty` | The working tree is not clean. | nothing changed |
| `refused_package` | A required file is missing; `speca` cannot resolve the package on the branch, or it does not validate; its status is neither `draft` nor `active`; its intent or contract drifted; its `linter` or `all_tests` is not a command the project has; or `speca` refuses the dry run of the first task move; or the survey finds the package cannot be implemented as written. | nothing changed |
| `refused_dependency` | A dependency is neither sealed nor has its last task `done`, judged on the work branch; `reason` names it. | nothing changed |

### The result file

One JSON object, written once, as the last thing the run does, after a
refusal too, with the same rules as af-spec's: a session that left no file,
or a file that does not parse or does not validate, has failed, and a path
the run cannot write is said as `result file not written: <error>`.

Schema: [`specification/schemas/af-impl-result.v1.json`](../specification/schemas/af-impl-result.v1.json),
`$id` `https://agent-fox.dev/schemas/af-impl-result.v1.json`. A member the
schema does not name is refused, except inside `gate`, which is speca's
answer copied.

| Member | Type | Present |
|---|---|---|
| `skill` | `"af-impl"` | always |
| `mode` | `"no_merge"` (a rework writes `"rework"` and a review `"review"`, below) | always |
| `outcome` | one of the nine above | always |
| `reason` | non-empty string | every `refused_*` outcome and `push_failed` |
| `package` | object: `spec_dir`, `spec_id`, `spec_name`, `title`, `status`, `profile` | every outcome but a refusal, with status `draft` or `active`; on `refused_package` and `refused_dependency` when `speca` could read the package, with any status |
| `branch` | non-empty string, the work branch | always |
| `head` | non-empty string, the full commit hash | always |
| `pushed` | boolean | always: whether `head` is on `origin`; `true` for `complete`, `complete_with_open_items`, `parked` and `gate_failed`, `false` for `push_failed`; on a refusal, whether `head` was already there |
| `tasks` | list of `{number ≥ 1, outcome, commit, verdict}`: `outcome` the task's state (`done`, `dropped`, `in_progress`, `pending`); a `done` task carries `commit` and `verdict` (`pass`, `pass_baseline_failing`, `regressed`, `still_failing`, `gate_failed`) | every outcome but a refusal |
| `deviations` | list of `{key, reason, adr}`, none empty | every outcome but a refusal |
| `open_items` | list of open items (below) | every outcome but a refusal; empty for `complete`, not empty for `complete_with_open_items` |
| `summary` | non-empty Markdown string: what the merge commit's message would have held | `complete`, `complete_with_open_items`, `gate_failed`; allowed on `parked` and `push_failed` |
| `run` | `{gate: {full, task, baseline_full_seconds, last_full_seconds}, open_items: {opened, closed, passed_on, reclassified}}`, the `AF-Run:` trailer's object; `full` and `task` each `{runs, seconds, reused}`, the four `open_items` members objects of counts keyed by kind (`defect:<severity>` for a defect) | as `summary` |
| `parked` | `{task ≥ 1, output}` | `parked` |
| `replies` | — | never: a `no_merge` result that carries it is refused |
| `gate` | speca's `result.gate` object: `verdict` (`pass`, `fail`, `not_run`) and `commands`, each with `name` and `seconds`, an `exit_code` unless `timed_out` is `true` (a command ended at the timeout has none), and whatever else speca puts there | required for `gate_failed`; on `complete` and `complete_with_open_items` its `verdict` is `pass` |
| `review` | `"self"` or `"external"`: who reviews the branch against its package; `external` when the run was given `--external-review` | optional, on every outcome; absent means `self` |
| `base`, `findings`, `discrimination` | — | never: a review's alone |

An open item:

| Member | Type | Required |
|---|---|---|
| `kind` | `awaits`, `defect`, `untested` or `deviation` | yes |
| `severity` | `security`, `data-loss`, `correctness` or `minor` | on a `defect`, and refused on any other kind |
| `awaits` | the receiving package's id, a string of two or more digits (`"31"`) | on an `awaits` item, and refused on any other kind |
| `title` | 1 to 60 characters, the issue title after `<NN_name>: ` | yes |
| `missing`, `why`, `closes` | non-empty strings | yes |
| `ids` | non-empty list of strings (`REQ-2.3`, `PATH-1`, `D-3`) | yes |
| `evidence` | list of strings (`file:line`, check output) | yes, possibly empty |
| `adr` | the ADR's path | where there is one |

`run.open_items.closed`, `passed_on` and `reclassified` are always `{}`: the
run reads and writes no issue. Whoever lands the work files the open items.

An implementation handed over:

```sh
claude -p "/af-impl .specs/62_retry_budget --unattended --no-merge --result impl.json"
```

```json
{
  "skill": "af-impl",
  "mode": "no_merge",
  "outcome": "complete_with_open_items",
  "package": {
    "spec_dir": ".specs/62_retry_budget",
    "spec_id": "62",
    "spec_name": "retry_budget",
    "title": "Give each call a retry budget",
    "status": "active",
    "profile": "full"
  },
  "branch": "work/62",
  "head": "9d0f3f1c9e2a7b4d6f8e0a1c3e5b7d9f1a3c5e7b",
  "pushed": true,
  "tasks": [
    { "number": 1, "outcome": "done", "commit": "5e7b9d0f3f1c9e2a7b4d6f8e0a1c3e5b7d9f1a3c", "verdict": "pass" },
    { "number": 2, "outcome": "done", "commit": "9d0f3f1c9e2a7b4d6f8e0a1c3e5b7d9f1a3c5e7b", "verdict": "pass" }
  ],
  "deviations": [],
  "open_items": [
    {
      "kind": "untested",
      "title": "no test of the retry cap under load",
      "missing": "A test that drives the cap with concurrent calls.",
      "why": "The suite has no concurrent harness.",
      "ids": ["REQ-2.3"],
      "evidence": ["retry/budget.go:41"],
      "closes": "A test that asserts the cap with concurrent calls."
    }
  ],
  "summary": "## Not complete: open items\n\n- untested: no test of the retry cap under load\n…",
  "run": {
    "gate": {
      "full": { "runs": 2, "seconds": 81.2, "reused": 1 },
      "task": { "runs": 2, "seconds": 80.4, "reused": 0 },
      "baseline_full_seconds": 40.6,
      "last_full_seconds": 40.6
    },
    "open_items": { "opened": { "untested": 1 }, "closed": {}, "passed_on": {}, "reclassified": {} }
  }
}
```

### Rework

`af-impl <package> --rework <findings file>` is for work a controller sends
back: its gate failed, a reviewer objected, a person rejected it, or landing
it conflicted with the base. The package's tasks are all done; the run
changes the finished work in answer to each finding, answers every one, and
moves no task state: it claims nothing, records no evidence, writes no
`progress.json` and never edits `prd.md`, `requirements.json` or
`tasks.json`. A package with a task still `pending` or `in_progress` is
refused and finished with `af-impl <package> --no-merge`.

```sh
claude -p "/af-impl .specs/62_retry_budget --unattended --rework findings.json --result rework.json"
```

#### The findings file

A JSON array of findings. Schema:
[`specification/schemas/af-impl-findings.v1.json`](../specification/schemas/af-impl-findings.v1.json),
`$id` `https://agent-fox.dev/schemas/af-impl-findings.v1.json`.

| Member | Type | Required |
|---|---|---|
| `id` | non-empty string, unique in the file | yes |
| `source` | `gate`, `review`, `person`, `health` or `conflict` | yes |
| `text` | non-empty string | yes |
| `file` | non-empty string, the file it is about | no |
| `line` | integer ≥ 1, only with `file` | no |
| `criterion` | `REQ-N.C`, or `PATH-N` for an execution path | no |
| `output` | string, the output it was read from (a failing command's tail) | no |
| `binding` | boolean; `true`: it must be fixed, not declined | no |
| `counterexample` | string of 1 to 300 characters: the wrong implementation the test passes and the criterion forbids; a review writes it for a finding of its discrimination questions | no |

The array is not empty, and a finding carries no other member. That `id`s do
not repeat is the skill's check, not the schema's: a file that breaks it, or
one that is missing, does not parse or does not validate, is refused with
`refused_findings` before anything changes. The findings are answered in the
file's order, every finding of source `conflict` first.

```json
[
  { "id": "f1", "source": "review", "text": "The error of Save is not checked.", "file": "retry/budget.go", "line": 41 },
  { "id": "f2", "source": "person", "text": "The cap has no test.", "criterion": "REQ-2.3", "binding": true }
]
```

#### What a rework does with each finding

- **About behaviour** (the code does something else than the package asks,
  or than the finding shows it should): a test of the behaviour first, run on
  the unchanged code. When it fails, the code is fixed until it passes: the
  finding is `fixed`. When it passes, nothing is fixed, the test is kept as a
  `test:` commit, and the finding is `not_reproduced`.
- **Not about behaviour** (a document, a name, a structure, a test that
  asserts too little): fixed directly, or `declined` with the reason. A
  finding of source `person`, or with `binding: true`, cannot be declined:
  when the run cannot fix it, it is `failed`.
- **Of source `conflict`**: before any other finding, the run fetches the
  base and the work branch, notes where `origin/<branch>` is, and rebases the
  work branch onto the base, resolving the conflicts with the finding's
  report in view. It never merges the base into the work branch. The finding
  is `fixed` when the rebase completed and the gate passed; a rebase that
  cannot complete is aborted and the finding is `failed`.

Each fix is one `fix: <subject>` commit (a kept test one `test: <subject>`
commit) whose body names the finding's `id` and the test, ending in the
trailer `Spec: <NN_name>, rework`; documentation a fix makes wrong is
corrected in the same commit.

After the last finding the run takes `speca <package> --gate full` on the tip
and, in a package that requires evidence, `speca <package>
--verify-evidence`. A verdict that is not landable gets one more fix and one
more gate; a second one ends the run as `rework_failed`. On a landable verdict
with a finding fixed, the run pushes the work branch. After a rebase the push
replaces the branch on `origin` with `git push
--force-with-lease=<branch>:<commit fetched>`, so only while `origin`'s branch
is still where the run fetched it: the one case in which `af-impl` rewrites
pushed commits, and it rewrites none of the base branch.

#### Outcomes of a rework

| `outcome` | Meaning | Pushed |
|---|---|---|
| `reworked` | At least one finding is `fixed`, none `failed`, the full gate (and the evidence check) on the tip is landable, and the branch is pushed. | yes |
| `nothing_changed` | Every finding is `declined` or `not_reproduced`; a kept test's `test:` commit stays local. | not by the run |
| `rework_failed` | A finding is `failed`, or the gate is not landable after the second try; the commits stay local, and `gate` holds speca's answer. | not by the run |
| `push_failed` | The push was refused; `reason` holds git's message, and the commits stay local. | no |
| `refused_findings` | The findings file is missing, does not parse, is not an array of findings of the published shape, is empty or repeats an `id`. | nothing changed |
| `refused_open_tasks` | A task of the package is `pending` or `in_progress`; `reason` names it and says to run `af-impl <package> --no-merge`. | nothing changed |
| `refused_branch`, `refused_dirty`, `refused_package`, `refused_dependency` | As for `--no-merge`, without the dry run of a task move. | nothing changed |

#### The result file of a rework

The same file, schema and rules as `--no-merge`'s, with `mode` `"rework"`.
The schema holds each outcome to its mode: a `no_merge` result cannot end
`reworked`, `nothing_changed`, `rework_failed`, `refused_findings` or
`refused_open_tasks`, and a rework cannot end with an outcome of `no_merge`
alone.

| Member | Type | Present |
|---|---|---|
| `skill` | `"af-impl"` | always |
| `mode` | `"rework"` | always |
| `outcome` | one of the ten above | always |
| `reason` | non-empty string | every `refused_*` outcome and `push_failed` |
| `package` | as for `--no-merge` | `reworked`, `nothing_changed`, `rework_failed`, `push_failed`; on a refusal when `speca` could read the package |
| `branch`, `head` | as for `--no-merge` | always |
| `pushed` | boolean | always: `true` for `reworked`, `false` for `push_failed`; for `nothing_changed` and `rework_failed`, whether the tip is on `origin`, `false` once the run made a local commit |
| `replies` | non-empty list of replies (below), one per finding, in the file's order | every outcome but a refusal |
| `open_items` | list of open items, as for `--no-merge`: what the rework leaves open (a declined finding that is a real gap, a fix whose attempt was taken out) | every outcome but a refusal |
| `gate` | speca's `result.gate`, as for `--no-merge` | required for a `rework_failed` without a `failed` reply, its `verdict` then `fail` or `not_run` |
| `tasks`, `deviations`, `summary`, `run`, `parked` | — | never: a rework moves no task, and the record of a fix is its commit and its reply |

A reply:

| Member | Type | Required |
|---|---|---|
| `id` | non-empty string, the finding's `id` | yes |
| `action` | `fixed`, `declined`, `not_reproduced` or `failed` | yes |
| `text` | non-empty string: what was done, or why not | yes |
| `commit` | non-empty string, the full hash of the fix or of the kept test; for a fixed `conflict` finding, the rebased tip | on `fixed` and `not_reproduced` |
| `test` | non-empty string, the test that failed first, or that passed on the unchanged code | on `not_reproduced` |

The replies must agree with the outcome: `reworked` holds a `fixed` reply and
no `failed` one; `nothing_changed` holds neither a `fixed` nor a `failed`
one; `rework_failed` holds a `failed` reply or a `gate` whose verdict is not
`pass`.

```json
{
  "skill": "af-impl",
  "mode": "rework",
  "outcome": "reworked",
  "package": {
    "spec_dir": ".specs/62_retry_budget",
    "spec_id": "62",
    "spec_name": "retry_budget",
    "title": "Give each call a retry budget",
    "status": "active",
    "profile": "full"
  },
  "branch": "work/62",
  "head": "3c5e7b9d0f3f1c9e2a7b4d6f8e0a1c3e5b7d9f1a",
  "pushed": true,
  "replies": [
    { "id": "f1", "action": "fixed", "text": "Save's error is returned; a test that fails the store saw it dropped.", "commit": "1a3c5e7b9d0f3f1c9e2a7b4d6f8e0a1c3e5b7d9f", "test": "TestBudget_ReturnsTheSaveError" },
    { "id": "f2", "action": "fixed", "text": "Added the missing test of the cap.", "commit": "3c5e7b9d0f3f1c9e2a7b4d6f8e0a1c3e5b7d9f1a" }
  ],
  "open_items": []
}
```

### Review

`af-impl <package> --review --base <branch> --findings <file> --result <file> [--run-result <file>]`
reviews the work branch that is checked out against its package, in a session
that did not write it. A controller runs it after a `--no-merge
--external-review` run and lands, reworks or stops on its outcome. The run
changes nothing: no file of the working tree, no branch, no commit, nothing
on `origin` and nothing on the forge.

```sh
claude -p "/af-impl .specs/62_retry_budget --review --base main --findings review-1.json --result review-1-result.json --run-result implement.json"
```

It reads the package's whole render, the diff from `origin/<base>`, the
commits' criterion-to-test lines, the run result when given, and the tests.
For every criterion of a done task and every path of the integration task it
answers the implementation (`implemented`, `partial`, `missing`,
`different`) and the test (`asserts_contract`, `weaker`, `tautological`,
`no_assertions`, `missing`), each with `file:line`. It asks the eight
questions of ADR 40 of the tests the branch wrote, over every `unwanted`
criterion, every `same_as` check and every other criterion when there are at
most 20 of them; with more, the 20 whose `sha256` of `<head>:<criterion id>`
sorts first, so the same commit gets the same choice. A deviation the run
declared with its ADR, and an open item it declared, is not raised again,
unless the item could have been fixed in the package.

Every finding about a criterion or a path is `binding: true`; one about a
document or a name is `binding: false`. The findings go to `--findings` in
the shape of the findings file above, source `review`, each finding of the
questions with its `counterexample`; with no finding, no file is written.

#### Outcomes of a review

| `outcome` | Meaning |
|---|---|
| `clean` | No binding finding; the findings file holds the ones that do not bind, or is not written. |
| `findings` | At least one binding finding. |
| `refused_open_tasks` | A task of the package is `pending` or `in_progress`. |
| `refused_branch` | `HEAD` is the base branch or detached (`branch` is then `HEAD`), or origin's branch is not at `HEAD`. |
| `refused_dirty` | The working tree is not clean. |
| `refused_package` | The package does not validate, is neither `draft` nor `active`, or has drifted. |

A refusal writes the result with a `reason`, writes no findings file and
changes nothing.

#### The result file of a review

The same file, schema and rules, with `mode` `"review"`.

| Member | Type | Present |
|---|---|---|
| `skill`, `mode`, `outcome` | `"af-impl"`, `"review"`, one of the six above | always |
| `reason` | non-empty string | every refusal |
| `package` | as for `--no-merge` | `clean`, `findings`; on a refusal when `speca` could read the package |
| `branch` | the checked-out branch, `HEAD` when detached | always |
| `head` | the commit reviewed, in full hex | always |
| `pushed` | whether origin's branch is at `head`; `true` for `clean` and `findings` | always |
| `base` | non-empty string, the base branch the diff was read from | `clean`, `findings` |
| `findings` | `{binding, other}`, integers ≥ 0: the findings written, binding and not; `binding` is 0 for `clean` and at least 1 for `findings` | `clean`, `findings` |
| `discrimination` | `{read, of}`, integers ≥ 0: of the criteria of the done tasks (`of`), how many were asked the questions (`read`) | `clean`, `findings` |
| `tasks`, `deviations`, `replies`, `summary`, `run`, `parked`, `open_items`, `gate`, `review` | — | never |

```json
{
  "skill": "af-impl",
  "mode": "review",
  "outcome": "findings",
  "package": {
    "spec_dir": ".specs/62_retry_budget",
    "spec_id": "62",
    "spec_name": "retry_budget",
    "title": "Give each call a retry budget",
    "status": "active",
    "profile": "full"
  },
  "branch": "specrun/62_retry_budget",
  "head": "3c5e7b9d0f3f1c9e2a7b4d6f8e0a1c3e5b7d9f1a",
  "pushed": true,
  "base": "main",
  "findings": { "binding": 1, "other": 1 },
  "discrimination": { "read": 12, "of": 12 }
}
```

## Validating a result

The repository ships no command for it: validate with any JSON Schema
validator for draft 2020-12. In Go, with
`github.com/santhosh-tekuri/jsonschema/v6`, as the schemas' own tests in
`specification/schemas/` do:

```go
c := jsonschema.NewCompiler()
schema, err := c.Compile("specification/schemas/af-spec-result.v1.json") // or af-impl-result.v1.json, or a findings schema
// …
doc, err := jsonschema.UnmarshalJSON(file)
// …
err = schema.Validate(doc) // nil: the result has the published shape
```
