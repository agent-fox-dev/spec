# The `specp` command

```
specp [flags] <file>                            a PRD document (NN-name.prd.json) → the PRD as Markdown, or its checklist
specp --import <file.md> [--force] [--dry-run]  a Markdown PRD (NN-name.md) → a PRD document beside it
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
The way in is `--import`, which reads a Markdown PRD, written by hand or
before the format, into a document (see [The import](#the-import)).

It follows the interface of its siblings: **exactly one positional input**
(none with `--import`, whose value is the Markdown file),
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
specp --import docs/prd/10-name.md                  # write docs/prd/10-name.prd.json from the Markdown
specp --import docs/prd/10-name.md --dry-run        # the document in result.document; nothing written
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
- `--dry-run` without `--render` or `--import` (without them nothing is
  written to begin with);
- `--force` without `--import`;
- no file;
- a name that does not end in `.prd.json`;
- a path that does not exist, a directory, or anything that is not a regular
  file;
- a `--dir` that is not a directory, the message naming it (in every form,
  though only `--check` reads the repository).

`--import` has refusals of its own, listed under [The import](#the-import).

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
| `specp --import <file.md>` | reads the Markdown PRD into a document and writes it beside the Markdown, the path with `.md` replaced by `.prd.json`, atomically; `result.imported` is `written` and `result.file` the path written. Writes no render. Refused (exit 2) when that file exists |
| `specp --import <file.md> --force` | the same, replacing a document that exists |
| `specp --import <file.md> --dry-run` | reads the Markdown the same way, puts the document it would write into `result.document`, sets `result.dry_run`, and writes nothing, whether or not a document exists beside it |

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
| `file` | the document that was read, as the input named it; with `--import`, the document written beside the Markdown PRD (with `--dry-run`, the one that would be) |
| `id`, `name` | the document's number and name; absent when it has none |
| `title` | the document's title |
| `status` | the document's status, `draft` or `ready`; absent when it has none |
| `rendered` | with `--render`: `written` or `unchanged`; absent without it |
| `render_file` | with `--render`: the path of the render beside the document |
| `dry_run` | `true` under `--dry-run`; `rendered` or `imported` then says what the call without it would have done |
| `ready` | with `--check`: `true` exactly when the three `must` lines passed, `false` otherwise; absent without `--check` |
| `checklist` | with `--check`: the fourteen lines, each `level` (`must` or `should`), `id`, `passed`, and `about` (the ids, targets or paths it is about, when it did not pass) or `note` (why a line that does not apply passed); absent without `--check` |
| `markdown` | the render, in the bare form only; absent with `--render`, which writes it instead, with `--check` and with `--import` |
| `imported` | with `--import`: `written`, the document was written (with `--dry-run`, would have been); absent without `--import` |
| `document` | with `--import --dry-run`: the document, as JSON, as the call without `--dry-run` would write it; absent otherwise |

### Reading it from Go

`envelope.DecodeSpecp` reads the object into `envelope.PRDEnvelope`, whose
`Result` is an `*envelope.PRDResult` with the fields above;
`envelope.RenderedWritten` and `envelope.RenderedUnchanged` are the values of
`Rendered`; with `--check`, `Ready` is a `*bool` and `Checklist` a list of
`envelope.PRDCheckLine`; with `--import`, `envelope.ImportedWritten` is the
value of `Imported`, and `Document` decodes as any JSON value (a
`map[string]any`; marshal it and unmarshal it into a `prddoc.Document` to
use it as one). A Go program can also read a document itself with the
`prddoc` package: `prddoc.Load(path)`, `prddoc.Render(doc, file)`,
`prddoc.Check(doc, prddoc.CheckOptions{File, Root, SpecsDir})` and
`prddoc.Import(markdown, path)` (see [api.md](api.md)).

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
| 0 | read (and, with `--render`, written or found unchanged; with `--check`, checked, whatever the checklist says); with `--import`, imported |
| 1 | failed: the file is not JSON or does not validate against `prd.v1.json` (stage `load`), the render or the imported document could not be written (stage `write`), or with `--import` the Markdown could not be read (stage `read`) or is no PRD: empty, opening with frontmatter, without a `#` title before its first `##`, or with a second one (stage `import`) |
| 2 | usage error: no file, a path that is no regular file, a name that does not end in `.prd.json` (with `--import`, in `.md`), a `--dir` that is no directory, a document that `--import` would overwrite without `--force`, or a flag that cannot hold, such as `--check` with `--render` or `--dry-run`, or `--import` with a positional file, `--render`, `--check`, `--dir` or `--specs-dir`; nothing was read |

## Flags

| Flag | Meaning |
|---|---|
| `--render` | write the render beside the document as `NN-name.md`, unless it already holds the same bytes |
| `--dry-run` | with `--render`: say whether the render would be written; with `--import`: give the document in `result.document`; and write nothing |
| `--check` | report the document's checklist and whether it is ready for the spec step, and write nothing |
| `--dir` | the repository the document's refs are resolved against; default `.` |
| `--specs-dir` | where `NN_name` packages live, for a `spec` ref; default `$AF_SPEC_DIR`, else `<dir>/.specs` |
| `--import` | read the Markdown PRD at this path, `NN-name.md`, into a document and write it beside it as `NN-name.prd.json` |
| `--force` | with `--import`: replace the document beside the Markdown PRD when there is one |
| `--schema` | print the flags, the input and the output's JSON Schema as one JSON object, and exit |
| `--version` | print the build identity and exit |

## Self-description (`--schema`)

`specp --schema` prints one JSON object: `tool`, `description`, `input`,
`flags` (a JSON Schema object of `check`, `dir`, `dry-run`, `force`, `import`,
`render` and `specs-dir`), `result` (the JSON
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

## The import

`specp --import <file.md>` is the way into the format for a PRD written in
a text editor, or before the format existed: it reads the Markdown by its
headings and list entries and writes the document beside it, so that
nothing is typed twice. It is one-way. It writes no render, and it reads
headings, list entries, fenced blocks and paragraphs only, keeping
everything else (tables, quotes, HTML) as text.

```sh
specp --import docs/prd/10-name.md            # writes docs/prd/10-name.prd.json
specp docs/prd/10-name.prd.json               # validates it and returns its render
```

Before the Markdown is read, the import is refused with exit code 2 for a
value that does not exist, is a directory or no regular file, or whose name
does not end in `.md`; for `--import` beside a positional file, `--render`,
`--check`, `--dir` or `--specs-dir`; and, without `--force` or `--dry-run`,
when the document beside the Markdown already exists:

```
docs/prd/10-name.prd.json already exists: --import never overwrites a document unasked; give --force to replace it, or --dry-run to see what would be written
```

The Markdown itself is refused with exit code 1, stage `import`, category
`input`, the message naming the file, the reason and the line, when it is
empty (no line), opens with a line `---` (frontmatter, which a document has
no place for), has no `#` title line before its first `##` heading or none
at all, or has a second `#` title:

```
docs/prd/x.md: no title: a ## heading comes before any # title line (line 1)
```

Nothing is written on a refusal. A document that cannot be written is exit
code 1, stage `write`, category `disk`, with its path in the message, and no
partial file is left.

### What becomes what

- Line ends are `\n` or `\r\n`, and a leading UTF-8 byte order mark is
  dropped. A first line that is an HTML comment is skipped, so a render can
  be imported. The `#` heading is the `title`. Text between it and the first
  `##` heading, other than empty lines, is a `custom` section with the id
  `preamble` and the title `Preamble`, placed first.
- Each `##` heading starts a section that runs to the next one. `Intent`,
  `Goals`, `Non-goals`, `Background`, `Requirements`, `Design Decisions`,
  `Sequencing`, `Dependencies`, `Verified External API` and `Glossary`,
  matched ignoring case and surrounding white space, give the kinds
  `intent`, `goals`, `non_goals`, `background`, `requirements`, `decisions`,
  `split`, `dependencies`, `external_api` and `glossary`, with the ids
  `intent`, `goals`, `non-goals`, `background`, `requirements`, `decisions`,
  `split`, `dependencies`, `external-api` and `glossary`. Any other heading,
  and a second heading of a kind already used, is a `custom` section with
  the heading as its `title`.
- Lines inside a fenced block (three or more backticks or tildes, closed by
  a fence of the same character at least as long) are never a heading or a
  list entry: the block stays whole in the text it stands in.
- **Intent** is its whole body as `text`, less the empty lines around it,
  byte for byte, with no items.
- **Goals, Non-goals, Background, Dependencies, Glossary** and custom
  sections: a body that is an optional text followed by one list running to
  the section's end keeps the text as the section's and makes an item of
  each top-level entry (`- `, `* `, `+ ` or a number and `. ` at the start of
  a line). An entry's continuation lines and nested lists belong to it,
  less the indentation of its marker's width. A bold run at the start of an
  entry is its `title` when a `:` follows it, when it ends in `.`, `?`, `!`
  or `:` inside the bold, or when it is the whole entry; one closing full
  stop and the `:` after it are not kept. Any other body (a list, then a
  paragraph; a table; a second list) is kept whole as the section's `text`,
  with no items: guessing where an item ends would lose or reorder prose.
- **Requirements**: the text before the first `###` is the section's
  `text`, and each `###` heading is an item titled by it, with everything
  under it as its `text`, `####` headings included; its paragraphs are not
  split into nested items. A heading `### Flow: {title}` is an item titled
  `{title}` and tagged `flow`. Paragraphs that begin `Constraint: ` or
  `End-to-end flow: ` and close the text before the first `###` become
  untitled items tagged `constraint` or `flow`, without the label, placed
  before the areas; one that is followed by an unlabelled paragraph, or that
  stands inside an area, stays in its text.
- **Design Decisions**: each numbered entry is a decision. `**{title}**`
  at its start is the question; `(provisional)` or `(open)` directly after
  the number or the question sets the `state` and is not kept; without it
  the state is `provisional` when the entry holds the word "provisional",
  in any case, and `settled` otherwise. A ` Why: ` splits off the `reason`.
- **Sequencing**: a numbered entry `{n}. **{package_name}**: {text}`, the
  name in snake_case, is a part whose `id` is the name with `-` for `_`; a
  closing ` After: {names}.` gives its `after`. Where that id is already
  taken it gets a suffix like any other, and the `after` of every part that
  names it follows. Any other entry is an item like a list entry.
- **Verified External API** is read like Requirements: each `###` heading is
  an item, and a last line `Status: **verified**`, `Status: **unverified**`
  or `Status: **NOT FOUND**` sets its `state` (`verified`, `unverified`,
  `not_found`) and is not kept. A body without `###` headings is the
  section's `text`.

Every id is a slug of the item's title, or of the first five words of its
text where it has none: lower case, every run of characters other than `a`
to `z` and `0` to `9` as one `-`, none at either end, cut to 40 characters,
`item-` before one that starts with a digit, and `item` for one with
nothing left. Ids are unique across the document, sections included: the
second and later use of a slug, in document order, gets `-2`, `-3`.

The document carries `$schema`, `schema_version` 1, `title`, `status`
`draft` and `source`, the Markdown's path as it was given, with `/`
separators; and `id` and `name` where the file is named `NN-name.md` with a
name the schema accepts (`10-keep-a-prd.md` gives `10` and `keep-a-prd`;
`notes.md` neither). It carries no timestamps, so importing a file twice
gives the same bytes, and it is written with two-space indentation and one
closing newline, `<`, `>` and `&` as they are.

Nothing is inferred: no `refs`, `covers`, `suggested`, `by` or `x-` key, and
no nested items. A person or an assistant adds them to the document
afterwards. A heading `### Constraint: {title}` stays an untagged area with
that title. The rules, and where they differ from the letter of the
package that specified them, are
[ADR 33](adr/33-import-a-markdown-prd-by-its-headings-and-list-entries.md).

The import holds the render: every Markdown PRD under `docs/prd/` imports
into a document that validates and whose render has the same `#`, `##` and
`###` heading lines in the same order, and importing a render of a document
without nested items and rendering the result gives the same bytes, with
one exception: a `settled` decision whose text holds the word
"provisional" renders with no marker and comes back `provisional`, so its
second render carries `(provisional)` ([ADR 33](adr/33-import-a-markdown-prd-by-its-headings-and-list-entries.md)). An edit
made to a render is still not merged into its document: importing a render
over its document with `--force` replaces the document and loses its ids,
refs and `suggested` marks.

## What it leaves out

`spec` taking a document as its input, and changing one piece of a document
by its id, are not forms of `specp` yet. The checklist reports and refuses
nothing; refusing a document whose `must` lines fail is for `spec` to do when
it takes one. An edit made to a render is never merged back: `--import` reads
a Markdown PRD into a new document.
