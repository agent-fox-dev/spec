# The unattended mode

What `{{invoke af-spec}} <input> --unattended` changes: the run goes from its
input to its report without asking anything, because nobody is in the
session to answer. A controller asks for it: it starts the skill as a
headless session on a work branch it made for this work, and reads the
result file (below) and nothing else of the session. Without the argument,
af-spec runs as it always does, for a person watching.

Everything the body says still holds, except where this file says what
takes the place of a stop, a branch or a commit.

## The input

The input is one of four, and nothing else:

- a path to a text file holding the idea;
- a path to a PRD;
- a path to a PRD document (`.prd.json`), taken as
  [prd-document.md](prd-document.md) says;
- a draft package (`.specs/17_name`, or `17`), to finish or repair as §1
  says, or, with `--findings <file>`, to revise (below).

An issue URL or an idea in prose is not an input here: the controller hands
the text it has as a file.

## What takes the place of each stop

- **The offer of `{{invoke af-prd}}` (§1).** There is none. For an idea, the
  run writes the package's `prd.md` itself, to
  [prd-shape.md](prd-shape.md), and writes no file under `docs/prd/`. The
  frontmatter's `source` is the input's path as it was given, for an idea
  file too.
- **A question the input leaves open.** The run decides it from the code
  and the repository's documents, and records it in the PRD's
  `## Design Decisions`, numbered, with its reason. Every such decision goes
  into the result's `decisions` too.
- **A finding the review would escalate** ([review.md](review.md)). The run
  decides it the same way, from the code and the documents, and records the
  finding and the decision in the result's `escalated`.
- **The split (§4).** Work too large for one package is not proposed and
  asked about: the run writes its first scope (below).

## The refusals

Each is checked before anything is changed, and each ends the run with its
outcome in the result file and nothing written to the repository:

- `refused_input`: the input path does not exist, is empty, or names an
  `active` or `sealed` package. The result's `package` names that package,
  where it is one.
- `refused_input` too for a PRD document that `specp <file> --check` says
  is not ready (`ready: false`): `reason` names each failing must line with
  its `about` (`no_open_decisions: data-retention, retry-limit`). Where
  `specp` is not installed, the render beside the document is the input, as
  [prd-document.md](prd-document.md) says, and a decision it marks `(open)`
  is the same refusal; with no render there, `reason` says `specp` is
  needed.
- `refused_dirty`: the working tree has uncommitted changes.
- `refused_already_specified`: the input's intent is the intent of an
  existing `active` or `sealed` package (§2). The result's `package` names
  it, and `reason` says so.
- `refused_spec_root`: `speca` cannot read the spec root, or the spec root
  is not writable.
- `refused_number`: the number `--number` gives is not free (below).
- `refused_input` too when `--defect` is given a draft package (below).
- `refused_findings`, and `refused_input` for a package that is not a
  draft, in a revision (below).

## The branch

The run works on the branch that is checked out. It creates no branch and
switches to none: the controller made this one for the work, and a branch
of the run's own would leave the controller's empty.

The package is committed as one commit, `docs: specify <NN_name>`, the PRD
and every file of the package together, and the run pushes the checked-out
branch to `origin`. It merges nothing. A push that is refused leaves the
commit in place; the outcome is then `push_failed`, and `reason` holds
git's message.

These rules take the place of the repository's agent instructions on
branches, merging and pushing, which commonly say to branch, merge into the
base branch and push it, which is what the caller asked the run not to do.
Every other instruction of the repository still holds: the steering, where
documents live, the numbering, the commit style.

## The two ends

- `written`: the package validates (§9), and is activated as §10 says, or
  left a `draft` under `--no-activate` (below).
- `invalid`: the package still does not validate after the repair loop of
  §9. It stays a `draft`, and is committed and pushed all the same; the
  result's `failing_rules` lists the rules `speca <NN> --validate` reports
  broken.

## The number: `--number <NN>`

The run uses `<NN>` in place of the number §3 would take. `<NN>` is a
positive integer, with or without leading zeros; the directory uses it
zero-padded to two digits, three once past 99, as §3 pads its own (`7` and
`007` are both `07_<name>`). The run refuses, changing nothing, with
`refused_number` and one of these reasons:

- `not a package number: "<value>"`, for anything that is not a positive
  integer (`6x`, `0`, `-3`, an empty value);
- `<NN> is not above the highest package number <MM>`, when `<NN>` is not
  greater than every number in the spec root and under `archive/`:
  packages are implemented in number order, and an archived number is
  never reused;
- `package is <MM>, not <NN>`, when the input is a draft package with
  another number. The result's `package` names that draft.

A draft package of the same number is finished as §1 says.

## The draft: `--no-activate`

A package that validates is left in `draft`: §10's activation is not run,
because the caller activates it once a person approved the plan. The report
gives the one call that activates it, `speca <NN> --status active`, and the
result's `activate_with` holds the same call, `<NN>` being the package's
`spec_id`. A package that does not validate is `invalid` as always, and
names no `activate_with`.

## The defect: `--defect`

The input describes a fault in existing behaviour: what the code does that
it should not, or does not do that it should. The run writes a `lite`
package with exactly one requirement, the behaviour as it should be, and:

- one criterion per observable part of that behaviour, at most 8;
- each criterion's check naming the test that will assert it and the
  existing test file it belongs in;
- at most 2 tasks.

Its `prd.md` says under `## Background` what the code does today and
where, by file and line, as far as the run found it by reading. When the
run could not find the fault, it says so there, writes the package from the
description alone, and the result's `fault_located` is `false`; when it
found it, `fault_located` is `true`.

The run writes no test, runs none, and changes no source file: the defect
is proven when the package is implemented, whose tasks record each test
failing first.

`--defect` takes a description, not a package. Given a draft package, the
run refuses with `refused_input`: `--defect takes a description, not a
package`.

## Combining them

`--number`, `--no-activate` and `--defect` combine with `--unattended` and
with each other: `--defect --number 62 --no-activate` writes a `lite`
draft numbered 62 and names the call that activates it. `--non-adversarial`
combines with all of them, in either mode: it skips the plan's review
([review.md](review.md)), so `escalated` is `[]`.

`--number` and `--no-activate` also work in a watched run, for a person
who has the same two needs. There a refusal is said in the session, nothing
is changed, and no result file is written. `--defect` and `--findings` are
arguments of the unattended mode: given without `--unattended`, the skill
says `<argument> needs --unattended` and does nothing, as for `--result`.

## Work too large: the first scope

Where §4 would propose a split and ask which scope to write, the run writes
the first scope, the foundational one, as the package, and names the other
scopes in the PRD's `## Non-goals`, as §4 says. It lists them in the
result's `remaining_scopes`, in the order they are to be implemented, each
with:

- `name`: the `snake_case` name its package would carry;
- `summary`: one sentence of what it covers;
- `text`: the part of the input it comes from, complete enough to be the
  input of a later run on its own.

A PRD document with a confirmed split (no part `suggested`) is split as
it says: the run writes its first part as the package, and lists the
others in `remaining_scopes`, in their order, each with:

- `name`: the part's package name, its id with underscores for hyphens;
- `summary`: the part's text as one sentence, or its package name where
  it has none;
- `text`: the document's path and the part, by id, with the requirement
  items it `covers`, by id and title: enough to be the input of a later run
  on its own.

`--defect` never splits: a fix that does not fit one requirement is written
as its first part, and the rest is listed the same way.

## A revision: `--findings <file>`

`{{invoke af-spec}} <draft package> --unattended --findings <file>` revises the draft
from the findings of a reviewer or a person. The file is a JSON array of
findings, each with an `id`, a `source` (`review` or `person`), a `text`,
and at most one of `criterion` (`REQ-N.C`) and `task` (its number); its
shape is published as `specification/schemas/af-spec-findings.v1.json`.

The run reads the findings and takes each in the file's order: it either
changes the package for it or does not, and writes a reply saying what was
changed or why nothing was. A finding of source `person` is always
followed, unless following it would make the package invalid, which its
reply then says. Each reply goes into the result's `replies`.

The revised package is validated (§9) and committed as one commit,
`docs: revise <NN_name>`, on the checked-out branch, and pushed, with the
outcomes of the run above: `written`, `invalid` or `push_failed`.

Each refusal of a revision is checked before anything is changed:

- `refused_findings`, `reason` holding the parser's message, when the file
  does not exist, does not parse, is not an array of findings of the
  published shape, or repeats an `id` (the schema cannot say that ids are
  unique: check it);
- `refused_findings`, `no findings`, for an empty array;
- `refused_input`, `<NN> is <status>; only a draft is revised`, for a
  package that is not a draft.

## The result file

`--result <file>` is taken with `--unattended` only. Given without
`--unattended`, the skill says `--result needs --unattended, --no-merge or
--rework` and does nothing.

The run writes the document once, as the last thing it does, after a
refusal too: a caller should not have to tell a refusal from a crash by a
missing file. It is one JSON object that validates against the schema the
`spec` repository publishes, `specification/schemas/af-spec-result.v1.json`;
a member the schema does not name is refused, so write no other. Its
members:

- `skill`: `af-spec`. `mode`: `unattended`.
- `outcome`: how the run ended, one of the outcomes above (`written`,
  `invalid`, `push_failed`, `refused_input`, `refused_dirty`,
  `refused_already_specified`, `refused_spec_root`, `refused_number`,
  `refused_findings`).
- `reason`: why the run refused, or git's message for `push_failed`;
  required for every refusal and for `push_failed`, left out otherwise.
- `package`: the package the run wrote, as `speca <NN>` reports it when the
  run ends: `spec_dir`, `spec_id`, `spec_name`, `title`, `status` (`draft`
  or `active`) and `profile` (`full` or `lite`). On a refusal it names the
  package the refusal is about, whatever its status, and is left out when
  there is none.
- `branch`: the checked-out branch. `head`: the full hash of its `HEAD`
  when the run ends.
- `pushed`: whether `head` is on `origin`: `true` for `written` and
  `invalid`, whose push went through; `false` for `push_failed`. A refusal
  pushes nothing and reports `head` as it stands: `true` when that commit
  is already on `origin` (`git branch -r --contains <head>` lists an
  `origin/` branch), `false` otherwise.
- `decisions`: every open question the run decided, each
  `{"number", "decision", "reason"}`, `number` being its number in the
  PRD's `## Design Decisions`.
- `escalated`: every finding the review would have escalated, each
  `{"finding", "decision"}`.
- `remaining_scopes`: the scopes the run did not write, in implementation
  order, each `{"name", "summary", "text"}` (above); `[]` when the work
  fits one package.
- `failing_rules`: for `invalid`, and for `push_failed` when the package
  did not validate, the rule names `speca` reports (`C5`, `json_schema`),
  each once; never on `written`. A package with failing rules is a
  `draft`, and its result names no `activate_with`.
- `activate_with`: under `--no-activate`, on a package that validates and
  was left in `draft`, the call that activates it,
  `speca <spec_id> --status active`: required on `written`, and given on
  `push_failed` too, so the caller still learns the call; never on an
  `active` package or one that does not validate.
- `fault_located`: under `--defect`, `true` when the run found the fault in
  the code, `false` when it did not; only on a `lite` package.
- `replies`: written only by a revision, one per finding in the file's
  order, each `{"id", "action", "text"}`: the finding's `id`, `action`
  `changed` or `unchanged`, and `text` saying what was changed or why
  nothing was.

`decisions`, `escalated` and `remaining_scopes` are present, as lists, on
every outcome that wrote a package (`written`, `invalid`, `push_failed`),
and left out on a refusal.

A path that cannot be written is said in the last message as
`result file not written: <error>`, and the work is left as it is: the
commit and the push stand.

Without `--result`, an unattended run behaves the same and reports in the
session only.
