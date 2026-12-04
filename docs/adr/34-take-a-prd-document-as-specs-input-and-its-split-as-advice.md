# 34. Take a PRD document as spec's input, and its split as advice

**Status:** accepted
**Date:** 2026-12-04
**Spec:** `35_spec_takes_prd_document`
**Related:** [ADR 03](03-pipeline-the-scopes-of-a-split.md), [ADR 04](04-hand-on-what-a-phase-learned.md), [ADR 09](09-review-the-prd-adversarially.md), [ADR 24](24-declare-handoffs-between-packages.md), [ADR 29](29-number-packages-in-implementation-order.md), [ADR 32](32-keep-prd-documents-in-a-package-and-a-command-of-their-own.md)

## Context

A PRD document (ADR 32) already says what `spec` otherwise has a model find
again from prose: whether a question is still open, which files and packages
the PRD points at, which profile its author chose, and how the author would
split the work. Read as a plain file, all of that is prose again, a
document with an open question is handed to an unattended run, and the
author's split is one more suggestion the model may silently ignore.

## Decision

`spec` reads a file named `*.prd.json`, or any file given with
`--input-kind prd`, as a document: `input.kind` is `prd`.

- **The render is the input.** `internal/cli` loads the document with
  `prddoc.Load` and keeps it on the input; the body is `prddoc.Render` of it,
  made in memory. The 256 KB bound applies to the render, the JSON is read
  whole, and a `.md` beside the document is never read.
- **Refuse before a token is spent.** A file that does not load is refused in
  `internal/cli`, and a document whose must lines fail is refused in
  `specgen.Preflight`, the one function the run and `--preflight` share; both
  are exit 1 at stage `input`, category `input`. A `draft` document is a
  warning, `prd_status_draft`, not a refusal.
- **Hold, do not replace.** What the document fixes is enforced by turning a
  submission back, as other submissions that would fail later are (ADR 04),
  not by overwriting it silently: a PRD whose `## Intent` is not the
  document's, verbatim, in the PRD tool and in the adversarial revision tool
  alike (ADR 09 is otherwise unchanged); a tasks artifact that lacks a
  dependency on a spec the document names, or, for a kept part, on the
  package of a part its `after` names. Overwriting would hide from the phase
  that the rest of its work must fit what it was given. The document's file
  refs and profile are applied in Go after the phase, since the phase cannot
  get them wrong in a way worth a turn.
- **A split is advice.** Confirmed parts (none `suggested`) are shown to the
  PRD phase of the whole input, which may keep, merge, divide or reorder
  them, and must account for every one, with a reason for every part it
  changes. A part is `kept` when exactly one scope delivers it, that scope
  delivers no other part, and the kept parts' scopes stand in the parts'
  order; where moves break the order, the largest order-keeping set is
  kept, earlier parts first on a tie. A kept part's scope is named after the
  part. What became of each part is `result.parts`, beside `result.split`,
  because a part can end in no package of its own or in several. The plan of
  the split (ADR 03) records the parts, so a resumed run reports them as the
  first run decided them.
- **Only a run with parts pays for them.** The PRD tool's split gains its
  `parts` and `reason` properties only when the document has confirmed
  parts: every optional property is a union parameter of a strict request,
  and a request may carry sixteen (ADR 04).
- **A dependency names a package of the spec root.** A `spec` ref is
  looked up in the spec root and its `archive/`, as the checklist's
  `refs_exist` line does, so a ref to an archived package is no unknown ref
  and raises no `prd_spec_ref_unknown`. It is not required among the
  package's dependencies, though: an archived package has landed, and the
  cross-spec rule `cross_spec_unknown_dependency` knows the spec root only,
  so the dependency would make the package invalid, which is what leaving
  out an unknown ref avoids.
- **A plan knows the document, not its render.** The split plan of a
  document is keyed by the document's JSON, so an edit the render leaves
  out (a ref, an `x-` key) is reported with `split_plan_stale` like any
  other.
- **Dependencies point backwards.** A kept part's `after` adds dependencies
  only on earlier packages of the split (ADRs 24 and 29); a part its `after`
  names that a moved part delivers later adds none.

## Consequences

- An unattended run never answers a question its author left open, and costs
  nothing to refuse.
- Every package written from a document carries the document's intent, so a
  split's packages share it; each scope's Goals and Non-goals say what that
  scope covers.
- The parts a person confirmed are visible in the result whenever the model
  changes them, with its reason, instead of being lost in the prose.
- Nothing is written back into the document: its status, its decisions and
  the ids of the packages it became stay as they were.
