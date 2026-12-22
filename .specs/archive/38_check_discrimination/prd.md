---
spec_id: "38"
spec_name: "check_discrimination"
title: "Ask of every check whether a wrong implementation passes it"
status: "archived"
created_at: "2026-12-18T09:26:40Z"
intent_hash: "e914dafa9d01ce6406d5970c6fa2aa48dbb2324351b972ad3cf12923d5c19df7"
contract_hash:
  requirements.json: "aaa8bd10f09b7328de6982cbdbdc40db35f82433080d6e2274854c22c3a95424"
  tasks.json: "421cf804e66e04ad46445eeb82b68d4322b6d18d6d07605893208452d9c5a786"
schema_version: 3
source: ".specs/prd/02-prove-checks-discriminate-and-keep-evidence-current.prd.json"
---

# Ask of every check whether a wrong implementation passes it

## Intent

A package promises that every criterion is checked, and a closed task promises that its tests failed before the change and pass after it. An audit of a repository built entirely with the kit found both promises weaker than they read. About one criterion in five had a test that a wrong implementation also passes: a default asserted against a value the test chose, one side of a limit, one alternative of an "A or B" condition, an absence asserted with no case where the thing is present, a `same_as` whose named check asserts something else. And "done" decayed after the close: later packages renamed, rewrote and deleted the tests an earlier package's evidence names, nothing noticed, and the recorded failing runs could not be found again. This makes the plan review ask of every check whether a wrong implementation passes it, has `speca` flag the check shapes that most often let one through, checks the evidence of every package at once and at every landing, lets a later package say which earlier criteria it changes, and records the checks the gate cannot run, and the failing runs, so that they can be checked again later.

## Goals

- Every finding of the plan review's `discrimination` rubric names an implementation that passes the check and violates its criterion.
- `speca --validate` reports, in `result.hints`, a check that cannot tell both sides of a limit, a `for any` criterion with no property check, an `unwanted` criterion checked only through `same_as`, and a package whose criteria are mostly checked through `same_as`.

## Non-goals

- **The evidence of every package, amends and flaky tests.** `speca --verify-evidence --all`, the landing check over every package, `amends` and flaky tests are the second part of this PRD's split, `evidence_across_packages`, a package of its own after this one.
- **Checks beyond the gate and replayed failing runs.** The `environment` of a check with its records, and `--replay-red`, are the third part, `evidence_beyond_gate`, after `evidence_across_packages`.
- **The mutation measure.** Mutating the code a task touched at the close, and storing the share of mutants its tests kill, is the second part of PRD 01, `evidence_adequacy`. This package neither builds nor gates on it.
- **A tool judging meaning.** `speca` does not judge whether a test asserts its criterion's `contract`. That stays the review's; the hints read only the shape of a check.
- **Detecting a test that returns early.** A test that returns before its assertions reports a pass to every runner. Telling it apart from a real pass is left to the mutation measure.
- **The reviewer's model.** Which model reviews, and whether a reviewer on a different model from the author is required, is recommendation 4 of the critical review and not settled here.
- **Blocking activation on the review.** An unresolved `critical` finding of the rubric is reported and counted; neither `spec` nor `speca` refuses an activation for it.
- **Rewriting existing packages.** Packages already written are not reviewed again; the hints report on them as on any package.

## Background

- **The plan review.** The plan review (`spec --adversarial-plan`, and the af-spec skill's review in a session) has three rubrics, `zero_decision`, `grounding` and `steering`, written in `specgen/templates/plan_review_system.md` and, for the skill, in `skills/af-spec/references/review.md`; ADR 21 keeps the two texts in step. The review's terminating tool, `submit_plan_review` (`specgen/plan_review_tool.go`), turns back a whole submission when any finding breaks a rule, and the run numbers the accepted findings `R<round>-F<n>`. Rubric 5 of `zero_decision` asks whether two coders could write code one check passes and another fails; none asks whether a wrong implementation passes the check. Findings are triaged four ways (ADR 16) and the review blocks nothing. The record of the rounds is `plan_review` in `spec`'s result, `envelope.Review`.
- **The authoring hints.** `speca --validate` reports authoring hints in `result.hints` beside the verdict, never in it (ADR 20): today `vague_language`, `line_reference` and `foreign_test_command`, from `internal/authoring`. `spec` sends `vague_language` back to the requirements phase once, and `line_reference` to the tasks phase once, beside the validator's warnings (`specgen/hints.go`).
- **The check.** A criterion's `check` is its own (`kind` unit, integration or property; `setup`; `pseudocode`) or `same_as` another criterion or a path's smoke check. The guidance `spec`'s requirements phase is given, and the af-spec skill's `checks.md`, today ask for a `unit` check over a table for a "for any" criterion unless it is an invariant a table cannot establish.
- **What the audit found.** The audit read every criterion of 22 packages against its test and the code, and mutated a sample. Of 549 criteria, 440 were verified; 44 were partly tested, 39 tested against something other than the criterion, 41 had tests that never run in the gate, 12 had none. Of 66 sampled criteria, 3 had a test that the mutant survived and 3 had no runnable test. Over this repository's own 18 packages, 2 of 264 own checks are of kind `property` (`docs/critical-review.md`).

## Requirements

### The plan review asks whether a wrong implementation passes

The plan review gains a fourth rubric, `discrimination`, in `spec --adversarial-plan` and in the af-spec skill's review. For every criterion and its check, the reviewer tries to name an implementation that passes the check and violates the criterion.

The rubric asks, of each check: (1) a value the criterion states (a default, a limit, a constant, a message): is it asserted against the value the production code uses, not one the test sets itself? (2) a limit: are both sides asserted, at the limit and one past it? (3) a condition with alternatives ("A or B", a list): is each alternative exercised? (4) an assertion that something is absent, refused or not called: does the same setup also show it present where the criterion says it is? (5) a `same_as`: does the named check assert this criterion's `contract`? (6) does the check assert what a caller sees, or an exact invocation (arguments, call order) the criterion does not require? (7) a stand-in for an external program or service: is the stand-in held to the real program's recorded output? (8) a smoke check: do its `real_components` go through the production wiring and defaults?

Every finding of the rubric carries `counterexample`: the implementation, in 1 to 300 characters, that passes the check and violates the criterion. A finding without one is dropped before triage and counted as dropped in the review's result.

A finding on an `unwanted` criterion is `critical`; on any other criterion `major`. Findings are triaged as today (ADR 16).

The rubric reads every `unwanted` criterion and every criterion with a `same_as` check. Of the others it reads all in a package of at most 20 criteria, and otherwise 20 chosen at random, with the seed in the review's result.

An unresolved `critical` finding of the rubric is reported in the review's result and counted there; it does not block activation.

### speca flags the check shapes that let a wrong implementation through

`speca --validate` reports four new authoring hints in `result.hints`. Like the others they are never findings of the verdict and never block an activation.

`check_limit_one_side`: a criterion whose `condition` or `action` states a whole number after one of *at most*, *at least*, *more than*, *fewer than*, *less than*, *up to*, *exceeds*, *within*, whose own check's `pseudocode` names fewer than two of that number, the number less one and the number plus one. The message names the number.

`check_for_any_not_property`: a criterion whose `action` begins *for any* or *for every* and whose own check's `kind` is not `property` (recommendation 5 of the critical review).

`check_unwanted_shared`: an `unwanted` criterion whose check is `same_as`. The message says that the failure's `contract` is asserted only if the named check asserts it.

`checks_mostly_shared`: a package in which more than half of the criteria have a `same_as` check. The message gives the count.

`spec` sends the four hints back to the plan phase once, as it does `vague_language`, and does not refuse the plan for them.

## Design Decisions

1. **Is check adequacy judged by a tool or by the review?** By the review, with a counterexample required, plus four hints that read only the shape of a check. Why: whether a check asserts a contract is a judgement of meaning (ADR 18 keeps word checks out of the verdict); the shapes the hints read are the ones the audit found most often.
2. **Does the rubric read every criterion?** Every `unwanted` criterion and every criterion with a `same_as` check; of the rest, every one in a package of up to 20 criteria, else a sample of 20. Why: most surviving defects in the audit were on failure contracts and shared checks; a review of every criterion of a large package costs more than it finds.
3. **Does an unresolved critical `discrimination` finding block activation?** No: it is reported in the review's result and counted. Why: the review has no record yet of how often its critical findings are right; gate once there is one, as PRD 01 did for the mutation score.
4. **One package or several?** Three, in order: the review and the hints (this package); the evidence of every package with amends and flaky tests; the environments and the replayed failing run. Why: this one changes only the authoring side and can land alone; the third builds on the verify forms the second changes.
5. **Profile and dependencies.** `full`, with two paths: the hints read through `speca --validate`, and a plan review through `spec`'s pipeline. The package lists no dependency: the plan review was built by package 18 and the hints' home by ADR 20, both landed, and the packages PRD 02 names (37, 28, 20, 26) are what the later two parts build on. Why: a dependency on a landed package changes no order and would only tie this package to actors it does not share.
6. **Where does a discrimination finding point, and who sets its severity?** Its `section` names a criterion id or an execution path id (question 8 is about a smoke check); a task number is turned back. The run sets its severity from what it names: `critical` for an `unwanted` criterion, `major` for any other criterion and for a path, whatever the reviewer wrote. Why: the PRD makes the severity a function of the criterion, so a tool can apply it and the reviser cannot argue it.
7. **What is dropped and what is turned back?** A `discrimination` finding whose `counterexample` is empty after trimming is dropped: not recorded, not numbered, not triaged, and counted in the round's `dropped` and the review's `dropped_count`. One longer than 300 characters is turned back with the submission, as a finding with an empty field is today, so the reviewer can shorten it. A `counterexample` on a finding of another rubric is recorded empty. Why: the PRD drops a finding with no counterexample; a long one is a finding worth keeping once it is shortened.
8. **What does the review's result record?** `counterexample` on each `discrimination` finding, `dropped` on each round, and on the review `dropped_count`, `discrimination_seed` and `discrimination_critical_unresolved_count`. Each is left out when it is zero or absent, so the PRD review's record, and a plan review that raised no `discrimination` finding, read as before. Why: a reader of an existing record sees no new key that says nothing.
9. **What is an unresolved critical finding?** A `critical` `discrimination` finding whose disposition is `escalated` or `unanswered`. `fixed` and `contested` resolve it, and a critical finding cannot be `declined` (ADR 16). Why: those are the two answers that leave the flaw in the package as written.
10. **How is the sample drawn?** Once per package, before the first round, and kept for every round, as the grounding facts are. When the package holds more than 20 criteria and more than 20 of them are neither `unwanted` nor shared, the run draws a seed, a random integer from 1 to 2^53−1 so that a JSON reader keeps it exact, and picks 20 of those criteria with it; the same seed and the same plan always give the same 20. Otherwise there is no draw and no seed. The review's prompt lists the criteria the rubric reads, in plan order. A `discrimination` finding on a criterion outside the list is accepted as any other. Why: a sample that changed between rounds would make the rounds incomparable; the list bounds what the reviewer is asked to read, not what it may report.
11. **Where do the four hints sit in `result.hints`, and when does `spec` send them back?** After `vague_language` and before `line_reference`: `check_limit_one_side`, `check_for_any_not_property` and `check_unwanted_shared`, each in criterion order, then `checks_mostly_shared`. `spec` sends them back with `vague_language` to the requirements phase, which is the phase that writes the checks, once. Why: the requirements hints stay together, and the phase that can act on a hint is the one that hears it.
12. **How does `check_limit_one_side` read a number?** The phrase, case ignored, then white space, then a whole number: digits not followed by a decimal point or comma and another digit (`within 1.5 seconds` states no whole number). The `pseudocode` names a value when it holds that value's digits with no digit immediately before or after them, so `20` is not named by `200` or `120`. For the number 0 the values are 0 and 1. One hint per distinct number per criterion. A criterion with its own check and no `pseudocode` names none and gets the hint; a criterion with a `same_as` check gets none, since the PRD reads only an own check. Why: these are the cases a coder would otherwise decide two ways.
13. **The guidance stops asking for what the hint flags.** The requirements phase's prompt, and the af-spec skill's `checks.md` and `requirements.md`, say that a criterion whose action begins "for any" or "for every" takes a `property` check, and that a criterion a table checks is written over the inputs it names instead. Why: recommendation 5 asks for property checks where a criterion says "for any"; a hint against what the generator was told to write would be sent back on every package.
14. **The rubric in a session.** `skills/af-spec/references/review.md` gains the rubric, its questions, the counterexample and the severity rule in the words of `plan_review_system.md`, in the same commit (ADR 21). In a session the author lists the criteria the rubric reads, choosing the 20 at random where the package has more, drops a finding with no counterexample, and reports the dropped count and the unresolved critical findings. Why: the session has no tool to enforce the rules, so the author applies them and says so.

## Sequencing

1. **check_discrimination**: The `discrimination` rubric and the four authoring hints. This package.
2. **evidence_across_packages**: `--verify-evidence --all`, the landing check over every package, `amends`, and flaky tests.
3. **evidence_beyond_gate**: The `environment` of a check with its records, and `--replay-red`. After: evidence_across_packages.

## Dependencies

- The plan review of ADR 17 and ADR 21 (package 18, archived), which gains its fourth rubric in `specgen` and in the af-spec skill.
- The authoring hints of ADR 20, in `internal/authoring`, which gain four checks.
- PRD 01's second part, `evidence_adequacy`, is not yet a package. This package does not depend on it.

## Glossary

- **counterexample**: an implementation that passes a check and violates the check's criterion.
- **positive control**: in a check that asserts something is absent, a case in the same setup where it must be present, so that the absence is not the check's own blind spot.
