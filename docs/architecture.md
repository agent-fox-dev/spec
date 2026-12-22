# Architecture

This repository holds the agent-fox specification format, its reference
implementation (the `afspec` Go library), the `spec` command, which turns a
product idea into a package of that format, the `specr` command, which
renders a package as Markdown, and the `speca` command, which reports a
package's state. It is one Go module, `github.com/agent-fox-dev/spec`.

## Layout

```
specification/              # The format (no production code)
  spec-format-v3.md         #   The current format reference
  spec-format-v2.md         #   Version 2, superseded, kept for reference
  spec-format.md            #   Version 1.3, kept for reference
  schemas/                  #   Canonical JSON Schemas, v1, v2 and v3, and those of specrun's ledger and run.json
                            #   and of af-spec's result and findings files (af-spec-result.v1.json,
                            #   af-spec-findings.v1.json) and af-impl's result and findings files
                            #   (af-impl-result.v1.json, af-impl-findings.v1.json), with their tests;
                            #   the Go package schemas embeds them (FS), which specrun validates against
afspec/                     # The reference library, package afspec
  schemas/                  #   Embedded copies of the v3 schemas
  testdata/                 #   Spec package fixtures for the tests
envelope/                   # The commands' JSON output as Go types (stdlib only)
cmd/spec/                   # The spec command: flags, help, the entry point
cmd/specr/                  # The specr command: a package rendered as Markdown
cmd/speca/                  # The speca command: a package's state, its verdict, the list, the gate
cmd/specp/                  # The specp command: a PRD document read, rendered as Markdown, checked; a Markdown PRD imported
prddoc/                     # A PRD document (NN-name.prd.json): load against prd.v1.json, render, check, import from Markdown
  schemas/                  #   The embedded copy of prd.v1.json
cmd/specrun/                # The specrun command: the implementation loop
specgen/                    # The generation pipeline: phases, prompts, review, split
  templates/                #   The prompts, as Markdown, embedded
skills/                     # The af-* skills, one source for six agents
  af-prd/SKILL.md           #   A skill: the frontmatter and the body
  af-prd/references/        #   The files only that skill links
  _shared/references/       #   The files more than one skill links
internal/
  agentrun/                 #   One model phase on the AgentKit driver
  cli/                      #   The shell: input, envelope, flags, progress
  codeindex/                #   The run's code-search index, linked by cmd/spec alone
  compactjson/              #   One-line JSON without HTML escaping, for envelope and internal/cli
  evidence/                 #   speca's evidence runner: a package's tests through evidence_tests or go test, its mutants through mutation_tests
  gate/                     #   speca's gate: run linter and all_tests, record and reuse a pass
  pathcmp/                  #   Whether two paths are one directory, for afspec and specpkg
  project/                  #   Language detection, the test-command audit, steering
  authoring/                #   The authoring hints: vague words, line references, foreign test commands
  repomap/                  #   The token-budgeted repository map
  scopedrender/             #   A task's scoped render, shared by specr --task and speca --begin
  skillgen/                 #   The skill render behind the make targets
  specpkg/                  #   What the commands share about a package on disk
  specrun/                  #   The loop: the next package, the work branch, the implement, review and rework
                            #   sessions, the landing, the issues, state, ledger
examples/                   # Programs using afspec: create, validate, work through tasks
docs/                       # Repository documentation
.specs/                     # Spec packages for work on this repository
```

Tests sit next to the code they test, as `*_test.go` files.
`make doc` writes the Go package reference of the public packages to
`docs/generated/`, which is committed so an agent can orient itself with it.

## The format and the library

`specification/` defines the format; `afspec` implements it. A change to the
format lands in both in the same change.

### The schema copies

`afspec` embeds its schemas with `//go:embed schemas/*.json`, and an embed
pattern cannot reach outside the package directory, so `afspec/schemas/` holds
copies of the four v3 files in `specification/schemas/` (the PRD frontmatter,
`requirements.json`, `tasks.json` and `progress.json`). The two sets must be
byte-identical. To change a schema:

1. Edit it in `specification/schemas/` and update the format reference.
2. Copy it over the file of the same name in `afspec/schemas/`.
3. Run `make json-gen` to regenerate `requirements.v3.go`, `tasks.v3.go`,
   `progress.v3.go` and `prd-frontmatter.v3.go`.

The v1 and v2 schemas have no copy in `afspec/`: the library reads version 3
only. `migrate.go` reads a version 2 package with types of its own, loosely,
to convert it ([ADR 19](adr/19-migrate-the-format-to-version-3.md)).

### What the library does

| Area | Files |
| --- | --- |
| Load and save, atomically and round-trip exact; every save writes `progress.json` and the render, `spec.md`, beside the artifacts, and `SaveProgress` writes `progress.json` alone | `afspec.go`, `prd.go`, `marshal.go`, `create.go`, `render.go`, `extensions.go` |
| Schema validation and the cross-file rules C1–C8 | `validate.go`, `schemas.go`, `unknown.go` |
| Lifecycle (`draft → active → sealed`, superseded, archived) and the intent hash | `lifecycle.go`, `intent.go` |
| The plan (`Plan`: the stored tasks and the derived integration task, with their states from `progress.json`), the task state machine, readiness (`IsReady`) and the next task (`NextTask`) | `task.go` |
| The migration from version 2 (`LoadV2`, `MigrateV2`) | `migrate.go` |
| Mutation and ID allocation | `mutate.go`, `nextid.go`, `bootstrap.go` |
| Discovery, the cross-spec dependency graph, lint | `discover.go`, `dirname.go`, `specsdir.go`, `graph.go`, `lint.go` |
| Derived coverage and traceability | `coverage.go` |
| Markdown rendering, with a token budget | `render.go`, `render_budget.go`, `estimate_tokens.go`, `ears.go` |
| Stepwise validation for a generation pipeline | `generation.go` |

The full API is listed in [afspec/README.md](../afspec/README.md).

## The output contract

The commands write one JSON object to stdout. Its Go types are the public
package `envelope`, which imports the standard library only: the envelope, the
error and warning vocabulary, `spec`'s result (`SpecResult`), `specr`'s
(`RenderResult`), `speca`'s (`AdminResult`) and `specp`'s (`PRDResult`). A
program that reads the output imports it and calls `envelope.DecodeSpec`,
`DecodeSpecr`, `DecodeSpeca` or `DecodeSpecp`; it
pulls in neither the model SDK nor the `replace` that `go.mod` carries for
agentkit-go.

The commands do not keep a second definition. `internal/cli` names the types
as aliases (`cli.Envelope` is `envelope.Envelope[any]`, since the shell does
not know which result it carries) and adds what only a producer needs: the
`Run` that accumulates warnings and cost, the `warnStages` table, the schema
generator behind `specr --schema` and `speca --schema`. `specgen.Result` embeds
`envelope.SpecResult`, `cmd/specr`'s `Result` embeds `envelope.RenderResult` and
`cmd/speca`'s embeds `envelope.AdminResult` and `cmd/specp`'s `envelope.PRDResult`,
adding the methods the shell asks
of a result (`Summary`, `Next`, `Artifacts`). Nothing under
`envelope/` imports another package of this module.

## The spec command

`spec` is documented for callers in [cli.md](cli.md) and
[configuration.md](configuration.md); the decision to build it here, on the
cut-down AgentKit, is [ADR 01](adr/01-run-the-spec-command-on-the-agentkit-driver.md).

### Package graph

```
cmd/spec ──> internal/cli ──> internal/agentrun ──> agentkit-go (driver, workspace,
   │              │                                  tools, catalog,
   │              ├──> aflib/issuex                   provider/anthropic)
   │              └──> prddoc (Load, Render, LoadMessage: a PRD document as the input)
   ├──> internal/codeindex ──> agentkit-go/codesearch
   └──> specgen ──> afspec, prddoc, internal/{agentrun, authoring, cli, project, repomap, specpkg}, aflib/issuex
```

Nothing under `internal/` imports `specgen`, and `afspec` imports nothing
from this repository but `internal/gate` and the leaf `internal/pathcmp`. AgentKit is consumed for the driver (`agentkit.New`),
the workspace a run is rooted at (`workspace.Open`), the read-only file tools
built over it (`tools.For`), outlines (`outline`), the model catalog
(`catalog.Lookup`), the Anthropic client (`anthropic.Resolve`), the schema
combinators (`schema`) and the indexed search (`codesearch`). Only
`internal/codeindex` imports `codesearch`, and only `cmd/spec` imports that:
`speca` and `specr` start on every call an agent makes, and the index
builder's package initialisation was most of what a start cost them.

### A run

1. **`internal/cli`** parses the flags, classifies and reads the one input (a
   file, text, stdin, a GitHub/GitLab thread through `aflib/issuex`, or a PRD
   document, loaded with `prddoc.Load` and kept on `cli.Input.Document`, whose
   body is its `prddoc.Render`),
   resolves the model (a tier or a catalog id, and its effort) and the
   Anthropic client, builds the run's one code-search index, and builds an
   `agentrun.Runner`. Every refusal up to here happens before a token is spent,
   and `--preflight` stops right after it, but for the checks `specgen.Preflight`
   makes, which it shares with the run (step 2).
2. **`specgen.Run`** refuses a PRD document whose must lines do not pass
   (`prddoc.Check`, in `specgen.Preflight`, which `--preflight` shares), reads
   what the document says beyond its render once (`specgen/prd_document.go`:
   the intent every PRD keeps, the files to read first, the specs the package
   depends on, the profile, the provisional decisions and the parts that seed
   the split; [ADR 34](adr/34-take-a-prd-document-as-specs-input-and-its-split-as-advice.md)), looks for an unfinished split plan for this input,
   detects the project's language (`internal/project`), lists the existing
   specs, and builds the repository map once (`internal/repomap`).
3. The **PRD phase** runs, unless a plan is being resumed. It may report a
   split, which is recorded as `<first_scope>.split.json` in the spec root,
   and it chooses the package's profile: `lite` for at most three
   requirements with no flow that crosses components, else `full`.
   Unless `--non-adversarial` is given ([ADR 43](adr/43-review-adversarially-by-default.md)),
   the PRD then goes through its **review rounds**
   (`specgen/rounds.go`, [ADR 09](adr/09-review-the-prd-adversarially.md),
   [ADR 16](adr/16-triage-every-review-finding-four-ways.md)): a
   `prd_review` phase finds its flaws, each with a rubric (`prd`, or
   `steering` for a contradiction of a directive), and a `prd_revision` phase
   answers every one `fixed`, `contested`, `escalated` or `declined`. The
   tools check what the run can check — a contest's counter-evidence against
   the PRD, the input and the repository, an escalation's decision against the
   revised body, that a critical or steering finding is not declined, that a
   later round does not raise a settled finding again — and the round loop
   stops once two consecutive rounds are clean (no critical or major
   finding), at the round limit, or as incomplete. The escalations are added
   to the open questions once the rounds stop, and the package is built from
   the last complete PRD. A split runs each
   scope's rounds in the coordinator, after its PRD phase and before its
   number is reserved, so the next scope's PRD phase is shown the revised PRD.
   A scope's plan rounds run elsewhere: inside its own
   package build, after its tasks phase, so the next scope's PRD and
   requirements phases do not wait for them; the check across specs still
   waits for the packages before it, and a resumed split reviews only the
   plans of the packages it writes.
4. For each package: a spec number is reserved by creating its directory (a
   scope of a split records it in the plan and, after a failed build, takes
   the same number again on the next run, `reserveSpecNumber`); the
   **requirements** and **tasks** phases run in that order, each a fresh agent
   that sees the PRD and the artifacts before it (the requirements phase is
   told the profile and writes a check on every criterion and a smoke check
   on every path; the tasks phase writes implement tasks only, since the
   integration task is derived); unless
   `--non-adversarial` is given the plan then goes through its **plan review rounds**
   (`specgen/rounds.go` `runPlanRounds`, on the same loop as the PRD's):
   a plan that does not validate in memory is not reviewed, otherwise the
   grounding facts are computed once and a `plan_review` and a
   `plan_revision` phase run each round, and the package carries on with the
   last complete plan; the optional **architecture** phase runs, from that
   plan; the package is saved with `afspec`, which writes its `progress.json`
   and `spec.md` beside the artifacts, read back,
   validated, activated, and its PRD posted under `--comment`. Validated is
   `specpkg.Verdict`, the verdict `speca --validate` gives: the package's own
   rules and the rules across specs that concern it, run over the spec root as
   it is then ([ADR 11](adr/11-validate-a-package-against-the-spec-root.md)).
   The requirements phase is shown the actors of the existing specs
   (`specgen/siblings.go`), because the rule across specs is about their names.
   A split pipelines its scopes (`specgen/split_run.go`): the PRD phases run
   in order, and each scope's package is built on its own goroutine as soon as
   its PRD exists, up to `--max-parallel` at once. The numbering, the
   landscape of existing specs and the split plan are shared between those
   goroutines under one lock; numbers are reserved by the coordinator, in
   scope order. A package may depend only on those before it, so the
   goroutines order themselves by number where it matters: a package's
   requirements phase waits for the requirements phase of each package before
   it, to read its actors, and its validation waits for each of them to settle
   (written and validated, or failed), because a dependency still being built
   is not on disk to be found.
5. **`internal/cli`** builds the envelope from the result and the run's
   bookkeeping (warnings, phases, forge writes) and prints it.

### A phase

`agentrun.Runner.Run` builds one `agentkit.Agent` per phase with:

- the phase's system prompt, the project's `AGENTS.md` and `CLAUDE.md` under
  `--trust-project`, and a closing note naming the granted tools;
- the phase's optional `Prefix`, sent as the driver's cached prefix ahead of
  the task (the PRD phase's input);
- the phase's own terminating tools, whose handlers validate the submission
  and either return `Terminate` or an error the model reads and repairs (a
  generation phase has two: `submit_<step>` and `patch_<step>`);
- the read-only built-ins and, with an index, `code_search` — never a shell,
  so no guard is needed and `agentkit.New` would refuse one without it;
- `MaxTurns`, `MaxCostUSD` and `Timeout` from the per-phase bounds, and
  `Prune` so old tool results leave the request before the window fills;
- `MaxTokens`, the cap on one response: 65,536 tokens for every phase
  (`specgen/phases.go`), or `--max-tokens`, which `Bounds.MaxTokens` carries
  and which replaces the phase's own cap. The model's thinking is spent from
  the same cap as its reply, and a phase's reply is one tool call carrying the
  whole document, so at `xhigh` and `max` a smaller cap is gone before the call
  begins. The driver goes on only while a response holds a tool call, so such
  a response ends the run as an `end_turn` with no result;
  `agentrun.Result.LastReason` keeps the response's own stop reason, which is
  how the `no_result` error tells that from a model that stopped on its own
  and names `--max-tokens` and the effort rather than a ceiling that was never
  reached;
- a provider that sends a model call again when its stream failed for a
  transient reason — a dropped or stalled connection, a truncated body, an
  overloaded or rate-limited API — after 2, 8 and 30 seconds
  ([ADR 08](adr/08-send-a-call-that-failed-mid-stream-again.md)). The SDK
  retries only a request whose response has not begun, and the driver ends
  the run on the first failed turn.

Each phase declares its kind (`prd`, `prd_review`, `prd_revision`,
`requirements`, `tasks`, `plan_review`, `plan_revision`, `architecture`), and the runner builds its agent on that kind's model and
effort from the run's `agentrun.Plan`: the tier's choice for the phase, or a
`--phase-model` override. A submit tool's rejection runs
`afspec.ValidateGenerationStepComplete` and the project audit together, so it
names every problem in one pass, and holds the rejected submission for the
step's patch tool (`specgen/patch.go`) to correct in place.

### What a phase is sent, and what is cached

A request is the tools, then the system prompt, then the messages, and the
provider caches it by prefix: whatever two requests share from the start is
paid for once at the full rate. The prompts are laid out for that
(ADR 04):

| Part | PRD phase | Review and revision phases | Generation and architecture phases |
|---|---|---|---|
| system | the mandate, then the run context: language, `steering.md`, repository map | the review's or the revision's mandate, then the same run context | the format's rules, then the same run context |
| prefix | the input and `--context` | — | — |
| task | the landscape of specs and, in a split, the scope block | the input and `--context`, the PRD with its open questions and relevant files, the codebase notes as the author's claims, the landscape, in a split the scope block without the PRD-writing instructions, earlier rounds' findings; the revision also the round's findings | the PRD, the codebase notes, the landscape, the relevant files, the artifacts before it, the step's instructions |

The run context (`runContextBlock`) is the same for every phase of a run, so
the packages of a split that run the same step on the same model read it,
and the 6000-token map in it, from the cache; every scope's PRD phase shares
the input as well. Tool sets differ between steps, and tools come first, so
the steps of one package do not share a prefix with each other.

A phase's own tools (the PRD, review, revision or artifact submit tool, and
for the artifact steps the patch tool) are declared strict; its built-in read-only tools are
not ([ADR 07](adr/07-keep-the-builtin-tools-out-of-strict-mode.md)).
agentkit-go declares strict the tools it is not told to leave out, in the
order they are sent, while they fit the API's counted limits (20 tools, 16
union parameters). The artifact schemas are kept strict-expressible: the identity fields the handler
writes are not declared, and a dictionary property, which strict mode cannot
declare, would be asked for as a list of entries (version 3 declares none; the
v2 glossary is a PRD section now).

The driver's event stream feeds the progress lines and the per-phase counts
(`tool_calls`, `tool_errors`); its `RunResult` is the phase's usage and stop
reason, which `agentrun` maps onto the envelope's error categories.

## The specr command

`specr` is documented for callers in [specr.md](specr.md); the decision is
[ADR 05](adr/05-render-a-package-with-its-own-command.md).

```
cmd/specr ──> afspec
    ├──────> envelope          (its result: RenderResult)
    ├──────> internal/specpkg  (the resolver, the display rule, the task summary)
    └──────> internal/cli      (the Run, Start, WriteAtomic, the --schema generator)
```

It does not use `cli.App`, which resolves a model, a forge and a code-search
index before it hands over: `specr` has none of those. `cmd/specr` parses its
own flags with `cli.Start`, which `speca` and `specp` share (help, parse
failures, `--version`, `--schema`), resolves the reference (`specpkg.Locate`), loads
the package with `afspec.LoadSpec`, validates it for a warning, renders it with
`RenderCombined`, `RenderIndividual` or, for `--task`, `internal/scopedrender`'s
`Task` over `RenderIndividualScoped` (the scoped render leaves the PRD's
`## Background` and `## Requirements` out, and `speca --begin` writes the
same Markdown), and emits a `cli.Envelope`. `--schema` is built by
`cli.FlagsDocument` and `cli.EnvelopeDocument` (`internal/cli/schemadoc.go`),
which describe a flag set and a Go type by reflection, reading each field's
`description` tag.

## The speca command

`speca` is documented for callers in [speca.md](speca.md); the decision is
[ADR 10](adr/10-report-and-change-the-state-of-a-package-with-its-own-command.md).

```
cmd/speca ──> afspec
    ├───────> envelope        (its result: AdminResult)
    ├───────> internal/project (the steering, for steering_malformed; the profile, for the hints)
    ├───────> internal/authoring (the hints of --validate)
    ├───────> internal/specpkg
    ├───────> internal/gate   (the gate form and the gate report; the tree id and the state directory of the evidence)
    ├───────> internal/evidence (the evidence form, the close on evidence and the verify form)
    ├───────> internal/scopedrender (the task's render that --begin writes)
    └───────> internal/cli    (the Run, Start, the --schema generator)

cmd/specr ──> internal/specpkg, internal/scopedrender
internal/scopedrender ──> afspec
specgen   ──> internal/specpkg, internal/authoring
internal/authoring ──> afspec, internal/project
internal/specpkg ──> afspec, envelope, internal/cli   (for the usage error)
internal/gate    ──> envelope                         (and git, as a process)
internal/evidence ──> afspec, internal/gate            (and the evidence command or go test, as a process)
afspec           ──> internal/gate                    (Split, for the evidence_tests_placeholder rule)
```

Like `specr`, it does not use `cli.App`, and it links `internal/cli` and so the
model stack, which it never uses (ADR 05, Consequences). `internal/specpkg`
holds what `spec`, `specr` and `speca` each need and none should copy: the
resolver of a package reference (`Locate`, `List`), the display rule for a path
(`Display`), the task summary with its `ready` (`TaskInfos`), the format's full
verdict on a package (`Verdict`: its own rules, then the rules across specs that
concern it, which `spec` applies to every package it writes and `speca
--validate` to the package it is asked about), the converters of
afspec's verdict and derived coverage into the envelope's `ValidationReport` and
`TraceReport` (`ReportOf`, `TraceOf`), and the names of the rules a verdict
breaks (`Rules`). It is a package of its own because `envelope` must stay
standard-library only and `internal/cli` does not import `afspec`.

`cmd/speca` has fourteen forms, each in a file of its own (the status form in three),
chosen by the flags in `forms.go`:

| Form | File | Reads | Writes |
|---|---|---|---|
| the report, `speca <spec>` | `report.go` | the package, the spec root's dependency graph for `dependents`, and the criteria of other packages that amend this one's, for `amended_by` | nothing |
| the verdict, `speca <spec> --validate` | `verdict.go`, through `specpkg.Verdict`, and `authoring.Hints` for the hints | the package and every package of the spec root, and of `archive/` for the targets of `amends`, for the cross-spec rules | nothing |
| the list, `speca --list` | `list.go` | every package directory of the spec root, and `archive/` with `--all` | nothing |
| the next package, `speca --next` | `next.go`; it goes through the spec root with `list.go`'s `packageDirs` and `archiveDirs` | every package of the spec root, ordered by the dependencies of their `tasks.json`, and the spec ids of `archive/` | nothing |
| the task form, `speca <spec> --task T --state S` | `task.go`, `plan.go`, `taskflags.go`, and `close.go` for a close on evidence | the package; in a package that requires evidence, the results of its tests for a close, through `internal/evidence` | `progress.json` alone, through `Spec.SaveProgress`; the content that changes is the task states, their evidence and its `updated_at` |
| the evidence form, `speca <spec> --task N --evidence <file>` | `evidence.go`, through `internal/evidence` | the evidence file, then the package, the results of the tests, the tree id, the commit and the patch of the tree from a `gate.Snapshot`, and the hashes of the files the entries name and the task touches | `progress.json`, through `task.go`'s `writeProgress`, and before it the patch of a failing run, under the package's `red/`; in the state directory, the run's log ([ADR 26](adr/26-close-a-task-on-evidence.md), [ADR 42](adr/42-record-the-checks-the-gate-cannot-run-where-they-run.md)) |
| the verify form, `speca <spec> --verify-evidence`, and every package, `speca --verify-evidence --all` | `verify.go`, through `internal/evidence`; the `--all` form goes through the spec root and `archive/` with `list.go`'s `packageDirs`, runs the tests of the packages that share a runner in one call, and runs a test that did not pass again alone | the package, or every package activated with a contract hash; the criteria that `active`, `sealed` and archived packages amend; the results of the recorded tests, those of an environment left out and judged by `records.go` against what changed since their record's commit | nothing in a package; in the state directory, the run's log. With `--environment`, the tests of that environment only, and `progress.json` alone, each one's `environment_run` ([ADR 42](adr/42-record-the-checks-the-gate-cannot-run-where-they-run.md)) |
| the replay form, `speca <spec> --replay-red --task N` | `replay.go`, through `internal/evidence` and `internal/gate` | the package, the task's failing runs, their commits through git and their patches under `red/` | nothing under `--dir`; a temporary directory per run, removed however the call ends ([ADR 42](adr/42-record-the-checks-the-gate-cannot-run-where-they-run.md)) |
| the status form, `speca <spec> --status S` | `status.go`, `status_checks.go`, `status_supersede.go` | the package, and the replacing package with `--by` | every artifact of the package (`progress.json` and `spec.md` included), through `Transition` or `Supersede`, and of the replacing package, through `Save`; then the directory, renamed under `archive/` by `MoveUnderArchive`, which rewrites no file |
| the render form, `speca <spec> --render`, and the sweep, `speca --render [--all]` | `render.go`; the sweep goes through the spec root with `list.go`'s `packageDirs` | the package, or every package of the spec root (and `archive/` with `--all`) | `spec.md` alone, through `cli.WriteAtomic`, when it is not the render already; never an artifact ([ADR 14](adr/14-commit-the-rendered-package-beside-its-json.md)) |
| the migrate form, `speca <spec> --migrate`, and the sweep, `speca --migrate [--all]` | `migrate.go`; the sweep goes through the spec root as the render sweep does | the package, or every package of the spec root (and `archive/` with `--all`) | every artifact of a version 2 package, written as version 3 through the library's `MigrateV2`, and its `test_spec.json`, removed; a version 3 package is left alone ([ADR 19](adr/19-migrate-the-format-to-version-3.md)) |
| the gate form, `speca <spec> --gate task\|full` | `gate.go`, through `internal/gate` | the package's `test_commands`, and the working tree, through git with a copy of the index | nothing under `--dir`; in the state directory, each command's log, the pass under its key (through a temporary file it renames) and a line of the run log ([ADR 22](adr/22-run-the-gate-with-speca.md)) |
| the begin form, `speca <spec> --task N --begin` | `begin.go`, through `task.go`'s move plan and `internal/scopedrender` | the package, and the commit `HEAD` names, through git | `progress.json` alone, the claim and `started_from`; the render, through `cli.WriteAtomic`, to the `--markdown-file` ([ADR 47](adr/47-open-and-close-a-task-with-one-call-each.md)) |
| the finish form, `speca <spec> --task N --finish --message <file>` | `finish.go`, through `gate.go`, `task.go`'s move plan and `close.go` | the message file, the paths changed since `started_from` and the untracked ones, through git; the task gate's commands; in a package that requires evidence, the results of its tests | `progress.json` (the task `done`), then a commit of the whole work tree, through git; a commit git refuses puts `progress.json` and the index back. Under `--dry-run`, nothing ([ADR 47](adr/47-open-and-close-a-task-with-one-call-each.md)) |
| the gate report, `speca <spec> --gate-report` | `gate_report.go`, through `internal/gate` | the package, the repository's run log in the state directory, and the commits since `--since`, through git | nothing |

`internal/gate` is the gate's machinery, and imports `envelope` and nothing of
the shell. `Split` splits a command string with quotes and nothing else;
`Runner` starts each command directly, in a process group of its own
(`proc_unix.go`; elsewhere the timeout ends the command alone), measures it on
a clock a test can replace, and sends its output to one `sink`: the log file,
the 40-line `tail` and, for a full gate's `all_tests`, the Go `units` reader,
all fed as the output is written. `ReadTree` works out the tree id through a
copied index and a temporary object directory; `Store` is the repository's
directory under the state directory (`StateDir`, `RepoDir`), with the logs, the
passes by `Key` and the run log (`AppendRun`, `ReadRuns`); `Top`, `Commit`,
`BaseBranch`, `MergeBase` and `Since` are the git questions the gate report
asks. `Snap` takes a `Snapshot` of the working tree, with paths left out, from
which `HasCommit` and `Diff` answer the evidence form's patch and the
environment records' staleness; `Head` and `Diff` answer the commit and the
dirtiness of an environment run. The gate form reads the tree before anything runs, looks the key up,
runs the commands when it finds no pass, and records a pass and logs every
pass and fail after; the report selects the logged runs by ancestry.

`internal/evidence` runs the tests a package maps its criteria to (ADR 26). With
the package's `evidence_tests`, it splits the command with `gate.Split`, puts
one argument per test in place of `{tests}`, starts it with no shell in a
process group of its own (`gate.Isolate`, `gate.EndGroup`) under one timeout,
and reads a JSON result line per test from its stdout (`parseResults`); a
test with no line is `missing`, or `error` when the command ended in failure. In a Go
module that names none, `gorunner.go` runs `go test -json -count=1` once per
package, with a `-run` pattern that alternates the tests named, each anchored at
every level, and reads the `pass`, `fail` and `skip` events of those tests,
`FailedBuild` and `build-fail` making every test of the package an `error`. Both
write the output to one log under the gate's log directory, and a run that
cannot reach its end is a `*Failure` of its kind (no runner, not started,
unsplittable, timed out). `MutationRunner` starts a package's `mutation_tests` the
same way, once, reads a JSON line per mutant, and `CountMutants` counts those on
changed lines (ADR 49); `cmd/speca/mutation.go` finds the changed files and
lines against the rebuilt tree of the earliest failing run. `cmd/speca` judges the statuses: the evidence form the
failing runs (`judgeFirstRun`), the close the passing ones (`closeOnEvidence`,
inside the task form's move plan, so that a refused close writes nothing for
any task), and the verify form the verdict.

The contract of an active package is frozen with its intent. Activation
records `contract_hash` (`afspec.ComputeContractHash`: the SHA-256 of each
contract file's canonical encoding without its extension keys);
`specpkg.ContractDrift` names the files that no longer match it, and
`specpkg.Writable` is false while there are any, so the task form, the evidence
form and the report's suggestions agree; `checkSealing` refuses sealing the
same way. The refusal is `speca`'s, not the library's `Save`: the library's
mutations of an active package are as they were.

What activation wrote into the frontmatter is held by a record of its own.
`Transition` to `active` sets `Spec.Activation` (the profile, the intent hash
and the contract hash), which every save writes into `progress.json`;
`(*afspec.Spec).ActivationDrift` (`afspec/activation.go`) names the
frontmatter fields that no longer agree with it. This refusal is the
library's: `Save`, `SaveProgress` and `Transition` return a lifecycle error
while it names any, `specpkg.Writable` is false, and `speca`'s
`checkActivationRecord` refuses a `--status` call before the checks of its
target (ADR 36).

A save does not write over a change it did not read. `LoadSpec` keeps a stamp
of `progress.json` (`afspec/stale.go`), and `writeUnchanged` wraps
`SaveProgress` and the full save: under `lockPackage`, a `flock` on the
package directory (`afspec/lock_unix.go`), it reads the file again, returns a
`*ConflictError` when it is another, and otherwise writes and takes the stamp
of what it wrote. `speca` turns the error into a retryable refusal of the
category `conflict` (`conflictRefusal` in `cmd/speca/task.go`), for the task
form, the evidence form and the status form (ADR 37).

The forms that write do so only through the library. The task form:
`plan.go` chooses the moves and applies them with `TransitionTask` (and, under
`--force`, `CompleteTaskStates` and `ResetTaskStates`), so the state machine is
`afspec`'s and not a copy; `task.go` sets the progress file's `updated_at` and
calls `Spec.SaveProgress`, which writes `progress.json` alone, through a temporary
file it renames, so that a task move touches no artifact of the contract and no
`spec.md` (format v3 §8.7). The status form's writes go through `Transition`,
`Supersede` and `Save`, which write every artifact and the render in the library's
canonical encoding, each file with the mode it had before. Both saves go
through `replaceFiles` (`afspec/replace.go`), which puts back the files
already renamed when a later rename fails (ADR 38). A call that is refused, and a dry
run, write nothing. Nothing outside the files that write may call `SaveProgress`,
`Save`, `Transition`, `Supersede` or `MigrateV2` (`task.go`, `migrate.go` and the
status form's files); a test of the sources checks it, and checks that the other
forms leave the file tree as it was.

The status form is a list of checks and a write (`status.go`, `statusChecks`). The
checks run in the order the spec fixes (load, the move, the target's own, the keys
a write would drop, the archive destination), and the first to refuse ends the
call with no result. The writes come in the order that puts the step most likely to
fail last: the status (`Transition` or `Supersede`), the id in the replacing
package's `supersedes` (`Save`), then `MoveUnderArchive`. The library calls and the
read-back are variables, as `Save` is in the task form, so that a test can fail them. A
move that fails after the status was written returns a result and the call that
finishes it, and `Result.Resumable` says so to the shell, which reports it in the
error. `cmd/speca` shares `unknownKeys` with the task form: the keys the library
reports as `unknown_field`, those of the `prd.md` frontmatter included, which
every status write would drop.

Readiness is not decided here: `IsReady` and `NextTask` are
`afspec`'s. `speca` uses both; `specr` reports `IsReady` on each task it lists,
through `specpkg.TaskInfo`; and `examples/tasks` picks its task with `NextTask`.
So the three agree on what "ready" and "next" mean.

The three commands name one another. `cli.SiblingCommands` (`internal/cli/siblings.go`)
is the one sentence that does, and each command's help and each `--schema`
description (`spec` has none) carry it. `specr`'s `next` also suggests the `speca` call
that claims a task or records it done, but only for a package that can take it, and
`internal/specpkg` holds the rule both commands ask: `Writable` (a draft, or an active
package whose intent has not drifted, `IntentDrift`). `speca` accepts a write and
suggests a claim by it, `specr` suggests a call of `speca` by it, and it keeps the answer
in a field of its result that is never written.

## The specp command

`specp` is documented for callers in [specp.md](specp.md); the decision to give
PRD documents a package and a command of their own is
[ADR 32](adr/32-keep-prd-documents-in-a-package-and-a-command-of-their-own.md).

```
cmd/specp ──> prddoc           (Load: the document against the embedded prd.v1.json; Render; Check; Import)
    ├──────> envelope          (its result: PRDResult)
    ├──────> afspec            (DefaultSpecDirName and SpecDirEnv, for the --specs-dir help)
    └──────> internal/cli      (the Run, Start, WriteAtomic, ResolveRoot, the --schema generator)
prddoc ──> afspec              (ListSpecDirs: the packages a spec ref may name)
```

A PRD document is not a package, so neither `afspec` nor `internal/specpkg` is
involved. `cmd/specp` parses its flags with `cli.Start` and refuses an
invocation that cannot hold before it reads anything (`main.go`); then
`prddoc.Load` reads the file, refuses one that is not JSON, and validates it
against `prddoc/schemas/prd.v1.json`, compiled once with `jsonschema/v6`, a copy
of `specification/schemas/prd.v1.json` that a test keeps byte-identical and that
is not one of `afspec`'s bundled schemas. `prddoc.Render` turns the document
into the Markdown PRD, reading no file and no clock; `cmd/specp/render.go`
compares it with the file beside the document and writes it through
`cli.WriteAtomic` only when the bytes differ. With `--check`, `main.go`
resolves the repository and the spec root with `cli.ResolveRoot` before the
document is read, and `cmd/specp/check.go` hands the loaded document to
`prddoc.Check` (`prddoc/check.go`), which evaluates the fourteen lines in
their fixed order: the ids and the content from the document alone, the refs
against the repository and the spec root (listed with `afspec.ListSpecDirs`,
the one use `prddoc` makes of `afspec`), the package refs against the
`require` lines of `go.mod`, read with the standard library
(`prddoc/manifest.go`), and the render beside the document against `Render`.
It writes nothing and opens no connection. `prddoc` imports nothing under
`internal/`, so a program can read and check a document with it alone.

With `--import`, `main.go` checks the flags and `cmd/specp/import.go`
refuses a value that is no `.md` file, or a document beside it that would be
overwritten without `--force`, before reading anything; then it reads the
Markdown and hands it to `prddoc.Import` (`prddoc/import.go`), which scans
it line by line with the standard library, tracking fenced blocks, cuts it
into sections at the `##` headings and into items at the `###` headings and
the top-level list entries, and gives every piece an id from `slug`
(`prddoc/slug.go`), made unique across the document in reading order. It
reads no file and no clock. The command encodes the document with
`cli.EncodeJSON` and writes it beside the Markdown through
`cli.WriteAtomic`, or with `--dry-run` puts it into the result. The importer
reads back the forms `prddoc.Render` writes, so a render imports into a
document that renders to the same bytes, but for the one exception
[ADR 33](adr/33-import-a-markdown-prd-by-its-headings-and-list-entries.md)
records; `render.go` is not changed for it.

## The specrun command

`specrun` is documented for callers in [specrun.md](specrun.md); the decision is
[ADR 23](adr/23-drive-the-implementation-loop-with-specrun.md).

```
cmd/specrun ──> internal/specrun ──> afspec                  (the next package, ChooseNext; the task states)
                                ├──> specification/schemas   (the af-impl result and findings schemas, embedded)
                                ├──> aflib/issuex            (the forge: labels, issues, comments)
                                ├──> aflib/envelope          (the one envelope on stdout)
                                └──> spec                    (the build identity)
claude -p, git, speca           (processes it starts)
```

It links nothing of `agentkit-go`: not `internal/cli`, `internal/specpkg` or
`specgen`. That is why the choice of the next package is in `afspec`
(`ChooseNext`, with `ListSpecDirs`, `(*Spec).IsLegacy` and
`(*Spec).OpenTasks`), where `speca --next` calls it too.

`internal/specrun` is one run of the loop. `flags.go` reads the flags and
their `SPECRUN_` variables; `specrun.go` is `Main`, the dry run and the loop,
which checks out and pulls the base branch before every step, chooses the
next package and writes the step's ledger line; `review.go` runs an implement
step as phases (implement, review, rework, land, issues) on the work branch
`specrun/<NN_name>`, recording each in the state before it begins, so that a
step is taken up at its phase
([ADR 46](adr/46-land-a-reviewed-work-branch-without-a-model.md));
`result.go` reads a session's result and findings files against the
published schemas of `specification/schemas`; `session.go` starts `claude -p`
in a process group of its own (`proc_unix.go`), reads its stream line by line
into `<step>.jsonl`, keeps the stream's `session_id`, ends the session when
it stalls, and measures a session from its stream (its tool calls, and the
Bash calls that ran `speca`, `specr`, `git` and `issue`); `land.go` merges a
reviewed work branch, runs `speca <package> --gate full` and
`speca --verify-evidence --all` on the merged tree, sends a conflict or a
failure back to a rework as a finding, pushes, and deletes the work branch
([ADR 41](adr/41-check-the-evidence-of-every-package-at-a-landing.md));
`issues.go` opens the issue of every open item a landing owes, kept in the
state until it is open; `diagnose.go` explains a stopped step from git, says how
to continue, and watches the base branch while a session runs
([ADR 27](adr/27-diagnose-a-stopped-step-and-say-how-to-continue.md)); `ledger.go`, `logdir.go`, `state.go` and `versions.go`
keep the ledger, the log directory with one directory per run (its run ID,
step files and `run.json`, [ADR 25](adr/25-group-specrun-logs-by-run.md)), the
state file with the resume, and what the run runs. The fake `claude` of the
tests is `internal/specrun/testdata/fakeclaude`, built once per test run and put
first on `PATH`.

## The skill render

`skills/` is one source tree that renders to the three skills for each of six
coding agents — Claude Code, Codex, Cursor, GitHub Copilot, pi and opencode —
all of which load a skill from a directory holding a `SKILL.md`. The decision and the agent
tables are [ADR 12](adr/12-render-the-skills-for-every-agent-from-one-source.md).

### The source

A skill is a directory directly under `skills/` whose name does not begin with
`_`, holding a `SKILL.md` — YAML frontmatter between two `---` lines, then the
body — and optionally its own `references/`. Files more than one skill links
are in `skills/_shared/references/`, which is not a skill because of the
underscore.

A skill links a reference file with a Markdown link whose target is
`references/<file>.md`, and **the link is the inclusion**: a file is rendered
into a skill when that skill's `SKILL.md` links it, or when a file already
included links it. A link resolves in the skill's own `references/` first and
in the shared pool second, and a name present in both is an error.

### The render

`internal/skillgen` is a `package main` that `make` runs with
`go run ./internal/skillgen`. It is not a command — `cmd/` is what `make build`
installs from — and it imports only the standard library and
`github.com/goccy/go-yaml`, so no target of it moves the agentkit-go pin,
reaches the network or reads a credential.

```
main.go      # the flags, the order of the run, the exit codes
agents.go    # the six agents: their keys, their invocation prefix, their directories
source.go    # reading a skills tree from an fs.FS, and resolving the links
render.go    # the frontmatter filter, the token, the name and description rules, the ceiling
check.go     # the warnings about a reference file nothing links
write.go     # writing the output tree
install.go   # resolving an agent's directory, installing and uninstalling
```

Reading a tree takes an `fs.FS`, so the tests drive it with `testing/fstest`
and only the behaviours that need a real directory use one. Everything it finds
is reported as `<source path>: <problem>` on stderr, every problem of a run in
one pass rather than the first, and it exits 1 and writes nothing when any
problem stands.

For each agent the render keeps only the frontmatter keys that agent reads, in
the source's order and with each key's own text: the frontmatter is filtered
line by line, because re-marshalling a parsed mapping would lose both. It
replaces `{{invoke <name>}}` with that agent's invocation syntax and changes no
other byte. A rendered body — the bytes after the line closing the frontmatter
— may be at most 24,576 bytes; a reference file has no limit.

`make skills` writes `build/skills/<agent>/<name>/SKILL.md` and that skill's
`references/`, replacing the output whole once every check has passed, in a
fixed order and with fixed modes, so a rerun over an unchanged source writes
the same bytes. `make skills-check` runs the checks and writes nothing, and
`make check` runs it after `test`.

### The install

`make install-skills` renders for one agent and replaces `<dir>/<name>/` whole
for each skill, touching no other entry under `<dir>`, so nothing stale is left
and a skill somebody else installed survives. `AGENT` picks the agent and
defaults to `claude`, `PROJECT` installs into a repository's own directory
instead of the user's, and `SKILLS_DIR` overrides both;
[configuration.md](configuration.md) has the directory of each agent. Where the
agent also loads another of its directories and that directory already holds a
skill of the same name, the install says it will see the skill twice and goes
ahead. `make uninstall-skills` resolves the same directory and removes the
source tree's own skill names, reading no `SKILL.md` so that it works when one
no longer parses.

## Consumers

agent-fox's tools import `afspec` as a library. Reading a package's state,
moving its tasks and changing its lifecycle status (activating, sealing,
archiving or superseding a package) have a command, `speca`; the same moves are
library API for an embedder to call.
