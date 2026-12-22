---
spec_id: "34"
spec_name: "prd_import"
title: "Import a Markdown PRD into a PRD document"
status: "archived"
created_at: "2026-12-04T13:40:00Z"
intent_hash: "5dbc9806ed942147fdebe62acad7bb3e07438865b062004e53db43589ed5fae1"
contract_hash:
  requirements.json: "e50d226daa3d07eaea43e6770c8e9e4b05246125bfcf5134c8c3e63cf77c11d5"
  tasks.json: "fcd31dfc6051c41a2f0b575e1f38bcca2a0793bb91f8c00463ebf40a5b6777d3"
schema_version: 3
source: "docs/prd/10-keep-a-prd-as-a-document-of-addressable-pieces.md"
---

# Import a Markdown PRD into a PRD document

## Intent

A PRD document is JSON with Markdown in strings, which nobody writes by
hand, and the PRDs that exist are Markdown. Read a Markdown PRD into a
document in one call, by its headings and list entries, so that a person
who works in a text editor and a PRD written before the format both have a
way in, and nothing has to be typed twice.

## Goals

- `specp --import <file.md>` writes `<name>.prd.json` beside a Markdown PRD,
  and the file it writes validates against
  `specification/schemas/prd.v1.json`.
- Each `##` heading becomes a section and each `###` area, list entry,
  numbered decision and glossary term an item with an id that is unique in
  the document.
- Importing a render and rendering the result gives the render back, byte
  for byte.
- Each Markdown PRD under `docs/prd/` imports, and the render of the
  result has the same `##` and `###` headings in the same order.
- An existing document is never overwritten without `--force`.

## Non-goals

- Round-tripping: import is for a Markdown PRD written by hand or before
  the format. An edit made to a render is not merged into its document;
  importing a render over its document with `--force` replaces the
  document and loses its ids, refs and `suggested` marks.
- Inferring `refs`, `covers`, `suggested` or `by`. A person or an assistant
  adds them to the document afterwards.
- Splitting the paragraphs of a requirement area into nested items (PRD 10
  decision 2).
- Converting the existing PRDs. They stay as records; this is the way in
  for whoever wants one in the model.
- Writing the render: `specp <file> --render` (package 32) does that.
- A full Markdown parser. Import reads headings, list entries, fenced
  blocks and paragraphs, and keeps everything else as text.

## Background

- Package 32 (`prd_document_render`) adds `specp`, the document types, the
  schema check and the render. Its design decisions fix the render's forms:
  the generated-from comment on the first line, `- **{title}.** {text}` for
  a list entry, `- **{title}**: {text}` for a glossary term, `### Flow:
  {title}` and `Constraint: ` for tagged requirement items, `{n}.
  **{title}** (provisional) {text} Why: {reason}` for a decision, `{n}.
  **{package name}**: {text} After: {names}.` for a part of a split, and a
  `Status: **verified**` line under an external API item.
- Package 33 (`prd_checklist`) adds `specp --check`.
- The PRDs in `docs/prd/` follow
  `skills/_shared/references/prd-shape.md`: `# Title`, then `## Intent`,
  `## Goals`, `## Non-goals`, `## Background`, `## Requirements` with `###`
  areas, `## Design Decisions` numbered, `## Dependencies`,
  `## Verified External API`, `## Glossary`. None has frontmatter.
- The schema's id pattern is `^[a-z][a-z0-9]*(-[a-z0-9]+)*$`; its document
  `name` pattern is `^[a-z0-9]+(-[a-z0-9]+)*$` and its `id` two or more
  digits.

## Requirements

### Import

`specp --import <file.md>` reads a Markdown PRD and writes the document
beside it as `<name>.prd.json`. It writes no render. It refuses to
overwrite an existing `.prd.json` (exit `2`) unless `--force` is given;
`--dry-run` writes nothing and reports the document in `result`.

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

End-to-end flow: an author runs `specp --import docs/prd/10-name.md`;
`specp` reads the Markdown and writes `docs/prd/10-name.prd.json`; the
author runs `specp docs/prd/10-name.prd.json`; `specp` validates the
document and answers with a render that has the headings of the Markdown.

## Design Decisions

1. Import is one-way and never merges (PRD 10 decision 1). It never splits
   a requirement area (PRD 10 decision 2).
2. Lines inside a fenced block (opened by three or more backticks or
   tildes) are never read as a heading or a list entry. A PRD about a
   Markdown tool is full of them.
3. A first line that is an HTML comment is skipped, so a render can be
   imported. Text between the `#` title and the first `##` becomes a
   `custom` section with the id `preamble` and the title `Preamble`:
   refusing it would keep out PRDs that open with a status line, and
   dropping it would lose text.
4. Headings are matched to kinds ignoring case and surrounding white
   space. A second section with the heading of a kind already used becomes
   a `custom` section with that title, since a document holds each kind
   once. Section ids are `intent`, `goals`, `non-goals`, `background`,
   `requirements`, `decisions`, `split`, `dependencies`, `external-api` and
   `glossary`; a custom section's id is the slug of its title.
5. The `intent` section is its whole body as `text`, with no items, less
   the empty lines around it: activation hashes that text.
6. A list entry begins with `- `, `* `, `+ ` or a number and `. ` at the
   start of a line; its continuation lines and nested lists belong to it,
   with their two-space indentation removed. A bold run at the start of an
   entry is its title when a `:` follows it or when it ends in `.`, `?`,
   `!` or `:` inside the bold; one closing full stop is not part of the
   title. An entry that is a bold run alone gives a title and no text.
7. A section other than `intent`, `requirements` and `external_api` whose
   body is not an optional text followed by one list that runs to its end
   is kept whole as the section's `text`, with no items. Guessing where an
   item ends would lose or reorder prose, and text is never wrong.
8. In `Requirements`, the paragraphs that begin `Constraint:` or
   `End-to-end flow:` and stand at the end of the text before the first
   `###` become untitled items tagged `constraint` or `flow`, without the
   label. One inside an area stays in the area's text: areas are not
   split. A heading `### Flow: {title}` is an item titled `{title}` and
   tagged `flow`. Headings of four or more `#` stay in the text.
9. A numbered decision written `**{title}** {text}` gives the title and the
   text; a ` Why: ` in it splits off the `reason`; a `(provisional)` or
   `(open)` directly after the number or the bold title sets the `state`
   and is not kept. Without that marker the state is `provisional` when
   the entry holds the word "provisional" in any case, and `settled`
   otherwise. A decision without a bold title is its text alone.
10. An entry of `Sequencing` written `**{package name}**: {text}` is a part
    whose `id` is the name with `_` as `-`; a closing ` After: {names}.`
    gives `after`. An entry in another form is an item like any list entry.
    `covers` is never inferred.
11. `Verified External API` is read like `Requirements`: each `###` is an
    item, and a last line `Status: **verified**`, `**unverified**` or `**NOT
    FOUND**` sets its `state` and is not kept.
12. A slug is the title, or the first five words of the text, in lower
    case, with every run of other characters than `a` to `z` and `0` to `9`
    as one `-`, none at the ends, cut to 40 characters; one that starts
    with a digit gets the prefix `item-`, and an empty one is `item`. Ids
    are made unique across the document, sections included, in document
    order.
13. The document carries `$schema`, `schema_version` 1, `title`, `status`
    `draft` and `source`, and `id` and `name` where the file is named
    `NN-name.md` with a name the schema accepts. It carries no timestamps,
    so importing one file twice gives the same bytes. `source` is the path
    as it was given, with `/` separators.
14. `--import` takes the Markdown file as its value and no positional file,
    and combines with `--force` and `--dry-run` only. A file not named
    `*.md` is a usage error.
15. A refusal of the content is stage `import`, category `input`, exit `1`,
    and names the line: no `#` title before the first `##`, a second `#`
    title outside a fenced block, an empty file, or a first line `---`.
16. Profile: full.

## Dependencies

- Package 32 (`prd_document_render`, draft): the `specp` command, the
  document types, the schema check, and the render forms import reads back.

## Glossary

- **import**: reading a Markdown PRD into a document.
- **slug**: an id made from a title or the first words of a text.
- **document**, **render**, **section**, **item**, **part**: as in package
  32.
