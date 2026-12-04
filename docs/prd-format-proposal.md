# Proposal: the PRD as a document model (`prd.json`)

**Status:** proposal, fourth draft. The open decisions of the third draft
are settled (see [Decisions](#decisions)); the next step is a spec. Nothing
here is read by any tool yet.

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
`external_api`, `glossary` (the sections of `prd-shape.md`), `split` (below)
or `custom`, a team's own section with its own title. A section holds Markdown `text`, a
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

A split is **advice to `spec`, not a contract**. The person knows the
domain; `spec` knows how large a package may be. So `spec` starts from the
PRD's parts and may merge, divide or reorder them, and reports each change
against the part ids (see [The spec step](#the-spec-step)).

### API dependencies

Two different things go by that name, and they live in different places.

**A library or service the work calls** is a `package` ref, on whatever item
relies on it, with the version the PRD was written against:

```json
{ "to": "package", "target": "github.com/go-git/go-git/v5", "version": "v5.19.3" }
```

That is the machine-readable part: a tool can check it against the manifest
and an app can show it as a chip. The signatures themselves stay prose: an
item in the `external_api` section, titled with the package, its signatures
in a fenced block, and `state` saying `verified`, `unverified` or
`not_found`. The format does not model symbols; `spec` writes
`external_apis` in `requirements.json` from that text, as it does today.

**What one part of a split provides to the next** is `after`, with the
providing part's `text` saying what it leaves. It is deliberately not a
contract: the precise form, a handoff with the criteria that depend on it
(ADR 24), is written by `spec` when it writes the packages.

A dependency on something that does not exist yet (PRD 02 needed `issuex`
released in `aflib` first) is an item in `dependencies` with a `prd`,
`spec` or `package` ref, and a part of a split can carry the same ref.

### What it deliberately does not have

- No behaviours, actors, triggers, failures or contracts as fields. That is
  `requirements.json`, and it is `spec`'s to write.
- No ids with meaning (`REQ-1.2`), no required traceability, no coverage.
- No copy of `external_apis`. A package is an item; its signatures are a
  fenced block in its text; `state` says whether they were read.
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
| offer a team its own shape | `custom` sections now; templates later |
| export | the render; `spec` takes it as it takes a PRD today |
| bring in a PRD written by hand | import: Markdown in, by headings; `specp --import` ([specp.md](specp.md#the-import)) |

A **template** is the full answer to hub's different shape, and it is not
part of the document format: a file a project keeps (say
`.specs/prd-template.json`) that lists the sections a new PRD starts with.
Hub's would add `Documentation` and `What is given up`; `spec`'s is
`prd-shape.md` as it stands. It is left to a later proposal. Until then a
new PRD starts with the sections of `prd-shape.md`, and a team adds its own
as `custom` sections.

## Checks: a checklist, not a verdict

The schema checks the shape and almost nothing else; its one condition is
that an item has a title or a text. On top, a short checklist that an app
shows as progress, which `specp <file> --check` reports
([specp.md](specp.md#the-checklist)) and which `spec` is to apply before it
takes a document. Two kinds of line:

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
- every file, PRD, ADR and spec a ref points at exists, and every package
  ref with a version is in the manifest at that version;
- nothing `suggested` is left unconfirmed;
- the render beside the document is current.

Whether a requirement is checkable, whether every failure says what the
caller sees, whether a word is vague: those need a reader. They stay with
`af-prd`'s own check and the adversarial PRD review (ADR 09). What changes
for them is that a finding can name an item instead of quoting a sentence.

## The spec step

Almost unchanged, on purpose. `spec` and `af-spec` take the **render**, which
is a PRD in the shape `prd-shape.md` defines, and do with it what they do
today. The package's `prd.md` is that render under its frontmatter; the
intent is the `intent` section's text, verbatim, so its hash is stable.

Reading the JSON buys four small things, none of which a package's content
depends on:

- the must-checks run before any model call, so a PRD with an open question
  is refused for free;
- `refs` to files are the `relevant_files` the phases read first, and `refs`
  to specs are the package's dependencies, without a model finding them
  again;
- `profile` and provisional decisions are passed on as data;
- a split is the starting point of the PRD phase's `recommended_split`
  (ADR 03), instead of a split found again from prose. Where the phase
  keeps a part, the package is generated from the render with the other
  parts' areas named as out of scope, and the part's `after` becomes the
  package's `dependencies`. Where it merges, divides or reorders parts, it
  says so, per part id and with a reason, in what it reports. With no split
  in the PRD, the phase proposes one from prose as it does today.

## The example

Hub's PRD 05, converted by hand; 34 addressable pieces. The render reads like
the original: its requirements are the original's own paragraphs, and its
`Documentation` table is a custom section. The render beside it is
`specp`'s ([specp.md](specp.md)), and so is the checklist,
`specp specification/examples/05-push-a-workspace-branch-to-the-forge.prd.json --check`
run in this repository (`ready: false`, 10 of 14 lines passed):

```
must    intent                pass
must    no_open_decisions     fail  deadline, event-outcomes
must    ids_resolve           pass
should  goals                 pass
should  non_goals             pass
should  background            pass
should  requirement_area      pass
should  flow                  pass
should  size                  pass
should  split_covers          pass  (there is no split: the document has no part)
should  refs_exist            fail  docs/prd/02-serve-the-forge-for-a-workspace.md, internal/workspace/clone.go, internal/wslock, internal/carrypatch/push_control.go, internal/carrypatch/push_mirror.go, internal/gitcmd/branch.go, internal/gitcmd/refname.go, internal/audit/emitter.go, docs/prd/03-bind-a-personal-access-token-to-a-workspace.md, docs/prd/04-let-org-members-read-org-workspaces.md
should  packages_in_manifest  fail  github.com/go-git/go-git/v5@v5.19.3
should  nothing_suggested     fail  deadline
should  render_current        pass
```

The two open questions are mine, not the format's: the PRD marks the push
deadline `*spec time*` without saying what a caller sees when it passes, and
does not say which outcomes emit the audit event. The format did not find
them; it gave them a place where a person sees them. The refs and the
package fail here because the paths, the PRDs and the go-git dependency the
example points at are the hub repository's, not this one's.

## What it costs

- **JSON with Markdown in strings is not for editing by hand.** It assumes an
  editor: an app, or an assistant. A person who wants a text editor writes
  Markdown and imports it; edits to a render are not read back (decision 1).
- **It checks little.** That is the trade this draft makes. A PRD that is
  complete by the checklist can still be vague.
- **One more file per PRD**, and a render that must not be edited.

## Decisions

Settled with the person on 2026-12-04; they were the open decisions of the
third draft.

1. **One direction, plus import.** The JSON is the source and the Markdown a
   render; the render is never edited and never read back. An importer reads
   a Markdown PRD into the model by headings, each `###` and list entry an
   item. That is how a PRD written by hand comes in: `specp --import
   <file.md>` ([specp.md](specp.md#the-import)). Round-tripping edits of
   a render is out.
2. **The author chooses how fine.** A requirement area is one `text`, or
   one level of `items` where a paragraph needs its own address (a decision,
   a comment or a split points at it). The format sets no rule, and the
   assistant does not split an area only to split it.
3. **`tag` stays**, with `flow` and `constraint`. It keeps the flow line of
   the checklist, and the render can label both.
4. **The PRD lives in `.specs/prd/`**: `.specs/prd/NN-name.prd.json` with
   its render `.specs/prd/NN-name.md` beside it, both committed, so a pull
   request shows a PRD that reads as one. `.specs/` is where the generated
   documents are meant to gather (ADRs and errata later, in a change of
   their own); this proposal moves nothing else.
5. **A split is advice.** `spec` starts from it and may merge, divide or
   reorder parts, and reports each change against the part ids with a
   reason. It does not need the person's confirmation to do so.
6. **Templates are a later proposal.** Until then new PRDs start with the
   sections of `prd-shape.md`, and `custom` sections carry a team's own.
7. **Existing PRDs stay as records.** The fourteen Markdown PRDs (nine in
   `spec`, five in `hub`) are not converted; anyone who wants one in the
   model imports it with `specp --import`.
