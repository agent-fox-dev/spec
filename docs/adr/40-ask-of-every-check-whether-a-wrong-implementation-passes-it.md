# 40. Ask of every check whether a wrong implementation passes it

**Status:** accepted
**Date:** 2026-12-18
**Related:** [ADR 16](16-triage-every-review-finding-four-ways.md), [ADR 17](17-review-the-plan-adversarially.md), [ADR 18](18-allow-extension-keys-and-move-word-checks-out-of-the-validator.md), [ADR 20](20-report-the-authoring-hints-beside-the-verdict.md), [ADR 21](21-review-the-plan-in-a-session-with-a-fresh-subagent.md)

## Context

A package promises that every criterion is checked. An audit of a
repository built with the kit found that about one criterion in five had a
test that a wrong implementation also passes: a default asserted against the
value the test set itself, one side of a limit, one alternative of a
condition, an absence asserted with no case where the thing is present, a
`same_as` whose named check asserts something else. None of the plan
review's three rubrics asked for this, and nothing in `speca` pointed at the
shapes of check that let it happen.

Whether a check asserts its criterion's contract is a judgement of meaning,
which the format's validation does not make (ADR 18).

## Decision

- **The plan review gains a fourth rubric, `discrimination`.** Of each
  check it reads, the reviewer tries to name an implementation that passes
  the check and violates the criterion, through eight questions written in
  `specgen/templates/plan_review_system.md` and, for a session, in the
  af-spec skill's `review.md` (ADR 21). The PRD review does not take the
  rubric.
- **A finding names its counterexample.** Every `discrimination` finding
  carries `counterexample`, the implementation, in 1 to 300 characters. One
  without it is a preference: the run drops it before triage, numbers only
  the findings it keeps, and counts it in the round's `dropped` and the
  record's `dropped_count`. One longer than 300 characters is turned back,
  so the reviewer can shorten it. Its `section` is a criterion or an
  execution path, never a task.
- **The run sets the severity.** `critical` on an `unwanted` criterion,
  `major` on any other criterion and on a path, whatever the reviewer wrote:
  the severity is a function of what the finding names, so a tool applies it
  and the reviser cannot argue it.
- **The rubric reads a bounded set.** Every `unwanted` criterion and every
  criterion whose check is `same_as`, where the audit found most surviving
  defects; of the others all of them, unless the plan holds more than 20
  criteria and more than 20 others, and then 20 chosen with a seed from 1 to
  2^53-1, drawn once before the first round and recorded as
  `discrimination_seed`, so every round reads the same criteria and a JSON
  reader keeps the seed exact.
- **An unresolved critical finding is counted, not gated.** A critical
  `discrimination` finding answered `escalated` or left `unanswered` is
  counted in `discrimination_critical_unresolved_count`; the package is still
  written and activated. The review has no record yet of how often its
  critical findings are right.
- **`speca` flags the shapes it can read without judging meaning.** Four
  authoring hints, beside the verdict and never in it (ADR 20):
  `check_limit_one_side`, `check_for_any_not_property`,
  `check_unwanted_shared` and `checks_mostly_shared`. `spec` sends them to the
  requirements phase once, beside its vague words (ADR 04), and its guidance
  now asks a "for any" criterion for a property check, so that the hint does
  not flag what the generator was told to write.

## Consequences

- A plan review's record grows by five keys, each left out when it is zero
  or absent, so a PRD review's record and a plan review with no
  `discrimination` finding read as before.
- Because the review's schema holds no optional property, `counterexample`
  is a required field of every plan finding, empty but for this rubric; a
  finding of another rubric keeps none.
- Packages already written are not reviewed again; the hints report on them
  as on any package.
