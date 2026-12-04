# 32. Keep PRD documents in a package and a command of their own

**Status:** accepted
**Date:** 2026-12-04
**Spec:** `32_prd_document_render`
**Related:** [ADR 05](05-render-a-package-with-its-own-command.md), [ADR 10](10-report-and-change-the-state-of-a-package-with-its-own-command.md), [ADR 14](14-commit-the-rendered-package-beside-its-json.md), [ADR 18](18-allow-extension-keys-and-move-word-checks-out-of-the-validator.md)

## Context

A PRD has been a Markdown file, and its pieces have no address: nothing
says which parts are confirmed or still open, and its links are prose. The
format now has a schema for a PRD kept as JSON, `prd.v1.json`, a document of
sections and items, each with a stable id, whose Markdown PRD is a render.
Something has to read such a document, refuse one that does not follow the
schema, and write its render.

The existing commands each own one job on a spec package: `spec` writes one,
`specr` renders one, `speca` reports and changes its state. A PRD document is
not a package, and `afspec` reads packages: its bundled schemas are the
package's artefacts, and a test counts them.

## Decision

PRD documents get a public package and a command of their own.

- **`prddoc`** reads a document. `Load(path)` validates the file against
  `prd.v1.json`, compiled once from a copy embedded in the package
  (`prddoc/schemas/prd.v1.json`, byte for byte the canonical
  `specification/schemas/prd.v1.json`, which a test compares). The copy is
  not added to `afspec/schemas/`: that set is the package format's.
  `Document`, `Section`, `Item` and `Ref` mirror the schema's members, and
  each keeps its `x-` keys through a load and writes them back after its own
  members, sorted by key, so a marshal reads back as the same document
  (ADR 18).
- **`specp`** is the command, one positional input, a `NN-name.prd.json`
  file, and one envelope on every program-driven path, through
  `internal/cli`, as for its siblings (ADRs 05 and 10). Its result type is
  `envelope.PRDResult`, decoded with `envelope.DecodeSpecp`. The sentence
  naming the sibling commands names it too.
- **Usage refusals come before anything is read**, in this order: the flags
  parse; `--dry-run` without `--render`; no file; a name that does not end in
  `.prd.json`; a path that does not exist or is not a regular file. Each is
  exit 2, and its message names the path or the flag and what is expected.
- **A file that is not JSON or does not validate is exit 1**, stage `load`,
  category `input`. A schema failure lists the leaves of the validation
  error, sorted by JSON pointer segment by segment, an index compared as a
  number (`/items/2` before `/items/10`), then by message, each pointer and
  message once. Each reads `"<pointer>": <message>`, the pointer quoted so
  that the document's own is `""`, and the library's own "at '…'" prefix is
  dropped so the pointer is named once. The message lists at most 20 and then
  says "and N more"; `prddoc.LoadError.Problems` holds all of them.
- **`prddoc.Render(doc, file)` writes every text as it is, less its trailing
  newlines**, the intent's text included: nothing else is trimmed, wrapped
  or escaped. A trailing newline is not part of the paragraph, and the
  render places the one empty line between blocks itself, so a text that
  ends in a newline would otherwise put two empty lines in a row. `file` is
  the document's base name, which the opening comment names; the render
  reads no file and no clock.
- **A text that opens with a block of its own starts below its lead.** An
  item's form puts its text after a lead on the same line (`**{title}.**`,
  `**{term}**:`, a decision's question and marker, a part's package name
  and colon). Where the text's first line opens a block that is not a
  paragraph (a list item, a fenced block, a table row, a quote), the lead
  stands alone and one empty line separates it from the text: on the lead's
  line the block would not begin, and a list's first entry would be lost
  into the paragraph. Every other text follows its lead after one space, as
  the forms give it.
- **`--schema` and `--version` are named in the description, not in the
  flags object.** `cli.FlagsDocument` leaves the two meta flags out of every
  command's `flags`, and specr's and speca's schema tests assert they are
  absent. specp's `--schema` lists `render` and `dry-run` under `flags`, and
  its description and usage text name `--schema` and `--version`. This
  departs from the package's check that the object lists all four flags; the
  command follows the shared rule instead of making an exception of itself.

## Consequences

- A later job on a document (the checklist, the import, taking a document as
  `spec`'s input) is a form of `specp` or a function of `prddoc`, not a flag
  of another command, and any Go program can read a document without the
  commands' machinery.
- The schema has two copies; changing the canonical one without the copy
  fails a test, and the Makefile's `json-gen` comment says which is which.
- A program reading `specp --schema` finds the meta flags in the description
  only, as it does for every other command.
