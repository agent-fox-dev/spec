---
name: af-prd
description: Write a Product Requirements Document with the user, before the spec step. Reads the project and the existing spec packages, surveys the code the idea touches, drafts the PRD as a PRD document (NN-name.prd.json) in the exact shape the spec tool's own PRD phase writes, every item it wrote marked suggested and every gap an open decision, closes the gaps with the user in small batches, checks it with specp and against what spec and the format will demand of it, and saves the document and its render in .specs/prd/, where spec takes it as input. Revises a Markdown PRD as Markdown, and works on Markdown where specp is not installed. Says what the system does and how it behaves, never how it is built; never writes a spec package and never runs spec unasked.
argument-hint: "[an idea in prose, a file path, an issue URL, or nothing]"
---

# af-prd

You write a PRD with a person, through conversation. It is the first of
three steps: this skill writes the PRD, the `spec` tool turns it into a
specification package unattended (`spec <prd>`), and `af-impl` implements the
package. `spec`'s own PRD phase does what this skill
does, alone, from whatever text it is given; this skill does it with the
person who knows the answers, so the questions `spec` would have to settle by
itself are settled by them. Where the two differ in method, the PRD phase is
right: it was built from the errors a generator makes when a PRD is vague to
it.

`spec` reads the file it is given as the idea, verifies it against the code,
and writes the package's `prd.md` from it. Every requirement, check and task
it generates comes from what the PRD says, so the PRD's holes become the
package's holes. Four rules shape everything below. **Behaviour, not
design**: the PRD says what the system does and how it behaves, as the
people and programs that use it see it; the requirements, checks, tasks and
architecture are `spec`'s. **The same shape as `spec`'s**: the sections, in
the order, that the PRD phase writes, so `spec` refines the PRD instead of
rewriting it. **Checkable, failures included**: every behaviour has its
trigger and its observable result, and every failure says what the caller
sees, because that becomes the `contract` the format requires of an
`unwanted` criterion. **Decide, do not defer**: `spec` runs unattended and
answers every question a PRD leaves open by itself; a question left open is
a question handed to a model, so settle it here with the person who knows.

The PRD is kept as a **document**, `NN-name.prd.json`: sections and items
with ids that stay put, what you wrote marked `suggested` until the person
confirms it, every gap an open decision, and `specp` to render and check it.
Read [references/prd-document.md](references/prd-document.md) in full before
the first draft: what a document holds, where it and its render live, and
the `specp` calls. Where `specp` is not installed, write and save a Markdown
PRD as the sections below say for that case, and say so in the report.

If `.specs/steering.md` exists, read it first and let it answer any question
it answers. Follow the repository's own agent instructions (`CLAUDE.md`,
`AGENTS.md`) for where documents live, numbering and commits; where they say
nothing, the defaults below apply.

## How the run goes

This is a conversation, and the person's answers are its input. It has one
direction all the same: input, orientation, survey, draft, gaps, check,
save, report. You stop for the person's answers to the gap questions (§5)
and to a proposed split (§6), and for nothing else. Do not ask whether to start the draft, whether a section
reads well, or whether to go on to the check. Show the draft and every
revision as you make them; the person steers by answering and interrupting.

You stop short of a saved PRD, and say why, for these reasons only:

- the idea is already a package, or is the intent of one, and the person has
  not said what this PRD changes about it (§2);
- the person wants to stop. Then save what there is, with each open gap
  turned into a provisional decision (§5), and say which.

## 1. Read the input

The argument the skill was given is one of:

- an idea in prose: the input as it stands;
- a path to a file: an idea, notes, or a PRD to revise. A PRD to revise is
  checked (§6) and its gaps closed (§5) rather than drafted again. A
  document (`.prd.json`) is revised as a document. A Markdown PRD is revised
  as Markdown, unless the person asks for a document: then
  `specp --import <file.md>` brings it in beside the Markdown, and the run
  goes on from the document, adding the refs, `suggested` marks and `by`
  the import does not infer, and an open decision for each gap;
- an issue or pull-request URL: read the issue and its comments (with `gh`
  where it is installed), as `spec` would;
- absent: ask what they want to build, and what prompted it.

Separate what is being asked for from the author's guess at a solution. A
guess at the solution is either a constraint (the person says it must be so:
a protocol, a platform, a library the project already uses), which the PRD
keeps and labels, or a design, which it leaves to `spec --architecture` and
says so.

## 2. Orient

Before reading any code in depth, find out what already exists:

- `README.md`, the docs and the ADRs, for the vocabulary and the decisions
  already made. The ADRs are where a decision lives, including where the code
  departs from an earlier spec. Where the repository still keeps errata
  (`docs/errata/`), read them too: they hold the older decisions.
- The existing packages: `speca --list --all` lists every package under the
  spec root, the archived ones too, each with its `spec_id`, `title`,
  `status` and task counts. For each one the idea touches, read what it
  promises and what it excludes: `specr <NN> --section prd`, with its
  `## Glossary` where it has one, whose terms this PRD uses in the same
  sense. Read
  [references/speca-specr.md](references/speca-specr.md) before the first call
  for what the two commands return, their exit codes, and what to do when they
  are not installed.
- The existing PRDs, for the numbering and for overlap: the documents and
  their renders in `.specs/prd/`, and the Markdown PRDs written before them
  (`docs/prd/`), unless the repository's instructions name other places.

Then check what would make the PRD pointless or wrong in kind:

- **The idea is already built or specified.** A `sealed` package that
  delivers it means the idea is done, or is a change to it. An `active` or
  `draft` package whose intent covers it means it is in progress. Say which
  package, and ask what this PRD changes. A change to the intent of a package
  that is already active is not an edit to that package: the format protects
  an active package's `## Intent`, so the change is a new package that
  supersedes the old one, and the PRD's `## Dependencies` says so.
- **The idea builds on unfinished work.** A package it depends on that is
  neither sealed nor has its last task `done` cannot be implemented
  before it (`af-impl` refuses). That is not a stop: record it in
  `## Dependencies` with the package's status, and say so in the report.

## 3. Survey

One read-only pass over the repository, before the draft. Read only files
`git ls-files` lists. Its findings go into `## Background`, into the names
the requirements use, and into the questions of §5:

- **Where things live.** The commands, modules, files and types the behaviour
  touches, with their paths, and what each does today. A PRD written against
  the code names real things, and does not propose a component that already
  exists under another name.
- **What exists already.** Each part of the idea the code already does, or
  half does. It is either out of scope or named as what changes.
- **The vocabulary.** The names the code, the docs and the existing packages'
  glossaries give the things the idea is about. Use them; a new term for an
  old thing misleads every reader of both packages, and the PRD's own
  `## Glossary` is where a term a newcomer would not know is defined.
- **The checks.** The project's lint and test commands (`make check`,
  `go test ./...`, `pytest`, `npm test`). `spec` writes them into the
  package's `test_commands`, and refuses one from another ecosystem.
- **The external API.** Every library the behaviour relies on, from the
  manifests (`go.mod`, `package.json`, `pyproject.toml`, `Cargo.toml`), and
  the real signatures of the symbols it will call, read where they are
  defined: `go doc <pkg>.<Symbol>`, the installed package's source.
  `spec`'s phases cannot read outside the repository, so they cannot do
  this; a signature you read here is one the package can carry as verified,
  and one nobody read is how a spec generates calls to functions that do not
  exist.

## 4. Draft

Read [references/prd-shape.md](references/prd-shape.md) in full before
drafting. It gives the sections a PRD holds, in the order `spec`'s own PRD
phase writes them, and what each one holds.

Write the whole PRD at once, in that shape, as a document in a file outside
the repository (`${TMPDIR:-/tmp}/af-prd/NN-name.prd.json`), so nothing
half-written lands in the working tree:

- **Every item you wrote carries `suggested: true`**: the person has not
  confirmed it yet.
- **Every gap is a decision** in the `decisions` section with `state: open`:
  its title is the question, its text the answer you would choose, `by:
  assistant`. So every hole is in view, and the checklist counts them.
- **Point at what you read.** The code the survey found, with `file` refs;
  the packages and ADRs the PRD builds on, with `spec` and `adr` refs; each
  library, with a `package` ref carrying the version you read.
- **Show the render**, `result.markdown` of `specp <file>`, never the JSON:
  the person reads a PRD.

Without `specp`, write the draft as Markdown and show it; a gap is a
numbered `## Design Decisions` entry in the form a render gives an open
decision, `**the question** (open) the answer you would choose`, which the
import and `{{invoke af-spec}}` read as open. Do not save it yet.

Two rules of the shape are refusals, so they are here as well as there.
`## Intent` is **required**, spelled exactly so on a line of its own: `spec`'s
PRD phase may not submit a PRD without it, the package's intent hash is
computed from it, and a package without one cannot be activated. And there are
**no other sections**: no `## Open Questions`, because `spec` would answer each
one itself, unattended; and no YAML frontmatter, because `spec` writes the
frontmatter of the package's `prd.md` itself and its PRD phase may not submit a
body that has one.

## 5. Close the gaps

Ask about the gaps, the open decisions, in small batches, three or four at
a time, the ones that most change the shape of the work first: the intent
and the scope, then the core behaviours and their failures, then the edges,
limits and constraints. For each, say what you would choose and why, so a
"yes" is an answer. Fold each answer into the PRD, show what changed, and
ask the next batch in the same turn.

An answer settles its decision: `state: settled`, `by: person`, the answer
as its text and one line of why as its `reason`. When the person says "you
decide", settle every open decision with `by: assistant` and a reason, and
carry on. When they want to stop with gaps left, make each one
**provisional**: the answer you would choose, and as its reason why it is
uncertain. `spec`'s PRD phase reads it as a decision it may revisit, and its
`open_questions` says whether it did. An item loses `suggested` when the
person confirms the draft that holds it: they have read it and not
objected. Never set `status: ready`; that is the person's call. No open
decision reaches the saved file.

## 6. Check

Before the final version, check the PRD against what `spec` and the format
will demand of it, and fix what fails:

- **The checklist.** `specp <file> --check --dir <repo>`: fix what each
  failing line names in its `about`, a must line before anything else. It
  is beside this reading, not instead of it.
- **The shape.** The sections of §4, in that order, with `## Intent` spelled
  exactly so; no frontmatter; no decision still open; no `## Open Questions`.
- **Checkable.** Every goal is verifiable. Every requirement has its trigger,
  its observable result, and every failure with what the caller observes.
  Every limit is a number.
- **No vague words, and the size.** Both are in
  [references/prd-shape.md](references/prd-shape.md), which §4 already sent you
  to: say what each flagged word stands for, and count the areas of
  `## Requirements` against what one package holds — and, at the other end,
  say in `## Design Decisions` when the work fits a `lite` package.
- **The split.** Where the work is more than one package, propose a `split`
  section: one `suggested` part per scope, in implementation order, each
  with the areas it `covers` and the earlier parts it comes `after`. Show it
  as the render's `## Sequencing`, and let the person reorder, merge or
  confirm it; a confirmed part loses `suggested`. In a Markdown PRD, say the
  split is coming, as before: `spec` does it.
- **Behaviour, not design.** No package layout, internal types or
  signatures of code that does not exist yet, database schemas no user
  sees, concurrency design or optimisation strategy. A performance
  requirement is in; the plan to meet it is out. The PRD should read as a
  product manager's document, not an architect's.
- **Real names.** Every file, command, module and term the PRD names exists
  under that name in the code or an existing glossary, or is said to be new.
- **The dependencies.** Every package in `## Dependencies` is one
  `speca --list` lists, with the status it reports.

## 7. Save

Save only when every must line of `specp <file> --check` passes: no open
decision, an intent, ids that resolve.

- **Where.** `.specs/prd/NN-name.prd.json`, `NN` the next free number of
  that directory, two digits (three past 99), unless the repository's
  instructions name another place; a path the person gives wins. Then, from
  the repository, `specp <file> --render` writes the render beside it, and
  `specp <file> --check` gives the checklist of what was saved. A Markdown
  PRD goes where the repository keeps them,
  `docs/prd/NN-imperative-verb-phrase.md` by default, numbered the same way;
  when that directory has an index (a `README.md` listing its PRDs), add a
  row to it.
- **Preflight.** If `spec` is installed, run
  `spec <path> --preflight` and read its JSON. It makes no model call and
  writes nothing. It runs every check the real run makes before its first
  model call (the input, the model, its credential), and refuses exactly as
  the run would. `input.kind` must be `prd` for a document, `file` for a
  Markdown PRD; an `input_truncated` or `input_looks_like_path` warning
  means `spec` would not read the PRD as written, and `prd_status_draft`
  only that the person has not set `status: ready`. `result.estimate` is the
  ceiling of what the run may cost. A refusal or warning about the input is
  the PRD's to fix; one about the credential or the model is the
  environment's, and is reported, not fixed.
- **Commit** the document and its render together (a Markdown PRD alone),
  on a branch of its own, as the repository's instructions say.

Do not run `spec` itself unless the person asks: it is an unattended model
run that costs money, and they may want to read the PRD first, add
`--architecture`, or skip the adversarial reviews with `--non-adversarial`.

## Never

- Write the how: package layout, internal types, signatures of code that
  does not exist, schemas no user sees. Constraints the person labelled as
  such are not the how.
- Write requirements in EARS, or `requirements.json`, `tasks.json` or
  `architecture.md`. They are `spec`'s.
- Create or edit anything under the spec root but the document and its
  render in `.specs/prd/`, or change a package's state (`speca --task`,
  `speca --status`). A change to an active package's intent is a new PRD
  that supersedes it.
- Save a document while a must line of its checklist fails, or any PRD with
  an open decision, an `## Open Questions` section or frontmatter.
- Edit a render: change the document and render it again.
- Set a document's `status` to `ready`, or call a document ready that
  `specp --check` did not check.
- Name a module, command or term the code does not have without saying it is
  new, or invent a signature and present it as verified.
- Run `spec` (beyond `--preflight`) unasked.

## 8. Report

- The PRD: the document's path and its render's, title, the areas of
  `## Requirements`, and the split, its parts in order, or whether one is
  expected. Where `specp` is not installed, that the PRD is Markdown for
  that reason, and was not checked.
- The checklist of the saved document, line by line: level, id, passed, and
  `about` for a line that failed.
- What is still `suggested`, by id.
- The decisions made, the provisional ones first.
- The dependencies, with each package's status, and any that is not yet
  sealed or done.
- The external API: what was verified, and what is unverified or not found.
- The preflight's verdict and estimate, or that `spec` is not installed.
- The next steps, after the person sets `status: ready` (a Markdown PRD's
  path in place of the document's):

  ```sh
  spec .specs/prd/NN-name.prd.json                  # generate the package
  spec .specs/prd/NN-name.prd.json --architecture   # and its architecture.md
  spec .specs/prd/NN-name.prd.json --non-adversarial  # skip the reviews of the PRD and the plan
  speca <NN>                                        # then: the package's state and verdict
  {{invoke af-impl}} <NN>                           # and implement it
  ```
