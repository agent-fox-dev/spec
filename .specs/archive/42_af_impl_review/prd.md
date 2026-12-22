---
spec_id: "42"
spec_name: "af_impl_review"
title: "Review a pushed branch with af-impl"
status: "archived"
created_at: "2026-12-21T21:54:55Z"
intent_hash: "5d49d30fea7706ae0e5c22ca27840b41048a1796f929f1507c054cdebd0ca6f4"
contract_hash:
  requirements.json: "741bb5a014b982b06a9179a4fdf581491bf9fe411819c343d1877c4943cd18d3"
  tasks.json: "249642b13e60e25a3f8dbbb4b9efcfb000975c553cf15cd25a2c94db892c7ef0"
schema_version: 3
profile: "lite"
source: ".specs/prd/03-land-packages-after-independent-review.prd.json"
---

# Review a pushed branch with af-impl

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
- **The landing from specrun and the task calls.** The work branch, the rounds, the landing, the issues, the resume and the ledger of `specrun` are package 43, `specrun_lands_branch`; `speca --task N --begin` and `--finish` and the repair of a configuration are package 44, `speca_task_begin_finish`.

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
10. **What profile does this package take?** `lite`: three requirements and no flow across components. The PRD's `full` is the profile of the work as a whole, whose flows are package 43's. Why: af-impl's modes in packages 27, 30 and 31 were `lite` for the same reason: what a test can check of a skill mode is the schema of the file it writes.
11. **How does a review finding name a path?** The findings schema's `criterion` accepts `PATH-N` as well as `REQ-N.C`. Why: the review answers for every path of the integration task, and a finding about one must say which.
12. **What does a review's result hold?** The mode `review`; the outcome `clean`, `findings` or a refusal; `package`, `base`, `findings` with the counts `binding` and `other`, and `discrimination` with `read` and `of`, every count required. Why: `specrun` decides from the outcome alone, and its ledger reads the counts.
13. **Where does a no-merge result say who reviewed?** An optional member `review`, `self` or `external`, on a `--no-merge` result only; absent means `self`. Why: a result written before it still validates.
14. **How does the review read the implementing run's account?** Through `--run-result <file>`, the result file of the `--no-merge` run, optional. Why: its `deviations` and `open_items` are what the review must not raise again, and without the file the review reads them from the commit bodies.
15. **Where do the rubric's eight questions live?** In a shared reference, `skills/_shared/references/discrimination.md`, that af-spec's plan review and af-impl's review both link. Why: a rendered skill carries only its own and the shared references, so the two skills read one text; the unattended pipeline's prompt keeps its own copy, as it keeps every rubric.
16. **How are the 20 criteria chosen when there are more?** The 20 whose sha256 of `<head>:<criterion id>` sorts first; the PRD first said a recorded seed. Why: a session cannot run a seeded generator the same way twice; a hash of the commit reviewed gives the same choice for the same commit, and needs no seed.
17. **What does --external-review leave out of the conformance pass?** Only the Review bullet's answers for every criterion and its test, which the caller's review gives. The survey decisions, the documentation contradicted, and every other measure stay. Why: the external review reads no survey, and moving those would relax a check.
18. **Where do the usage errors of the modes live?** In a new reference, `references/modes.md`, which §1 of SKILL.md sends every argument after the package to. Why: the body is 128 bytes under its 24576-byte ceiling, and a session given `--external-review` without `--no-merge` must still read the refusal.
19. **Is --base required for a review?** No: origin's default branch when not given, as for `--no-merge` and `--rework`. Why: one rule for the base across af-impl's modes; specrun always passes it.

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
