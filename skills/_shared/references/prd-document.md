# The PRD document

A PRD can be kept as a **document**: a JSON file of sections and items, each
with an id that stays put, which a person and an assistant write in turns
and both can check. `{{invoke af-prd}}` writes one, `{{invoke af-spec}}` and
the `spec` command take one as their input, and `specp` reads, renders,
checks and imports them. Both skills read this same file, so the two cannot
drift. What a PRD *says* is still [prd-shape.md](prd-shape.md): the document
is the form it is kept in, and its render is a PRD of that shape.

## The two files

- **The document**, `NN-name.prd.json`, in `.specs/prd/` unless the
  repository's instructions name another place. `NN` is the next free number
  of that directory, two digits (three past 99); `name` is kebab case
  (`^[a-z0-9]+(-[a-z0-9]+)*$`). `.specs/prd/` holds documents, not packages:
  `speca` takes only directories named `NN_name`, so it is never mistaken for
  one.
- **The render**, `NN-name.md` beside it, written by `specp <file> --render`.
  It is generated: never edit it. Change the document and render again. It
  opens with a comment that says so, and shows titles and texts only (ids,
  `suggested`, refs and `x-` keys are data for tools).

Both are committed together. Markdown PRDs written before documents stay
where they are (`docs/prd/` in a repository that keeps them there).

## What a document holds

The top level: `schema_version` (`1`), `title` (an imperative verb phrase)
and `sections` are required; `$schema`
(`https://agent-fox.dev/schemas/prd.v1.json`), `id` (`"NN"`, a string),
`name`, `status`, `created_at`, `updated_at`, `source` (the path or issue URL
the idea came from, or `"interactive"`) and `profile` (`full` or `lite`) are
optional. `status` is `draft` or `ready`, and **the person sets it**: `ready`
says they hand it to `spec`. A skill never sets `status: ready`; `spec` only
warns about a draft.

**Sections**, in the order of [prd-shape.md](prd-shape.md), each `{id, kind,
text, items}`. The kinds are `intent`, `goals`, `non_goals`, `background`,
`requirements`, `decisions`, `split`, `dependencies`, `external_api`,
`glossary` and `custom`; every kind but `custom` occurs at most once. A
`custom` section has a `title`, which is its heading. `split` renders as
`## Sequencing`, `decisions` as `## Design Decisions`, `external_api` as
`## Verified External API`.

**Items**, each with:

- `id`, required: a slug (`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`), unique across the
  whole document, sections included. It names the thing, not its place:
  **never renumber an id, and never reuse one** an item has had, even after
  the item is deleted. Refs, `covers` and `after` point at ids, and a person
  and a tool talk about a piece by its id.
- `title` and `text`. `text` is free Markdown with no headings. A
  requirement area is an item whose title is the area's name; a decision's
  title is its question and its text the answer.
- `items`: nested items, one level by convention, where a paragraph needs an
  address of its own (one behaviour of an area, one failure of a behaviour).
- `tag`, in `requirements`: `flow` (an end-to-end flow, which `spec` turns
  into an execution path) or `constraint`.
- `state`: in `decisions`, `open` (a gap: a question still to answer),
  `provisional` (answered, and the answer is uncertain) or `settled`; in
  `external_api`, `verified`, `unverified` or `not_found`.
- `reason`: a decision's one line of why. `by`: `person` or `assistant`,
  who made the decision: who settled it, or, for an open one, whose
  suggested answer its text is.
- `suggested: true`: written by the assistant and not yet confirmed by the
  person. It goes when the person confirms the draft that holds the item.
- `refs`: typed pointers, each `{to, target, version, note}`. `to` is `item`
  (target an id of this document), `file` (a repository-relative path),
  `spec` (a package's spec id), `prd` and `adr` (a repository-relative
  path, as for `file`: `docs/adr/12-….md`, not `12`), `package` (a library
  as its manifest names it, with the `version` that was read) or `url`.
- `x-` keys, anywhere: kept and never rendered.

**A split** is the `split` section: one item per **part**, in implementation
order, each part one package. A part's package name is its id with
underscores for hyphens (`search-index` becomes `search_index`). `covers`
lists the top-level requirement items (areas) the part delivers, every area
covered by exactly one part and no part covering more than six; `after` lists
the earlier parts it builds on. A split is **confirmed** when no part is
`suggested`.

## The calls

`specp` prints one JSON object; read `result`. Exit 0 is read (with
`--check`, checked, whatever it found), 1 is a file that is not JSON or not
valid against `prd.v1.json` (each failing value named by its JSON pointer),
2 a usage error (no file, a name not ending in `.prd.json`).

- `specp <file>`: `result.markdown` is the render. Show the person this, not
  the JSON.
- `specp <file> --render`: writes the render beside the document as
  `NN-name.md`.
- `specp <file> --check [--dir <repo>] [--specs-dir <dir>]`: the checklist,
  fourteen lines in a fixed order, each `{level, id, passed, about, note}`,
  `about` naming the ids or paths of a line that failed. Three **must**
  lines: `intent`, `no_open_decisions`, `ids_resolve`. Eleven **should**
  lines: `goals`, `non_goals`, `background`, `requirement_area`, `flow`,
  `size`, `split_covers`, `refs_exist`, `packages_in_manifest`,
  `nothing_suggested`, `render_current`. `result.ready` is true exactly when
  the three must lines pass. Refs resolve under `--dir` (default the current
  directory), so a document kept outside the repository is checked with
  `--dir <repo>`. It writes nothing.
- `specp --import <file.md> [--force] [--dry-run]`: reads a Markdown PRD into
  `NN-name.prd.json` beside it, a section per `##` heading, an item per
  `###` area and per list entry. It never overwrites a document without
  `--force`, and infers no refs, `covers`, `suggested` or `by`: add those
  after.
- `spec <file>.prd.json --preflight`: `input.kind` is `prd`. `spec` refuses
  a document whose must lines fail before any model call; a `draft` status
  is only the warning `prd_status_draft`.

## Taking a document as input

A path ending in `.prd.json` is a document. Before anything else:

1. Run `specp <file> --check`. When `result.ready` is false, stop: name each
   failing must line with its `about`. Nothing is written.
2. Take `result.markdown` of `specp <file>` as the PRD, as a Markdown PRD
   is taken. The document's `## Intent` text is the package's, verbatim.
3. The package's `source` is the document's path.
4. Read the files its `file` refs name in the orientation, with the code.
5. Its `spec` refs are the package's dependencies, except a package under
   `archive/`, which has landed.
6. Its `profile` is the package's; the sizing step does not decide it again.
7. A confirmed split is the proposal of the sizing step: its parts, in their
   order, each under its package name, are the scopes offered. The person
   still chooses which to write (unattended, the first is written). A split
   with a part still `suggested` is not confirmed, and the sizing step works
   as for a Markdown PRD.

## Without `specp`

Where `specp` is not installed, the skill works on Markdown, as it did
before documents: `{{invoke af-prd}}` writes and saves a Markdown PRD, and
`{{invoke af-spec}}` given a `.prd.json` takes the render beside it
(`NN-name.md`) as a Markdown PRD, stopping as in step 1 for a decision the
render marks `(open)`, and with no render there, stops and says `specp` is
needed. Either says so in its report. A skill that could not run `--check`
never says a document is ready.
