# Steering Directives

Rules for every agent and skill that plans, writes or reviews a change here.

<!-- Replace what is in comments, and delete what does not apply. -->

## Design

- Reuse before you write: look in this codebase, then the declared
  dependencies, then the standard library. A new dependency needs a reason.
- The software runs on Linux and macOS.
<!-- - Invariants of this project that the code alone does not show. -->
<!-- - Generated files, which nobody edits, and the command that writes them. -->

## Tests

- Name test files for the code they test and tests for the behaviour they
  check. No file, test name or comment carries a spec, requirement or task
  id. The commit that implements a task maps its criteria to tests.
- Test each behaviour once, at the level where it lives. Variants are one
  table. End-to-end tests prove only what no lower level can.
- Look for a shared helper before writing a fixture.
<!-- - Where the shared helpers are. -->
- Tests are safe to run in parallel unless they say why not, and an expensive
  fixture is built once. The full gate has a budget of 120 seconds.
- Do not test artefacts: a document's content, a type's fields, the import
  graph or that a helper exists.

## Comments and documentation

Comments give the reason, not a restatement of the code. Cite an ADR where a
decision is the reason, never a spec or requirement id.

Update the documentation in the same change as the behaviour. Create a
document when there is something to put in it.

| Changed | Update |
|---|---|
| REST endpoints or public API | `docs/api.md` |
| commands or flags | `docs/cli.md` |
| config keys or environment variables | `docs/configuration.md` |
| package layout or data flow | `docs/architecture.md` |
| setup or project overview | `README.md` |

- A decision, or a divergence from a spec, is an ADR:
  `docs/adr/NN-imperative-verb-phrase.md`, `NN` the next free number.
- PRDs are documents in `.specs/prd/`: `NN-name.prd.json` with its render
  `NN-name.md`, written with `af-prd` and checked with `specp`.
