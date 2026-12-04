# Keep a PRD as a document of addressable pieces

## Intent

A PRD is written by a person and an assistant in turns, and a Markdown file
gives those turns nothing to hold on to: no piece has an address, nothing
says which parts are confirmed or still open, and its links are prose. Keep
the PRD as a JSON document of sections and items, each a piece of Markdown
with a stable id, and make the Markdown PRD a render of it, so that an
editor, a chat and `spec` can read and change one piece at a time while the
PRD stays prose.

## Goals

- A `prd.json` file that follows `specification/schemas/prd.v1.json` is
  rendered to a Markdown PRD in the shape of `prd-shape.md`, and the same
  file always renders to the same bytes.
- A Markdown PRD in the shape of `prd-shape.md` is imported into a
  `prd.json` in one call, and rendering that file gives a PRD with the same
  sections, headings and paragraphs in the same order.
- One call reports a checklist for a `prd.json`: three `must` lines and the
  `should` lines, each passed or not, each failure naming the ids or paths
  it is about.
- `spec` given a `prd.json` whose `must` lines do not all pass refuses it
  before any model call.
- `spec` given a `prd.json` with a split starts its split from those parts
  and reports every part it merged, divided or reordered.
- `/af-prd` saves a new PRD as `.specs/prd/NN-name.prd.json` with its render
  `.specs/prd/NN-name.md` beside it.

## Non-goals

- Round-tripping: an edit made to a render is never read back. A person who
  wants to work in a text editor writes Markdown and imports it.
- Templates (a project's own list of starting sections). A later PRD; until
  then a team's own sections are `custom` sections.
- Converting the fourteen existing Markdown PRDs (nine in `spec`, five in
  `hub`). They stay as records; import is there for whoever wants one in.
- Comments, threads, revisions, presence, or any app. The format gives them
  ids and `x-` keys and nothing else.
- Behaviours, actors, triggers, failures or contracts as fields of the PRD.
  That is `requirements.json`, which `spec` writes.
- Modelling the symbols of an external API. Signatures stay a fenced block
  in an item's text; `spec` writes `external_apis` from the render as today.
- Moving ADRs and errata under `.specs/`. A change of its own.
- A command that changes one piece of a document by id (add an item,
  replace its text, settle a decision, confirm a suggestion). A later PRD;
  until then the assistant and apps edit the JSON and run the check.

## Background

- `docs/prd-format-proposal.md` (fourth draft) describes the model and
  records the seven decisions this PRD is built on.
- `specification/schemas/prd.v1.json` is the schema draft, marked
  "PROPOSAL, not yet read by any tool".
  `specification/examples/05-push-a-workspace-branch-to-the-forge.prd.json`
  is a real PRD in it, and the `.md` beside it is its render, made by a
  throwaway script that is not in the repository.
- PRDs today are Markdown files in `docs/prd/` (`01` to `09`), in the shape
  `skills/_shared/references/prd-shape.md` defines. `/af-prd` writes them
  and tracks its open points with `**[GAP]**` markers in the text.
- `spec <input>` (`cmd/spec`, `specgen`) classifies its argument as `issue`,
  `file`, `stdin` or `text`, bounds it at 256 KB and hands it to the PRD
  phase. That phase returns `recommended_split`, `relevant_files` and
  `profile` (`specgen.PRD`), all found by a model from prose. A split is
  pipelined, one package per scope (ADR 03), and a package's cross-spec
  `dependencies` name earlier packages (ADR 29).
- `spec --preflight` runs every check the run makes before its first model
  call and writes nothing.
- `specr` renders a package and `speca` reports and validates one; each
  writes one JSON envelope to stdout and exits `0` (ran), `1` (could not be
  read) or `2` (usage). Both take a package reference, not a file.
- A package's render is committed beside its JSON as `spec.md`, and a render
  that differs from the JSON is an error (ADR 14).
- The validator already allows `x-` extension keys in a package (ADR 18);
  the PRD schema allows them on every object.

## Requirements

A new command, `specp`, does the three document jobs: render, check and
import. It is installed by `make build` beside `spec`, `specr`, `speca` and
`specrun`, writes exactly one JSON envelope to stdout as they do, and makes
no model call and no network call.

### The document

A PRD document is a JSON file named `NN-name.prd.json` that validates
against `specification/schemas/prd.v1.json`: a list of sections, each with a
`kind` and Markdown `text`, `items`, or both; an item is a piece of Markdown
with an `id`, and may carry `title`, `tag`, `state`, `reason`, `by`,
`covers`, `after`, `suggested`, `refs` and one level of nested `items`.
Every object takes `x-` keys, which no tool gives a meaning and every tool
keeps when it rewrites the file.

Every command that reads a document first validates it against the schema.
A file that is not JSON, or does not validate, is not read further: the
command exits `1` and its envelope's `error.message` names the file and each
schema error with its JSON pointer. A path that does not exist or is not a
regular file is exit `2`.

Constraint: Linux and macOS; Windows is best effort.

### Render

`specp <file> --render` writes the Markdown render to the file beside the
document with the same name and the extension `.md`
(`.specs/prd/10-name.prd.json` gives `.specs/prd/10-name.md`), and reports
`written` or `unchanged`. `--dry-run` writes nothing and reports which it
would be. `specp <file>` with no flag writes the render into its envelope
(`result.markdown`) and to no file.

The render is a PRD in the shape of `prd-shape.md`:

- `# {title}`, then one `##` section per section of the document, in the
  document's order. The headings are `Intent`, `Goals`, `Non-goals`,
  `Background`, `Requirements`, `Design Decisions`, `Sequencing` (kind
  `split`), `Dependencies`, `Verified External API`, `Glossary`; a `custom`
  section's heading is its `title`. A section's `text` comes before its
  items.
- `## Intent` holds the `intent` section's `text` byte for byte, so the
  intent hash of a package made from the render is stable across renders.
- Goals, non-goals, dependencies and glossary items are list entries; a
  glossary entry is `- **{title}**: {text}`.
- A requirement item with a `title` is a `### {title}` area followed by its
  `text` and then its nested items, each a paragraph led by its bold title
  where it has one. An item tagged `flow` or `constraint` is labelled as
  one.
- Decisions are numbered in list order: the question (`title`), the answer
  (`text`), the `reason`, and `(provisional)` or `(open)` where the `state`
  says so.
- Parts of a split are numbered in list order: the part's package name (its
  `id` with `-` as `_`), its `text`, and "after: …" where `after` names
  parts.
- An `external_api` item is the package as a heading, its `text`, and its
  `state` as **verified**, **unverified** or **NOT FOUND**.
- Ids, `suggested`, `refs` and `x-` keys are not rendered: the render
  reads as a PRD written by hand.

Rendering the same document twice gives the same bytes. A file that could
not be written is exit `1` with the path in `error.message`.

### The checklist

`specp <file> --check` reports `result.checklist`: one entry per line with
its `level` (`must` or `should`), `id`, `passed` and, when not passed, the
item ids or paths it is about. `result.ready` is true when every `must`
line passed. The call exits `0` whatever the lines say and writes nothing.

`must` lines:

- `intent`: there is an `intent` section with non-empty `text`;
- `no_open_decisions`: no item of the `decisions` section has `state: open`;
- `ids_resolve`: every id is unique in the document, and every `ref` with
  `to: item`, every `covers` and every `after` names an id that exists.

`should` lines:

- `goals`, `non_goals`, `background`: each section exists and is not empty;
- `requirement_area`: `requirements` has at least one item;
- `flow`: at least one requirement item is tagged `flow`, unless `profile`
  is `lite`;
- `size`: at most 6 top-level requirement items, or a `split` section;
- `split_covers`: every top-level requirement item is in the `covers` of
  exactly one part, no part covers more than 6, and a part's `after` names
  only parts listed before it;
- `refs_exist`: every `file`, `prd`, `adr` and `spec` ref names something
  that exists (a path relative to the repository root; a spec by its id in
  the spec root, archive included);
- `packages_in_manifest`: every `package` ref with a `version` is in the
  repository's `go.mod` at that version. A repository with no `go.mod`
  passes the line with a note that packages were not checked;
- `nothing_suggested`: no item carries `suggested: true`;
- `render_current`: the `.md` beside the document exists and is its render.

A `url` ref is never fetched.

### Import

`specp --import <file.md>` reads a Markdown PRD and writes the document
beside it as `<name>.prd.json`. It writes no render. It refuses to overwrite an existing `.prd.json` (exit `2`) unless
`--force` is given; `--dry-run` writes nothing and reports the document in
`result`.

- The `#` heading is the `title`. Each `##` heading is a section: the ten
  headings of the render map back to their kinds, and any other heading is
  a `custom` section with that title. Text before the first list or `###`
  of a section is the section's `text`.
- In `Requirements`, each `###` is an item with that title and the text
  under it. Its paragraphs are not split into nested items. A paragraph
  beginning "Constraint:" becomes an item tagged `constraint`.
- In the other sections each top-level list entry is an item; an entry
  written `**title**: text` or `**title.** text` gives the item its title.
- A numbered design decision is an item with `state: settled`, or
  `provisional` when its text says "provisional".
- Each item's `id` is a slug of its title, or of its first five words where
  it has none; a slug already taken gets `-2`, `-3`.
- `id` and `name` come from the file name where it is `NN-name.md`;
  `status` is `draft`; `source` is the Markdown file's path. No `refs` are
  inferred and nothing is marked `suggested`.
- A file with no `#` heading, or with frontmatter, is refused: exit `1`,
  the reason in `error.message`, nothing written.

The imported document validates against the schema, and its render has the
same sections, headings, list entries and paragraphs, in the same order, as
the Markdown it came from.

### `spec` takes a document

When `spec`'s input is a file whose name ends in `.prd.json`, it is read as
a document: `input.kind` is `prd`.

- The document is validated and its `must` lines are checked before any
  model call. One that does not pass is refused at stage `input`, exit `1`,
  with the failing lines and their ids in `error.message`. `spec --preflight`
  refuses the same way.
- A document whose `status` is `draft`, or that has none, is not refused:
  the run goes on and reports a `prd_status_draft` warning.
- The PRD phase is given the render as its input, as it is given a Markdown
  PRD today. The package's `prd.md` keeps the `intent` section's text
  verbatim as `## Intent`, and its `source` is the document's path.
- `file` refs are handed to the PRD phase as files to read first, and are
  in `relevant_files` of the result whatever the model adds. `spec` refs are
  the package's cross-spec `dependencies`. `profile`, when the document sets
  it, is the package's profile. Decisions with `state: provisional` are
  named to the PRD phase as ones it may revisit.
- A `split` section whose parts are all confirmed (none `suggested`) is the
  starting point of `recommended_split`: the phase is shown the parts, their
  order, `covers` and `after`. It may keep, merge, divide or reorder them.
  `result.split` says, for every part id, whether it was kept or changed,
  and for each change what became of it and one line of why. A kept part's
  package is named after the part (`-` as `_`) and its `after` becomes its
  `dependencies`.
- A document with no split, or with a `suggested` part, is split from prose
  as today.

End-to-end flow: a person runs `spec .specs/prd/10-name.prd.json`; the
document is validated and checked; the render is produced in memory; the PRD
phase and the generation phases run; a valid package is written whose
`prd.md` names the document as its `source`; the envelope reports the
package and, where there was a split, what became of each part.

### `/af-prd` and `/af-spec` write and take a document

- `/af-prd` keeps the PRD it is writing as a document from the first draft:
  what it wrote and the person has not confirmed is `suggested`, and a gap is
  a decision with `state: open` in place of a `**[GAP]**` marker. Stopping
  with gaps left turns each into `provisional`. It saves
  `.specs/prd/NN-name.prd.json`, `NN` the next free number of that directory,
  runs `specp --render` and `specp --check`, and reports the checklist. It
  does not save while a `must` line fails.
- `/af-spec` given a `.prd.json` runs `specp <file> --check`, stops when
  `ready` is false, and otherwise works from the render, with the document's
  path as the package's `source`.
- Both still take a Markdown PRD as they do today.

End-to-end flow: a person runs `/af-prd` with an idea; answers its
questions; the document and its render are written under `.specs/prd/`;
`specp --check` reports `ready: true`; `spec` on that file writes the
package.

## Design Decisions

1. The JSON is the source and the Markdown a render, with a one-way import
   (the person, proposal decision 1). Round-tripping is the expensive
   version and nobody needs it yet.
2. How fine the items of a requirement area are is the author's choice
   (the person, decision 2). Import therefore never splits an area.
3. `tag` stays, with `flow` and `constraint` (the person, decision 3).
4. A document and its render live in `.specs/prd/`, both committed (the
   person, decision 4).
5. A split is advice to `spec`, which may change it and must report what it
   changed (the person, decision 5).
6. Templates are a later PRD; existing PRDs stay as records (the person,
   decisions 6 and 7).
7. The checklist never fails the call: `must` lines gate `spec`, not
   `specp --check`, as `speca --validate` exits `0` for an invalid package.
8. Package refs are checked against `go.mod` only. Both repositories that
   use the format are Go; other manifests are added when one needs them.
9. The three document jobs get a command of their own, `specp` (the
   person): `speca` and `specr` take a package reference, and a document is
   a file, not a package (ADRs 05 and 10: one command per job).
10. Changing one piece by id is a later PRD (the person): this one is
    already six areas.
11. `spec` warns about a `draft` document and does not refuse it (the
    person): the `must` lines are the gate, and a forgotten status should
    not cost a run.
12. The render shows no ids, refs or `suggested` markers (the person): it is
    what `spec` and a reviewer read.
13. `render_current` is a `should` line, not an error: `spec` renders from
   the JSON itself and never reads the `.md`.

## Dependencies

- ADR 03 (pipeline the scopes of a split): the split this PRD seeds.
- ADR 14 (commit the rendered package beside its JSON): the same rule,
  applied to a PRD.
- ADR 18 (extension keys): `x-` keys, as in a package.
- ADR 24 (handoffs) and ADR 29 (number packages in implementation order):
  a part's `after` becomes `dependencies` that point at earlier packages;
  handoffs stay `spec`'s to write.
- ADR 09 (adversarial PRD review): unchanged; it reads the render.

## Glossary

- **document**: a PRD as a `prd.json` file.
- **render**: the Markdown PRD written from a document; never edited.
- **item**: a piece of a section with an id: a goal, a non-goal, a
  requirement area, a decision, a part, a dependency, a term.
- **part**: an item of the `split` section; one proposed spec package.
- **checklist**: the `must` and `should` lines reported for a document.
