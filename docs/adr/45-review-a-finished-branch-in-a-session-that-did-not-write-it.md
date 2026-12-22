# 45. Review a finished branch in a session that did not write it

**Status:** accepted
**Date:** 2026-12-22
**Related:** [ADR 31](31-stop-af-impl-at-the-pushed-branch.md), [ADR 40](40-ask-of-every-check-whether-a-wrong-implementation-passes-it.md), [ADR 23](23-drive-the-implementation-loop-with-specrun.md)

## Context

The conformance pass of `af-impl` reviews the finished diff against the
package "on a fresh footing", but the session that does it is the one that
wrote the code; with `--unattended`, the session that briefed and committed
every task. A gap it filled in its head does not look like a gap when it
reads its own work back. ADR 40 gave the plan review a question that finds
such gaps in a check (would a wrong implementation pass it?) and nothing
asked it of the tests a branch wrote. A controller that lands work nobody
watched needs a review it can act on without reading prose: an outcome, and
findings it can hand to `--rework`.

## Decision

- **A review is a mode of `af-impl`, `--review`.** It reviews the pushed
  work branch that is checked out against its package, in a session the
  caller starts fresh, and changes nothing: no file, branch, commit, push or
  forge call. It shares af-impl's reading of a package and its schemas; the
  fresh session gives the independence.
- **It answers for every criterion and path**, the implementation and the
  test, each with `file:line`, and asks ADR 40's eight questions of the
  tests the branch wrote. The questions live in one shared reference,
  `skills/_shared/references/discrimination.md`, that af-spec's plan review
  and af-impl's review both read.
- **The criteria the questions read** are every `unwanted` criterion, every
  `same_as` check, and the others when there are at most 20; with more, the
  20 whose `sha256` of `<head>:<criterion id>` sorts first. A session cannot
  replay a seeded draw; a hash of the commit reviewed gives the same choice
  for the same commit.
- **Every finding about a criterion or a path binds**, so a rework cannot
  decline it; a finding about a document or a name does not. A deviation the
  implementing run declared with its ADR, and an open item it declared, is
  not raised again unless it could have been fixed in the package.
- **The result says how the review ended**: `clean`, `findings` or a
  refusal, with the counts of binding and other findings and of the criteria
  read. The schema holds `clean` to no binding finding and `findings` to at
  least one, so a caller can act on the outcome alone. A finding carries a
  `counterexample`, and its `criterion` may name a path.
- **`--no-merge --external-review` leaves that review to the caller.** The
  conformance pass then gives no answer for each criterion and its test, and
  keeps every other measure: the survey decisions, the documentation it
  contradicts, the package check, the clean-environment gate and the fixes.
  The result says `"review": "external"`.
- **The modes and their usage errors move to `references/modes.md`**, which
  §1 of the skill's body sends every argument to, because the body sat at its
  byte limit.

## Consequences

- A controller can run implement, review and rework as three sessions and
  land only on a clean review; package 43 makes `specrun` do so.
- A review costs a session per round. The conformance pass of an
  `--external-review` run is shorter by the same answers, so one review is
  made per diff, not two.
- The findings schema and the result schema grow, and a document written
  before still validates: every new member is optional or belongs to the new
  mode.
