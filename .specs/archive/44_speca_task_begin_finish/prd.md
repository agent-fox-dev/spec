---
spec_id: "44"
spec_name: "speca_task_begin_finish"
title: "Open and close a task with one call each"
status: "archived"
created_at: "2026-12-21T22:04:32Z"
intent_hash: "5d49d30fea7706ae0e5c22ca27840b41048a1796f929f1507c054cdebd0ca6f4"
contract_hash:
  requirements.json: "3dc597bc575821a703dd994005347603e5989a37d529ed94519ce0acb8858473"
  tasks.json: "14ae2a7482e9c057098d5a788e06529d116890483a926b9390e2d824a3a1d275"
schema_version: 3
source: ".specs/prd/03-land-packages-after-independent-review.prd.json"
---

# Open and close a task with one call each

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
- **The review and the landing.** `af-impl --review` and `--external-review` are package 42, `af_impl_review`; the work branch, the rounds, the landing, the issues, the resume and the ledger of `specrun` are package 43, `specrun_lands_branch`.

## Background

- **The loop today.** Each step of `specrun` (`internal/specrun/specrun.go`, `implement`) runs `claude -p "/af-impl <dir> --unattended"` and, whatever the session's exit code, checks from the repository that the package landed (`land.go`, `landed`): the base branch checked out, the tree clean, `HEAD` moved, no task open; then the dropped tasks and `speca --verify-evidence --all`. The session itself merges into the base branch, opens the issues and pushes (ADR 23).
- **The no-merge and rework modes.** `af-impl <package> --no-merge --result <file>` ends at the push of the checked-out work branch and writes a result file valid against `specification/schemas/af-impl-result.v1.json`: an `outcome` (`complete`, `complete_with_open_items`, `parked`, `gate_failed`, `push_failed`, `refused_*`), the `summary` and `run` a merge commit would hold, the `deviations` and the `open_items` a landing would file (ADR 31). `af-impl <package> --rework <findings file>` answers findings in the shape of `af-impl-findings.v1.json` on finished work, one reply each (`fixed`, `declined`, `not_reproduced`, `failed`); a finding of source `person` or with `binding: true` cannot be declined. nightshift drives both; `specrun` uses neither (`docs/controller.md`).
- **The review is the implementer's own.** The conformance pass of af-impl (§6, `conformance.md`) reviews the diff against the spec "on a fresh footing" and answers for every criterion `implemented`, `partial`, `missing` or `different`, and for its test `asserts_contract`, `weaker`, `tautological`, `no_assertions` or `missing`. With `--unattended` it is the orchestrating session that does it: the one that briefed every task and committed it. The plan review's `discrimination` rubric (ADR 40) asks of a check whether a wrong implementation passes it, with a counterexample; nothing asks it of the tests a branch wrote.
- **The per-task bookkeeping.** For each task af-impl §5 claims it (`speca --task N --state in_progress`), renders it scoped (`specr --task N --markdown-file`), runs `speca --gate task --base <start commit>`, records it done (`--state done`), checks with `git status` and `git diff` that the package changed in `progress.json` alone, and commits with a `Spec: <NN_name>, task <N>` trailer. The start commit is kept by the session, not by `speca`.
- **What one run measured.** The localbrew run `20261221T124947Z-016e` landed 04, 05 and 06 in 107, 134 and 163 minutes, with 475, 564 and 637 tool calls. Calls to `speca`, `specr`, `git` and `issue` were 25 to 30% of them, and about 80% of the orchestrating session's own calls. Five repair sessions followed, 4 to 14 minutes each. The repair of #8, a Playwright timeout, wrote a test that asserts the configured timeout is at least 120 s.

## Requirements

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
10. **What profile does this package take?** `full`, with one execution path. Why: a task's open and close cross `speca`, the gate, the evidence and git end to end.
11. **Where is a task's start commit kept?** In the task's entry of `progress.json`, as the optional member `started_from`, a 40-digit commit. Why: `progress.json` is where the tools keep a task's state, and the member is optional in format version 3, so every package written before it still validates.
12. **What may change in the package directory while a task runs?** `progress.json` and the failing runs' patches under `red/`, which the evidence form writes. Why: both are written by `speca` and committed with the task; anything else is a change to the spec.
13. **What does --begin do with a task claimed by the older call?** It refuses at stage `task` and names `--state done` as the way to close it. Why: its start commit is not known, and a guessed one would scope the task gate wrongly.
14. **How is the af-impl part checked?** It is not: af-impl's use of the two calls and the repair of a configuration are steps of a task, as every skill text is, since no test reads a skill's text (steering). The calls themselves carry the criteria.
15. **Where does the scoped render live, so that speca and specr write the same bytes?** In a new package, `internal/scopedrender`, moved out of `cmd/specr`. Why: package main cannot be imported, and a copy would drift.
16. **How is a refused commit undone?** `progress.json` is written back byte for byte as it was before the close. Why: the state machine has no move from `done` to `in_progress`, and the passing runs the close recorded are not true of a work that was not committed.
17. **Where does the Spec trailer go?** Into the message's trailer block: appended to the last paragraph when it holds only `Key: value` lines, else after a blank line. Why: af-impl writes its `Deviation:` trailers at the end of the message, and git reads trailers from the last paragraph only.
18. **What may --begin and --finish be given?** One task id; `next`, `all` and lists are usage errors. Why: a task is opened and closed one at a time, from one start commit.
19. **What does would_commit list?** The paths the commit would hold: those that differ from `HEAD` or are untracked. Why: it answers what `--finish` would commit, not what the task changed.
20. **Are --force and --dry-run allowed?** `--force` with neither, `--dry-run` with `--finish` only. Why: no check of a close is relaxed, and `--begin` writes too little to preview.
21. **Where may the message file be?** Outside the work tree; one inside it is refused at stage `message`. Why: inside, it would be committed with the task and would count as a change outside the package.
22. **In what order does --finish check?** The message, then `nothing_changed`, then `spec_changed`, then the gate. Why: the cheap checks refuse before the gate spends minutes on tests.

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
