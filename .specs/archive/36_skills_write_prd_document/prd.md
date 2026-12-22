---
spec_id: "36"
spec_name: "skills_write_prd_document"
title: "Have af-prd write a PRD document and af-spec take one"
status: "archived"
created_at: "2026-12-04T14:20:00Z"
intent_hash: "ed0c179e3a5fdbf963f5758cfca1cd24f714ebb0a015f8287b87d49c8ae1b150"
contract_hash:
  requirements.json: "dc0de330def345f95b204cea3d059115956ec9f63b42ca64815cef1bbd9f8565"
  tasks.json: "f024c23f64f462967198938d5ed0a33f5d7ca82f72e853dea111818eca289fa3"
schema_version: 3
profile: "lite"
source: "docs/prd/10-keep-a-prd-as-a-document-of-addressable-pieces.md"
---

# Have af-prd write a PRD document and af-spec take one

## Intent

The PRD document exists so that a person and an assistant can write a PRD
in turns and both see its state. `/af-prd` is that assistant, and today it
tracks its open points with `**[GAP]**` markers in a Markdown file and a
promise that none survive. Have `/af-prd` keep the PRD as a document from
the first draft, with what it wrote marked as suggested and every gap an
open decision, and have `/af-spec` take such a document, so that the two
skills use the format the tools already read.

## Goals

- `/af-prd` saves a new PRD as `.specs/prd/NN-name.prd.json` with its
  render `.specs/prd/NN-name.md` beside it, and reports the checklist
  `specp --check` gives for it.
- No PRD is saved while one of its `must` lines fails: no open decision
  reaches the saved file, as no `[GAP]` does today.
- `/af-spec` given a `.prd.json` stops when the checklist says it is not
  ready, and otherwise writes the package from the render with the
  document's path as its `source`.
- Both skills still take a Markdown PRD as they do today.
- The skills render for every agent with the shared reference that
  describes the document, and stay within the body limit.

## Non-goals

- Changing what a PRD says: the shape of `prd-shape.md`, the rules against
  vague words and the size of a package stay as they are.
- `/af-impl`. It reads the package, not the PRD.
- A command that changes one piece of a document by id. The skill edits
  the JSON file and runs the check.
- Converting the existing Markdown PRDs, and moving ADRs or errata under
  `.specs/`.
- Templates for a project's own sections.

## Background

- `skills/af-prd/SKILL.md` writes a Markdown PRD to
  `docs/prd/NN-imperative-verb-phrase.md` in the shape of
  `skills/_shared/references/prd-shape.md`, marks what it lacks as
  `**[GAP]**`, closes the gaps with the person in batches, turns the ones
  left at a stop into provisional decisions, and runs
  `spec <path> --preflight`.
- `skills/af-spec/SKILL.md` takes a path to a PRD, proposes a split to the
  person when the work is larger than one package, and writes the
  package's `prd.md` with the PRD's path as `source`. Its body is within a
  few hundred bytes of the 24,576-byte limit `internal/skillgen` holds
  every skill body to; its detail lives in `skills/af-spec/references/`.
- `internal/skillgen` renders the skills for every agent from `skills/`:
  a reference file under `skills/_shared/references/` is copied into every
  skill that links it, a link that resolves nowhere is refused, and
  `make skills-check` runs the rules inside `make check`.
- Packages 32, 33 and 34 add `specp <file> --render`, `--check` and
  `--import`; package 35 lets `spec` take a `.prd.json` and refuse one
  whose `must` lines fail.
- `docs/templates/AGENTS.md` is the template of a project's agent
  instructions; it says PRDs live in `docs/prd/`.

## Requirements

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

What the repository can check of this is the skills tree itself: both
skills link one shared reference that describes the document and the
`specp` calls, the render for every agent carries it in both skills, and
both bodies stay within the limit.

## Design Decisions

1. A document and its render live in `.specs/prd/`, both committed (the
   person, PRD 10 decision 4). A repository whose instructions name
   another place keeps it; `docs/prd/` stays where Markdown PRDs are.
2. Profile: lite. The work is the text of two skills and one reference;
   there is no flow through code of this repository to run end to end.
3. The skills' behaviours are instructions to an agent, and no test of
   this repository can run a session. They are written out in the task's
   steps, which the implementer follows and the reviewer reads; the
   criteria hold what the repository can check, the render of the skills
   tree. Package 27 (`unattended_mode`) drew the same line.
4. What both skills need to know about a document is one shared reference,
   `skills/_shared/references/prd-document.md`: the two skills cannot
   drift, and `/af-spec`'s body has no room for it.
5. Until it is saved, `/af-prd` keeps the draft document in a file outside
   the repository and shows the person the render `specp <file>` returns,
   not the JSON: the person reads a PRD, and nothing half-written lands in
   the working tree.
6. Confirmation: an answer of the person to a gap settles that decision
   with `by: person`; "you decide" settles it with `by: assistant` and a
   reason; an item the person has read and not objected to when they say
   the draft is right loses `suggested`. `/af-prd` does not set `status:
   ready`; the person does, and `spec` only warns about a draft.
7. Where `specp` is not installed, both skills work as they do today, on
   Markdown, and say so in the report: a skill that cannot run the check
   must not claim a document is ready.
8. A Markdown PRD given to `/af-prd` to revise is revised as Markdown
   unless the person asks for a document; then `specp --import` brings it
   in and the run goes on from the document.
9. `/af-spec` treats a document's confirmed split as the proposal of its
   own sizing step and still asks the person which scope to write; in
   unattended mode a document that is not ready is the outcome
   `refused_input`.

## Dependencies

- Package 32 (`prd_document_render`, draft): `specp <file>` and
  `--render`.
- Package 33 (`prd_checklist`, draft): `specp <file> --check`, the `must`
  lines and `ready`.
- Package 34 (`prd_import`, draft): `specp --import`, for a Markdown PRD a
  person wants as a document.
- Package 35 (`spec_takes_prd_document`, draft): `spec <file>.prd.json`
  and its preflight, which `/af-prd` runs on what it saved.
- Package 29 (`af_spec_under_controller`, active, all tasks done): the
  unattended mode of `/af-spec` and its `refused_input` outcome.

## Glossary

- **document**, **render**: as in package 32.
- **checklist**, **must line**, **ready**: as in package 33.
- **gap**: a question `/af-prd` could not answer from the input or the
  code; in a document, a decision with `state: open`.
