# Proposal: the PRD as data (`prd.json`)

**Status:** proposal, for discussion. Nothing here is read by any tool yet.

- Schema draft: [`specification/schemas/prd.v1.json`](../specification/schemas/prd.v1.json)
- A real PRD converted to it (hub's PRD 05):
  [`specification/examples/05-push-a-workspace-branch-to-the-forge.prd.json`](../specification/examples/05-push-a-workspace-branch-to-the-forge.prd.json)
- Its render:
  [`specification/examples/05-push-a-workspace-branch-to-the-forge.md`](../specification/examples/05-push-a-workspace-branch-to-the-forge.md)

## The problem

A PRD is Markdown, and only one thing in it is read by a machine: the
`## Intent` section, for its hash. Everything else `af-prd` demands of a PRD
(§6 of the skill: the shape, checkable, real names, the dependencies) is
checked by the model that wrote it, reading its own prose. The fourteen PRDs
in `spec` and `hub` show what that costs:

- **The shape drifts.** The nine `spec` PRDs follow `prd-shape.md`, with
  variations (`## Sequencing` in 07, `### End-to-end flows` or `### The flows`
  or none). The five `hub` PRDs use another shape entirely: numbered sections,
  `Vocabulary`, `The API`, `The CLI`, `Acceptance criteria`, `What is given
  up`, `Documentation`, a `Status:` line, and 15 lines marked `*spec time*`, which
  are open questions under another name.
- **Completeness is a reading.** "Every failure says what the caller sees"
  cannot be checked in prose. Whether a behaviour has no failure or its author
  forgot them looks the same.
- **Nothing connects.** A goal no requirement delivers, a flow through a
  behaviour that was renamed, an actor called "operator" in one place and
  "the person" in another: no tool can see any of them.
- **The spec step re-derives the structure.** `spec`'s PRD phase and
  `af-spec` both read the prose and work out the areas, the failures and
  their contracts, the flows and their actors, the split, the profile, the
  dependencies and the external API. Each is a place a model can read it
  differently from the author.

## The proposal in one paragraph

The PRD's source of truth becomes `docs/prd/NN-name.prd.json`, valid against
`prd.v1.json`. The Markdown PRD, `docs/prd/NN-name.md`, is rendered from it
and committed beside it, as `spec.md` is beside a package (ADR 14). The JSON
holds the **skeleton** as data (ids, references, enumerations, the slots
`af-prd` already asks for) and the **content** as Markdown strings inside
those slots. A PRD stays prose about behaviour: no EARS, no checks, no tasks.
The rules below run over the skeleton, and the spec step starts from it
instead of from a reading of it.

## The structure

| JSON | Renders as | What it is |
|---|---|---|
| `prd_id`, `name`, `title`, `source`, `created_at`, `steering_version` | file name, `# title` | identity; `name` is the kebab-case file name |
| `intent` | `## Intent` | one Markdown paragraph, rendered verbatim, so the intent hash is stable |
| `goals[]` `G-n` | `## Goals` | verifiable outcomes |
| `non_goals[]` `NG-n`, `lands_in` | `## Non-goals` | what is out, and where it lands |
| `background.text`, `.existing[]`, `.test_commands` | `## Background` | prose; the real files with what each does today; the project's checks |
| `actors[]` | first line of `## Requirements` | every person, program and component, one name each |
| `surfaces[]` `S-n` | `### Surfaces` | what a user touches: `cli`, `http`, `config`, `file`, `event`, `library`, `skill`; `new`, `changed` or `removed`; its shape |
| `areas[]` `AREA-n`, `serves` | `### {Area}` | a group of behaviours; becomes one requirement |
| `areas[].behaviours[]` `BEH-n.m` | a paragraph and three lists | `actor`, `state`, `trigger` (or `invariant`), `response`, `observable[]`, `failures[]`, `boundaries[]`, `unavailable[]` |
| `behaviours[].failures[]` `BEH-n.m.Fk` | `Failures:` list | `when`, `observable`, `leaves` |
| `flows[]` `FLOW-n` | `### End-to-end flows` | `setup`, `steps[]` of actor and action, `end_state[]`, `covers` |
| `constraints[]` `C-n` | `### Constraints` | what the person says must be so |
| `scopes[]` | `### Scopes` | the packages a large PRD splits into, in implementation order |
| `decisions[]` `D-n`, `profile` | `## Design Decisions` | question, decision, reason, `decided_by`, `provisional` with `why_unsure`, `gives_up`, `settles` |
| `questions[]` `Q-n` | `## Open Questions`, draft only | the gaps: question, `proposed`, `blocks` |
| `dependencies[]` | `## Dependencies` | `kind` (spec, prd, adr, doc, external), `ref`, `relation` (builds_on, changes, supersedes, unordered), `status`, `reason` |
| `external_apis[]` | `## Verified External API` | as in `requirements.v3.json`, with `status` per symbol (verified, unverified, not_found), `assumed`, `read_from` |
| `glossary[]` | `## Glossary` | term, definition, `new`, `defined_in` |
| `documentation[]` plus the surfaces | `## Documentation` | the documents to update |
| `x-…` anywhere | not rendered | extension keys, as in the package format (ADR 18) |

Four choices in it are worth arguing about.

**A behaviour is slots, not a sentence.** The slots are the five bullets
`prd-shape.md` already lists for every behaviour. `failures` is required: it
is either a list, each entry with what the caller observes, or empty with
`cannot_fail` saying why. That one rule turns "did the author think about
failure" from a reading into a schema error. It is not EARS: there is no
pattern, no `SHALL`, no check; `response` and `observable` are free prose.

**Gaps are first-class.** `af-prd` writes `**[GAP]** the question` into the
draft and promises none reaches the saved file. Here a gap is an entry of
`questions`, with the answer the author would choose and the elements it
blocks, and a PRD with one is valid but not *ready*. A draft can be saved,
committed and reviewed with its gaps in view; the spec step refuses it. The
hub PRDs' `*spec time*` markers become these, or provisional decisions.

**Surfaces are listed once.** Every real PRD in both repositories defines
commands, flags, routes, result fields, config keys or events, inline. As a
list they give the documentation table for free (a `cli` surface means
`docs/cli.md`, per the steering's table), which the hub PRDs write by hand
and the `spec` PRDs repeat as a "Documentation and build" area.

**The split is the author's.** `scopes` assigns every area to a package, in
implementation order. Today the PRD phase proposes a split from prose and
ADR 03 pipelines it; with `scopes` the split is in the PRD, decided with the
person who knows which part is foundational.

### What the hub shape maps to

| hub PRD section | here |
|---|---|
| `Status: proposed`, `*spec time*` | `questions`, or `decisions` with `provisional` |
| `Vocabulary` | `glossary` |
| `Background: what exists` table | `background.existing` |
| `The API`, `The CLI`, `Configuration` | `surfaces`, and the areas whose behaviours use them |
| `Order of work`, `Sequencing` | `scopes` |
| `Acceptance criteria` | `flows` (with `setup`), and the failures and boundaries of behaviours |
| `What is given up, stated plainly` | `decisions[].gives_up` |
| `Documentation` | derived from `surfaces`, plus `documentation` |

## The rules

Three levels, as for a package: the schema, the rules, and the hints. The
rules match no words (design rule 3 of the format, ADR 18); what needs a
reader stays with the adversarial PRD review (ADR 09).

**Schema.** Shape, id patterns, enumerations, and the conditionals: a
behaviour has a `trigger` or is an `invariant`; empty `failures` needs
`cannot_fail`; a provisional decision needs `why_unsure`; a symbol that is
not verified needs `assumed`; only a spec is superseded.

**The PRD's own rules** (no repository needed):

| Rule | Checks | Severity |
|---|---|---|
| P1 | every id is unique; `BEH-n.m` sits in `AREA-n`, `BEH-n.m.Fk` in `BEH-n.m` | error |
| P2 | every reference resolves: `serves`, `surfaces`, `constraints`, `covers`, `settles`, `blocks`, scope `areas`; every `actor` is declared; a declared actor plays a part | error; unused actor warning |
| P3 | every goal is served by an area; an area serves a goal | error; warning |
| P4 | every surface is the surface of a behaviour | error |
| P5 | a full PRD has a flow and a lite PRD has none and at most three areas (C7's twin); every area is passed through by a flow | error; warning |
| P6 | more than 6 areas need `scopes`; with scopes, every area is in exactly one, and a scope holds at most 6; an area holds at most 8 behaviours | warning; error for the assignment |
| P7 | a glossary term is defined once, case ignored | error |
| P8 | **ready**: no `questions`; provisional decisions are listed | blocks the spec step only |

**Grounded rules** (the repository; the file system answers, not a model, as
for the plan review's grounding facts):

| Rule | Checks |
|---|---|
| G1 | every `background.existing[].path` exists |
| G2 | every `prd`, `adr` and `doc` dependency exists |
| G3 | every `external_apis[].package` is in a manifest, at that version |
| G4 | the file name is `{prd_id}-{name}`, and the number is used once in its directory |

**Rules across the spec root** (`speca --list --all` and the packages):

| Rule | Checks |
|---|---|
| X1 | every `spec` dependency exists, with a lower number; its recorded `status` is still its status (warning) |
| X2 | a superseded package is `active` or `sealed` |
| X3 | a term with `defined_in` is in that package's glossary; a term another package defines differently is flagged (warning) |
| X4 | for each `builds_on` package that has execution paths, a flow shares an actor with one of them. `af-spec` §6 calls the miss "an error no later artifact can repair"; here it is caught before a package exists |
| X5 | no package already names this PRD as its `source` (info) |

**Hints** (word level, never a verdict; reported as `result.hints`, ADR 20):
the vague words of `prd-shape.md` in any string; a failure whose `observable`
names no code, status or wording; a boundary without a number; a title that
does not start with a verb.

**Left to the review**: behaviour, not design; whether a goal is verifiable;
whether a `cannot_fail` is true. The review gains something too: a finding
addresses `BEH-2.3.F1` instead of quoting a sentence, and a revision is a
patch to that element (`specgen/patch.go` already does this for packages).

## What the spec step does with it

The package format does not change. `prd.md` in a package stays Markdown
with frontmatter; its body is the render, and `source` names the `.prd.json`.

| PRD | Package | How |
|---|---|---|
| `intent` | `## Intent`, `intent_hash` | verbatim |
| `title`, `scopes[].name` | `title`, `spec_name` | copied |
| `profile` | frontmatter `profile` | copied; no phase decides it again |
| `scopes` | one package per scope | deterministic; replaces `recommended_split` |
| `areas[]` | `requirements[]` | one each, in order |
| `behaviours[]` | criteria | the model writes the EARS sentence and the check; `actor`, `state` and `trigger` are its condition, `response` its action |
| `failures[]` | `unwanted` criteria | `when` is the condition, `observable` the `contract` |
| `boundaries[]`, `unavailable[]` | criteria | one each |
| `flows[]` | `execution_paths[]` | `steps` copied; `setup` and `end_state` copied into `smoke`; the model adds `real_components` and `pseudocode` |
| `external_apis[]` | `external_apis[]` | copied; `verified` is true when every symbol is |
| `dependencies[]` of kind spec | `tasks.json` `dependencies`, frontmatter `supersedes` | copied |
| `background.test_commands` | `test_commands` | copied |
| `background.existing[]` | `relevant_files` for every phase | copied |
| `decisions[]` with `provisional` | `open_questions` of the result | copied |

Two consequences:

- **The PRD phase is skipped for a ready `.prd.json`.** It exists to turn an
  idea into this structure, unattended. A Markdown file, an issue or prose is
  still accepted as input and still goes through it; its output becomes this
  same structure, so there is one path after it.
- **Coverage becomes checkable in both directions.** The generator stamps
  each criterion and path with the element it came from (`"x-prd":
  "BEH-1.1.F2"`, written by the tool, not the model), and one more rule says
  every behaviour, failure, boundary and flow of the scope is covered by at
  least one criterion or path. "The PRD's holes become the package's holes"
  is true today and invisible; this makes a dropped failure an error.

## Commands and skills

A recommendation, not a requirement of the format:

- `spec <file.prd.json> --preflight` gives the PRD's verdict (schema, rules,
  grounding, cross-root rules, hints, `ready`). It already is the call that
  checks an input without a model call, and `af-prd` §7 already runs it.
- `specr --prd <file.prd.json>` renders the Markdown; a `rendered` rule warns
  when the committed `.md` is not the render, as for `spec.md`.
- `afspec` gains `LoadPRD`, `ValidatePRD`, `RenderPRD`, types generated from
  the schema as for the other artifacts.
- `af-prd` drafts the JSON, shows the render, asks about `questions` in
  batches as it does now, and replaces most of its §6 with the preflight
  verdict. `prd-shape.md` becomes the description of the schema's slots.
- `af-spec` reads the JSON, and its §4 (size and split) and the actor rule of
  §6 become lookups.

## What the example showed

Hub's PRD 05, 173 lines, converted by hand; the prototype validator and
renderer were a throwaway script, not part of this change.

- **It fits.** Every section of a PRD written to the *other* shape has a
  slot. The seven acceptance criteria became two flows, and the failures and
  boundaries of four behaviours.
- **The structure found two gaps the prose hides.** The PRD gives the push a
  2-minute deadline and does not say what the caller observes when it
  passes, or when the forge is unreachable; and it does not say whether
  `hub.branch.push` is emitted for `up_to_date` or a refused push. Both
  surfaced while filling `unavailable` and the event's surface, and are
  `Q-1` and `Q-2` in the example. Package 38, generated from this PRD,
  settled both in its own Design Decisions (8, 23 and 24), without the
  person who wrote the PRD.
- **Grounding found two stale paths.** `internal/carrypatch/push_control.go`
  and `internal/gitcmd/` are now under `carrypatch/`. They were right when
  the PRD was written, which is the point of running G1 at spec time.
- **The verdict:** schema and P1 to P7 clean, not ready (two questions),
  two G1 errors, one hint.

## What it costs

- **The render reads less well than a hand-written PRD.** PRD 08's
  requirements are fluent prose with tables in the flow of the argument; a
  render of slots is lists. `area.text` and `behaviour.notes` take the prose
  that fits no slot, and the renderer can be improved, but a reader of the
  `.md` will notice.
- **JSON is unpleasant to write by hand.** In practice `af-prd` writes it and
  a person steers; a person who edits by hand edits strings with escaped
  newlines. YAML as the authoring syntax over the same schema would ease
  that and adds a second encoding; I would not, since the package files are
  JSON.
- **It moves work forward.** Enumerating failures per behaviour in the PRD
  is what `af-prd` asks for already, but the schema will not let it slide.
  For a one-flag `lite` PRD that is overhead.
- **It leans toward the requirements file.** The line that keeps the two
  apart: the PRD has no EARS pattern, no check, no pseudocode, no task and
  names no test. If the behaviours start to read like criteria, the slots
  are too fine.

## Open decisions

1. **Canonical JSON with a committed render** (proposed), or Markdown that a
   tool parses into this structure? The second keeps hand-editing and makes
   the parser the weak point; the intent section shows it works for one
   section and the fourteen PRDs show it would not for the rest.
2. **Are `surfaces` in?** They are the largest addition to `prd-shape.md`.
   Without them the documentation table and rule P4 go.
3. **Do `scopes` replace the PRD phase's split**, or only seed it?
4. **Does a ready `.prd.json` skip the PRD phase**, or does the phase still
   verify it against the code? Skipping saves the most; G1 to G3 are the
   mechanical part of that verification, the rest is the adversarial review.
5. **The coverage stamp** (`x-prd`): today the generator refuses `x-` keys
   from a model. The stamp is written by the tool, which needs the model to
   say which element each criterion came from; a field of the tool's input
   schema that never reaches the file is one way.
6. **Where the commands live**: `spec --preflight` and `specr --prd` as
   above, or a command of its own.
7. **Existing PRDs** are records of sealed and active packages. Proposed:
   leave them; the format applies from the next PRD.

## Sequencing, if this goes ahead

1. The schema, `LoadPRD`, the rules P and G, and the render in `afspec`;
   `spec --preflight` and `specr --prd`.
2. `af-prd` writes it; `af-spec` and `spec` read it, with the deterministic
   copies of the table above.
3. The rules across the spec root, and the coverage stamp and its rule.

Each is one PRD of its own, written in this format from the second on.
