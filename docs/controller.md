# Running the skills under a controller

A **controller** is a program that starts skill sessions, reads the file each
one leaves, and lands the work itself. nightshift
(`agent-fox-dev/nightshift`) is one: it starts each session headless, with
`claude -p "/af-spec …"`, in a clone on a work branch it checked out for
that piece of work, with nobody in the session to answer a question.

This page is the contract between such a caller and the skills: the
arguments that make a skill run with nobody watching, the result file it
writes, and the published JSON Schemas a caller validates that file against.
What the skill does in each mode is in its own text,
[`skills/af-spec/references/unattended.md`](../skills/af-spec/references/unattended.md).

## af-spec

### Arguments

| Argument | With | What it does |
|---|---|---|
| `--unattended` | | The run goes from its input to its report without asking anything. Every open question is decided from the code and the repository's documents and recorded, numbered, in the package's `## Design Decisions`. |
| `--result <file>` | `--unattended` | Writes the result file (below) at `<file>`. Without `--unattended` the skill says `--result needs --unattended, --no-merge or --rework` and does nothing. |
| `--number <NN>` | | Writes the package under `<NN>` in place of the next free number. `<NN>` is a positive integer, with or without leading zeros; the directory pads it to two digits, three past 99. It must be above every number in the spec root and under `archive/`. |
| `--no-activate` | | Leaves a package that validates in `draft`; the report and the result's `activate_with` name the call that activates it, `speca <NN> --status active`. |
| `--defect` | `--unattended` | The input describes a fault in existing behaviour: the run writes a `lite` package of exactly one requirement, at most 8 criteria and at most 2 tasks, and writes no test and changes no source file. |
| `--findings <file>` | `--unattended`, a draft package as input | Revises the draft from the findings in `<file>` (below) and answers each one. |

`--number`, `--no-activate` and `--defect` combine with `--unattended` and
with each other. `--number` and `--no-activate` also work in a watched run,
where a refusal is said in the session and no result file is written.
`--defect` and `--findings` belong to the unattended mode: given without
`--unattended`, the skill says `<argument> needs --unattended` and does
nothing.
`af-spec` run without any of these arguments behaves as it always has.

The input of an unattended run is a path to a text file holding the idea, a
path to a PRD, or a draft package.

### Branches and commits

An unattended run works on the branch that is checked out: it creates no
branch and switches to none. It commits the package as one commit,
`docs: specify <NN_name>` (a revision: `docs: revise <NN_name>`), and pushes
that branch to `origin`. It merges nothing. These rules take the place of the
repository's agent instructions on branches, merging and pushing; every other
instruction of the repository still holds.

### Outcomes

| `outcome` | Meaning | Changed anything |
|---|---|---|
| `written` | The package validates, was committed and pushed; activated, or left a draft under `--no-activate`. | yes |
| `invalid` | The package does not validate after the repair loop; committed and pushed as a draft, with `failing_rules`. | yes |
| `push_failed` | The package was committed and the push was refused; `reason` holds git's message. | yes, the commit |
| `refused_input` | The input does not exist, is empty, or is an `active` or `sealed` package; `--defect` given a package (`--defect takes a description, not a package`); `--findings` given a package that is not a draft (`<NN> is <status>; only a draft is revised`). | no |
| `refused_dirty` | The working tree has uncommitted changes. | no |
| `refused_already_specified` | The input's intent is that of an existing `active` or `sealed` package, which `reason` names. | no |
| `refused_spec_root` | `speca` cannot read the spec root, or it is not writable. | no |
| `refused_number` | `not a package number: "<value>"`, `<NN> is not above the highest package number <MM>`, or `package is <MM>, not <NN>`. | no |
| `refused_findings` | The findings file does not exist, does not parse, is not an array of findings of the published shape, or repeats an `id` (with the parser's message); or it is empty (`no findings`). | no |

### The result file

One JSON object, written once, as the last thing the run does, after a
refusal too. A caller treats a session that left no file, or a file that does
not parse or does not validate, as failed. A path the run cannot write is said
in the session's last message, `result file not written: <error>`.

Schema: [`specification/schemas/af-spec-result.v1.json`](../specification/schemas/af-spec-result.v1.json),
`$id` `https://agent-fox.dev/schemas/af-spec-result.v1.json`. A member the
schema does not name is refused.

| Member | Type | Present |
|---|---|---|
| `skill` | `"af-spec"` | always |
| `mode` | `"unattended"` | always |
| `outcome` | one of the nine above | always |
| `reason` | non-empty string | every `refused_*` outcome and `push_failed` |
| `package` | object: `spec_dir`, `spec_id`, `spec_name`, `title`, `status`, `profile` | `written`, `invalid`, `push_failed`; on a refusal when it is about a package |
| `branch` | non-empty string | always |
| `head` | non-empty string, the full commit hash | always |
| `pushed` | boolean | always: whether `head` is on `origin`; `true` for `written` and `invalid`, `false` for `push_failed`; on a refusal, whether `head` was already there |
| `decisions` | list of `{number ≥ 1, decision, reason}` | `written`, `invalid`, `push_failed` |
| `escalated` | list of `{finding, decision}` | `written`, `invalid`, `push_failed` |
| `remaining_scopes` | list of `{name, summary, text}`, `name` matching `^[a-z][a-z0-9]*(_[a-z0-9]+)*$`, none empty | `written`, `invalid`, `push_failed` (empty when the work fitted one package) |
| `failing_rules` | non-empty list of rule names (`C5`, `json_schema`), each once | required on `invalid`, allowed on `push_failed`, refused on `written`; its package is a `draft` and names no `activate_with` |
| `activate_with` | `speca <digits> --status active` | required on `written` with a `draft` package, given on `push_failed` for a valid draft; refused on an `active` package and on a package with failing rules |
| `fault_located` | boolean | under `--defect`; only with a package of profile `lite` |
| `replies` | list of `{id, action, text}`, `action` `changed` or `unchanged`, `id` non-empty | a revision |

The `package` of a run that wrote one is `draft` or `active` (`invalid`:
`draft` only); the `package` a refusal names may hold any lifecycle status
(`draft`, `active`, `sealed`, `superseded`, `archived`). `profile` is `full`
or `lite`.

A plan written with nobody watching:

```sh
claude -p "/af-spec idea.txt --unattended --number 62 --no-activate --result plan.json"
```

```json
{
  "skill": "af-spec",
  "mode": "unattended",
  "outcome": "written",
  "package": {
    "spec_dir": ".specs/62_retry_budget",
    "spec_id": "62",
    "spec_name": "retry_budget",
    "title": "Give each call a retry budget",
    "status": "draft",
    "profile": "full"
  },
  "branch": "plan/62",
  "head": "3f1c9e2a7b4d6f8e0a1c3e5b7d9f1a3c5e7b9d0f",
  "pushed": true,
  "decisions": [
    { "number": 1, "decision": "The budget is per call, not per session.", "reason": "internal/agentrun retries per call." }
  ],
  "escalated": [],
  "remaining_scopes": [],
  "activate_with": "speca 62 --status active"
}
```

### The findings file

`af-spec <draft package> --unattended --findings <file>` takes a JSON array of
findings. Schema:
[`specification/schemas/af-spec-findings.v1.json`](../specification/schemas/af-spec-findings.v1.json),
`$id` `https://agent-fox.dev/schemas/af-spec-findings.v1.json`.

| Member | Type | Required |
|---|---|---|
| `id` | non-empty string, unique in the file | yes |
| `source` | `review` or `person` | yes |
| `text` | non-empty string | yes |
| `criterion` | `REQ-N.C` | no |
| `task` | integer ≥ 1 | no |

The array is not empty; a finding names at most one of `criterion` and
`task`, and carries no other member. That `id`s do not repeat is the skill's
check, not the schema's. A finding of source `person` is always followed,
unless following it would make the package invalid; the result's `replies`
answer every finding, in the file's order.

```json
[
  { "id": "f1", "source": "review", "text": "The retry criterion has no upper bound.", "criterion": "REQ-2.3" },
  { "id": "f2", "source": "person", "text": "Split the second task.", "task": 2 }
]
```

## Validating a result

The repository ships no command for it: validate with any JSON Schema
validator for draft 2020-12. In Go, with
`github.com/santhosh-tekuri/jsonschema/v6`, as the schemas' own tests in
`specification/schemas/` do:

```go
c := jsonschema.NewCompiler()
schema, err := c.Compile("specification/schemas/af-spec-result.v1.json")
// …
doc, err := jsonschema.UnmarshalJSON(file)
// …
err = schema.Validate(doc) // nil: the result has the published shape
```
