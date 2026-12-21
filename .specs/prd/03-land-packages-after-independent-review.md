<!-- Generated from 03-land-packages-after-independent-review.prd.json. Do not edit: change that file, or run specp 03-land-packages-after-independent-review.prd.json --render. -->

# Land every package from specrun after an independent review

## Intent

specrun implements spec packages with nobody watching, and what it lands must do what the package says: its requirements, its tasks and its tests. That is not traded for speed or cost. Today two parts of that promise rest on the session that wrote the code: it reviews its own work against the spec, and it carries out the bookkeeping and the landing by following a long procedure. This moves what a program can do into programs and what needs judgement into a session that did not write the code. The implementing session stops at a pushed work branch, a fresh session reviews that branch against the spec, the implementer answers its findings, and specrun lands the branch itself, only on checks that pass. A task opens with one speca call and closes with one. A deviation stays allowed: declared, recorded and left to a person.

## Goals

- **Every landing was reviewed by another session.** Every package `specrun` lands was reviewed against its spec by a session that did not write it, and lands only when the last review round has no binding finding.
- **specrun lands without a model.** `specrun` merges the work branch, runs the full gate on the merged tree and the evidence of every package, pushes the base branch and opens an issue for every open item, with no model session in that step.
- **Unresolved findings stop the loop.** A package whose review still has a binding finding after the last rework round does not land: the loop stops naming each finding and the pushed work branch.
- **Two calls per task.** A task opens with one `speca` call and closes with one; the close runs the task gate, records the task done and commits the work and the state as one commit.
- **The cost of each session is measured.** The ledger line of an implement step records its review rounds, the binding findings of each round, its rework rounds and, for each session, the tool calls it made and how many of them called `speca`, `specr`, `git` or `issue`.
- **No tests of a configuration value.** A repair whose cause is a configuration value or the test environment is closed on a recorded reproduction, and writes no test that asserts a configuration value.

## Non-goals

- **Changing what fidelity is checked by.** The contract hash, the evidence of a task, the task state machine and the gate keep their rules. This PRD adds a review and moves the landing; it relaxes no check.
- **Changing deviations.** A deviation stays allowed as today: decided, recorded in an ADR, and an open item of kind `deviation` (`af:deviation`) for a person when it leaves a criterion unmet.
- **Choosing between per-task subagents and one session.** Whether `--unattended` keeps one subagent per task is not decided here. The ledger's measures make the comparison possible; the comparison is a run of its own.
- **Watched af-impl runs.** A person running `/af-impl <package>` without `--no-merge` still gets the run that reviews itself and merges; it changes only by the two `speca` calls of each task.
- **The reviewer's model.** The review session runs on the same model as every other session. A reviewer on another model is left out, as it is in PRD 02.
- **Pull requests.** `specrun` merges and pushes; it opens no pull or merge request.
- **Fixing the branch's own defects.** The conformance pass already fixes a defect of the branch on the branch and files one only when the fix needs a person's decision (`conformance.md`). Issue #5 of the measured run was filed for that reason: the fix needed a storage key other than the one the spec fixed. Nothing is added.
- **The reconcile and the other repairs.** The reconcile step and the repair of defects and untested criteria keep their rules, but for the repair of a configuration or environment cause.

## Background

- **The loop today.** Each step of `specrun` (`internal/specrun/specrun.go`, `implement`) runs `claude -p "/af-impl <dir> --unattended"` and, whatever the session's exit code, checks from the repository that the package landed (`land.go`, `landed`): the base branch checked out, the tree clean, `HEAD` moved, no task open; then the dropped tasks and `speca --verify-evidence --all`. The session itself merges into the base branch, opens the issues and pushes (ADR 23).
- **The no-merge and rework modes.** `af-impl <package> --no-merge --result <file>` ends at the push of the checked-out work branch and writes a result file valid against `specification/schemas/af-impl-result.v1.json`: an `outcome` (`complete`, `complete_with_open_items`, `parked`, `gate_failed`, `push_failed`, `refused_*`), the `summary` and `run` a merge commit would hold, the `deviations` and the `open_items` a landing would file (ADR 31). `af-impl <package> --rework <findings file>` answers findings in the shape of `af-impl-findings.v1.json` on finished work, one reply each (`fixed`, `declined`, `not_reproduced`, `failed`); a finding of source `person` or with `binding: true` cannot be declined. nightshift drives both; `specrun` uses neither (`docs/controller.md`).
- **The review is the implementer's own.** The conformance pass of af-impl (§6, `conformance.md`) reviews the diff against the spec "on a fresh footing" and answers for every criterion `implemented`, `partial`, `missing` or `different`, and for its test `asserts_contract`, `weaker`, `tautological`, `no_assertions` or `missing`. With `--unattended` it is the orchestrating session that does it: the one that briefed every task and committed it. The plan review's `discrimination` rubric (ADR 40) asks of a check whether a wrong implementation passes it, with a counterexample; nothing asks it of the tests a branch wrote.
- **The per-task bookkeeping.** For each task af-impl §5 claims it (`speca --task N --state in_progress`), renders it scoped (`specr --task N --markdown-file`), runs `speca --gate task --base <start commit>`, records it done (`--state done`), checks with `git status` and `git diff` that the package changed in `progress.json` alone, and commits with a `Spec: <NN_name>, task <N>` trailer. The start commit is kept by the session, not by `speca`.
- **What one run measured.** The localbrew run `20261221T124947Z-016e` landed 04, 05 and 06 in 107, 134 and 163 minutes, with 475, 564 and 637 tool calls. Calls to `speca`, `specr`, `git` and `issue` were 25 to 30% of them, and about 80% of the orchestrating session's own calls. Five repair sessions followed, 4 to 14 minutes each. The repair of #8, a Playwright timeout, wrote a test that asserts the configured timeout is at least 120 s.

## Requirements

### af-impl reviews a finished branch

`af-impl <package> --review --base <branch> --findings <file> --result <file>` reviews the work branch that is checked out against the package, in a session that did not write it. It changes nothing: the branch, `HEAD`, the tree and the forge are as they were when it ends.

It reads the package's whole render, the diff from `origin/<base>`, the commits' criterion-to-test lines, the result file of the implementing run when the caller names it, and the tests. For every criterion of a done task and every path of the integration task it answers the implementation (`implemented`, `partial`, `missing`, `different`) and the test (`asserts_contract`, `weaker`, `tautological`, `no_assertions`, `missing`), each with `file:line`. Of the criteria ADR 40's rubric reads (every `unwanted` criterion, every `same_as` check, and all others when there are at most 20 of them, else the 20 whose sha256 of `<head>:<criterion id>` sorts first, so the same commit gets the same choice) it asks the rubric's eight questions of the test the branch wrote, and names a counterexample, 1 to 300 characters, for each finding.

A departure from a criterion that the implementing run declared as a deviation, with its ADR, is not a finding; one it did not declare is. An open item the implementing run declared is not raised again, unless the reviewer shows it could have been fixed in this package; then it is a finding.

Every finding about a criterion or a path is written with `binding: true`; a finding about anything else (a document, a name) with `binding: false`. The findings go to `--findings` in the shape of `af-impl-findings.v1.json`, source `review`, which gains an optional `counterexample` member. The result's `outcome` is `clean` (no binding finding; the findings file holds the non-binding ones, or is not written), `findings`, or a refusal as the rework's: `refused_open_tasks`, `refused_branch`, `refused_dirty`, `refused_package`.

**What a refused review leaves.** A refusal writes the result with the refusal's outcome and a `reason` naming the check, writes no findings file and changes nothing. `--review` without `--findings` and `--result` is a usage error said in the session, with nothing written.

### af-impl leaves the review and the landing to its caller

`af-impl <package> --no-merge --external-review` runs as `--no-merge` does, but its conformance pass leaves to the caller the Review step's answers for every criterion and its test; everything else stays: the answer for every survey decision, the search for documentation the code contradicts, the documentation, the package check, the clean-environment gate and the fixes. The result says `"review": "external"`. Without the argument the conformance pass is as it is today.

`--external-review` without `--no-merge` is refused, said in the session: `--external-review needs --no-merge`, with nothing changed.

### Flow: specrun implements, reviews and reworks a package on a work branch

The operator runs `specrun`; it syncs the base branch as today and chooses the next package; it creates the work branch `specrun/<NN_name>` from the base branch's tip, or checks it out where it exists locally or on origin; it starts `claude -p "/af-impl <dir> --no-merge --external-review --unattended --result <run dir>/<step>-result.json"`; the session implements the tasks and pushes the branch; `specrun` reads the result.

The result must exist and validate against `af-impl-result.v1.json`. When it does not, the step stops with `no result` or `invalid result`, naming the file and the first failing JSON pointer. `parked`, `gate_failed`, `push_failed` and every `refused_*` stop the step with that outcome and the result's `reason` verbatim. `complete` and `complete_with_open_items` go on, once the repository agrees: the work branch is checked out, the tree is clean, origin's work branch is at `HEAD`, and the package has no task `pending` or `in_progress`; the first that fails stops the step with the reason it names, as the landing checks do today.

Then `specrun` starts the review, `/af-impl <dir> --review --base <base> --findings <run dir>/<step>-review-<R>.json --result <run dir>/<step>-review-<R>-result.json`, `R` from 1. A review session that moved `HEAD`, switched the branch or left the tree dirty stops the step with `review changed the repository`. `clean` goes to the landing. `findings` starts `/af-impl <dir> --rework <findings file> --base <base> --unattended --result <run dir>/<step>-rework-<R>.json`, with the binding findings only, and then the next review.

`--rework-rounds N`, 0 to 5, default 2, bounds the reworks of one package. When a review after the last rework still has a binding finding, or a rework ends `rework_failed` or answers a binding finding `failed`, the step stops with `review unresolved`: `result.stopped` names each finding (id, criterion, text) and the pushed work branch, and nothing is merged. A value outside 0 to 5 is a usage error, exit 2.

### Flow: specrun lands the work branch

After a clean review `specrun` checks out the base branch, pulls it with `--ff-only`, and merges the work branch with `--no-ff`. The merge commit's subject is `Merge <NN_name>: <title>`; its body is the result's `summary`, the review rounds and their binding finding counts, and an `AF-Run:` trailer holding the result's `run` object, which `specrun` reads afterwards as it reads one today.

On the merged tree it runs `speca <dir> --gate full` and `speca --verify-evidence --all`. Both must answer `pass` (`not_run` of the evidence only when no package requires evidence). Then it pushes the base branch, deletes the work branch on origin and locally, and the landing checks of today follow: the dropped tasks, the open items of the next area, the label rules and the stop on a serious defect.

A merge conflict aborts the merge. A gate or evidence verdict that is not `pass` resets the base branch to the commit it had before the merge, which was never pushed. Either is sent to a rework as one binding finding, source `conflict` or `gate`, with the conflicting paths or the failing command's `tail`, and counts as a round of `--rework-rounds`; a review follows it. A push the remote refuses is retried once after a new pull and merge; a second refusal stops the step with `push failed` and git's message, the merge undone locally. A work branch that cannot be deleted is a low warning `work_branch_kept`, not a stop.

The operator runs `specrun`; package NN is implemented on `specrun/NN_name`, reviewed clean, merged, gated and pushed; the ledger records NN `landed` with its review rounds; origin has no `specrun/NN_name` branch.

### specrun opens the issues of the open items

For each entry of the last result's `open_items`, `specrun` opens one issue on the forge after the base branch is pushed: titled `<NN_name>: <title>`, labelled `af:<kind>` and `af:from-<NN>`, `af:severity-<severity>` for a defect and `af:awaits-<MM>` for an awaits item, its body the entry's `missing`, `why`, `ids`, `evidence`, `adr` and `closes`, and the merge commit. An open issue with the same title and `af:from-<NN>` is not opened twice, so a resumed step opens only what is missing.

An issue that cannot be created stops the loop at stage `forge`, after the ledger line is written with outcome `landed`, as a failing label rule does today; the issues still owed are kept in the state, and the next start opens them before it chooses a step.

### A crashed step resumes at its phase, and the ledger measures it

The state records the phase of a running implement step (`implement`, `review`, `rework`, `land`, `issues`), its round and the result files it has. A run that starts with such a step continues it at that phase: a phase that was running is run again from its start, on the work branch as origin has it. A step recorded in `land` whose merge commit is already on origin's base branch goes on with the issues.

The ledger line of an implement step gains `review_rounds`, `binding_findings` (one count per review, in order), `rework_rounds`, and `sessions`: per session its kind (`implement`, `review`, `rework`), its minutes, its `tool_calls` and the number of them that ran `speca`, `specr`, `git` or `issue`, read from the session's stream. `specrun --ledger` shows the review rounds in a column `REVIEWS`. A stream that cannot be read leaves that session's counts out, with a low warning `session_unmeasured`.

### speca opens a task

`speca <package> --task N --begin [--markdown-file <file>]` claims task N as `--state in_progress` does, records the commit `HEAD` names as the task's start commit in `progress.json`, and, with `--markdown-file`, writes the task's scoped render there as `specr <package> --task N` does. `result` names the task, its state, the start commit and the render's path.

A task already `in_progress` with a start commit is answered as it stands, with `resumed: true` and no write. The claim's refusals are the claim's, with their stages. A directory that is not in a git work tree, or one with no commit, is refused at stage `git` with exit 1, and nothing is written.

### speca closes a task and commits it

`speca <package> --task N --finish --message <file>` closes a task that is `in_progress` and has a start commit. In order, the cheap checks before the gate:

1. It reads the message file. One that is missing, empty, over 64 KiB or inside the work tree refuses at stage `message`.
2. It refuses at stage `nothing_changed` when no file outside the package changed since the start commit, committed or not.
3. It checks that, since the start commit, the package's directory changed in `progress.json` and under `red/` alone. Another changed file refuses at stage `spec_changed`, naming each.
4. It runs the task gate, `--gate task --base <start commit>`. A verdict that is not `pass` refuses at stage `gate`, with the gate's answer in `result.gate`.
5. It records the task `done` as `--state done` does, its evidence included; that call's refusals pass through.
6. It commits every change of the work tree as one commit: the message file's text, with the trailer `Spec: <NN_name>, task <N>` added to its trailer block.

A commit that git refuses (a hook, no identity) puts `progress.json` back as it was, refuses at stage `commit` with git's message, and leaves the work uncommitted. Every refusal leaves the task `in_progress` and commits nothing. `result` names the commit, the gate's verdict and the task's next ready task. `--dry-run` runs steps 1 to 4 and says what it would commit, writing nothing.

af-impl's §5 uses `--begin` and `--finish` in place of the claim, the render, the record, the package check and the commit; a task that has no start commit (claimed before this change) is closed as today.

### A repair of a configuration or the environment records a reproduction

When the issue `af-impl --repair <issue>` is given is caused by a configuration value or the test environment (a timeout, a worker count, a tool's install), and the fix changes no product code, the repair writes no regression test. Its `fix:` commit body holds the reproduction instead: the command, its output before the fix and after it. The closing comment of the issue repeats it.

A fix that also changes product code writes the regression test as today. A cause that cannot be reproduced is answered as today.

## Design Decisions

1. **Is spec fidelity negotiable?** No. The requirements, the tasks and the tests of a package are what `specrun` lands; every change here keeps or strengthens that, and none relaxes a check. Why: The person's rule for this work.
2. **Do deviations stay allowed?** Yes, as today: decided, recorded in an ADR, declared in the result, and an `af:deviation` issue for a person when a criterion is left unmet. The reviewer checks the declaration and raises only a departure that was not declared. Why: The person kept them: the intent can be right where the letter is wrong, as the superseded package 01 showed.
3. **Which review findings block the landing?** Every finding about a criterion or a path, written `binding: true`, so a rework cannot decline it. Findings about documents or names are not binding. An open item the implementer declared is not raised again unless it could have been fixed in the package. Why: The person chose it: fidelity is the rule, declared gaps already go to a person, and undeclared ones are what the review exists to catch.
4. **How many reworks before the loop stops?** `--rework-rounds`, 0 to 5, default 2; a merge conflict and a failed gate on the merged tree count as rounds. Why: The person chose it: the PRD and plan reviews converge in about 2 rounds, and a third rework usually means the finding needs a person.
5. **Is the reviewer a mode of af-impl or a skill of its own?** A mode, `af-impl --review`. Why: The person chose it: it shares af-impl's reading of a package and its schemas; the fresh session gives the independence.
6. **Does af-impl still review itself under specrun?** No: `--external-review` leaves the conformance Review step to the caller; the clean-environment gate, the package check and the documentation stay. Why: The person chose it: one review per diff, by the session that did not write it.
7. **Does speca --finish commit, or only check?** It commits, adding the `Spec:` trailer. Why: The person chose it: the commit is where the task's traceability lives, and its trailer is a rule a tool applies and a session forgets.
8. **What is the work branch called, and does it survive the landing?** `specrun/<NN_name>`, deleted on origin and locally once the base branch is pushed. Why: The person chose it: a prefix of its own keeps it apart from feature/ branches, and the merge commit holds its history.
9. **Profile** `full`, in three packages (see Sequencing). Why: The person confirmed the split: the independent review and the landing first, then the bookkeeping.

## Sequencing

1. **af_impl_review**: The review mode, `--external-review`, and the `counterexample` member of the findings schema.
2. **specrun_lands_branch**: The work branch, the review and rework rounds, the landing without a model, the issues, the resume and the ledger. After: af_impl_review.
3. **speca_task_begin_finish**: `--begin`, `--finish`, their use in af-impl §5, and the environment repair.

## Dependencies

- **20_specrun_driver, 22_open_items_read_back, 24_specrun_repair (active, all tasks done).** The loop, the label rules, the stop on a serious defect and the repair this changes.
- **27_unattended_mode, 30_af_impl_no_merge, 31_af_impl_rework (active, all tasks done).** The modes `specrun` now drives, and the result and findings schemas it reads and writes.
- **28_close_task_on_evidence, 38_check_discrimination, 39_evidence_across_packages (active, all tasks done).** The close `--finish` performs, the rubric the review applies, and the evidence check the landing runs.
- **ADRs 23, 31 and 40.** ADR 23's "sessions are checked, not trusted" extends to the result file; ADR 31's no-merge mode is used as written; ADR 40's rubric is applied to tests, not only to checks.

## Verified External API

### github.com/agent-fox-dev/aflib/issuex

`Client.CreateIssue(ctx context.Context, repo Repo, req CreateIssueRequest) (Issue, error)`; `CreateIssueRequest{Title, Body string; Labels, Assignees []string}`; `Client.ListIssues(ctx context.Context, repo Repo, filter IssueFilter, page Page) (List[Issue], error)`; `IssueFilter{State string; Labels []string; ...}`. Read with `go doc`.

Status: **verified**

### github.com/santhosh-tekuri/jsonschema/v6

`(*Compiler).Compile(loc string) (*Schema, error)`; `(*Schema).Validate(v any) error`. Already used to validate the result schemas in `specification/schemas/af_impl_result_test.go`. Read with `go doc`.

Status: **verified**

## Glossary

- **work branch**: The branch `specrun/<NN_name>` a package is implemented, reviewed and reworked on before `specrun` merges it.
- **review round**: One review session of a work branch and the rework that answers its binding findings, if any.
- **binding finding**: A review finding with `binding: true`: one about a criterion or a path, which a rework must fix and cannot decline.
