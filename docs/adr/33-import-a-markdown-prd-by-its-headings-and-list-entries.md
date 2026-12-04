# 33. Import a Markdown PRD by its headings and list entries

**Status:** accepted
**Date:** 2026-12-04
**Spec:** `34_prd_import`
**Related:** [ADR 32](32-keep-prd-documents-in-a-package-and-a-command-of-their-own.md), [ADR 14](14-commit-the-rendered-package-beside-its-json.md), [ADR 18](18-allow-extension-keys-and-move-word-checks-out-of-the-validator.md)

## Context

A PRD document is JSON with Markdown in strings, which nobody writes by
hand, and the PRDs that exist are Markdown. `specp` needs a way in: a call
that reads a Markdown PRD into a document, so that a person who works in a
text editor, and a PRD written before the format, are not typed twice. The
render of a document (ADR 32) fixes the forms each kind of item takes, and
the import reads those forms back. Where a hand-written PRD has another
shape, the import must not lose or reorder prose to find items in it.

## Decision

`prddoc.Import(markdown, path)` reads a Markdown PRD into a document, and
`specp --import <file.md>` writes it beside the Markdown as
`NN-name.prd.json`, never over an existing one without `--force`.

- **By headings and list entries only.** `#` is the title, each `##` a
  section, each `###` of Requirements and Verified External API an item,
  each top-level list entry of the other sections an item. Lines inside a
  fenced block are never read as either. Everything else (tables, quotes,
  HTML, `####` headings) is text. It is not a Markdown parser.
- **Text is never wrong.** A section whose body is not an optional text
  followed by one list running to its end is kept whole as its text, with no
  items: guessing where an item ends would lose or reorder prose.
- **One-way.** Nothing is inferred: no `refs`, `covers`, `suggested`, `by`,
  `x-` keys or nested items, and a requirement area is never split.
  Importing a render over its document replaces the document.
- **Deterministic.** No timestamps and no clock, so a file imports to the
  same bytes every time (ADR 14). The document is written with two-space
  indentation, one closing newline, and `<`, `>` and `&` as they are:
  `prddoc`'s marshal no longer escapes them, since an encoder that wants
  them escaped does so itself, while one that does not cannot undo an
  escape a `MarshalJSON` method wrote.
- **A list entry loses the width of its own marker.** The package's
  criterion says an entry's continuation lines lose "their two-space
  indentation". The render indents a numbered entry's continuation lines by
  the width of its number (`1. ` three spaces, `10. ` four), so the import
  removes at most the width of each entry's own marker: two for `- `, `* `
  and `+ `, more for a number. Removing two would leave a stray space in
  every numbered entry's text and break the round trip the package asks
  for; for a bulleted list the two rules are the same.
- **A lone label takes a block.** The render writes an untitled
  `constraint` or `flow` requirement whose text opens with a block as the
  label alone on its line, then the block. The import reads that form back,
  and only that form: a lone `Constraint:` or `End-to-end flow:` followed by
  a paragraph is text.
- **Ids are slugs, unique in reading order,** sections included. A part of
  a split keeps its package name as its id where it can; where that id is
  already taken it gets a suffix like any other, and the `after` of every
  part that names it follows the renamed id.
- **Line ends** `\r\n` read as `\n`, and a leading UTF-8 byte order mark is
  dropped, so a file saved on Windows imports as its LF twin.

## Consequences

- Every Markdown PRD under `docs/prd/` imports into a document that
  validates, and whose render keeps the file's `#`, `##` and `###` heading
  lines in order; tests hold that, and that a render of a document without
  nested items imports and renders to the same bytes.
- **One document does not come back.** The package asks that any document
  without nested items survive a render and an import byte for byte, and
  also that a decision without a state marker be `provisional` when its
  text holds the word "provisional". A `settled` decision whose text holds
  that word renders with no marker (settled has none) and is read back as
  `provisional`. Both cannot hold without changing the render, which
  package 32 fixed; the import follows the reading rule. Whether the render
  should mark a settled decision, or the rule should yield to the round
  trip, is the format owner's call.
- A heading `### Constraint: {title}`, which the render writes for a titled
  top-level constraint, comes back as an untagged area with that title; it
  renders to the same bytes.
