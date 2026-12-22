---
spec_id: "35"
spec_name: "spec_takes_prd_document"
title: "Let spec take a PRD document as its input"
status: "archived"
created_at: "2026-12-04T14:00:00Z"
intent_hash: "fdb6d087b818d497d03a9dea71587f617442a18a27e0cb2b1fc680e71a716e05"
contract_hash:
  requirements.json: "e9e0f3f2401a96bd159f6c0d477e73820e180d85830fde2797e12ad0aeb3afc9"
  tasks.json: "f6d6a3723984d08923ffb3bef1a2f0c9b460d9f70f9a495acdfbd72ef806ac5b"
schema_version: 3
source: "docs/prd/10-keep-a-prd-as-a-document-of-addressable-pieces.md"
---

# Let spec take a PRD document as its input

## Intent

A PRD document already says what `spec` otherwise has a model find again
from prose: whether a question is still open, which files and packages the
PRD points at, which profile the author chose, and how the author would
split the work. Let `spec` read the document itself, refuse one that is not
ready before a token is spent, and start from what the document says, while
the package it writes is generated from the render exactly as it is from a
Markdown PRD today.

## Goals

- `spec <file>.prd.json` reads the file as a document: `input.kind` is
  `prd`.
- A document that does not validate, or whose `must` lines do not all pass,
  is refused before any model call, by `spec` and by `spec --preflight`
  alike.
- The package's `prd.md` keeps the document's intent text verbatim and
  names the document as its `source`.
- Every file the document points at is in `relevant_files`, every spec it
  points at is among the package's `dependencies`, and its `profile` is the
  package's.
- A document's confirmed split is where the split starts, and the result
  says for every part whether it was kept or changed, and why.

## Non-goals

- Binding `spec` to the split. A split is advice (PRD 10 decision 5):
  `spec` may merge, divide or reorder parts, and reports it.
- Refusing a `draft` document. `spec` warns and goes on (PRD 10 decision
  11).
- Reading the `.md` render beside a document. `spec` renders from the JSON.
- Writing anything back into the document: no status change, no answer to a
  decision, no id of the package it became.
- Writing `external_apis` or handoffs from the document's fields. `spec`
  writes them from the render, as today.
- `--check`'s `should` lines. They are shown by `specp`; `spec` does not
  act on them.
- `/af-prd` and `/af-spec` (package `skills_write_prd_document`).

## Background

- `spec <input>` (`cmd/spec`, `internal/cli/input.go`) classifies its
  argument as `issue`, `file`, `stdin` or `text` (`cli.Resolve`), bounds it
  at 256 KB and hands it to the PRD phase (`specgen`). `--input-kind`
  forces the classification.
- The PRD phase submits `spec_name`, `title`, `body`, `open_questions`,
  `recommended_split`, `relevant_files`, `codebase_notes` and `profile`
  (`specgen.PRD`). A submission that would fail later is turned back with
  the reason (`submitPRDTool`), and the phase submits again.
- A split is recorded as a plan (`specgen.SplitPlan`), pipelined one
  package per scope (ADR 03), and reported as `result.split`, one entry per
  scope with its `name`, `scope` and `status`. A plan belongs to an input
  by its kind, origin and hash.
- A package's cross-spec `dependencies` are written by the tasks phase from
  the PRD's `## Dependencies`; a dependency on a package that does not
  exist makes the package invalid.
- `spec --preflight` (`specgen.RunPreflight`) runs every check the run
  makes before its first model call and writes nothing.
- A package's `prd.md` records where the idea came from as `source`.
- Package 32 (`prd_document_render`) adds the reading of a document
  against the schema and the render; package 33 (`prd_checklist`) adds the
  checklist with its three `must` lines.

## Requirements

### `spec` takes a document

When `spec`'s input is a file whose name ends in `.prd.json`, it is read as
a document: `input.kind` is `prd`.

- The document is validated and its `must` lines are checked before any
  model call. One that does not pass is refused at stage `input`, exit `1`,
  with the failing lines and their ids in `error.message`.
  `spec --preflight` refuses the same way.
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
  The result says, for every part id, whether it was kept or changed, and
  for each change what became of it and one line of why. A kept part's
  package is named after the part (`-` as `_`) and its `after` becomes its
  `dependencies`.
- A document with no split, or with a `suggested` part, is split from prose
  as today.

End-to-end flow: a person runs `spec .specs/prd/10-name.prd.json`; the
document is validated and checked; the render is produced in memory; the PRD
phase and the generation phases run; a valid package is written whose
`prd.md` names the document as its `source`; the envelope reports the
package and, where there was a split, what became of each part.

## Design Decisions

1. A split is advice to `spec` (the person, PRD 10 decision 5), and a
   `draft` document is a warning, not a refusal (the person, PRD 10
   decision 11).
2. The refusal is category `input`, like an input that cannot be read. The
   message lists each failing `must` line with what it is about, as in
   `no_open_decisions: deadline, event-outcomes`, and names
   `specp <file> --check`.
3. `--input-kind prd` forces the classification; with it, a file that is
   not a document is the same refusal. A file named `*.prd.json` given
   with `--input-kind file` is read as plain text, as the flag says.
4. The 256 KB bound applies to the render, not to the JSON file: the
   document is read whole, and a render past the bound is cut and reported
   with `input_truncated` like any input. `input.bytes` is the render's
   size and `input.origin` the document's path.
5. The intent is kept by turning back a PRD submission whose `## Intent`
   differs from the document's intent text, with a message that quotes
   the rule, as other submissions that would fail later are turned back.
   Replacing it silently would hide from the phase that the rest of its
   PRD must fit that intent.
6. A `file` ref that names nothing in the repository is left out of
   `relevant_files`, with the existing `relevant_files_unavailable`
   warning naming it. A `spec` ref that names no package is left out of
   the dependencies with a `prd_spec_ref_unknown` warning: written into
   the package it would make the package invalid.
7. The dependencies are kept by turning back a tasks submission that lacks
   one of the document's spec refs, or, for a kept part, the package of a
   part its `after` names. The reason written for it is the phase's.
8. A document's `profile` wins over the phase's own judgement in both
   directions. Without one the phase decides, as today.
9. What became of the parts is reported in a member of its own,
   `result.parts`, beside `result.split`: `split` lists the packages, and
   a part can end in none of its own or in several. An entry is `part`,
   `outcome` (`kept` or `changed`), `scopes` (the names of the scopes that
   deliver it) and `reason`, required for `changed`.
10. A part is `kept` when exactly one scope delivers it, that scope
    delivers no other part, and the scopes of kept parts stand in the
    parts' order. Everything else is `changed`: merged with another part,
    divided over several scopes, or moved.
11. The phase accounts for every part: a PRD submission that names a part
    in no scope, or changes one without a reason, is turned back naming
    the parts.
12. A split section whose parts are all confirmed but which fails the
    `split_covers` line is still shown to the phase, with a
    `prd_split_incomplete` warning: it is advice, and the phase can repair
    what a check can only name.
13. With a `suggested` part the split is not shown and a
    `prd_split_suggested` warning says so; `result.parts` is absent then, as it is
    for a document without a split.
14. Profile: full.

## Dependencies

- Package 32 (`prd_document_render`, draft): reading a document against
  the schema, and the render.
- Package 33 (`prd_checklist`, draft): the `must` lines and the
  `split_covers` line.
- ADR 03 (pipeline the scopes of a split): the split this package seeds.
- ADR 29 (number packages in implementation order) and ADR 24 (handoffs):
  a part's `after` becomes `dependencies` that point at earlier packages;
  handoffs stay `spec`'s to write.
- ADR 09 (adversarial PRD review): unchanged; it reads the PRD the phase
  wrote.

## Glossary

- **document**, **render**, **part**: as in package 32.
- **must lines**, **ready**: as in package 33.
- **scope**: one package of a split, as `spec` plans it.
- **kept part**: a part that one scope delivers alone, in the parts' order.
