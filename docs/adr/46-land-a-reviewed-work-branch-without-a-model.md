# 46. Land a reviewed work branch without a model

**Status:** accepted
**Date:** 2026-12-22
**Related:** [ADR 23](23-drive-the-implementation-loop-with-specrun.md), [ADR 31](31-stop-af-impl-at-the-pushed-branch.md), [ADR 41](41-check-the-evidence-of-every-package-at-a-landing.md), [ADR 45](45-review-a-finished-branch-in-a-session-that-did-not-write-it.md)

## Context

`specrun` ran one `/af-impl <package> --unattended` session per package and
checked afterwards, from the repository, that it had landed. The session that
wrote the code also reviewed it, merged it and opened its issues, so nothing
the loop could act on stood between the code and the base branch, and a
session cut short left only git to say how far it got. ADR 31 gave af-impl a
mode that stops at the pushed branch with a result file, and ADR 45 a review
in a session that did not write the branch. What lands, and when, is
bookkeeping a program does without judgement.

## Decision

- **A package is implemented on a work branch, `specrun/<NN_name>`**, by
  `/af-impl --no-merge --external-review --unattended --result`. specrun reads
  the result against the published schema and the repository: finished, on
  the work branch, clean and pushed, no task open, a dropped task covered by
  an open item.
- **A fresh session reviews it** (`--review`). The binding findings go to a
  rework session (`--rework`), and a new review follows, for at most
  `--rework-rounds` reworks (default 2, 0 to 5); a review that still finds
  after them stops the loop with `review unresolved` and the findings. The
  review decides when the branch may land; nobody's prose does.
- **specrun lands the branch itself, with no model.** It merges the work
  branch into the up-to-date base branch with `--no-ff`, runs the package's
  full gate and the evidence of every package on the merged tree, pushes, and
  deletes the work branch. A conflict or a merged tree that fails goes back to
  a rework as a binding finding (`conflict-R`, `gate-R`), within the same
  rounds. A refused push is answered once, by merging again onto origin's new
  base.
- **specrun opens an issue for every open item** of the implementing and the
  rework results, since a `--no-merge` session opens none. The items are owed
  in the state from the moment the merge lands, so a forge that refuses, or a
  crash, loses none.
- **An open issue with the item's title is the item's issue, with or without
  `af:from-<NN>`.** Package 43's REQ-4.2 skips an item only when such an issue
  carries `af:from-<NN>`. The title names the package, and the label rule
  `incomplete-labels`, which runs after every landing, gives such an issue the
  `af:from-<NN>` it lacks; filing a second issue would leave two open issues
  for the item, both with the label, which REQ-4.2's own check forbids. The
  code skips an exact open title.
- **The state records the step's phase** (implement, review, rework, land,
  issues), its round, its result files and the work tip a landing merges,
  before each phase begins. A start takes a step up at its phase. A landing
  taken up merges nothing twice: a merge of the recorded work tip on origin's
  base means it landed; otherwise the local base goes back to origin's and
  the step lands again.
- **The ledger measures every session**: its minutes, its tool calls and its
  Bash calls that ran `speca`, `specr`, `git` and `issue`, read from its
  stream, with the review and rework rounds of the step.

## Consequences

- No commit reaches the base branch without a review that found nothing
  binding and a full gate on the merged tree.
- A package costs at least two sessions, and one more per rework round. The
  ledger says what each spent, so whether the review pays for itself is a
  number.
- An open issue a person opened with the exact title of an item takes the
  item's place; the deviation is filed for a person to accept or change the
  criterion.
- A step cut short is taken up where it stopped, not from its first session.
