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

The input is one of three, and nothing else:

- a path to a text file holding the idea;
- a path to a PRD;
- a draft package (`.specs/17_name`, or `17`), to finish or repair as §1
  says.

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

## The refusals

Each is checked before anything is changed, and each ends the run with its
outcome in the result file and nothing written to the repository:

- `refused_input`: the input path does not exist, is empty, or names an
  `active` or `sealed` package. The result's `package` names that package,
  where it is one.
- `refused_dirty`: the working tree has uncommitted changes.
- `refused_already_specified`: the input's intent is the intent of an
  existing `active` or `sealed` package (§2). The result's `package` names
  it, and `reason` says so.
- `refused_spec_root`: `speca` cannot read the spec root, or the spec root
  is not writable.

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

- `written`: the package validates (§9), and is activated as §10 says.
- `invalid`: the package still does not validate after the repair loop of
  §9. It stays a `draft`, and is committed and pushed all the same; the
  result's `failing_rules` lists the rules `speca <NN> --validate` reports
  broken.

## The result file

`--result <file>` is taken with `--unattended` only. Without it the skill
says `--result needs --unattended, --no-merge or --rework` and does
nothing.

The run writes the document once, as the last thing it does, after a
refusal too: a caller should not have to tell a refusal from a crash by a
missing file. It is one JSON object that validates against the schema the
`spec` repository publishes, `specification/schemas/af-spec-result.v1.json`;
a member the schema does not name is refused, so write no other. Its
members:

- `skill`: `af-spec`. `mode`: `unattended`.
- `outcome`: how the run ended, one of the outcomes above (`written`,
  `invalid`, `push_failed`, `refused_input`, `refused_dirty`,
  `refused_already_specified`, `refused_spec_root`), or one that the
  sections of the other arguments name.
- `reason`: why the run refused, or git's message for `push_failed`;
  required for every refusal and for `push_failed`, left out otherwise.
- `package`: the package the run wrote, as `speca <NN>` reports it when the
  run ends: `spec_dir`, `spec_id`, `spec_name`, `title`, `status` (`draft`
  or `active`) and `profile` (`full` or `lite`). On a refusal it names the
  package the refusal is about, whatever its status, and is left out when
  there is none.
- `branch`: the checked-out branch. `head`: the full hash of its `HEAD`
  when the run ends.
- `pushed`: `true` when the branch with the package's commit is on
  `origin`, as it is for `written` and `invalid`; `false` for
  `push_failed`. A refusal pushes nothing, and says `false`.
- `decisions`: every open question the run decided, each
  `{"number", "decision", "reason"}`, `number` being its number in the
  PRD's `## Design Decisions`.
- `escalated`: every finding the review would have escalated, each
  `{"finding", "decision"}`.
- `remaining_scopes`: the scopes the run did not write; `[]` when the work
  fits one package.
- `failing_rules`: for `invalid`, and for `push_failed` when the package
  did not validate, the rule names `speca` reports (`C5`, `json_schema`),
  each once; never on `written`.
- `replies`: written only by a revision from findings.

`decisions`, `escalated` and `remaining_scopes` are present, as lists, on
every outcome that wrote a package (`written`, `invalid`, `push_failed`),
and left out on a refusal.

A path that cannot be written is said in the last message as
`result file not written: <error>`, and the work is left as it is: the
commit and the push stand.

Without `--result`, an unattended run behaves the same and reports in the
session only.
