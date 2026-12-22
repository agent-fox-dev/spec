# The survey brief

What `af-impl` §3 produces in one read-only pass over the spec and the
repository, before any branch exists. Every task is given this brief, so it is
written once and read at every step that needs it.

- **Handoffs.** Before the spec's prose about wiring, read the package's own
  `## Handoffs` (what it leaves, to whom) and, in each task's `specr --task`
  render, the inbound handoffs it takes with the sender's text: they say
  what this package wires and what it leaves unwired on purpose.
- **Where things live.** For each module, type, command and file the spec
  names: the file it is in, its callers, its tests. Where the spec expects
  something that does not exist, where it should be created and what it
  should look like to fit.
- **Conventions.** The test framework and where tests live, how errors are
  handled, how packages are wired, what the linter enforces, what the
  Makefile does. Read a neighbouring test file rather than guessing a style.
- **Decisions and divergences.** Read the ADRs that concern the area, where
  the repository keeps them (`docs/adr/`). List the title and status of every
  ADR, and search their text for the commands, packages, types and files the
  tasks `touch`. Read in full each one the spec or that code cites, each one
  whose title or matching passage decides something about what the tasks
  change, and any ADR that amends or supersedes one of these. When a match
  leaves it unclear, read the ADR. A passing mention does not make one
  relevant. List in the brief the ADRs you read, so that a missing one shows.
  Read also the errata of the packages this one builds on
  (`docs/errata/<NN>_*.md`, where it keeps them): each package in the
  spec's `dependencies`, each package whose code the tasks `touch`, and the
  errata that carry no package number. Not the other ADRs or errata, not the
  project's PRDs, and not the reference documentation, which the code
  supersedes: this holds whatever the project's instructions say a session
  reads first, since the package holds what it needs of the PRDs and the
  code says what the code does. Record each rule a task must follow and each divergence it
  would otherwise trip over, in a line with the file it comes from, in the
  entry of the task it concerns, or in the general part when it concerns
  them all. A task reads the brief and not these files, so a rule the brief
  leaves out is a rule no task follows.
- **Where the checks go.** For each check the spec carries — a criterion's
  own check, a path's smoke check — the production area it exercises and that
  area's existing test file, or where one would be created; the existing tests
  that already assert part of what it asks for, by file and name, starting
  from the ones its `pseudocode` names; and the repository's shared test
  helpers, which the steering file may name, so that no task copies one.
- **Drift.** Every place the spec's assumptions and the code disagree: what
  the spec assumes, what the code does, and the decision, numbered `D-1`,
  `D-2`, … and written in the past tense as it will read in the merge commit
  ("Followed the code: …"). Prefer the code's reality when the spec is merely
  wrong about a detail; prefer the spec's intent when the code is what the
  spec changes. Prose that hands work to another package ("package N
  registers …") is checked with `speca <N>`: when N is sealed or its last
  task is `done`, the handoff goes nowhere, and a numbered decision says
  either "this package wires it" or "filed as a defect".
- **Open items for this package.** With `issue --list --state open --label`,
  list every item labelled `af:awaits-<this package>`, and every open
  `af:defect` and `af:untested` item whose evidence names a file this
  package's tasks touch. Map each `awaits` item to the task that will satisfy
  it, or record a numbered decision with the reason it will not be; list
  each defect in the touched area as a known fault the plan neither builds
  on nor copies the code around. An exported entry point an `awaits` item
  names is used, not re-implemented.
- **What the tasks do not say.** Per task, what a coder needs to know that
  `steps` and `touches` leave out.
