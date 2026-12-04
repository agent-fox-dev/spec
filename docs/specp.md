# The `specp` command

```
specp [flags] <file>    a PRD document (NN-name.prd.json) → the PRD as Markdown, or its checklist
```

`specp` reads a PRD document: a Product Requirements Document kept as a JSON
file of sections and items, each a piece of Markdown with a stable id, that
validates against
[`specification/schemas/prd.v1.json`](../specification/schemas/prd.v1.json).
It refuses a file that is not JSON or does not follow the schema, and renders
the document as a Markdown PRD, which it returns or writes beside the
document, or reports its checklist: what is still to do before the document
can be handed to the spec step. The JSON is the source; the Markdown is a render and is never
edited ([ADR 32](adr/32-keep-prd-documents-in-a-package-and-a-command-of-their-own.md)).

It follows the interface of its siblings: **exactly one positional input**,
**exactly one JSON object** on stdout on every program-driven path, the help
on stderr, and one exit-code table. It makes no model call and no network
call. `spec` writes a package from an idea, `specr` renders one, `speca`
reports and changes its state, `specp` reads and renders a PRD document and
reports its checklist: each
command's help and `--schema` say so, in the sentence `cli.SiblingCommands`.

```sh
specp docs/prd/10-name.prd.json                     # read it; the render is result.markdown
specp docs/prd/10-name.prd.json --render            # write docs/prd/10-name.md beside it
specp docs/prd/10-name.prd.json --render --dry-run  # say whether --render would write it
specp docs/prd/10-name.prd.json --check             # its checklist, and whether it is ready
specp --schema                                      # the interface, as JSON Schema
```

Two paths are for a person and print text instead: `--version` prints
`specp` and the build identity, and `-h`/`--help` or a bare invocation prints
the help to stderr. A bare invocation exits 2; when stdout is not a terminal
it also writes a usage envelope, so a program still gets one object to parse.

## The input

The one argument is the path of a document, a file whose name ends in
`.prd.json`. The name is how a tool tells a document from a Markdown PRD, and
the render's name is derived from it. Before anything is read, `specp`
refuses, with exit code 2, in this order:

- a flag that does not parse, or two files;
- `--check` with `--render` or `--dry-run` (one writes and one never does; a
  caller who wants both runs both), the message naming both flags;
- `--dry-run` without `--render` (without `--render` nothing is written to
  begin with);
- no file;
- a name that does not end in `.prd.json`;
- a path that does not exist, a directory, or anything that is not a regular
  file;
- a `--dir` that is not a directory, the message naming it (in every form,
  though only `--check` reads the repository).

Then it reads the file and validates it against the schema, which the binary
embeds. A file that is not JSON, or that does not validate, is read no
further: exit code 1, stage `load`, category `input`. The message names the
file and every value that fails, by its JSON pointer, as `"<pointer>":
<message>`, the document itself being `""`:

```
10-x.prd.json does not follow prd.v1.json (2 errors): "": additional properties 'owner' not allowed; "/sections/0/kind": value must be one of 'intent', 'goals', …
```

The failures are in pointer order, an array index compared as a number
(`/items/2` before `/items/10`). The message lists at most 20 and then says
`and N more`: one wrong value can fail many branches of the schema.

## The forms

| Form | What it does |
|---|---|
| `specp <file>` | reads the document and returns its render in `result.markdown`; writes no file |
| `specp <file> --render` | writes the render beside the document, the document's path with `.prd.json` replaced by `.md` (`docs/prd/10-name.prd.json` gives `docs/prd/10-name.md`). When that file already holds the render's bytes it is left as it is, modification time included, and `result.rendered` is `unchanged`; otherwise it is written atomically and `result.rendered` is `written` |
| `specp <file> --render --dry-run` | makes the same comparison, reports `written` or `unchanged` as `--render` would, sets `result.dry_run`, and writes nothing |
| `specp <file> --check [--dir <repo>] [--specs-dir <dir>]` | reports the document's checklist in `result.checklist` and whether it is ready in `result.ready` (see [The checklist](#the-checklist)); writes nothing and fetches nothing, and exits 0 whatever the lines say |

A render that cannot be written is exit code 1, stage `write`, category
`disk`, with the render file's path in the message; a render file that existed
before keeps its bytes, and no temporary file is left.

## The output

```jsonc
{
  "tool": "specp",
  "version": "v1.6.4",
  "ok": true,
  "status": "done",
  "exit_code": 0,
  "summary": "specp: 05-push-a-workspace-branch-to-the-forge.md would be unchanged (dry run), Push a workspace branch to the forge",
  "result": {
    "file": "specification/examples/05-push-a-workspace-branch-to-the-forge.prd.json",
    "id": "05",
    "name": "push-a-workspace-branch-to-the-forge",
    "title": "Push a workspace branch to the forge",
    "status": "draft",
    "rendered": "unchanged",
    "render_file": "specification/examples/05-push-a-workspace-branch-to-the-forge.md",
    "dry_run": true
  },
  "duration_ms": 2,
  "started_at": "2026-12-04T13:56:03Z"
}
```

`ok`, `status`, `exit_code`, `summary`, `error` and `warnings` mean what they
mean for `spec` (see [cli.md](cli.md#the-output)). `<`, `>` and `&` are written
as they are, not as `<` escapes, so the Markdown reads the same in the raw
JSON.

### `result`

| Field | Meaning |
|---|---|
| `file` | the document that was read, as the input named it |
| `id`, `name` | the document's number and name; absent when it has none |
| `title` | the document's title |
| `status` | the document's status, `draft` or `ready`; absent when it has none |
| `rendered` | with `--render`: `written` or `unchanged`; absent without it |
| `render_file` | with `--render`: the path of the render beside the document |
| `dry_run` | `true` under `--dry-run`; `rendered` then says what `--render` would have done |
| `ready` | with `--check`: `true` exactly when the three `must` lines passed, `false` otherwise; absent without `--check` |
| `checklist` | with `--check`: the fourteen lines, each `level` (`must` or `should`), `id`, `passed`, and `about` (the ids, targets or paths it is about, when it did not pass) or `note` (why a line that does not apply passed); absent without `--check` |
| `markdown` | the render, in the bare form only; absent with `--render`, which writes it instead, and with `--check`. It is the last field |

### Reading it from Go

`envelope.DecodeSpecp` reads the object into `envelope.PRDEnvelope`, whose
`Result` is an `*envelope.PRDResult` with the fields above;
`envelope.RenderedWritten` and `envelope.RenderedUnchanged` are the values of
`Rendered`; with `--check`, `Ready` is a `*bool` and `Checklist` a list of
`envelope.PRDCheckLine`. A Go program can also read a document itself with the
`prddoc` package: `prddoc.Load(path)`, `prddoc.Render(doc, file)` and
`prddoc.Check(doc, prddoc.CheckOptions{File, Root, SpecsDir})` (see
[api.md](api.md)).

```go
env, err := envelope.DecodeSpecp(stdout)
if err != nil {
    return err
}
if !env.OK {
    return env.Error
}
md := env.Result.Markdown
```

### Exit codes

| Code | Meaning |
|---|---|
| 0 | read (and, with `--render`, written or found unchanged; with `--check`, checked, whatever the checklist says) |
| 1 | failed: the file is not JSON or does not validate against `prd.v1.json` (stage `load`), or the render could not be written (stage `write`) |
| 2 | usage error: no file, a path that is no regular file, a name that does not end in `.prd.json`, a `--dir` that is no directory, or a flag that cannot hold, such as `--check` with `--render` or `--dry-run`; nothing was read |

## Flags

| Flag | Meaning |
|---|---|
| `--render` | write the render beside the document as `NN-name.md`, unless it already holds the same bytes |
| `--dry-run` | with `--render`: say whether the render would be written, and write nothing |
| `--check` | report the document's checklist and whether it is ready for the spec step, and write nothing |
| `--dir` | the repository the document's refs are resolved against; default `.` |
| `--specs-dir` | where `NN_name` packages live, for a `spec` ref; default `$AF_SPEC_DIR`, else `<dir>/.specs` |
| `--schema` | print the flags, the input and the output's JSON Schema as one JSON object, and exit |
| `--version` | print the build identity and exit |

## Self-description (`--schema`)

`specp --schema` prints one JSON object: `tool`, `description`, `input`,
`flags` (a JSON Schema object of `render`, `dry-run`, `check`, `dir` and
`specs-dir`), `result` (the JSON
Schema of the envelope, `PRDResult` under `result`) and `exit_codes`. As for
every command, the `flags` object leaves out `--schema` and `--version`;
specp's `description` names them instead. The object is checked in as
`cmd/specp/testdata/schema.golden.json`.

## The render

The render is a Markdown PRD in the shape of `prd-shape.md`, the same bytes
for the same document every time; it reads no clock.

- The first line is
  `<!-- Generated from {file name}. Do not edit: change that file, or run specp {file name} --render. -->`,
  then an empty line, then `# {title}`.
- Each section of the document, in the document's order, is a `##` section
  headed by its kind: `Intent`, `Goals`, `Non-goals`, `Background`,
  `Requirements`, `Design Decisions` (`decisions`), `Sequencing` (`split`),
  `Dependencies`, `Verified External API` (`external_api`), `Glossary`. A
  `custom` section is headed by its `title`, or its `id` where it has none. A
  section's `text` comes before its items; a section with neither is its
  heading alone.
- Every text is written as it is, less its trailing newlines (`\r` and `\n`
  alike): `## Intent` holds the `intent` section's text byte for byte, so the
  intent hash of a package made from the render is stable across renders.
  Every other text also loses its leading empty lines, and an empty text is
  no text: an item with nothing to show is its list marker alone (`-`,
  `3.`).
- In every title (the document's, a section's, an item's), each run of white
  space that holds a line break is one space, so a heading or a bold lead
  stays on one line. Titles are not otherwise escaped.
- Blocks are separated by exactly one empty line, and the render ends with
  one newline.
- Ids, `suggested`, `refs` and `x-` keys are not rendered.

Each kind of item has its form:

| Section | Item |
|---|---|
| goals, non-goals, background, dependencies, custom | a list entry: `- **{title}.** {text}`, `- **{title}**` for a title alone, `- {text}` for a text alone. No full stop is added after a title that ends in `.`, `?`, `!` or `:`. Continuation lines are indented two spaces, and nested items are entries indented two spaces under it |
| glossary | `- **{title}**: {text}` |
| requirements | a titled item is a `### {title}` area, then its text, then each nested item as a paragraph, `**{title}.** {text}` or `{text}`; an untitled item is its text as a paragraph |
| requirements, tagged | a titled top-level `flow` is `### Flow: {title}`, a nested or untitled one begins `End-to-end flow:`; a `constraint` begins `Constraint:` before its bold title (a titled top-level one is `### Constraint: {title}`). Without a title, the label is the lead of the text |
| decisions | numbered in list order: `{n}. **{title}** {text} Why: {reason}`, with ` (provisional)` or ` (open)` after the bold title where the `state` says so, without `Why:` when there is no reason, and `{n}. {text}` with the marker before it when there is no title |
| split | numbered in list order: `{n}. **{package name}**: {text}`, the package name being the item's `id` with `-` as `_`, followed by ` After: {names}.` where `after` names parts |
| external_api | `### {title}`, its text, then `Status: **verified**`, `Status: **unverified**` or `Status: **NOT FOUND**`; no status line when the item has no `state` |

Lists are tight: the entries of one list are on consecutive lines. Where an
item's text opens with a block of its own (a list, a fenced block, a table, a
quote), its lead (`**{title}.**`, a term and its colon, a decision's question,
a part's name, `Constraint:` or `End-to-end flow:` before an untitled
requirement's text) stands alone and the text follows after one empty line,
so the block begins. Likewise, where a decision's or a part's text ends in
such a block, its `Why: {reason}` or `After: {names}.` follows after one
empty line as a paragraph of its own, indented under the entry, instead of
on the block's last line.

`specification/examples/05-push-a-workspace-branch-to-the-forge.md` is
`specp`'s render of the document beside it, and a test keeps the two equal.

## The checklist

`specp <file> --check` answers whether the document can be handed to the
spec step, and what is still to do, without a model reading it. It reports
fourteen lines, always all of them and always in this order, so an app can
show them as progress. Each has its `level`, `id` and `passed`; a line that
did not pass names in `about` what it is about, each once and in document
order; a line that does not apply to the document passes and says why in
`note`. `result.ready` is true exactly when the three `must` lines passed,
whatever the `should` lines say. The checklist never fails the call: like
`speca --validate`, the verdict is in the JSON, and the exit code is 0.

The `must` lines are the conditions for handing a document on:

| Line | Passes when | `about` when it does not |
|---|---|---|
| `intent` | a section of kind `intent` has a `text` with a character that is not white space | `intent` |
| `no_open_decisions` | no item of the `decisions` section has `state: open` | the open decisions' ids, in list order |
| `ids_resolve` | every section id and item id, nested ones included, occurs once in the document (one id space), and every ref with `to: item`, every `covers` and every `after` entry names an id that occurs | each duplicated id once, then each unresolved target once |

The `should` lines say what a draft still lacks:

| Line | Passes when | `about` or `note` |
|---|---|---|
| `goals`, `non_goals`, `background` | the section of that kind exists and has a non-blank `text` or at least one item | `about`: the line's id |
| `requirement_area` | the `requirements` section has at least one item | `about`: `requirements` |
| `flow` | a `requirements` item, at either level, is tagged `flow`; with `profile: lite` it does not apply | `about`: `requirements`; under `lite`, `note`: `the profile is lite, which asks for no flow` |
| `size` | the `requirements` section has at most 6 top-level items, or there is a `split` section with at least one part | `about`: `requirements` |
| `split_covers` | every top-level requirement item is in the `covers` of exactly one part, every `covers` entry names a top-level requirement item, no part covers more than 6, and a part's `after` names only parts listed before it; suggested parts count like any other | `about`: the areas not covered exactly once, the `covers` targets that are not areas, the parts that cover more than 6 or whose `after` names themselves or a later part, each at its first occurrence in the document; with no part, `note`: `there is no split: the document has no part` |
| `refs_exist` | every `file`, `prd` and `adr` ref names a file or directory under the repository root, and every `spec` ref names a package of the spec root or of its `archive/`, by its directory name (`32_name`) or its number (`32`, leading zeros ignored). An absolute target, or one that leaves the root through `..`, does not exist. `url`, `package` and `item` refs are not looked at, and nothing is fetched | `about`: each missing target once, as the document writes it |
| `packages_in_manifest` | every `package` ref with a `version` names a module on a `require` line of the repository's `go.mod` (single line or block, `// indirect` included) at that version, compared as strings; a `replace` is not followed, and a ref without a `version` is not checked | `about`: `{target}@{version}` for each ref that is not required; `go.mod` when it cannot be read. With no `go.mod`, or no versioned package ref, `note`: `packages were not checked: …` |
| `nothing_suggested` | no item, at either level and in any section, parts included, carries `suggested: true` | `about`: their ids |
| `render_current` | the `.md` beside the document (its path with `.prd.json` replaced by `.md`) exists and holds exactly the render's bytes | `about`: that path, when it is missing or differs |

The repository is `--dir`, by default the current directory; the spec root
is `--specs-dir`, else `$AF_SPEC_DIR`, else `.specs` under the repository,
resolved as `specr` and `speca` resolve theirs. `render_current` looks beside
the document wherever it is, as `--render` writes. The checklist does not
judge the prose: whether a requirement is checkable or a word is vague stays
with `/af-prd`'s own check and the adversarial PRD review (ADR 09).

On the example document, in this repository:

```jsonc
"summary": "specp: checked specification/examples/05-push-a-workspace-branch-to-the-forge.prd.json, not ready, 10 of 14 passed",
"result": {
  "ready": false,
  "checklist": [
    {"level": "must", "id": "intent", "passed": true},
    {"level": "must", "id": "no_open_decisions", "passed": false, "about": ["deadline", "event-outcomes"]},
    {"level": "must", "id": "ids_resolve", "passed": true},
    …
    {"level": "should", "id": "split_covers", "passed": true, "note": "there is no split: the document has no part"},
    {"level": "should", "id": "refs_exist", "passed": false, "about": ["docs/prd/02-serve-the-forge-for-a-workspace.md", "internal/workspace/clone.go", …]},
    {"level": "should", "id": "packages_in_manifest", "passed": false, "about": ["github.com/go-git/go-git/v5@v5.19.3"]},
    {"level": "should", "id": "nothing_suggested", "passed": false, "about": ["deadline"]},
    {"level": "should", "id": "render_current", "passed": true}
  ]
}
```

## What it leaves out

The import of a Markdown PRD, `spec` taking a document as its input, and
changing one piece of a document by its id are not forms of `specp` yet. The
checklist reports and refuses nothing; refusing a document whose `must`
lines fail is for `spec` to do when it takes one. An edit made to a render is
never read back.
