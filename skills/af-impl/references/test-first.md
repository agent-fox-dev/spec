# Writing the tests first

What `af-impl` §5 step 3 does with the checks of the criteria a task owns,
and what the integration task writes and checks that no component test can.

## The checks a task owns

Each criterion the task owns carries its check in `requirements.json`:
`kind`, `setup` and `pseudocode`, with the criterion's `condition` as the
given, its `action` as the when and its `contract` as the then — or
`same_as`, naming the criterion whose own check covers it too, or the path
whose smoke check does. A check is a behaviour to cover, not a function to
write. Write it in the project's own framework, in the test file of the
production area it exercises (the file named after the handler, store,
command or function; create one only when none exists), with a name that
says the behaviour (`TestCreate_RejectsDuplicateSlug`). Test at the level
where the behaviour lives: a handler through its router, a store
function directly, a pure function directly. When several criteria share
one check (the error cases, a status list, a caller matrix), write one
table-driven test that covers them all. When an existing test already
exercises the behaviour — the check's `pseudocode` names it where the
spec's author found one — extend it rather than add another. Use the
shared test helpers the survey found instead of copying one. Do not put
spec, requirement, criterion or path ids in function names, file names or
comments, and do not create a test file named after the spec, the task or
a check kind (`smoke_spec05_test.go`, `property_test.go`). Write down,
for the commit, which test covers each criterion the task owns
(`REQ-3.2 → internal/workspace/create_test.go:TestCreate_RejectsDuplicateSlug`),
a criterion with `same_as` mapped to the test of the check it shares; one
that is `same_as` a path is covered by that path's smoke test, which the
integration task writes, so name the path.

Run the new and extended tests and watch them fail **before** any
implementation file changes; keep the command and the failure, because
you report them.

**In a package that requires evidence** (`speca <package>` reports
`evidence_required: true`), `speca` sees the failure, not you. Write an
evidence file, outside the repository, that maps every criterion the task
owns (for the integration task, every path) to the tests that cover it, and
record it before any implementation file changes:

```sh
speca <package> --task <N> --evidence "${TMPDIR:-/tmp}/af-impl-<NN>-task-<N>-evidence.json"
```

The file is `{"evidence": [{"covers": "REQ-1.1", "tests": ["./pkg:TestName"], "files": ["pkg/name_test.go"]}]}`.
Name in `files` the files that hold the entry's tests, from the repository's
top level, from the first evidence call on: `speca` records their hashes and
refuses the close when one changed since, and a file named only later, or
dropped later, has its tests judged again, so they must still fail then. If a test had to be corrected after its failing run, either
record the evidence again, so that the test is seen failing as it is now, or
add `changed_after_red` with the reason to its entry and record again; never
leave `files` out to get past the refusal. The close also refuses when no
file changed since the failing run, and when only test files did.
A Go test is `<package>:<Test>` or `<package>:<Test>/<subtest>`, the package
as `go test` takes it; another project names the identifiers its
`evidence_tests` command takes. `speca` runs the tests, refuses a test that
does not fail, and records each failing run in `progress.json`, with the
patch of its tree under `<package>/red/`, committed with the task. A check
that names an `environment` is recorded failing where that environment is;
the close does not run its tests. A refusal
names each test and why: one that passes needs its entry's `no_red` if the
behaviour already existed, and one that does not build is not a failing
test. Fix the tests and record again. The close (`--finish`) runs them
again and closes the task only when every criterion has an entry, every
test has a failing run or a `no_red`, and every test passes; a refused
close is a failed attempt of the task, never answered with `--force`. A
refusal at stage `status` naming `requirements.json` or `tasks.json` means
the contract changed after activation: restore it, and record a divergence
as a deviation in an ADR, never in the spec. If the tests cannot compile until the task adds a
signature, add the minimal stub first (empty body, zero value, "not
implemented"), then see them fail on behaviour, not on a compile error.
An `unwanted` criterion's test asserts the outcome its `contract` names,
not merely "an error occurred". A `unit` check stubs collaborators at
most; an `integration` check runs two or more real components and stubs
only external I/O. A `property` check is a real invariant over an input
domain (a round trip, idempotence); where a table of representative
inputs proves the same, write the table. A test that passes before the
implementation proves nothing about it: when a red first run is
impossible (a pure refactor, a docs-only change, a check whose behaviour
the code and an existing test already deliver), say so as a test-first
deviation, with the existing test that covers it, rather than burying it
in notes. In a package that requires evidence the deviation is declared in
the evidence file itself, as the entry's `no_red` with the reason, and the
close raises a low `evidence_no_red` warning for it.

**The two mutation warnings.** A close in a package that names
`mutation_tests` may warn, and the task is `done` either way. To act before
the commit, run `speca <package> --task <N> --state done --dry-run` before
`--finish`: it runs the tests and the measure and writes nothing, while
`--finish --dry-run` measures nothing.
`evidence_mutation_low` lists the lines where a wrong change went unnoticed:
read each one, and where a criterion asks for the behaviour there, make the
test assert it and record the evidence again, seen failing, before closing.
A mutant that changes nothing a criterion asks for needs no test; say so in
the commit body with the count. Never write a test only to raise the score.
`evidence_mutation_not_run` names why nothing was measured: report the reason
in the commit body, and do not call the tests measured.

## The integration task

**The integration task** is last: task N+1, derived by the tools from the
package and in no file, which `specr <package> --task N+1` renders with
every path's smoke check and a `## Contracts` section. It exists to catch
the wiring gaps component tests cannot see. Write each path's smoke check
as a test that runs the path once with the `real_components` it lists,
none of them mocked, and asserts its `end_state`, without asserting again
what the tasks' tests assert; it goes in the area's existing end-to-end
test file where there is one (the `pseudocode` names it), not in a file of
the spec's own. Then trace every execution path through the real code and
confirm each step calls the next; for every criterion under `## Contracts`,
confirm production code consumes the result, not only a test; search every
`touches` path for stub markers (`panic("not implemented")`, `TODO`,
`NotImplementedError`, a bare `return nil` on a non-trivial path); confirm
entry points that belong to another spec are called from production code.
A path that is not live in production code fails this task, and a recorded
decision or a deferral does not satisfy it. The one exception is a declared
outbound handoff (`## Handoffs`, and its step in the rendered task): a path
step unwired only because the handoff's receiver does not take it yet does
not fail the task. It is an `awaits` item for that package, and the
handoff's criteria are covered by a test that calls the entry point
directly. Every other path that is not live still fails the task. For each
inbound handoff the render lists, confirm by `file:line` that production
code wires it; one a task takes and the code does not wire fails the task.

## The traceability line in the commit

Once the code no longer carries the spec's ids, the commit body is where the
map from a criterion to the test that covers it lives. Write one line per
criterion the task owns, and in the integration task one per path:

```
REQ-3.2 → internal/workspace/create_test.go:TestCreate_RejectsDuplicateSlug
PATH-1 → cmd/search/main_test.go:TestSearch_IndexesAndFinds
```

Name a table test's case after the colon where it helps. Write the intent
of the check's `pseudocode` into the test's name and file, never the id
itself. In a package that requires evidence, the lines are the task's
`evidence` in `speca <package>`'s report, each `covers` against its tests,
copied rather than written from memory. The integration task records its
paths' smoke tests with `--evidence` too; they need not fail first.
