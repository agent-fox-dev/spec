# Steering Directives

Rules for every agent and skill that plans, writes or reviews a change here.

## Design

- Reuse before you write: look in this codebase, then the dependencies in
  `go.mod`, then the standard library. A new dependency needs a reason.
- The software runs on Linux and macOS. Windows is best effort.
- The v3 JSON Schemas exist twice, in `specification/schemas/` and
  `afspec/schemas/`. Change both, and regenerate the `afspec/*.v3.go` types
  with `make json-gen`.
- Never edit generated files: `docs/generated/`, `afspec/*.v3.go`, a
  package's `spec.md`, or a PRD's Markdown render.

## Tests

- Name test files for the code they test and tests for the behaviour they
  check. No file, test name or comment carries a spec, requirement or task
  id. The commit that implements a task maps its criteria to tests.
- Test each behaviour once, at the level where it lives. Variants are one
  table. End-to-end tests prove only what no lower level can.
- Use the package's `helpers_test.go` before writing a fixture.
- Tests run with `t.Parallel()` unless something prevents it, and an
  expensive fixture is built once. The full gate has a budget of 120 seconds.
- Do not test artefacts: a document's content, a struct's fields, the import
  graph or that a helper exists.
- After a deliberate change to `--schema` output, regenerate the golden files
  with `UPDATE_GOLDEN=1` and read the diff.

## Comments and documentation

Comments give the reason, not a restatement of the code. Cite an ADR where a
decision is the reason, never a spec or requirement id.

Update the documentation in the same change as the behaviour:

| Changed | Update |
|---|---|
| exported Go API or a package comment | `docs/api.md`, and run `make doc` |
| `spec` | `docs/cli.md` |
| `specr`, `speca`, `specp`, `specrun` | `docs/<command>.md` |
| the package format | `specification/spec-format-v3.md` |
| environment variables, make variables, the steering's keys | `docs/configuration.md` |
| package layout or data flow | `docs/architecture.md` |
| build, install or make targets | `docs/development.md` |
| what an agent must know of a command | the skills under `skills/` |
| project overview or quickstart | `README.md` |

- A decision, or a divergence from a spec, is an ADR:
  `docs/adr/NN-imperative-verb-phrase.md`, `NN` the next free number. The
  errata in `docs/errata/` are older divergences that still hold.
- PRDs are documents in `.specs/prd/`: `NN-name.prd.json` with its render
  `NN-name.md`, written with `af-prd` and checked with `specp`.
