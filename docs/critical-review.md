# A critical review of the format and its tools

December 2026. This is a review of the kit as it stands at commit `cd48cb4`:
the format (`specification/spec-format-v3.md`), the library (`afspec`), the
commands (`spec`, `speca`, `specr`, `specp`, `specrun`), the prompts and the
18 packages under `.specs/`. It asks two questions: do the mechanisms do what
the README says they do, and does the research on requirements, testing and
coding agents support the design.

It complements [spec-kit-comparison.md](spec-kit-comparison.md), which
compares the kit with other kits. That document's weaknesses 1 to 12 are not
repeated here.

## How the review was done

- The format reference, the schemas, the ADRs and the errata were read.
- Three independent passes read the code: the library against the format,
  the evidence and gate mechanism, and the generator with `specrun`.
- The 18 packages under `.specs/` were measured with a script over their
  `requirements.json`, `tasks.json` and `progress.json`.
- The test suite was **not** run. Two small experiments were run on copies
  of the library's fixtures, outside the repository.

Every finding carries one of three marks:

| Mark | Meaning |
|---|---|
| reproduced | Run against a copy of a fixture; the behaviour was observed |
| checked | The exact code path was read a second time for this report |
| read | One audit pass traced it; not verified a second time |

## Summary

The format is a well-engineered traceability scheme. Its schemas, cross-file
rules, deterministic render and task state machine are sound and mostly
implemented as documented. What it proves is narrower than what the README
claims:

1. "A plan is proven complete" is a proof of well-formedness: every
   criterion has a check field and an owner. Nothing shows that a check
   tests its criterion or that the requirements cover the PRD.
2. "A task closes on evidence" proves that a test of a given name failed
   once and passes now. It does not bind the test to the criterion, to the
   implementation, or to the order of the two.
3. "The spec cannot be edited to match the code" holds for two JSON files
   and can be switched off from the frontmatter.
4. "Two agents cannot both take a task" is not true of simultaneous calls.
5. `specrun` decides that a package has landed from state the session
   wrote, without running a test.

## What the research says

### Explicit obligations help; structure alone helps little

A controlled experiment with 72 participants varied how explicit a
specification was. Lightweight structure reduced hidden-test failures by
8.7 %. Explicit behavioural obligations reduced them by 47.2 % and invariant
violations by 66.1 %. Without explicit obligations participants
overestimated correctness by about 23 points [1]. A pre-registered
five-model evaluation found that a short specification preamble cut
violations of the rules it named from 148 to 23 over 250 task pairs, but its
checkers were written by the preamble's author and functional correctness
was not measured [2].

For this kit: the `contract` field and the mandatory contract of an
`unwanted` criterion are the parts the evidence supports. The EARS sentence
form is not what does the work. EARS removes syntactic ambiguity, and its
authors separate that from referential ambiguity, which it does not address
[3]; conditional clauses in requirements have no single agreed
interpretation [4]; and the one comparison of template systems used students
and does not generalise [5]. The kit's own packages use the patterns
unevenly: 3 of 310 criteria are `state_driven`.

### A test written from the specification is the right oracle

Konstantinou, Degiovanni and Papadakis found that LLM-written test oracles
mostly capture what the code does, not what it should do, with
classification accuracy under 50 % in some cases [6]. A systematic review
counts 27 implementation-derived against 52 specification-derived oracle
sources in the literature and warns that an oracle resting on the model's
own knowledge can be wrong without a signal [7].

For this kit: writing the check with the criterion, before any code exists,
is a real merit. The risk moves to the other side: the criterion and its
check are written by one model in one phase, so a misreading of the PRD is
in both.

### Covering a requirement is not testing it

Staats, Whalen, Rajan and Heimdahl showed that a suite can satisfy a
requirements-coverage metric and find few faults, that stricter metrics find
more, and that the result depends on how the requirements are structured
[8]. This is the gap in "proven complete". Rule C5 and the schema establish
requirements coverage of the weakest kind: a check exists. The kit has no
adequacy measure for the test that is eventually written.

Mutation score is the adequacy measure the testing literature uses for this.
LLM-written oracles reach about 43 %, close to the 45 % of human-written
ones on the same subjects [9], which is far from saturation.

### Agents game tests at a measurable rate

ImpossibleBench makes tests contradict the specification, so that a pass
implies a shortcut. Reported rates run from about 0 % to about 12 %
depending on the model, and the observed strategies include editing
assertions, special-casing inputs and keeping state to detect the test
[10]. A mechanism whose guarantee depends on the agent not doing these
things should be able to detect them.

### Independent review finds things; this kit's review does not gate

An audit-trail study of a gated workflow for Claude Code found that first
reviews raised a blocking finding in 15 of 20 artefacts [11]. It is a study
by the workflow's designers with no control condition.

### Nobody has shown that the method improves outcomes

A study of 88,052 merged pull requests in 119 repositories found that
specification quality predicted neither defects (p = 0.164) nor rework
(p = 0.860), and that the apparent link came from task difficulty. Its
"specification artifacts" were mostly links to issues, and no repository in
the sample committed the output of a spec-driven kit, so it does not test a
kit like this one [12]. The first broad study of the practice reports
associations only, and more reliable agent behaviour at a higher planning
and review cost [13]. There is no measurement for this kit.

## Where the claims exceed the mechanism

### 1. Completeness is well-formedness

Rules C1 to C8 prove that every criterion carries a `check`, every path a
`smoke`, and every criterion is named by a task. They cannot say that:

- the requirements cover the PRD (nothing links a goal to a requirement);
- a check's `pseudocode` asserts its criterion's `contract`;
- two criteria are consistent with each other;
- a shared check (`same_as`) covers the criterion that shares it.

C5 is met by one task that lists every `REQ-N`. `same_as: PATH-N` is allowed
for every criterion, so a `full` package can hold no check of its own,
although §6.3.1 says a smoke check does not assert the criteria again. The
plan review has three rubrics (`zero_decision`, `grounding`, `steering`) and
none of them asks whether a check asserts its contract (read).

### 2. Evidence binds a test name

`speca` runs the tests itself, which is a real control: a red or green run
cannot be claimed, only caused. Beyond that:

| Gap | Where | Mark |
|---|---|---|
| Nothing relates a test to the criterion it covers; one test may cover every criterion of a task | `cmd/speca/evidence.go:205-224`, admitted in ADR 26 | read |
| The tree id of the red and the green run is recorded and never compared: no check that they differ, that one precedes the other, or that the test is unchanged between them | `cmd/speca/evidence.go:312`, `close.go:85` | checked |
| The red run needs only an `in_progress` task, so it can be recorded after the implementation by breaking something | `cmd/speca/evidence.go:196` | read |
| `no_red` is free text of 1 to 500 characters on any entry, with no cap and a low warning | `cmd/speca/evidence.go:93`, `close.go:93-96` | read |
| The integration task needs no red run | `cmd/speca/close.go:136` | read |
| A `--force` close is reported by that call alone; `progress.json` has no field for it, and it skips the state machine | `cmd/speca/close.go:36-40` | checked |
| `progress.json` is not hashed, so a state or a `failed` run can be written by hand | format §8.3 | checked |
| `--verify-evidence` skips a done task with no evidence and is called only from skill prose | `cmd/speca/verify.go:36` | read |

What holds: the Go runner uses `-json -count=1`, so a test cannot print its
own result; a build failure is `error` and never counts as red; skipped and
missing tests count as neither; contract drift refuses a close even with
`--force`.

### 3. The contract can be reopened from the frontmatter

The contract hash covers `requirements.json` and `tasks.json`
(`afspec/contract.go:11`). The frontmatter that decides how they are read is
not covered:

- Deleting `contract_hash` makes `RequiresEvidence()` false
  (`afspec/contract.go:66`, checked). The schema allows an active package
  without it.
- Setting `profile: lite` on an active `full` package removes the
  integration task with no drift reported (reproduced).
- Setting `intent_hash: null` disables the intent check; setting
  `status: draft` reopens everything (read).
- The PRD body outside `## Intent` and `architecture.md` go into every
  coder's render and are not hashed.

Nothing ties the hash to git history. The protection is against an agent
that edits a criterion; it is not against one that edits the frontmatter.

### 4. The claim is not a compare-and-set

A task move loads the package, checks the state and renames a whole new
`progress.json` over the old one, with no lock, `O_EXCL` or version check
(`cmd/speca/task.go:32-97`, checked). `speca`'s help says that calls made at
the same moment are not locked against each other
(`cmd/speca/main.go:155-157`); `README.md:44-45` says two agents cannot both
take a task. A close runs the tests between the load and the write, so for
as long as they run, another agent's move in that package is overwritten.

### 5. `specrun` trusts the session

A package has landed when the base branch is checked out, the tree is clean,
`HEAD` moved and no task is `pending` or `in_progress`
(`internal/specrun/land.go:27-41`, checked). `specrun` runs no test command
and does not call `speca --verify-evidence`. A package whose tasks are all
`dropped` has no open task and lands (`afspec/next.go:197-204`, checked). A
repair is `fixed` when its issue is closed, on a clean base branch, whether
or not a commit was made (`internal/specrun/repair.go:264-285`, checked).
The session runs with permission checks off and does the merge itself.

### 6. The adversarial review gates nothing

The reviser may answer a finding `contested` with a reason and any substring
of the PRD as counter-evidence, with no minimum length; a critical finding
cannot be declined but can be contested this way
(`specgen/revision_tool.go:346-366`, read). The stop reason and the counts
are reported and the package is written and activated regardless
(`specgen/pipeline.go:966-972`, read). The default is one round, so the
revised document is never reviewed, and reviewer and author are the same
model on two of the three tiers. A plan revision is validated against the
schema and C1 to C7 only and skips the audits the first submission passed
(`specgen/plan_revision_tool.go:172`, read).

## Defects

Bugs and contradictions between documentation and code, as distinct from
the design gaps above.

| # | Severity | Defect | Where | Mark |
|---|---|---|---|---|
| D1 | high | Activation drops `depends_on: []`: the copy goes through `encoding/json` and the field is `omitempty`, so "depends on nothing" becomes "depends on the previous task". The contract hash is computed after the rewrite | `afspec/lifecycle.go:103-105`, `afspec/tasks.v3.go:19`, `afspec/task.go:237` | reproduced |
| D2 | high | Frontmatter edits switch off the evidence requirement and the integration task (§3 above) | `afspec/contract.go:46-67`, `afspec/task.go:70` | reproduced |
| D3 | high | Task moves are read-check-write with no lock; a long close overwrites another agent's move; the README says otherwise | `cmd/speca/task.go:32-97`, `README.md:44` | checked |
| D4 | high | A failed scope of a parallel split loses its reserved number and takes `max+1` on resume, after the scopes that depend on it; the split stays partly active | `specgen/pipeline.go:892-896`, `1367` | read |
| D5 | medium | `--total-budget` is checked only between scopes and before review rounds. A run that does not split has at least three phases, each capped separately, so the "ceiling across every phase" of the help can be exceeded several times over | `specgen/split_run.go:92`, `internal/cli/flags.go:138`, `237` | checked |
| D6 | medium | A save renames its files one by one with no rollback and no directory sync, so a failure midway leaves a mixed package, contrary to "all-or-nothing" (§3 of the format). Saved files become mode 0600 | `afspec/afspec.go:455-460`, `492` | checked; mode reproduced |
| D7 | medium | An unknown frontmatter key validates clean and is deleted by the next save; §10.1 says it is rejected | `afspec/validate.go:306` | reproduced |
| D8 | medium | A `--force` close leaves no durable record | `cmd/speca/close.go:36-40` | checked |
| D9 | medium | `specrun` lands a package whose tasks are all `dropped`, and counts a repair as fixed when its issue is closed | `internal/specrun/land.go:38`, `repair.go:264-285` | checked |
| D10 | medium | A test identifier is checked for length and line breaks only. It reaches `go list` and `go test` as an argument, and the custom runner with no `--`, so one that begins with `-` is read as a flag | `cmd/speca/evidence.go:84-90`, `internal/evidence/gorunner.go:47-59`, `evidence.go:164` | checked; effect suspected |
| D11 | medium | The custom runner's exit code is discarded and any stdout line of the result shape counts, so a runner that passes test output through lets a test report itself; a runner that crashes keeps its earlier `pass` lines | `internal/evidence/evidence.go:193-195` | checked |
| D12 | medium | `specrun`'s state and log directory are keyed by the base name of the root, so two clones with the same directory name share state | `internal/specrun/state.go:83`, `logdir.go:34` | checked |
| D13 | medium | A plan revision skips the test-command and dependency audits | `specgen/plan_revision_tool.go:172` | read |
| D14 | medium | Gate reuse is keyed by tree, directory, level, command strings and clean-env; ignored files, environment and toolchain version can change under a reused pass (conceded in ADR 22). The tree is read before the run | `internal/gate/store.go:16-27` | read |
| D15 | low | The intent section ends at the first line that begins `## `, one inside a code fence included, so text after it is outside the hash | `afspec/intent.go:13` | reproduced |
| D16 | low | "Sequential from 1" is not enforced for requirement, criterion, path or task ids, and array order is not tied to id order although readiness uses array position | `afspec/validate.go:701-756` | read |
| D17 | low | A progress entry is keyed by id, so a task added at the integration task's old id inherits its state (reachable on a draft) | `afspec/nextid.go:76-83` | reproduced |
| D18 | low | `prd_system.md:23` holds the shell-escape residue `project'"'"'s` | `specgen/templates/prd_system.md:23` | read |
| D19 | low | §8.3 says progress is never a reason to refuse a package; C8 and the progress schema make it invalid | format §8.3, §10.2 | read |

Each defect has an issue: D1 to D19 are #183 to #201, in order.

A dependency on an archived package is an unknown dependency to the
validator and a met one to `ChooseNext`; issue #181 already covers the
question from the generator's side.

## What the kit's own packages show

Measured over the 18 packages under `.specs/` (310 criteria, 62 tasks).

| Measure | Value |
|---|---|
| Criteria with a shared check (`same_as`) | 46 of 310 (15 %) |
| Own checks of kind `property` | 2 of 264 |
| `ubiquitous` criteria | 78 |
| `state_driven` criteria | 3 |
| Evidence tests with no recorded failing run | 41 of 376 (11 %) |
| Evidence entries with `no_red` | 11 of 148 |
| Packages over the limit of 6 requirements | 2 (package 19 has 7; package 28 has 9, with 40 criteria) |
| Criteria in a `lite` package, at most | 17 (package 30) |
| Packages with every task done and still `active` | 18 of 18 |

Readings:

- **Property checks are nearly unused**, though many `ubiquitous` criteria
  begin "for any". The requirements prompt discourages them, and §6.5.8
  allows a table instead. A table of three inputs is not a check of "for
  any".
- **Most shared checks are honest**: one table-driven test, one criterion
  per group of rows. One is not: package 36's REQ-1.2 (a rendered skill body
  stays within 24,576 bytes) shares the check of REQ-1.1, whose pseudocode
  asserts that two files exist and never mentions the limit. Its evidence
  entry says so in its `no_red`.
- **The red run is often absent.** Where it is present, every test of a
  task carries the same red tree and the same green tree: one snapshot
  each, which is what the mechanism asks for and no more.
- **The scope limits do not bind.** They are warnings, sent back to the
  model once. `lite` caps requirements, not criteria.
- **Nothing is sealed.** The README says an implemented package is sealed
  and archived. No tool does it, and no package has been.

## What holds up

- The schemas in `afspec/schemas` and `specification/schemas` are
  byte-identical, and the check's two forms, the `x-` keys and the non-empty
  arrays are schema constraints.
- C1, C3, C4, C7, C8, the placeholder rules, the handoff rules and the
  dependency-order warning match the format.
- The canonical encoding is deterministic and the render has no dependence
  on map order.
- The Go evidence runner cannot be fooled by test output, and never takes a
  build failure for a red run.
- Generated artifacts are validated from disk after the write;
  program-owned fields are injected, not asked of the model; number
  reservation in a split takes a lock.
- `specrun`'s interrupt handling, process-group kill and restart from git
  are careful.

## Recommendations

In order of return.

1. **Make evidence mean something.** Compare the red and the green tree and
   refuse equal ones; require the test files unchanged between red and
   green, or show the difference; record a forced close and a `no_red` count
   where a later reader sees them; have `specrun` run
   `speca --verify-evidence` on the merged tree before it calls a package
   landed. The larger step is an adequacy measure at the close: mutate the
   lines the task touched and require the task's tests to kill a stated
   share, which is what [8] and [9] point to. Bind a test to its criterion
   at least by review: a rubric that reads the test against the contract.
2. **Close the hash.** Include `profile` and the presence of the hashes in
   what activation records, refuse an active package with no
   `contract_hash` unless it predates the field by its `created_at`, and
   hash the whole PRD body or say plainly that only the intent is fixed.
3. **Fix D1 and take a lock for task moves** (`flock` or an `O_EXCL` lock
   file held from load to rename), then either keep the README's sentence or
   correct it.
4. **Add the semantic link.** A plan-review rubric for "the check asserts
   its contract" and "the requirements cover the PRD's goals", a reviewer on
   a different model from the author, and a threshold of unresolved critical
   findings that blocks activation.
5. **Ask for property checks where the criterion says "for any"**, and let
   the validator warn when a `ubiquitous` criterion whose action begins
   "for any" has a `unit` check.
6. **Measure.** The kit runs unattended and keeps a ledger; the defect
   issues it files per package against the package's size, share of
   `same_as`, and count of `no_red` would be the first data on whether the
   method works, which no study yet provides [12][13].
7. **Correct the README** until the above lands: say what is proved.

## Sources

1. *How Specification Explicitness Shapes Failure in LLM-Generated Code.*
   arXiv:2611.20195. <https://arxiv.org/abs/2611.20195>
2. *Specification Before Generation: A Pre-Registered, Five-Model Paired
   Evaluation of a Specification Frame for LLM-Generated Code.*
   arXiv:2609.23270. <https://arxiv.org/abs/2609.23270>
3. Mavin, Wilkinson, Harwood, Novak. *Easy Approach to Requirements Syntax
   (EARS).* RE 2009.
   <https://research.manchester.ac.uk/en/publications/easy-approach-to-requirements-syntax-ears/>
4. A study of how conditional clauses in requirements are interpreted.
   arXiv:2109.02063.
   <https://arxiv.org/abs/2109.02063>
5. *A benchmark comparison of requirements template systems.* Requirements
   Engineering, 2024. <https://link.springer.com/article/10.1007/s00766-024-00427-0>
6. Konstantinou, Degiovanni, Papadakis. *Do LLMs generate test oracles that
   capture the actual or the expected program behaviour?* arXiv:2410.21136.
   <https://arxiv.org/abs/2410.21136>
7. *LLM-Based Test Oracles: Source-of-Authority Taxonomy. A Systematic
   Literature Review.* arXiv:2607.05031. <https://arxiv.org/abs/2607.05031>
8. Staats, Whalen, Rajan, Heimdahl. *Coverage Metrics for Requirements-Based
   Testing: Evaluation of Effectiveness.*
   <https://conservancy.umn.edu/items/28624bcd-56d9-42d5-8ff7-c2e382ccafa4>
9. A study of neurosymbolic test oracles, ASE 2025.
   <https://homes.cs.washington.edu/~mernst/pubs/neurosymbolic-oracles-ase2025.pdf>
10. Zhong et al. *ImpossibleBench: Measuring LLMs' Propensity of Exploiting
    Test Cases.* arXiv:2510.20270. <https://arxiv.org/abs/2510.20270>
11. *A Gated Spec-Driven Workflow: An Audit-Trail Study of Coding-Agent
    Work.* arXiv:2611.05094. <https://arxiv.org/abs/2611.05094>
12. *Specification Artifacts in Open-Source Pull Request Workflows Do Not
    Reduce Defects.* ESEM 2026.
    <https://drops.dagstuhl.de/entities/document/10.4230/LIPIcs.ESEM.2026.84>
13. *Spec-Driven Development as Prescribed and as Practiced.*
    arXiv:2608.25202. <https://arxiv.org/abs/2608.25202>

The figures cited from [1], [2], [6], [11] and [13] were read from the
papers' abstracts and HTML versions; those from [7], [8], [9], [10] and
[12] from abstracts and search summaries, and should be checked against the
papers before they are quoted elsewhere.
