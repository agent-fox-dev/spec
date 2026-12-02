# Proposal: the PRD as a document model (`prd.json`)

**Status:** proposal, fourth draft, for discussion. Nothing here is read by
any tool yet.

- Schema draft: [`specification/schemas/prd.v1.json`](../specification/schemas/prd.v1.json) (76 lines)
- A real PRD in it (hub's PRD 05):
  [`specification/examples/05-push-a-workspace-branch-to-the-forge.prd.json`](../specification/examples/05-push-a-workspace-branch-to-the-forge.prd.json)
- Its render:
  [`specification/examples/05-push-a-workspace-branch-to-the-forge.md`](../specification/examples/05-push-a-workspace-branch-to-the-forge.md)

The first draft modelled a behaviour as slots (actor, trigger, response,
failures with ids) and mapped each onto a part of `requirements.json`. That
made the PRD a second, weaker requirements file. This draft drops all of it.

## What it is for

A PRD is a document a person and an assistant write together, in turns. A
Markdown file is a poor backing store for that:

- **Nothing in it has an address.** "Tighten the second non-goal" means the
  assistant rewrites the file and the person rereads it. A comment, a
  suggestion or a diff has nothing to attach to but a line number.
- **Its state is invisible.** Which parts did the assistant draft and nobody
  confirm? Which questions are still open? `af-prd` tracks this with
  `**[GAP]**` markers in the text and a promise that none survive; hub's PRDs
  use `*spec time*`, 15 times.
- **Its links are prose.** A PRD names files, packages, ADRs and other PRDs.
  No tool can follow them, so no tool can say that one went stale.
- **Its shape is a convention.** The nine `spec` PRDs follow
  `prd-shape.md`; the five `hub` PRDs use numbered sections of their own.

So: keep the PRD as prose, and give the prose a spine. The JSON is what an
editor, a chat (a ChatPRD-style app, or `af-prd` in a terminal) and the
`spec` tool read and write. The Markdown PRD is a render of it.

## The model

Three things, all small.

**A document is a list of sections.** Each has a `kind`: `intent`, `goals`,
`non_goals`, `background`, `requirements`, `decisions`, `dependencies`,
`glossary` (the sections of `prd-shape.md`, but for one: see "APIs" below),
`split` or `custom`, a team's own section with its own title. A section holds Markdown `text`, a
list of `items`, or both.

**An item is a piece of Markdown with an id.** One shape for all of them: a
goal, a non-goal, a requirement area, a decision, a dependency, a term.

```json
{ "id": "fast-forward", "title": "Fast-forward, or forced",
  "text": "The push is `refs/heads/<name>:refs/heads/<name>`, fast-forward only. A non-fast-forward refusal from the forge is 409 `non_fast_forward` …",
  "refs": [{ "to": "item", "target": "no-rewrite" }] }
```

- `id` is a stable slug, never renumbered. It says nothing about position,
  so items can be reordered, and a comment or a chat message that names one
  keeps pointing at it. Numbers ("Goal 2", "Decision 7") are the render's.
- `title` and `text` are the content. `text` is free Markdown: lists, tables,
  fenced blocks. **A requirement is prose**, exactly as `prd-shape.md` asks.
  The format does not know what a trigger, a failure or a contract is.
- `items` nests one level, for a requirement area whose paragraphs are worth
  addressing one by one. An author who does not want that writes one `text`.
- `refs` are typed pointers: to another `item`, a `file`, a `spec`, a `prd`,
  an `adr`, a `package`, a `url`. They are what a UI shows as chips and a tool can check.
- `suggested: true` marks what the assistant wrote and the person has not
  confirmed.
- `tag` marks two things in requirements that the prose shape already
  singles out: a `flow` (an end-to-end flow) and a `constraint`.

**A decision is an item with a `state`.** `open` is a question nobody has
answered; `provisional` an answer that may be revisited; `settled` is
settled. `title` is the question, `text` the answer (or the assistant's
suggestion while it is open), `reason` one line of why, `by` the person or
the assistant. Open questions and design decisions are one list, because
one becomes the other: answering a question does not move it anywhere.

That is the whole format. Document fields are `id`, `name`, `title`,
`status` (`draft` or `ready`, set by the person), `source`, `profile` and
the timestamps. Any object takes `x-` keys, as the package format does, for
what an app keeps for itself (a thread id, a cursor, an author).

### Splitting a large PRD

A PRD larger than one package says how it splits, in a section of kind
`split`. Each item is one part, which becomes one spec package:

```json
{ "id": "split", "kind": "split", "items": [
  { "id": "forge-client-reads",
    "text": "The client and the reads, with `forge:read`, the error mapping and `afc forge status`.",
    "covers": ["forge-client", "api-reads"] },
  { "id": "forge-writes",
    "text": "Issues, comments, labels and pull requests, with `forge:write` and the audit events.",
    "covers": ["api-writes"], "after": ["forge-client-reads"] },
  { "id": "forge-webhook-ingress",
    "text": "The ingress, its verification, the delivery log and the relayed events.",
    "covers": ["webhook-ingress"], "after": ["forge-writes"] },
  { "id": "forge-upstream-targets", "suggested": true,
    "text": "`?target=upstream` on carry-patch workspaces, with the upstream credential.",
    "covers": ["upstream-targets"], "after": ["forge-writes"] }
] }
```

This is hub's PRD 02, whose "Order of work" ends with "steps 4 and 5 are
independent once 3 has landed". That sentence is why a part has two things:

- **The order is the list's.** Parts are implemented top to bottom, the
  foundational one first, which is also how packages are numbered (ADR 29).
- **`after` is the dependency.** It names the parts a part builds on. Two
  parts that do not name each other can be built in either order, or at
  once. A part that names none depends on none.
- `covers` names the requirement items the part delivers. The part's `id` is
  the package's name (`forge-writes` becomes `forge_writes`), and its `text`
  says what it covers and, where it matters, what it leaves for later parts.

A split is proposed like anything else: the assistant adds the parts with
`suggested: true`, the person reorders, merges or confirms them. It renders
as `## Sequencing`, which is what PRD 07 here and the hub PRDs already call
it.

### APIs

Three things go by that name. Two belong in a PRD and one does not.

**The API the product exposes is PRD content.** Routes, commands, flags,
exit codes and error names are behaviour as the caller sees it, and they are
the names everything after the PRD inherits. They need nothing from the
format: they are prose and fenced blocks in requirement items, as in the
example.

**The libraries and services the work relies on are a fact the PRD states**,
as a `package` ref on whatever item relies on it, with the version the PRD
was written against:

```json
{ "to": "package", "target": "github.com/go-git/go-git/v5", "version": "v5.19.3" }
```

A tool can check it against the manifest and an app can show it as a chip.
A dependency on something not released yet (PRD 02 needed `issuex` in
`aflib` first) is an item in `dependencies` with such a ref, and a part of
a split can carry it too.

**The signatures the code will call are not PRD content.** Which function
with which options is how it is built; nobody reviewing a PRD can judge it,
and it goes stale with the next dependency bump. So the format has no
`external_api` section, and this is the one place it departs from
`prd-shape.md`, which has `## Verified External API`.

That section exists for a practical reason: `spec`'s unattended phases
cannot read outside the repository, so `af-prd` reads the signatures and the
PRD carries them. The PRD is a courier there. Taking the section out means
the signatures have to reach the spec step another way:

- `af-spec`, in a session, already reads them itself (its §2) and marks the
  package's `external_apis` verified. Nothing changes for it.
- `spec`, unattended, needs one of two things: a tool that reads a
  dependency's documentation (`go doc`, the module cache), or a **survey
  file** that `af-prd` writes beside the PRD and `spec` takes with it. A
  survey file would also be the home of the rest of what `af-prd`'s survey
  finds and a PRD should not hold: the real test commands, the files a later
  phase should read first. That is ADR 04's `codebase_notes`, written one
  step earlier and by something that can read more.

Until one of them exists, a package generated unattended from a PRD in this
format marks more signatures `verified: false` than it does today. That is
the cost of this decision, and it is open decision 6.

**What one part of a split provides to the next** is `after`, with the
providing part's `text` saying what it leaves. It is deliberately not a
contract: the precise form, a handoff with the criteria that depend on it
(ADR 24), is written by `spec` when it writes the packages.

### What it deliberately does not have

- No behaviours, actors, triggers, failures or contracts as fields. That is
  `requirements.json`, and it is `spec`'s to write.
- No ids with meaning (`REQ-1.2`), no required traceability, no coverage.
- No external API section and no signatures. The PRD names the package it
  relies on; reading what it exports is the spec step's work.
- No comments, threads, revisions or presence. Those are an app's data. The
  format gives them stable ids to hang on and stays out of the way.

## What an app does with it

| An app wants to | The model gives it |
|---|---|
| show the PRD as cards, an outline, a form | sections and items, one shape |
| let the assistant change one thing | a patch addressed by id: add an item, replace its text, settle a decision. `specgen/patch.go` already patches packages this way |
| show what changed in a turn | a diff per item, not per line |
| attach a comment or a chat turn to a piece | the item's id |
| show "the assistant suggests" with accept and reject | `suggested` |
| keep an inbox of what is still to answer | decisions with `state: open`, each pointing at what it blocks |
| show progress | the checklist below |
| link out: open the file, show the package's status | `refs` |
| offer a team its own shape | a template: the sections a project wants, in its order, with its custom ones |
| export | the render; `spec` takes it as it takes a PRD today |

A **template** is the answer to hub's different shape, and it is not part of
the document format: a file a project keeps (say `.specs/prd-template.json`)
that lists the sections a new PRD starts with. Hub's would add
`Documentation` and `What is given up`; `spec`'s is `prd-shape.md` as it
stands.

## Checks: a checklist, not a verdict

The schema checks the shape and almost nothing else; its one condition is
that an item has a title or a text. On top, a short checklist that an app shows as progress and `spec
--preflight` reports. Two kinds of line:

**Must, before the spec step takes it** (three, all mechanical):

- there is an intent;
- no decision is `open`;
- ids are unique and every ref to an item resolves.

**Should** (shown, never blocking):

- goals, non-goals and background are filled;
- there is a requirement area, and a flow unless the profile is `lite`;
- at most 6 requirement areas, or a split;
- a split covers every requirement area exactly once, at most 6 a part, and
  a part's `after` names only parts before it;
- every file, PRD, ADR and spec a ref points at exists, and every package is
  in the manifest at that version;
- nothing `suggested` is left unconfirmed.

Whether a requirement is checkable, whether every failure says what the
caller sees, whether a word is vague: those need a reader. They stay with
`af-prd`'s own check and the adversarial PRD review (ADR 09). What changes
for them is that a finding can name an item instead of quoting a sentence.

## The spec step

Almost unchanged, on purpose. `spec` and `af-spec` take the **render**, which
is a PRD in the shape `prd-shape.md` defines, without its external API
section (see "APIs"), and do with it what they do today. The package's `prd.md` is that render under its frontmatter; the
intent is the `intent` section's text, verbatim, so its hash is stable.

Reading the JSON buys four small things, none of which a package's content
depends on:

- the must-checks run before any model call, so a PRD with an open question
  is refused for free;
- `refs` to files are the `relevant_files` the phases read first, and `refs`
  to specs are the package's dependencies, without a model finding them
  again;
- `profile` and provisional decisions are passed on as data;
- a confirmed split is the split: one package per part, in order, each
  generated from the render with the other parts' areas named as out of
  scope, and `after` written as the package's `dependencies`. Today the PRD
  phase proposes a split from prose (`recommended_split`, ADR 03); it still
  does when the PRD has none, or only a suggested one.

## The example

Hub's PRD 05, converted by hand; 34 addressable pieces. The render reads like
the original: its requirements are the original's own paragraphs, and its
`Documentation` table is a custom section. The render and the checklist came
from a throwaway script that is not part of this change. The checklist:

```
[x] must   an intent
[ ] must   no open questions: deadline, event-outcomes
[x] must   ids are unique and item refs resolve
[x] should goals
[x] should non-goals
[x] should background
[x] should at least one requirement area
[x] should at least one end-to-end flow (full profile)
[ ] should every file, PRD and ADR it points at exists: internal/carrypatch/push_control.go, internal/carrypatch/push_mirror.go, internal/gitcmd/branch.go, internal/gitcmd/refname.go
[ ] should nothing suggested is left unconfirmed: deadline
[x] should at most 6 requirement areas, or a split
[x] should a split covers every requirement area once, at most 6 a part
[x] should a part builds only on parts before it
[x] should every package it points at is in the manifest, at that version
```

The two open questions are mine, not the format's: the PRD marks the push
deadline `*spec time*` without saying what a caller sees when it passes, and
does not say which outcomes emit the audit event. The format did not find
them; it gave them a place where a person sees them. The four paths were
right when the PRD was written and have since moved under `carrypatch/`.

## What it costs

- **JSON with Markdown in strings is not for editing by hand.** It assumes an
  editor: an app, or an assistant. A person in a text editor edits the
  Markdown, which then has to be read back in (open decision 1).
- **It checks little.** That is the trade this draft makes. A PRD that is
  complete by the checklist can still be vague.
- **One more file per PRD**, and a render that must not be edited.

## Open decisions

1. **One direction or two?** Proposed: JSON is the source and the Markdown a
   render. An app would also want *import*: read a Markdown PRD into the
   model, by headings, with each `###` and list entry an item. That is
   feasible because the model is this loose, and it is how the fourteen
   existing PRDs would come in. Round-tripping hand edits of a render is the
   harder version, and I would leave it out.
2. **How fine are the items of a requirement area?** The example splits "The
   operation" into seven paragraphs. Finer items mean better addresses and a
   render that reads as a list of labelled paragraphs.
3. **Is `tag` worth having?** It is the one place the format knows something
   about requirements. Without it the flow line of the checklist goes, and
   `lite` is only the author's word.
4. **Where does the file live?** `docs/prd/NN-name.prd.json` beside its
   render, or inside an app's store with the repository holding only the
   render. The first keeps the PRD reviewable in a pull request.
5. **Does a confirmed split bind `spec`?** Proposed: yes for the parts,
   their order and `after`; `spec` may still report that a part is too large
   for one package, and stops there instead of splitting it again by itself.
6. **How do signatures reach the unattended `spec`** once the PRD no longer
   carries them: a tool that reads a dependency's documentation, or a survey
   file written by `af-prd`? Proposed: the survey file, because it also takes
   the test commands and the files to read first, and needs no new access
   for `spec`. It changes `prd-shape.md`, `af-prd` §3 and §4 and `spec`'s
   PRD phase, so it is a PRD of its own.
7. **Templates**: in this proposal, or a later one?
8. **Existing PRDs**: leave them as records, or import them once decision 1
   allows it.
