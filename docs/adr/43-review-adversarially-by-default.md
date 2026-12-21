# 43. Review adversarially by default

**Status:** accepted
**Date:** 2026-12-21
**Related:** [ADR 09](09-review-the-prd-adversarially.md), [ADR 16](16-triage-every-review-finding-four-ways.md), [ADR 17](17-review-the-plan-adversarially.md), [ADR 21](21-review-the-plan-in-a-session-with-a-fresh-subagent.md)

## Context

ADR 09 and ADR 17 made both adversarial reviews opt-in: `spec --adversarial`
reviewed the PRD, `spec --adversarial-plan` reviewed the plan, and the
`af-spec` skill ran its plan review (ADR 21) only when the person asked for
one. They were opt-in because they cost money: one round of each review is
two more phases per package. In practice a package without them is generated
from a PRD and a plan that only the validator has read. A
validator proves that the plan covers the PRD. It does not prove that a coder
can follow the plan without deciding the design, or that the PRD asks for the
right thing. Running without the reviews had become the exception, but it was
what you got unless you asked for more.

## Decision

- **Both reviews run by default.** Every `spec` run reviews every PRD it
  writes before the package is generated, and every plan it generates before
  the package is written. Every `af-spec` run reviews the plan in a fresh
  subagent before activation.
- **One flag turns them off: `--non-adversarial`.** On `spec` it turns off
  both reviews; on `af-spec`, which has only the plan review, it turns off
  that one. There is no flag that keeps one review and skips the other. A
  caller who wants just one of them is served by the `specgen.Options` fields
  `Adversarial` and `AdversarialPlan`, which stay independent.
- **The opt-in flags are removed.** `--adversarial` and `--adversarial-plan`
  are no longer flags: a run that passes them gets a usage error and is not
  silently accepted. Passing them now would do nothing, and passing either of
  them with `--non-adversarial` would contradict itself.
- **`--adversarial-rounds` stays**, with its default of 1. Given with
  `--non-adversarial`, it is a usage error, because it would have no review
  to limit.

## Consequences

- A default `spec` run costs more and takes longer: the preflight estimate
  for one package goes from 3 phases to 7, and with
  `--adversarial-rounds 3` it is 15. The result always carries `review`
  and `plan_review`, and the summary counts them, unless
  `--non-adversarial` is given.
- Scripts and controllers that passed `--adversarial` or `--adversarial-plan`
  must drop those flags. The reviews they asked for are now the default.
- A caller that needs the old, cheaper run, for example a smoke run or a
  tight budget, passes `--non-adversarial`.
