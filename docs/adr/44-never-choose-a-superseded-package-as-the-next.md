# 44. Never choose a superseded package as the next

**Status:** accepted
**Date:** 2026-12-21
**Related:** [ADR 23](23-drive-the-implementation-loop-with-specrun.md), [ADR 29](29-number-packages-in-implementation-order.md)

## Context

When the intent of an active package changes, the change is written as a new
package, and the new package lists the old one in its `supersedes`. The old
package is retired by its own lifecycle call. `af-spec` never changes the
state of another package, so it leaves that call to the owner, and nothing
reminded the owner to make it.

`afspec.ChooseNext` (which `speca --next` and specrun both use) decided
whether a package was open from that package's own status and tasks alone. An
old package that was still `active`, with every task pending, was chosen
ahead of real work whenever its number came first. In one repository specrun
handed it to `af-impl`. The session saw the `supersedes` declaration and
refused to build the project's foundation a second time. specrun recorded
"HEAD did not move" and advised running again, which would make the same
choice.

Retiring the old package also takes more than the one call people tend to
expect. The lifecycle lets only a sealed package be superseded. An active
package with open tasks is sealed only by force, and a draft can only be
archived.

## Decision

- **The `supersedes` of an active or sealed package counts.** `ChooseNext`
  never chooses a package that such a package names in its `supersedes`. It
  lists that package in `waiting`, with a reason that names the replacement
  and the calls that retire the old package, as the lifecycle allows them:
  `--status archived` for a draft; `--status sealed --force`, then
  `--status superseded --by <id>`, for an active package. A draft's
  `supersedes` does not count, because its intent may still change.
- **The leftover package is a warning across packages.**
  `cross_spec_superseded_not_retired` is a warning of the old package, on
  `prd.md`, raised while its status is not `superseded` or `archived`. It
  names the same calls. It is not an error: nothing chooses the package, so
  it does no harm beyond being left over.
- **The tools do not retire it themselves.** Retiring a package is a
  lifecycle decision for its owner. Choosing the next package only reads
  state, so it does not write any.

## Consequences

- specrun moves on to the real next package. When the superseded package is
  the only open one left, specrun stops at stage `waiting`, and the reason
  says exactly what to run.
- A dependency on the superseded package stays unmet until the package is
  retired. Packages should depend on the replacement instead.
