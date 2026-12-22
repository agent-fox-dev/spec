---
spec_id: "33"
spec_name: "prd_checklist"
title: "Report a checklist for a PRD document"
status: "archived"
created_at: "2026-12-04T13:20:00Z"
intent_hash: "8d2b2a75203d51e94c9905ed9b275171a95a7b74d1ab65e7a236605d8b80cad1"
contract_hash:
  requirements.json: "122a6b9391ef501e08eb9a1681e0aa4f1641e4d56c301b4a72e939533c9dfad4"
  tasks.json: "e8e1c94349486225c7f19a110cd88a89957c8342c39c72ea38a0870e01e9e1f2"
schema_version: 3
source: "docs/prd/10-keep-a-prd-as-a-document-of-addressable-pieces.md"
---

# Report a checklist for a PRD document

## Intent

A PRD kept as a document has state a tool can read: which questions are
still open, which pieces the assistant wrote and nobody confirmed, which
links point at nothing. Report that state as a short checklist, so that an
author, an app and the spec step all see the same answer to "can this PRD
be handed on, and what is still to do", without a model reading it.

## Goals

- `specp <file> --check` reports `result.checklist`: three `must` lines and
  eleven `should` lines, each with its `id`, `level` and `passed`, and each
  line that did not pass with the item ids or paths it is about.
- `result.ready` is true exactly when the three `must` lines passed.
- The call exits `0` whatever the lines say, writes nothing, and makes no
  network call: a `url` ref is never fetched.

## Non-goals

- Refusing a document. The `must` lines gate `spec`, in package
  `spec_takes_prd_document`; `specp --check` only reports.
- Judging the prose: whether a requirement is checkable, whether a failure
  says what the caller sees, whether a word is vague. That stays with
  `/af-prd`'s own check and the adversarial PRD review (ADR 09).
- Checking package refs against any manifest but `go.mod`.
- Import of a Markdown PRD (package `prd_import`), and the skills (package
  `skills_write_prd_document`).
- Fixing anything: the checklist names what is missing and changes no file.

## Background

- Package 32 (`prd_document_render`) adds the `specp` command, the reading
  of a document against `specification/schemas/prd.v1.json`, and the render
  with `specp <file> --render`, which writes `NN-name.md` beside the
  document.
- The schema checks the shape and one condition only: an item has a title
  or a text. It does not check that ids are unique or that a ref resolves.
- `speca <package> --validate` exits `0` for an invalid package: the verdict
  is in the JSON, not in the exit code. A stale `spec.md` is rule
  `rendered` there (ADR 14).
- The spec root is `.specs/` or `$AF_SPEC_DIR`, with archived packages
  under `archive/`; `internal/cli.ResolveRoot` resolves it from `--dir` and
  `--specs-dir` for `specr` and `speca`, and `afspec.ListSpecDirs` lists
  the packages of a root.
- The repository's manifest is `go.mod`; `golang.org/x/mod` is not among
  its dependencies.

## Requirements

### The checklist

`specp <file> --check` reports `result.checklist`: one entry per line, in
the order below, with its `level` (`must` or `should`), `id`, `passed` and,
when not passed, `about`: the item ids or paths it is about. A line that
does not apply to the document passes and says why in `note`.
`result.ready` is true when every `must` line passed. The call exits `0`
whatever the lines say and writes nothing.

Paths in refs and the manifest are resolved against the repository, which
is the working directory or `--dir`; the spec root is `.specs/` under it,
`$AF_SPEC_DIR` or `--specs-dir`.

A document that is not JSON or does not validate against the schema is
refused as every `specp` call refuses it: exit `1`, no checklist.
`--check` with `--render`, or a `--dir` that is not a directory, is exit
`2`.

`must` lines:

- `intent`: there is an `intent` section with non-empty `text`;
- `no_open_decisions`: no item of the `decisions` section has
  `state: open`;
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

End-to-end flow: an author runs `specp .specs/prd/10-name.prd.json
--check` on a document with one open decision; `specp` validates the
document and reports `ready: false` with `no_open_decisions` naming the
decision's id; the author settles the decision in the file and runs the
call again; `specp` reports `ready: true`.

## Design Decisions

1. The checklist never fails the call (PRD 10 decision 7): `must` lines
   gate `spec`, not `specp --check`, as `speca --validate` exits `0` for an
   invalid package.
2. Package refs are checked against `go.mod` only (PRD 10 decision 8).
3. `render_current` is a `should` line, not an error (PRD 10 decision 13):
   `spec` renders from the JSON itself and never reads the `.md`.
4. The lines are always all fourteen, in one fixed order: `intent`,
   `no_open_decisions`, `ids_resolve`, `goals`, `non_goals`, `background`,
   `requirement_area`, `flow`, `size`, `split_covers`, `refs_exist`,
   `packages_in_manifest`, `nothing_suggested`, `render_current`. An app
   shows them as progress and should not have to guess which are missing.
5. A line that does not apply passes with a `note`: `flow` under `profile:
   lite`, `split_covers` with no `split` section, `packages_in_manifest`
   with no `go.mod` or no versioned package ref. A third state would make
   every reader of `passed` handle it.
6. Section ids and item ids, nested ones included, share one id space, as
   the schema's description of an id says ("unique in the document"). A
   duplicate is reported once, by its id.
7. A text of only white space is empty, for `intent` and for the sections
   of the `goals`, `non_goals` and `background` lines; such a section is
   not empty when it has a non-empty `text` or at least one item.
8. `flow` counts a requirement item at either level. `size` counts
   top-level requirement items, and a `split` section counts only when it
   has at least one part.
9. `split_covers` also fails for a `covers` entry that names something
   other than a top-level requirement item, and names it. Parts marked
   `suggested` count like any other: whether a split is confirmed is the
   `nothing_suggested` line's business.
10. `refs_exist`: a `file`, `prd` or `adr` target that is absolute, or
    leaves the repository through `..`, does not exist. A `spec` target is
    a package's number (`32`) or its directory name (`32_name`). `about`
    holds each missing target once.
11. `packages_in_manifest` compares the ref's `version` with the version
    on the package's `require` line of `go.mod`, direct or indirect, as
    strings; a `replace` is not followed. A package ref without a
    `version` is not checked. A `go.mod` that cannot be read fails the
    line with `go.mod` in `about`.
12. `nothing_suggested` looks at items at both levels, parts included.
13. `render_current` fails with the `.md`'s path in `about` both when the
    file is missing and when it differs.
14. `--check` and `--render` are separate calls: one writes and one never
    does, and a caller who wants both runs both.
15. Profile: full.

## Dependencies

- Package 32 (`prd_document_render`, draft): the `specp` command, the
  loading of a document and the render that `render_current` compares
  with.
- ADR 09 (adversarial PRD review): what stays a reader's job.
- ADR 14: the rule `render_current` applies to a document.

## Glossary

- **checklist**: the `must` and `should` lines reported for a document.
- **line**: one entry of the checklist, with an `id`, a `level` and
  `passed`.
- **ready**: every `must` line passed.
- **document**, **render**, **item**, **part**: as in package 32.
