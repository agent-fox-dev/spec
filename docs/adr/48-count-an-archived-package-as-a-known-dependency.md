# 48. Count an archived package as a known dependency

**Status:** accepted
**Date:** 2026-12-22
**Related:** [ADR 29](29-number-packages-in-implementation-order.md), [ADR 34](34-take-a-prd-document-as-specs-input-and-its-split-as-advice.md), [ADR 44](44-never-choose-a-superseded-package-as-the-next.md)

## Context

The cross-spec rule `cross_spec_unknown_dependency` looked for a
dependency in the spec root only. Archiving a finished package therefore made
every unfinished package that depends on it invalid, and af-impl refuses a
package that does not validate. Sealing and archiving packages 19 to 40 and
42 to 44 made 41 and 43 invalid that way: 41 depends on 28, 37 and 40, and 43
on nine archived packages.

The rest of the library already treats an archived package as one that has
landed. `ChooseNext` counts a dependency under `archive/` as finished, and
the amendment rule lets a criterion amend a criterion of an archived package.
ADR 34 recorded the old limit as the reason `spec`'s split leaves an archived
ref out of a package's dependencies.

## Decision

- **A dependency is known when it names a package of the spec root or of
  `archive/`.** The root's package wins when both hold the id. The message of
  a dependency that is neither says so.
- **The edge to an archived package is held to the actor rule.** A package
  whose dependency moves under `archive/` gets the same `cross_spec_actor`
  verdict as before the move.
- **A take may name a handoff of an archived package.** A sender archived
  after its receiver listed the handoff has landed, and the handoff is still
  its. An archived sender's handoffs raise no `handoff_not_taken`: the
  receiver was warned while the sender was open.
- **The other rules keep the spec root.** A handoff's `to` still names a
  package of the root, since an archived package takes no handoff, and the
  cycle rule and the order warning read the root's edges only.
- **af-impl counts an archived dependency as finished.** `speca <id>`
  refuses an archived package's bare id and names its path under
  `archive/`; the skill reads that as the answer.

## Consequences

- A finished package can be archived while later packages that depend on it
  are still open.
- `spec`'s split still leaves an archived ref out of the dependencies it
  adds (ADR 34). That is now a choice of the split rather than a necessity,
  and changing it is a change to `spec`.
