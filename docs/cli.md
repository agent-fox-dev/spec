# The `spec` command

```
spec [flags] <input>    a product idea → a validated specification package
```

Its companions `specr`, which renders an existing package as Markdown, `speca`,
which reports a package's state and changes it (an implementer opens a task
with `speca <spec> --task N --begin` and closes it in a commit with
`--finish --message <file>`), and `specp`, which reads and
renders a PRD document, reports its checklist and imports a Markdown PRD
into one, share this interface and
are documented in [specr.md](specr.md), [speca.md](speca.md) and
[specp.md](specp.md). `spec --help`
says so.
`specrun`, the loop that implements every open package with `/af-impl` on a
work branch, has it reviewed by a second session, reworked within
`--rework-rounds N` (`SPECRUN_REWORK_ROUNDS`, default 2), and lands it
without a model, is documented in [specrun.md](specrun.md), with its flags,
warnings and stop reasons.

`spec` turns a product idea into a complete, validated version 3 package under
`.specs/NN_name/`. It takes **exactly one positional input** and writes
**exactly one JSON object** to stdout on every program-driven path. Progress
goes to stderr, so a caller can pipe stdout straight into a parser.

Two paths are for a person and print text instead: `--version` prints the
build identity (the version, then the commit and build time when the build
set them, from the variables in `version.go`), and `-h`/`--help` or a bare invocation prints the help to
stderr. `--help` exits 0 and writes nothing to stdout. A bare invocation exits
2; when stdout is not a terminal it also writes a usage envelope, so a program
still gets one object to parse.

```sh
spec "a cache in front of the widget catalog, with a TTL"
spec ./docs/prds/widget-cache.md --architecture
spec .specs/prd/10-widget-cache.prd.json
spec https://github.com/acme/widgets/issues/42 --comment
spec - < idea.md
spec ./idea.md --dry-run
```

## The input

The argument is classified in Go before anything else happens. `--input-kind`
forces the classification instead.

| The argument is | Then it is | What is used |
|---|---|---|
| a GitHub or GitLab issue or pull/merge-request URL, a tab of one (`…/pull/42/files`) included | `issue` | the issue, its body and its comments |
| a path to a readable regular file whose name ends in `.prd.json` | `prd` | the PRD document's render (see [A PRD document](#a-prd-document)) |
| a path to any other readable regular file | `file` | the file's contents |
| `-` | `stdin` | everything piped in |
| anything else | `text` | the text itself |

A path that does not exist is text, not an error, and so is a directory. When
the text is a single line with no whitespace that looks like a path and
nothing exists there, the run says so with a `high` `input_looks_like_path`
warning; `--input-kind file` turns the same mistake into a usage error.

Input is bounded at 256 KB, cut at a line boundary with the cut marked in the
text, and reported as `input.truncated` with an `input_truncated` warning. An
issue with more comments than the forge client reads (five pages) is reported
as `input.comments_truncated`. `--context` is measured against the same bound:
input and context together over it is a usage error.

### A PRD document

A file whose name ends in `.prd.json`, or any regular file given with
`--input-kind prd`, is read as a PRD document (see [the `specp`
command](specp.md)): `input.kind` is `prd`, `input.origin` the path as given,
cleaned, and `input.bytes` the size of its render. The JSON is read whole, and
the 256 KB bound applies to the render, which is what the PRD phase reads.
`--input-kind file` reads a `*.prd.json` file as plain text; a document in a
file named otherwise is a `file` input unless `--input-kind prd` says so.

Two refusals come before any model call, the same with and without
`--preflight`, each exit 1 at stage `input`, category `input`, with nothing
written:

- a file that is not JSON, or does not validate against `prd.v1.json`, in the
  words `specp` uses: `<file> does not follow prd.v1.json (2 errors): "/sections/0/kind": …`,
  every failing value by its JSON pointer, at most twenty and then
  `and N more`;
- a document that does not pass the three must lines of its checklist, each
  failing line with what it is about:
  `the PRD document .specs/prd/10-name.prd.json is not ready to be specified: no_open_decisions: deadline, event-outcomes; run specp .specs/prd/10-name.prd.json --check for its checklist`.

A document whose `status` is `draft`, or that has none, is not refused: the run
goes on with a `prd_status_draft` warning naming it.

What the document says, the run uses:

- **The render is the input.** The PRD phase reads the document's render,
  made from the JSON in memory; a `.md` file beside the document is never
  read.
- **The intent is kept.** A PRD whose `## Intent` is not the document's intent
  text, verbatim (the empty lines around it aside), is turned back to the phase
  that wrote it (`intent_not_verbatim`), the PRD phase of every scope of a
  split and a PRD review's revision alike. The package's `prd.md` keeps the
  document's intent, and its `source` is the document's path.
- **Files.** Every `file` ref of an item or a nested item that names a regular
  file of the repository is named to the PRD phase as a file to read first,
  once each, in document order, and comes first in `result.relevant_files`,
  whatever the phase adds or leaves out. One that names nothing is left out
  with a `relevant_files_unavailable` warning naming it.
- **Specs.** Every `spec` ref is looked up by number (`9` names `09_name`) or
  by directory name, in the spec root and its `archive/`. One that names no
  package is left out with a `prd_spec_ref_unknown` warning. One that names an
  archived package is left out without a warning: that package has landed,
  and a dependency must name a package of the spec root. The package's
  `tasks.json` must depend on each of the others: a tasks submission that
  lacks one is turned back, naming the missing numbers.
- **Profile.** A document's `profile` is the package's, whatever the PRD
  phase submits; without one the phase decides.
- **Provisional decisions.** Decisions whose `state` is `provisional` are
  named to the PRD phase, by question and answer, as ones it may revisit.

#### A document's split

When the document's `split` section has at least one part and no part is
`suggested`, the PRD phase of the whole input is shown the parts, in order,
each as the package it becomes (its id with `-` as `_`), with its text, the
titles of the requirement items it covers and the parts it comes after. The
split is advice: the phase may keep, merge, divide or reorder the parts, and
must account for every one. Each scope of its `recommended_split` then names
the parts it delivers (`parts`) and, where it changes one, why (`reason`). A
submission is turned back (`invalid_parts`) when a part is in no scope, a scope
names a part the document does not have, a changed part has no reason, or a
document of two or more parts gets no split at all. A document of one part
needs no split: its one package keeps it.

A part is **kept** when exactly one scope delivers it, that scope delivers no
other part, and the scopes of the kept parts stand in the parts' order; where
moved parts break that order, the largest set of parts that keeps it is kept,
earlier parts first on a tie. Every other part is **changed**. A kept part's
scope is named after the part, whatever name the phase gave it (`--name`
still names the first package), and its package's `tasks.json` must depend on
the earlier packages of the split that deliver the parts its `after` names.

`result.parts` says what became of each part, one entry per part of the
document in its order, beside `result.split`, which lists the packages:

```json
"parts": [
  { "part": "forge-client-reads", "outcome": "kept", "scopes": ["forge_client_reads"] },
  { "part": "forge-writes", "outcome": "changed", "scopes": ["forge_issue_writes", "forge_label_writes"],
    "reason": "issue and label writes take different permissions, so each is a package" }
]
```

`reason` is present for `changed` only. The split plan keeps the parts, so a
run that resumes the split reports them as the first run decided them; a plan
made for a document is matched by its path, and an edited document resumes
with `split_plan_stale`, an edit to data the render leaves out (refs, `x-`
keys) included. Without a `split` section, with one that has no
parts, or with a `suggested` part, the work is split from the prose as for any
input and `result.parts` is absent; a `suggested` part also raises
`prd_split_suggested`. A split whose parts are all confirmed and that fails the
checklist's `split_covers` line is shown all the same, with a
`prd_split_incomplete` warning naming what the line is about.

Flags may come before or after the input.

## How a run works

Every phase reads the repository with the read-only file tools
(`read_file`, `list_files`, `find_files`, `search_files`, `file_outline`,
`find_symbol`, `find_references`) and, when the run's code-search index is
built, `code_search`. No phase has a tool that writes or a shell. The only
thing written is the package, by this program, after the phases.

The run is unattended, and the design follows from that. Nobody is waiting to
answer questions, so the **PRD phase** resolves every open question itself,
records each in a `## Design Decisions` section, and reports the ones it is
least sure of as `result.open_questions`. It also chooses the package's
profile: `lite` when the work is at most three requirements and no flow
crosses components end to end (such a package has no execution path and no
integration task), else `full`; the frontmatter records `profile: lite` and
nothing for a full package.

Then two **generation phases**, in the order the format fixes, each a fresh
conversation that sees the PRD and the artifacts before it:

1. `requirements.json` — EARS criteria, each with its check, and end-to-end
   execution paths, each with its smoke check. The phase is told the profile:
   a `lite` package writes no path and at most three requirements, a `full`
   one at least one path. It writes one check per behaviour (variants as a
   table on the owner, `same_as` on the others), a `property` check only for a
   real invariant, a smoke check that asserts the end of its path, no check of
   an artefact, and names the repository's existing tests in `pseudocode`
2. `tasks.json` — one flat list of implement tasks, each owning criteria,
   with no tests, kind or state; the integration task is derived from the
   package, not generated

The requirements phase is also told what the rules across specs (below) will ask
of its execution paths: for each spec the package depends on, at least one step
must be played by an actor that also plays a step in that spec's paths, by the
same name (case is ignored). It is shown the actors the paths of the existing
specs use and, in a split, those of the earlier packages of the run once their
requirements are written. The `dependencies` of `tasks.json` name a spec by its
number alone (`06`), never by its directory name.

Each artifact is submitted through a tool whose schema is the format's own JSON
Schema, and whose handler runs every cross-file rule decidable at that point
(`afspec.ValidateGenerationStepComplete`). A violation comes back to the model
naming the rule, and it corrects itself: the repair loop is the agent loop, and
the turn ceiling is the repair budget. One rejection names every problem at
once: the schema errors first, then the cross-file rules that fail as well (run
even when the schema does not pass), then the project audit below. The model
corrects the failing fields with `patch_<artifact>`, JSON-pointer `add`,
`remove` and `replace` operations on the submission that was turned back,
instead of writing the whole artifact again; the patched artifact is checked
exactly like a submission.

An artifact that passes every rule but has warnings on its own file is sent
back once with them: from the validator, an error outcome without a `contract`
(`missing_contract`) or a scope past the format's limits (`scope_limit`); from
the generator's own checks, vague wording such as "properly" or "as needed" in
a criterion (`vague_language`) and the four shapes of a check that let a wrong
implementation through (`check_limit_one_side`, `check_for_any_not_property`,
`check_unwanted_shared` and `checks_mostly_shared`, which [speca.md](speca.md)
describes), sent to the requirements phase, and a step or `touches` entry that
names a line of a file, such as `store.go:88` (`line_reference`), sent to the
tasks phase. None of them refuses an artifact. The generator's checks are
not the format's rules: `speca --validate` reports both, and the test-command
audit below, as `hints` beside its verdict, never in it. The model fixes what
it agrees with, or keeps the artifact with a patch of no operations; the next
submission is accepted with whatever warnings remain.

A tasks artifact, from the tasks phase or a plan revision, loses every
`depends_on` that names only the task before it in the array, which is what an
absent `depends_on` already means. Any other `depends_on`, an empty one among
them, is kept.

The PRD phase hands on what it learned reading the code as `codebase_notes`
(at most 12000 bytes): the files, the real signatures, the conventions. Every
later phase of the package is shown them, and so is each later scope's PRD
phase in a split, so the same code is not read again phase after phase.

With `--architecture` a fourth phase writes `architecture.md`; a failure
there is a `architecture_not_written` warning, not a failed run.

The package is then written — the artifacts, `progress.json` with every task
`pending`, and `spec.md`, the render — read back from disk, validated, and
activated (`draft → active`, computing the intent hash) if it validates.

Validated means the format's whole verdict, the one `speca <spec> --validate`
gives: the package's own rules (the schemas and `C1`…`C8`), then the rules
across specs (format v3 §10.3) that concern it, applied to the spec root as it
is once the package is written. They are an unknown dependency, a dependency
cycle, and a spec it depends on whose execution paths share no actor with its
own (where both packages have paths; a `lite` package is held to nothing
there). A dependency on a spec with a higher number is the warning
`cross_spec_dependency_order`: the specs are numbered in the order they are
to be implemented, a split in the order of its scopes, so a dependency names
an earlier spec ([ADR 29](adr/29-number-packages-in-implementation-order.md)). A spec that an active or sealed spec names in its `supersedes` and that was not retired is the warning `cross_spec_superseded_not_retired`, of the old spec. A package that breaks one is on disk, in `draft`, and reported as
`invalid_spec` with the rule named in `result.validation`. The actor rule is applied only here: the phase that
writes the dependencies comes after the requirements, so it could not repair it.
A spec root that cannot be read for the check fails the run at stage
`validate`, category `disk`.

### The adversarial review

Every PRD the run writes is reviewed before its package is generated, unless
`--non-adversarial` is given ([ADR 43](adr/43-review-adversarially-by-default.md)).
That happens after the PRD phase and `--name`, and before the
package number is reserved. In a split it happens for each scope in turn, after
the planned name replaces the model's. With `--non-adversarial` none of it
runs: the phases, prompts, result, summary, files and usage are those of a run
without it.

A **round** is one review and, when the review raised anything, one revision:

- **The review** (phase `prd_review`, tool `submit_prd_review`) is a fresh
  conversation. It is told to find flaws, not to approve. It is sent:
  - the PRD as it stands: its name, title, body, open questions and relevant
    files;
  - the input and `--context`;
  - the PRD phase's `codebase_notes`, labelled as the author's claims to check
    against the code;
  - the steering, the repository map and the existing specs; when the
    steering says something, the review checks the PRD against every
    directive, and a contradiction is a `steering` finding quoting the
    directive. A `steering` finding is fixed, contested or escalated, never
    declined: if a directive is wrong, the remedy is to amend the steering;
  - in a split, the split, what the earlier scopes deliver, and that another
    scope's work is not a dropped ask.

  It has the read-only file tools. It submits at most 30 findings, each with a
  `severity` (`critical`, `major` or `minor`), a `rubric` (`prd`, a flaw of the
  PRD, or `steering`, a contradiction of a directive), `section`, `flaw`,
  `evidence`, `remedy` and `reopens`. The run numbers them `R<round>-F<n>`. A
  submission is turned back when it has more than 30 findings, a finding with an
  empty field, or a rubric other than the two, or when a finding:
  - has the rubric `steering` and the severity `minor` (a steering finding is
    `critical` or `major`);
  - has the rubric `steering` and evidence that quotes no passage of the
    steering body verbatim, whitespace aside (with no steering, no finding can
    have that rubric);
  - reopens anything in round 1;
  - reopens an id no earlier round raised, or one that was not contested
    (fixed, declined, escalated or unanswered);
  - reopens a contested finding with the evidence its contest answered,
    compared with whitespace collapsed;
  - repeats a contested finding's section and flaw without naming it in
    `reopens`;
  - repeats a declined or escalated finding's section and flaw, with or without
    `reopens`: such a finding cannot be raised again.

  A flaw an earlier round fixed that the PRD still has is raised as a new
  finding, with `reopens` empty.
- **The revision** (phase `prd_revision`, tool `submit_prd_revision`) is
  another fresh conversation, sent the same as the review plus the round's
  findings by id, and the input. It answers every finding one of four ways and
  submits the complete body:
  - `fixed`: the PRD is changed to remedy it;
  - `contested`: it does not hold, with a `reason` and `counter_evidence` the
    run checks — a quote that appears in the PRD under review or the input,
    whitespace aside, or a repository path (a file or a directory) that
    exists, with what it shows;
  - `escalated`: it holds, and remedying it takes a decision a person should
    own, with the `question`, two or three `options`, the `decision` taken
    provisionally and the `reason` it is uncertain. The decision must appear
    in the revised body, whitespace aside, under `## Design Decisions` opening
    with "Provisional:", so the package stays complete; once the rounds have
    stopped, the run adds every escalation to `result.open_questions` as
    `question`, `decision` and `why_unsure`, in round order, skipping a
    question already there;
  - `declined`: it holds and is not remedied in this package, with a `reason`
    saying it is out of scope or naming the later package that carries it.
  It has no field for a finding's severity or rubric, so it cannot change
  either.
  - **What it may replace.** Open questions, relevant files and notes are
    optional: an omitted one keeps the earlier value and an empty list clears
    it. It has no field for the spec name, the title or the split, so they
    cannot change.
  - **What is turned back.** A finding with no answer or two; an id outside
    the round; a disposition other than the four; an escalation missing its
    question, its two or three options, its decision or its reason, or whose
    decision is not in the revised body; a contest with no reason, or
    whose counter-evidence is neither a quote found in the PRD or the input nor
    a path that exists (a path outside the repository does not); a decline with
    no reason; a declined `critical` finding or `steering` finding; a fixed
    answer that left the PRD unchanged; and a body or relevant file the PRD
    phase's tool would refuse (`missing_intent`, `frontmatter_in_body`,
    `invalid_relevant_files`).

A round is **clean** when its review raised no `critical` and no `major`
finding. A clean round's `minor` findings are still revised; a review that
raised nothing has no revision. The rounds go on until two consecutive rounds
are clean, or `--adversarial-rounds` rounds have run. Each
round reviews the PRD the last revision left, and every round after the first
is shown the earlier findings with their rubrics, dispositions and the fields
each answer carries.
`result.review.stop_reason` says why the rounds stopped:

- `converged`: two consecutive rounds were clean.
- `rounds_exhausted`: the allowed rounds ran without two consecutive clean
  ones.
- `incomplete`: a phase that did not finish, or the budget. It wins over the
  other two, a round that would have converged included.

With the default of one round the rounds stop as `rounds_exhausted` or
`incomplete` and never converge: one round costs what it always did, and the
result says honestly that a single review is a single sample. Converging takes
at least two rounds; `--adversarial-rounds 3` gives a PRD with one serious flaw
the room to be fixed and then reviewed clean twice.

**When a round cannot finish.** A review or revision can stop at its budget,
turns or `--phase-timeout`, on a refusal, or on a model, API or internal error.
That stops the rounds with a `high` `prd_review_incomplete` warning naming the
spec, the round, the phase and why. The package is generated from the last
complete PRD, and a failed revision's findings are `unanswered`. It never fails
the run or changes its exit code.

**The total budget.** With `--total-budget`, the spend is checked before each
review and each revision, as before every other phase. A run already at the
ceiling stops the rounds the same way.

**Interrupts.** An interrupt (Ctrl-C, SIGTERM) during a review or revision is
not such a failure. The run stops as interrupted, at stage `prd_review` or
`prd_revision` with category `aborted`.

The package is generated from the final PRD: `prd.md`, the `--comment` text,
`result.open_questions` and `result.relevant_files`, and what every later phase
is sent. In a split, the next scope's PRD phase is shown the revised PRD and
notes. The review itself is in the result only, never in the package or the
comment.

Each review and revision is a phase in the progress lines
(`scope 2 of 3 (issuex_github): reviewing the PRD (round 1 of 2)`), followed
by `the review raised 1 critical, 2 minor; the round is not clean` or
`the revision answered: 2 fixed, 1 contested`. Each one is also a
`prd_review` or `prd_revision` entry in `usage.phases[]`.

### The plan review

The plan of every package the run generates —
`requirements.json` and `tasks.json` — is reviewed after the tasks phase and
before the architecture phase and the write, unless `--non-adversarial` is
given, so `architecture.md` is written from the revised plan. It runs apart
from the PRD's review, and `--non-adversarial` turns both off: a run with it
runs only the PRD, generation and architecture phases. A dry run reviews the
plan too and writes nothing. The `af-spec` skill runs the same review in a
session, by default and skipped with its own `--non-adversarial`, with a fresh
subagent as the reviewer ([ADR 21](adr/21-review-the-plan-in-a-session-with-a-fresh-subagent.md)).

Before the first round the plan is validated in memory against the schemas
and C1 to C7. A plan that does not validate is not reviewed: a `high`
`plan_review_skipped` warning names the scope and the number of errors, no
plan phase runs, and the package is written and validated as it would be
without the flag, failing the run on the same errors. Otherwise the run
computes the **grounding facts**: for every path in every task's `touches`,
whether it exists in the repository as a file or a directory, resolved inside
the repository and looked at on the file system, not judged by a model.

The reviewer applies three written rubrics, carried in its prompt as their
questions, plus the steering, and every finding names its `rubric` and its
place in the plan by id in `section` (a task by its number, a criterion or
execution path id; anything else is turned back):

- `zero_decision` — a coder holding the package and the code would have to
  make a design choice the plan does not make: where the code goes; a name,
  signature, error, message, format or order a check asserts or another task
  relies on; a library, algorithm or data structure left open where the
  choice shows; a step that leaves the work open; two coders who could both
  follow a task and disagree on a check;
- `grounding` — the plan names what is not there: a path in `touches` that
  does not exist and nothing creates (its evidence is the grounding fact, and
  a finding naming a path the facts do not list is turned back), a symbol
  that does not exist, a claim about the code that does not hold, or a test
  command that does not run a test;
- `steering` — a contradiction of a directive, quoting it verbatim and the
  text of the plan, `critical` or `major`, never declined. With no steering
  there is nothing to check;
- `discrimination` — a check that an implementation violating its criterion
  also passes: a value asserted against one the test set itself, one side of
  a limit, one alternative of a condition, an absence with no case where the
  thing is present, a `same_as` whose check does not assert this contract, an
  exact invocation the criterion does not require, a stand-in not held to the
  real program's output, a smoke check that bypasses the production wiring.
  Every such finding carries `counterexample`, the implementation, in 1 to 300
  characters ([ADR 40](adr/40-ask-of-every-check-whether-a-wrong-implementation-passes-it.md)).

The `discrimination` rubric reads every `unwanted` criterion and every
criterion whose check is `same_as`, and of the others every one, unless the
plan holds more than 20 criteria and more than 20 others: then 20 of them,
chosen with a seed from 1 to 2^53-1 drawn once before the first round. Every
round's prompt lists the same criteria, in plan order; a finding on another
criterion is still taken. A `discrimination` finding whose `counterexample` is
empty is dropped before triage: not recorded, not numbered and counted. One
whose `counterexample` is longer than 300 characters, or whose `section` is a
task or no criterion or path of the plan, is turned back. The run sets its
severity from what it names, whatever the reviewer wrote: `critical` on an
`unwanted` criterion, `major` on any other criterion and on a path. A finding
of another rubric keeps no `counterexample`. An unresolved critical
`discrimination` finding is reported and counted, and the package is still
written and activated.

For a plan, `critical` is a plan that builds the wrong thing or whose checks
contradict its criteria; `major` a choice left to the coder that a check or
another task depends on, a path or symbol that does not exist and nothing
creates, or a contradicted directive; `minor` a choice no test or task sees,
or the wording.

The reviser submits the two artifacts whole. It may not change the PRD, the
spec id or name of either artifact, or the actors of the execution paths
(compared ignoring case), and its plan must pass the schemas and C1 to C7; a
revision that breaks either is turned back with each change or broken rule
named, until it passes.

The rounds are the PRD review's, applied to the plan unchanged: the same
`R<round>-F<n>` ids, the four dispositions and their checks, the repeat rules,
convergence on two consecutive clean rounds, the six totals, and
`--adversarial-rounds` as the limit — counted apart from the PRD's rounds.
Each round is a `plan_review` phase (tool `submit_plan_review`) and, when it
raised anything, a `plan_revision` phase (tool `submit_plan_revision`), each a
fresh conversation with the whole of every per-phase ceiling, the read-only
file tools and the code-search index. Neither is shown the input or
`--context`: the plan answers to the PRD. A revised plan passes every check
the first submission passed: the schemas, the cross-file rules, and the two
audits of the tasks (the project's own `test_commands`, and a dependency on
every package a PRD document says the work builds on). One that fails any is
turned back in the phase with all of them named.

A plan review or revision that does not finish — its budget, turns,
`--phase-timeout`, a model or API error, or a `--total-budget` already spent
before it starts — stops the rounds as `incomplete` with a `high`
`plan_review_incomplete` warning naming the scope, the round, the phase and
why. The findings of a revision that did not finish are `unanswered`, the
package is written from the last complete plan, and the run's exit code does
not change. An interrupt fails the run as aborted at `plan_review` or
`plan_revision`. Progress names each phase:
`scope 2 of 3 (widget_github): reviewing the plan (round 1 of 2)`.

### The project audit

The project's language is detected from its manifest (`go.mod`, `Cargo.toml`,
`pyproject.toml`, `package.json`, `pom.xml`, `Gemfile`, …), and a tasks
artifact whose `test_commands` names another ecosystem's runner is refused
before it is written, with the project's real commands in the message. A
repository with several manifests has each of those ecosystems. A command the
table does not know (`./scripts/ci.sh`) is left alone.

### More than one spec's worth of work

A spec is one cohesive feature. When the input is more, the PRD phase writes
the PRD for the first scope and reports the full split; `spec` then writes
**every** scope, one package per scope, each later scope getting its own PRD
phase.

The scopes are **pipelined**. Their PRD phases run one after another, each
shown the Intent, Goals and Non-goals of the scopes before it — from `prd.md`
for a package on disk, and from the PRD this run just wrote for one still
being generated. A scope's package (its three generation phases, the write,
the validation) starts as soon as its PRD exists, beside the next scope's PRD
phase, with at most `--max-parallel` packages (default 3) in flight. Package
numbers are reserved in scope order, and the result reports the packages in
plan order, whichever finishes first. A package depends only on those before
it, and is validated against them (the rules across specs), so its requirements
phase waits for the requirements phase of every package before it, to be shown
their actors, and its validation waits for those packages to settle; the phases
between still overlap, and the packages are validated in plan order
([ADR 11](adr/11-validate-a-package-against-the-spec-root.md)). `--max-parallel 1` writes the scopes one
after another, each scope's PRD waiting for the package before it. Progress
lines of a scope carry its label (`scope 2 of 4 (issuex_github): …`).

The split is recorded in the spec root as `<first_scope>.split.json` while it
is unfinished. A run that stops early leaves the plan and the packages it
wrote, and **running `spec` on the same input again resumes from the scope
that failed**. A file, PRD document or issue input is matched by where it came from; text and
stdin by content. A plan for a different input is reported
(`split_plan_foreign`) and left alone. `--dry-run` writes no plan and resumes
none.

A package's number is reserved when it is allocated, by creating its directory
under a short lock (`.spec-number.lock` in the spec root), so a concurrent run
cannot take the same number. In a split the number is also recorded in the
plan (`reserved`), and it stays the scope's when its build fails and the
directory is given back: the resumed run writes the scope under that number,
so it is still numbered before the scopes after it, some of which may have
been written meanwhile and may name it as a dependency. Only when another
package took the number in between does the scope get the next free one, with
the warning `scope_renumbered`. A package that does not validate stops nothing:
it is on disk, its errors name the rules, the later scopes are written, and
the run exits 1 with `category: "invalid_spec"`. Any other failure — a PRD or
generation phase, a `--total-budget` stop before a phase — stops
the run starting anything new; the packages already being generated finish
and are recorded in the plan. The failed scopes are marked `failed` in
`result.split`, the error names the first of them, and the next run on the
same input writes the scopes still without a package. `--total-budget` counts
the phases that have finished, so the packages of a split that are generated
at the same time can together take a run past it, each by no more than what
was left when its phase started.

## Flags

### spec's own

| Flag | Default | Effect |
|---|---|---|
| `--specs-dir` | `<dir>/.specs`, or `$AF_SPEC_DIR` | where `NN_name` packages live |
| `--name` | the model's choice | override the spec name; must match `[a-z][a-z0-9]*(_[a-z0-9]+)*`; ignored, with a warning, while resuming a split |
| `--architecture` | off | also write the optional `architecture.md` |
| `--no-activate` | off | leave a valid package in `draft` |
| `--comment` | off | post the finished PRD back to the issue the input came from; needs an issue input and a forge token (`GITHUB_TOKEN`/`GH_TOKEN` or `GITLAB_TOKEN`). An invalid package's PRD is not posted |
| `--max-parallel` | 3 | how many packages of a split are generated at once, beside the next scope's PRD phase; `1` writes the scopes one after another; less is a usage error |
| `--non-adversarial` | off | skip both adversarial reviews, which every run otherwise does: the review of every PRD the run writes before its package is generated (see [the adversarial review](#the-adversarial-review)), and the review of the plan of every package — its requirements with their checks, and its tasks — after the tasks phase and before the architecture phase and the write (see [the plan review](#the-plan-review)). In each, a fresh agent looks for the flaws and another revises the artifact to answer them |
| `--adversarial-rounds` | 1 | the most rounds of each review the run does, the PRD's and the plan's counted separately, 1 to 5; a review stops once two consecutive rounds raise nothing `critical` or `major`. With both reviews and `3`, a package may run up to twelve review and revision phases. A value outside 1 to 5 (an explicit `0` included), or the flag with `--non-adversarial`, is a usage error; a non-integer is refused by the flag parser |

### The model and the ceilings

| Flag | Default | Effect |
|---|---|---|
| `--dir` | `.` | the repository to work in; the file tools cannot reach outside it |
| `--model` | `$AF_MODEL`, else `$AGENTKIT_MODEL`, else `STANDARD` | a tier (`SIMPLE`, `STANDARD`, `ADVANCED`) or a model id from AgentKit's catalog (an `anthropic/` prefix is accepted). An id the catalog does not list is refused, since it would have no price and no budget could stop it |
| `--effort` | `$AF_MODEL_EFFORT`, else each phase's tier effort | `off`, `low`, `medium`, `high`, `xhigh`, `max`, for every phase. An effort a phase's model does not take is lowered to the highest it does, with an `effort_clamped` warning naming the phases |
| `--phase-model` | none | `PHASE=MODEL[:EFFORT]`, repeatable: run one phase — `prd`, `prd_review`, `prd_revision`, `requirements`, `tasks`, `plan_review`, `plan_revision` or `architecture` — on another model (a tier or a catalog id) and, when given, effort. Without an effort the phase takes `--effort`, else the tier's effort for that phase, else none. A later value for the same phase wins. A phase or effort that does not exist is a usage error; an unknown model is a `model` failure |
| `--max-turns` | 60 | per-phase turn ceiling, also the repair budget |
| `--max-tokens` | 65536 | the output token cap of one model response in every phase. The model's thinking is spent from the same cap as its reply, so a phase on a high effort can use it up before it calls its submit tool; that fails as `no_result`, and this is the flag to raise. The model's own output ceiling still applies, so a larger value than it allows is lowered to it. Not `specr --max-tokens`, which is a render budget |
| `--budget` | 5.00 | per-phase spend ceiling, in dollars |
| `--phase-timeout` | none | wall-clock ceiling on one phase |
| `--total-budget` | none | ceiling on the whole run, across every phase. No phase starts once the run has spent it, and a phase that starts may spend what is left of it at most, where that is less than `--budget`. A stop is an error at stage `budget` with `fix_hint.flag` `--total-budget`: a split keeps its plan and the packages already written, and the next run on the same input continues; an input that does not split writes no package. Without `--non-adversarial` it stops the review rounds rather than the run, and `architecture.md` is left out with an `architecture_not_written` warning. The spend counted is that of the phases that have finished, so packages generated at the same time (`--max-parallel`) can together exceed it |
| `--repo-map-tokens` | 6000 | token budget of the repository map (tracked files and their top-level declarations) in every phase's prompt; `0` disables it. A map that cannot be built is a `repo_map_build_failed` warning |
| `--trust-project` | off | admit the repository's `AGENTS.md` and `CLAUDE.md` into every phase's system prompt. `.specs/steering.md` is always given to the phases |
| `--context` | none | additional context, repeatable; each value is one paragraph of a labelled block shown beside the input |

A tier chooses a model and an effort per phase. The PRD and the requirements
are where a spec's judgment is made, what each criterion demands and how it
is checked; the tasks and the architecture turn them into structure the
validator checks, and every turn of a phase pays for its effort, the turns
that only read a file included. So the later phases run lower:

| Tier | `prd` | `requirements`, `plan_review`, `plan_revision` | `tasks`, `architecture` |
|---|---|---|---|
| `SIMPLE` | `claude-sonnet-5-5` `medium` | `claude-sonnet-5-5` `medium` | `claude-sonnet-5-5` `low` |
| `STANDARD` | `claude-sonnet-5-5` `high` | `claude-sonnet-5-5` `high` | `claude-sonnet-5-5` `medium` |
| `ADVANCED` | `claude-opus-5-5` `xhigh` | `claude-opus-5-5` `high` | `claude-sonnet-5-5` `high` |

`prd_review` and `prd_revision` run on the `prd` column: judging a PRD takes
the judgment writing one does. A `--phase-model prd=…` does not move them;
`--phase-model prd_review=…` does. They are listed in `model.phases`, the
`--phase-model` help and `effort_clamped` whether or not `--non-adversarial` is given,
since those describe the resolved plan. `plan_review` and `plan_revision`
run on the `requirements` column, which each tier names for them explicitly:
judging a plan takes the judgment writing its requirements does.

A model id given to `--model` runs every phase, at `--effort` or none. To run
everything at one effort, give `--effort`; to change one phase, give
`--phase-model`:

```sh
spec ./idea.md --model ADVANCED --phase-model tasks=claude-haiku-4-5:medium
spec ./idea.md --phase-model prd=ADVANCED      # STANDARD, with the PRD on ADVANCED's
```

### The run

| Flag | Default | Effect |
|---|---|---|
| `--input-kind` | guess | force the input's classification: `file`, `prd`, `text`, `issue` or `stdin`; a mismatch is a usage error raised before anything is read or fetched, except that a regular file given as `prd` is read, and one that is not a PRD document is refused at stage `input`, exit 1 |
| `--dry-run` | off | write nothing to disk or to a forge: no package, no plan, no comment. The phases still run and the package that would have been written is reported, its `spec_package` artifact marked `"dry_run": true` |
| `--preflight` | off | run every check that would refuse the run, then stop before any model phase (see below) |
| `--detail` | `summary` | `summary` prints the trimmed `result`, `full` everything computed |
| `--output` | none | also write the envelope stdout gets to this file, atomically and before stdout; relative to the working directory. `-` and a directory are usage errors; a failed write is an `output_not_written` warning |
| `--verbose` | off | trace tool calls, turns, phase ceilings and any response cut off at the output token limit on stderr |
| `--quiet` | off | print nothing on stderr |
| `--show-text` | off | stream the model's prose to stderr |
| `--version` | | print the build identity and exit |

A negative `--budget`, `--total-budget`, `--max-turns`, `--max-tokens`,
`--phase-timeout` or `--repo-map-tokens` is a usage error.

## Preflight (`--preflight`)

`--preflight` performs every check the ordinary run makes before its first
model call — flag combinations, `--dir`, the input (classified and fetched),
the model, its credential, `--name`, `--comment`'s preconditions, the schemas,
and any split plan to resume — reports them, and stops. A run that would be
refused is refused identically, with the same stage, category, message and
exit code. One whose checks pass exits 0 with `result.stage` `preflight`,
`result.preflight` (one `{check, ok, detail}` per check, including the
informational `symbol_backend`, `code_search_index` and `phase_models` — the
model and effort each phase will run on, e.g.
`prd claude-opus-5-5/xhigh; requirements claude-opus-5-5/high; …`, and for a
PRD document that passes its must lines `prd_document`, with its path as the
detail) and `result.estimate`:

```json
"estimate": {
  "phases": 3,
  "max_turns_per_phase": 60,
  "max_budget_per_phase_usd": 5,
  "max_total_usd": 15
}
```

`phases` is the PRD phase plus one per generation step, plus one with
`--architecture`, plus two per allowed round for the PRD's review and two more
per allowed round for the plan's, for the next package, unless
`--non-adversarial` is given; when a split is being resumed, that figure times the scopes still to
write. `spec --preflight` therefore reports 7,
`spec --preflight --adversarial-rounds 3` reports 15 and
`spec --preflight --non-adversarial` reports 3. A split a not-yet-written PRD calls for is the model's decision, so
the package count is a lower bound; the review rounds can stop early, so their
count is an upper bound. Unless `--non-adversarial` is given, `phase_models` lists
`prd_review` and `prd_revision` right after `prd`, and
`plan_review` and `plan_revision` right after `tasks`.

## The output

```jsonc
{
  "tool": "spec",
  "version": "v0.3.0",
  "ok": true,
  "status": "done",
  "exit_code": 0,
  "summary": "spec: wrote .specs/07_widget_cache; 2 open questions",
  "warnings": [ { "code": "project_language_unknown", "severity": "low", "stage": "preflight", "message": "…" } ],
  "result": { /* see below */ },
  "artifacts": [ { "kind": "spec_package", "path": ".specs/07_widget_cache", "id": "07", "valid": true } ],
  "side_effects": [ { "action": "comment", "kind": "prd", "target": "acme/widgets#42", "url": "…", "ok": true } ],
  "next": [ { "tool": "impl", "input": ".specs/07_widget_cache", "flags": [], "why": "the package validates and is ready to implement" } ],
  "input": { "kind": "issue", "origin": "https://github.com/acme/widgets/issues/42", "bytes": 3184 },
  "model": { "spec": "STANDARD", "id": "claude-sonnet-5-5", "effort": "high",
             "phases": { "prd": { "id": "claude-sonnet-5-5", "effort": "high" },
                         "tasks": { "id": "claude-sonnet-5-5", "effort": "medium" }, … } },
  "usage": { "input_tokens": 48211, "output_tokens": 31004, "cache_read_tokens": 212000,
             "cache_creation_tokens": 18400, "cost_usd": 1.19, "turns": 23,
             "phases": [ { "name": "prd", "scope": "widget_cache", "model": "claude-sonnet-5-5", "effort": "high",
                           "turns": 9, "stop_reason": "tool_terminate", … } ] },
  "duration_ms": 214003,
  "started_at": "2026-10-13T13:20:30Z"
}
```

`ok` is the one field a caller has to read: true only when the whole job was
done, never beside a non-zero `exit_code` or an `error`. `status` is derived
from the exit code. `summary` is one sentence of at most 200 characters, with a
clause counting high-severity warnings on a success. Unless
`--non-adversarial` is given it also counts the reviews of every package, after the open questions:
`spec: wrote .specs/07_widget_cache; 2 open questions; review: 2 rounds, 9 findings (1 steering), 7 fixed`
(`review: 1 round, 0 findings` when nothing was found; the parenthesis counts
the findings with the rubric `steering`, and is left out when there are none).
A clause counts the plan reviews the same way, after
it: `plan review: 2 rounds, 5 findings, 4 fixed`.

`usage.input_tokens` is net of the prompt cache; the cache figures are what
make it agree with `cost_usd`. Each phase in `usage.phases[]` carries the same
figures, its `scope` (the spec it worked on), the `model` and `effort` it ran
on, `tool_calls` and `tool_errors` by tool. `model.id` and `model.effort` are
what `--model` resolved to; `model.phases` is what each phase was given. Five or more failed tool calls in one phase raise a `tool_errors`
warning.

`artifacts` lists one `spec_package` per package written (and a `comment` per
PRD posted), built from facts the program holds, never from the model's
account. `side_effects` lists every write to a forge. `next` suggests `impl`
(agent-fox's implementation tool) on every package that validates, in split
order, and `spec` again on the same input while a split is unfinished; an
input that was raw text or stdin is named `<same input>`.

### Reading it from Go

The shape of this object is a public Go package,
[`envelope`](api.md#envelope), which depends on the standard library only.
`envelope.DecodeSpec` reads what `spec` wrote into `envelope.SpecEnvelope`,
and the command builds its output from the same types, so a program that
decodes with them cannot drift from it:

```go
env, err := envelope.DecodeSpec(stdout)
if err != nil {
    return err // not an envelope
}
if !env.OK {
    return env.Error // an *envelope.ErrorInfo; it is an error
}
for _, p := range append([]envelope.Package{env.Result.Package}, env.Result.FollowOnSpecs...) {
    fmt.Println(p.SpecDir, p.Validation.Valid, len(p.OpenQuestions))
}
```

The result of `--detail summary` decodes into the same `envelope.SpecResult`,
with the fields the summary leaves out zero; `Detail` says which view it was.

### `error`

Present exactly when `ok` is false:

```jsonc
"error": { "stage": "requirements", "category": "budget",
           "message": "…", "retryable": false, "resumable": false,
           "fix_hint": { "flag": "--budget", "current": 5, "suggest": 10 } }
```

`stage` names the step: `usage`, `input`, `preflight`, `prd`, `prd_review`,
`prd_revision` (an interrupt during the review), `plan`, `requirements`, `tasks`, `scaffold`, `write`, `validate`,
`budget`. `resumable` is true while an unfinished split plan exists (never at
stage `preflight`). `fix_hint` names a mechanical remedy where one is known: the
flag to raise for a ceiling, the environment variables for a missing
credential, the tiers for an unknown model.

A run that fails while it generates a package (stage `requirements` or
`tasks`) has written nothing: the package directory is removed.
Its `result` keeps what the PRD phase decided (`spec_id`, `spec_name`, `title`,
`open_questions`) and claims no package: `spec_dir` and `status` are empty,
`artifacts` is `[]`, there is no `spec_package` entry in the envelope's
`artifacts`, and `summary` is the error. A failure after the package is
written, such as `invalid_spec`, still names the package on disk.

| Category | Means | `retryable` |
|---|---|---|
| `usage` | the invocation was wrong; nothing was fetched or written | no |
| `input` | the input could not be read (a private issue, an unreadable file) | no |
| `auth` | no credential for the model, or for the forge under `--comment` | no |
| `model` | the model could not be resolved | no |
| `api` | a provider or transport failure | yes |
| `budget`, `max_turns` | a phase stopped at its ceiling | no |
| `aborted` | cancelled (Ctrl-C) or past `--phase-timeout` | yes |
| `refusal` | the model declined the request | no |
| `no_result` | a phase ended without an accepted submission; the message says why and what to change: a ceiling to raise, or, when a response hit the output token limit while the model was still thinking, `--max-tokens` to raise or the effort to lower | no |
| `disk` | the filesystem refused a write | no |
| `invalid_spec` | the package was written and does not validate, by its own rules or by those across specs | no |
| `internal` | a bug in spec | no |

### Exit codes

| Code | `status` | Meaning |
|---|---|---|
| `0` | `done` | a valid package was written |
| `1` | `failed` | failed; the stage is named. An `invalid_spec` failure still leaves the package on disk; a split that stopped early keeps its plan to resume from |
| `2` | `usage` | usage error — nothing was fetched, nothing was written |

### `result`

`result` describes the first package this run wrote: `spec_dir`, `spec_id`,
`spec_name`, `title`, `status`, `source`, the `artifacts` written (`prd.md`,
`requirements.json`, `tasks.json`, `architecture.md` with `--architecture`,
and `progress.json` and `spec.md`, the progress and the render, which every
save writes beside them; a dry run lists neither of the last two), the counts
(`requirements`, `criteria`, `execution_paths`, `tasks`; the integration task,
which is derived, is not counted), and:

- `validation` — the format's verdict, every error naming its rule (`C1`…`C8`,
  `json_schema`, `completeness`, and across specs `cross_spec_unknown_dependency`,
  `cross_spec_cycle`, `cross_spec_actor`), and every warning naming its own
  (`cross_spec_dependency_order` and `cross_spec_superseded_not_retired` among them)
- `traceability` — derived, never stored: `criteria_covered`,
  `criteria_uncovered`, `paths_covered`, `paths_uncovered`, `criteria_unowned`
- `open_questions` — the decisions made under uncertainty
- `relevant_files` — the files the PRD phase pointed the later phases at
- `comment_url` — the PRD comment, under `--comment`
- `review` — the PRD's review: `rounds_run`, `rounds_allowed`,
  `stop_reason`, the six totals `findings_count`, `fixed_count`,
  `contested_count`, `escalated_count`, `declined_count` and
  `unanswered_count` (derived from the rounds, the first the sum of the other
  five), and `rounds`, each `{round, clean, findings}`. A finding has `id`,
  `severity`, `rubric` (`prd` or `steering`), `section`, `flaw`, `evidence`,
  `remedy`, `reopens` (when it has one) and `disposition` — `fixed`,
  `contested`, `escalated`, `declined` or `unanswered` — with the fields that
  answer carries: `reason` and `counter_evidence` for a contest; `question`,
  `options`, `decision` and `reason` for an escalation; `reason` for a decline;
  none for `fixed` or `unanswered`. Absent with `--non-adversarial`
- `plan_review` — the plan's review, in the same
  shape as `review`, its findings' `rubric` being `zero_decision`,
  `grounding`, `steering` or `discrimination`, and a `discrimination` finding
  carrying `counterexample`. A round has `dropped`, the findings it dropped
  for want of a counterexample; the review has `dropped_count`, their sum,
  `discrimination_seed`, the seed the rubric's 20 criteria were chosen with,
  and `discrimination_critical_unresolved_count`, the critical
  `discrimination` findings answered `escalated` or `unanswered`. Each of
  these is left out when it is 0 or absent. Absent with
  `--non-adversarial`, and from a package whose plan did not validate and so
  was not reviewed

When the input was more than one spec's worth of work: `follow_on_specs` (the
further packages, each with the same fields), `split` (every scope with its
`status`: `done`, `invalid`, `failed` or `pending`, and for the packages this
run wrote `valid`, `error_count`, `open_questions_count`, `trace_gaps`) and
`split_plan` (present only while the split is unfinished). When the input was
a PRD document whose split seeded the run: `parts` (see [a document's
split](#a-documents-split)).

Under `--detail summary` (the default) `result` keeps `spec_dir`, `spec_id`,
`spec_name`, `status`, `artifacts`, `validation` without its warnings,
`traceability`, `open_questions`, `review` without its `rounds`, `split`, `parts`, and on a `--preflight` run `stage`,
`preflight` and `estimate`. `result.detail` says which view was printed.

### Warning codes

| Code | Severity | Stage |
|---|---|---|
| `input_truncated` | high | input |
| `input_looks_like_path` | high | input |
| `prd_status_draft` | low | input |
| `comments_unreadable` | low | input |
| `comments_truncated` | low | input |
| `effort_clamped` | low | preflight |
| `code_search_unavailable` | low | preflight |
| `specs_dir_unreadable` | low | preflight |
| `project_language_unknown` | low | preflight |
| `steering_malformed` | high | preflight |
| `name_flag_ignored` | low | usage |
| `repo_map_build_failed` | low | repo_map |
| `scope_renamed` | low | prd |
| `scope_renumbered` | high | scaffold |
| `scope_count_mismatch` | low | prd |
| `relevant_files_unavailable` | low | prd |
| `prd_spec_ref_unknown` | low | prd |
| `prd_split_suggested` | low | prd |
| `prd_split_incomplete` | low | prd |
| `tool_errors` | low | phase |
| `split_plan_foreign` | low | split |
| `split_plan_unreadable` | low | split |
| `split_plan_stale` | high | split |
| `split_plan_update_failed` | high | split |
| `split_plan_not_removed` | low | split |
| `architecture_not_written` | low | write |
| `activation_failed` | high | activate |
| `comment_not_posted` | low | report |
| `output_not_written` | low | emit |
| `prd_review_incomplete` | high | prd_review |
| `plan_review_skipped` | high | plan_review |
| `plan_review_incomplete` | high | plan_review |

`steering_malformed` is raised once, before the first model call, when the spec
root's `steering.md` opens with frontmatter that breaks one of its rules
([configuration.md](configuration.md#the-steering)); the message names every
rule broken. The run goes on: every phase is given the directives, no version
is named, and the packages it writes record no `steering_version`. It changes
no exit code.

## What changed from agent-fox's `spec`

The command was moved here from agent-fox, where it shared a shell with
`triage`, `fix` and `impl`. The pipeline, its flags, its result and its exit
codes are the same. What a single command did not need was left behind:
`--schema` and its self-description document, the events file and
`--emit-events`, the report file and `--report-file`, `schema_version`,
`session_id`, `timings`, `x-trust` and `untrusted_fields`, and `--vendor` (the
tiers resolve to Claude models only). `--effort` lost `minimal`, which AgentKit
no longer sends. [ADR 01](adr/01-run-the-spec-command-on-the-agentkit-driver.md)
records the decision.
