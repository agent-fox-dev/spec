# The `specrun` command

```
specrun [--max N] [--stall D] [--rework-rounds N] [--log-dir DIR] [--strict-skills]   implement, review and land every open package
specrun --dry-run                                                 the next step, and nothing changed
specrun --ledger [--run ID]                                       every step so far, or one run's, as a table
specrun --reset-state                                             discard the state file
```

`specrun` is the implementation loop. It implements one spec package after
another until every package is done, a step stops, or `--max` packages have
landed, choosing the next package with the same code as `speca --next`
(`afspec.ChooseNext`). Each package is implemented on a work branch of its
own, `specrun/<NN_name>`, by a headless Claude Code session running
`/af-impl`; a second session, which did not write the branch, reviews it;
what the review finds binding goes to a rework session, for at most
`--rework-rounds` rounds; and `specrun` lands the reviewed branch itself,
without a model: the full gate and the evidence of every package on the
merged tree, the merge, the push, and an issue for every open item. It reads
every session's result file and checks it against the repository instead of
trusting the session's account. It keeps its state in one file outside the
repository, so that it takes a step up at the phase it was cut short in, ends
a session that has stopped making progress, and keeps every session's full
stream, grouped by the run that started it, and a ledger of what each step
took and each session spent. The decision is
[ADR 23](adr/23-drive-the-implementation-loop-with-specrun.md); the grouping by
run is [ADR 25](adr/25-group-specrun-logs-by-run.md), the review in a session
that did not write the branch
[ADR 45](adr/45-review-a-finished-branch-in-a-session-that-did-not-write-it.md),
and the landing without a model
[ADR 46](adr/46-land-a-reviewed-work-branch-without-a-model.md).

It runs in the repository it is started in (the git work tree of the working
directory), with the spec root `afspec` resolves there (`.specs`, or
`$AF_SPEC_DIR`). It writes one JSON envelope to stdout when it ends, through
`aflib/envelope`, whose JSON is the envelope `spec`, `specr` and `speca`
write, and one line per step to stderr as it goes. It calls no model API: every session is a
`claude -p` process, and the command links nothing of `agentkit-go`.

```sh
specrun                         # implement every open package, in dependency order
specrun --max 1                 # land one package, then stop
specrun --dry-run               # which package would be next, or why none can start
specrun --stall 45m             # end a session that writes nothing for 45 minutes
specrun --rework-rounds 0       # stop at the first review that finds, without a rework
specrun --ledger                # what every step took
specrun --ledger --run 20261113T142530Z-7f3a   # what one run's steps took
specrun --reset-state           # forget the step that was running
```

`--help` prints the help to stderr, `--version` the build identity and
`--ledger` the ledger table to stdout; none of the three writes an envelope.

## The forge

`specrun` reaches the forge of the repository's origin remote, GitHub or
GitLab, through `aflib/issuex`, with the token the `issue` command reads
(`GITHUB_TOKEN` or `GH_TOKEN`, `GITLAB_TOKEN`): it opens a landing's open
items as issues with it, the reconcile and repair sessions' `issue` calls use
the same token, and the label rules decide what the loop does next. Without a client (no token, no origin remote naming a GitHub
or GitLab repository, a forge that is not supported) a run refuses to start
at stage `preflight`, naming the variables or the remote. A dry run goes on
with a low `forge_unavailable` warning, and writes nothing to a forge in any
case.

Before its first step, once the base branch is pulled, a run creates every
label of the scheme the repository lacks; one that exists is left as it is
(`issuex` lists no labels, so a conflict on creating one is how it is found),
and a label that cannot be created otherwise refuses the run at stage
`preflight`:

| Label | Meaning |
|---|---|
| `af:awaits`, `af:defect`, `af:untested`, `af:deviation` | the kind of an open item; an issue carries exactly one |
| `af:severity-security`, `af:severity-data-loss`, `af:severity-correctness`, `af:severity-minor` | the severity of a `defect` |
| `af:accepted`, `af:rejected`, `af:repair-failed` | what a person decided about a deviation, and a repair that did not land |
| `af:from-<NN>`, `af:awaits-<NN>` | for every package under the spec root and `archive/` that loads: the package that opened an item, and the package an `awaits` item waits for |

What each label means, who sets it and how an item labelled with it is
resolved, a person's part included, is in [open-items.md](open-items.md).

## The loop

Each step is **implement the next package**, in phases: implement, review,
rework, land and issues. The state records each phase before it begins, so
that a step cut short is taken up there ([State and resume](#state-and-resume)).
Every file a phase names is in the [run's directory](#runs), named for the
step (`<step>`, as `0001-implement-01_cache`).

1. Check out the base branch and pull it with `--ff-only`. The base branch is
   the branch `refs/remotes/origin/HEAD` names, else `main`. The working tree
   must be clean first: every step leaves it so, and changes in it are a
   person's or the unfinished task of an interrupted session, which checking
   out the base branch would carry along.
2. Ask `afspec` for the next package: the first open package in dependency
   order, ties broken by number, whose every dependency is finished.
3. **Implement.** Check out the package's work branch, `specrun/<NN_name>`:
   made from the base branch's tip when neither the repository nor origin has
   it, else at the tip that loses no commit, origin's when the branch here is
   absent or behind it, the one here when origin has none or it is ahead. A
   branch that diverged from origin's is not taken up: the step stops with
   `work branch diverged: specrun/<NN_name> is at <commit> here and at
   <commit> on origin, and each holds a commit the other lacks`, and no
   session starts. Then start the session on it:

   ```
   claude -p "/af-impl <spec_dir> --no-merge --external-review --unattended --result <run dir>/<step>-result.json" \
     --output-format stream-json --verbose \
     --permission-mode bypassPermissions --disallowedTools ScheduleWakeup,CronCreate
   ```

   `--no-merge` has af-impl push the work branch and write its result file
   instead of merging; `--external-review` leaves its conformance pass's
   answer for every criterion and its test to the review below; and
   `--unattended` runs each implement task in a subagent with a fresh
   context, since nobody watches the session
   ([controller.md](controller.md)). Every session of the loop starts in a
   process group of its own, with `CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS` set
   to the stall time in milliseconds, so that a session never waits on its
   subagents longer than `specrun` waits on the session, and `SPECRUN_RUN_ID`
   set to the [run's ID](#runs), so that what the session writes can name it.
   Timers are disallowed: a pending one would keep a finished headless
   session alive.

   When the session ends, **whatever its exit code**, its result and the
   repository are checked, in this order:

   | Check | Reason when it fails |
   |---|---|
   | the result file exists and validates against `af-impl-result.v1.json`, in mode `no_merge` | `no result: <file>`; `invalid result: <file> at "<pointer>": …`, the first failing JSON pointer |
   | its `outcome` is `complete` or `complete_with_open_items` | the outcome, then `: ` and the result's `reason` where it has one |
   | the work branch is checked out | `not on the work branch` |
   | the working tree is clean | `working tree not clean` |
   | origin's work branch is at `HEAD` | `work branch not pushed` |
   | the package has no task `pending` or `in_progress`, read through `afspec` | `tasks still open` |
   | a package with a `dropped` task has a task `done`, and its result an open item | `no task done`, `tasks dropped with no open item` |

   A dropped task is work the package does not do, so it does not land a
   package by itself: a session that drops every task has implemented
   nothing, and one that drops some must say what was left out in an open
   item; `result.stopped.detail` names the dropped tasks. When the session's
   last `result` event says it ended in an error (`is_error`), the reason is
   that error instead, because the check only says where the error left the
   work: `the session ended with an API error (<status>): <first line>` when
   the event gives an `api_error_status` (stage `session`, category `api`,
   retryable), and `the session ended with an error: <first line>` otherwise
   (stage `session`).
4. **Review.** Round R, from 1. Start a session on the work branch, which
   reviews it against the package and changes nothing
   ([ADR 45](adr/45-review-a-finished-branch-in-a-session-that-did-not-write-it.md)):

   ```
   /af-impl <spec_dir> --review --base <base> --findings <run dir>/<step>-review-R.json \
     --result <run dir>/<step>-review-R-result.json --run-result <run dir>/<step>-result.json
   ```

   A session that moved `HEAD`, checked out another branch or left the tree
   dirty stops the step with `review changed the repository`, whatever it
   says. Its result must validate in mode `review` with the outcome `clean`
   or `findings`; else the step stops with `no review result: <file>`,
   `invalid review result: …` naming the pointer, or `review <outcome>:
   <reason>` for a refusal. A clean review goes on to the landing. The
   binding findings of a review that found, in the order it wrote them
   (validated against `af-impl-findings.v1.json`), go to a rework.
5. **Rework.** While fewer than `--rework-rounds` reworks have run (default
   2, 0 to 5): check out the work branch at origin's tip (a rework that
   resolved a conflict pushed a rebase), write the binding findings to
   `<step>-rework-R-findings.json`, and start

   ```
   /af-impl <spec_dir> --rework <run dir>/<step>-rework-R-findings.json --base <base> --unattended \
     --result <run dir>/<step>-rework-R.json
   ```

   Its result must validate in mode `rework` with the outcome `reworked` or
   `nothing_changed`, and the repository must hold what it says: on the work
   branch, clean and pushed. Else the step stops with `no rework result:
   <file>`, `invalid rework result: …`, `rework <outcome>: <reason>`, `not on
   the work branch`, `working tree not clean` or `work branch not pushed`.
   Round R + 1's review follows. When the rounds are spent and the review
   still finds, or a rework's outcome is `rework_failed`, the step stops with
   `review unresolved`: `result.stopped.findings` lists each binding finding
   of the last review (or each finding the failed rework replied `failed`
   to, every finding it was sent when it replied `failed` to none) with its
   `id`, its `criterion` where it has one, and its `text`, and
   `result.stopped.branch` names the work branch, pushed and kept. Origin's
   base branch is unchanged.
6. **Land**, without a model, after a clean review
   ([ADR 46](adr/46-land-a-reviewed-work-branch-without-a-model.md)).
   `specrun` checks out the base branch and pulls it with `--ff-only` (one it
   cannot bring up to date stops the step with `merge failed: …`, the work
   branch checked out again), and merges the work branch with `--no-ff`. The
   merge commit's subject is `Merge <NN_name>: <title>`, its body the
   implementing result's `summary` and the line `Reviews: <R>, binding
   findings: [<count of each review>]`, and its trailer `AF-Run:` the
   result's `run` object. Then:

   - a merge that conflicts is aborted, and goes back to a rework as the
     binding finding `conflict-R` (source `conflict`), naming the paths and
     asking to rebase the work branch onto `origin/<base>`;
   - `speca <spec_dir> --gate full` and then `speca --verify-evidence --all`
     run on the merged tree ([Verifying the evidence](#verifying-the-evidence)).
     One that does not pass, or cannot run, undoes the merge and goes back to
     a rework as the binding finding `gate-R` (source `gate`, what failed in
     its `output`);
   - the base branch is pushed. When origin refuses, the base branch is set
     to origin's, merged, checked and pushed once more; a second refusal
     stops the step with `push failed:` and git's message, the local base
     branch at origin's tip;
   - the work branch is deleted on origin and here. One that origin keeps is
     a low `work_branch_kept` warning naming it, and the package landed all
     the same.

   A finding a landing sends back takes a rework round like a review's:
   with none left, the step stops with `review unresolved` and that
   finding.
7. **Issues.** Every open item of the implementing result and of each
   rework's result, each title once, is owed its issue from the moment the
   merge lands, in the state's `owed_issues`. `specrun` opens each, titled
   `<NN_name>: <title>` and labelled `af:<kind>`, `af:from-<NN>`, a defect's
   `af:severity-<severity>` and an awaits item's `af:awaits-<MM>`; the body
   says what is missing and why, the ids it concerns, the evidence, the ADR
   where there is one, what closes it, and the merge commit. An item whose
   title an open issue holds already is not filed again, whatever that
   issue's labels: the rule `incomplete-labels` below gives it the
   `af:from-<NN>` it lacks (a deviation from the package that specified it,
   recorded in ADR 46). A forge that refuses stops the loop at stage `forge`
   with `open items not filed: …`, after the step's ledger line; the items
   not yet opened stay in the state, and the next start opens them, once
   each, before it chooses a step.
8. The step's ledger line is written, and the label rules run on the landed
   package (the sections below). A step that stopped is
   [explained](#a-stopped-step-explained): what git shows of the repository,
   what the session said last, and what to do before running `specrun` again
   continues it.

Every stop of an implement step has exit code 1, at stage `land` unless
another stage is named above or under [The output](#the-output).

The loop ends with exit code 0 when no package is open (`all_done`), or once
`--max` packages have landed in this run. When packages are open and none can
start, because each waits on a dependency that is not finished or does not
load, or is superseded by an active or sealed package and not yet retired, it stops with exit code 1 at stage `waiting`, and `result.waiting` gives
each package's reason as `speca --next` words it; when the dependencies form a
cycle it stops at stage `graph`, naming the cycle. A working tree that is not
clean, a base branch that cannot be checked out or pulled, and a missing `git`
or `claude` stop it at stage `preflight` before any session.

### The check after a landing

When a package has landed, `specrun` lists its open issues: those labelled
`af:from-<NN>`, and those whose title starts with the package's directory
name and a colon (`01_cache: …`), as an open item's issue is titled. Each must
carry exactly one kind, `af:from-<NN>`, for a `defect` exactly one severity,
and for `awaits` an `af:awaits-<MM>`. The rule `incomplete-labels` makes an
issue that lacks any of these a `deviation`: its other kind labels are
removed, `af:deviation` and, when missing, `af:from-<NN>` are added, and a
comment names the rule, what was missing and the commit of the base branch,
so that a person decides it:

```
specrun, rule incomplete-labels, on 4b1f0c2…: it has no kind; it lacks af:from-01. It is now af:deviation, for a person to decide.
```

A complete issue, an issue of another package and a closed issue are not
touched, and the rule changes nothing the second time it runs. The check is
owed in the state (`label_check`) from the landing until it is done, and a
change's comment is owed (`pending_comments`) from before its labels change
until it is posted. A forge call that fails stops the loop at stage `forge`,
after the package's ledger line is written with outcome `landed`, and a crash
leaves the same: the next start posts the owed comments and applies the rule
again before it chooses a step. A landing the next start finds in the
repository (see *State and resume*) gets its trailer read and its issues
checked the same way. A package that has gone under `archive/` since is
checked there; one found nowhere is left unchecked, with a note.

### Items that await a finished package

After the check above, `specrun` lists every open issue labelled
`af:awaits`, whatever package opened it. One whose every `af:awaits-<NN>`
names a package that is finished (sealed, superseded or archived, under
`archive/`, or with no task pending or in progress, as `afspec`'s
`IsFinished` says), or names no package at all, will never be taken up: the
rule `awaits-finished` removes `af:awaits` and its `af:awaits-<NN>` labels,
adds `af:defect` and `af:severity-correctness`, and comments, naming the
packages and the commit of the base branch. An item that still awaits one
package that is open, or that is there but does not load (whether it is
finished is not known), is not touched, whatever else it awaits; nor are a
closed issue and one that is not `af:awaits`. The rule changes nothing the
second time, and its forge failures stop the loop as the other rule's do.

### Stopping on a serious defect

After a package lands and the label rules ran, `specrun` lists its open
issues labelled `af:defect` and `af:from-<NN>`. When one carries a severity in
`--stop-on` (default `security,data-loss`), the loop stops with exit code 1 at
stage `defect`: `result.stopped.reason` is `serious defect`, and
`result.stopped.issues` names each issue (`number`, `url`, `title`,
`severity`); the package's ledger line, outcome `landed`, holds them too. A
deviation, an untested item and a defect of another severity never stop it,
and `--stop-on ''`, or `SPECRUN_STOP_ON` set to the empty string, stops on
none. A stop at the next start reports the same `result.stopped` as the one
after the landing.

The state records the last package that landed (`last_landed`), and every
start makes the same check for it before it chooses a step, so starting
`specrun` again is not the way past a stop. To go on, a person closes the
issue, changes its severity label, or runs with a `--stop-on` that no longer
holds it.

## The reconcile

A reconcile is a step of the loop that brings every open item in line with
the base branch: a session for what needs judgement, rules for the rest. It
runs after every `--reconcile-every` landed packages (default 5), before the
next package, and once more when every package is done, unless a reconcile
was the last step and no package landed since (on a repository whose ledger
records no reconcile, that is one session even when nothing was open,
[docs/errata/20_specrun_driver.md](errata/20_specrun_driver.md)). The state
counts the packages since the last one (`since_reconcile`), so a restart
continues the count, and a reconcile recorded as running is run again first.
`--reconcile-every 0` leaves only the one at the end.

**The session.** `specrun` selects the issues the session may adopt: the
open issues with no label starting `af:` whose title starts with the
directory name of a package under the spec root or its archive and a colon,
as af-impl titled an open item before the label scheme. It writes them as a
JSON array of `{number, title, url, package}` to `<step>-adopt.json` in the
run's directory (`[]` when there are none) and starts

```
claude -p "/af-impl --reconcile <run dir>/<step>-adopt.json --report <run dir>/<step>-report.md" …
```

with the flags, process group, stream files and stall of every session. The
session adopts the issues of the file (their kind and labels), closes the
`af:*` issues whose closing condition holds on the base branch, and writes the
report; it changes no code. When it ends, the base branch must be checked out,
the tree clean and `HEAD` where it was: a session that changed the repository
stops the loop (outcome `stopped`, or `stalled`), and no rule is applied. A
missing report is a low `reconcile_report_missing` warning.

**The rules**, each change with a comment naming the rule and the commit of
the base branch:

| Rule | What it does |
|---|---|
| `adoption-unsettled` | an issue of the adopt file still open with no kind gets `af:deviation` and `af:from-<NN>` of the package its title names |
| `deviation-accepted` | an open `af:deviation` with `af:accepted` (and not `af:rejected`) is closed, the comment naming the first ADR or erratum (`docs/adr/….md`, `docs/errata/….md`) its body cites, or saying it cites none |
| `deviation-rejected` | an open `af:deviation` with `af:rejected` (and not `af:accepted`) loses both labels and gets `af:defect` and `af:severity-correctness` |
| `incomplete-labels`, `awaits-finished` | as after a landing, for every package under the spec root and its archive |

A deviation with both `af:accepted` and `af:rejected` is nobody's decision: it
is left as it is, with a low `deviation_conflict` warning naming it. A person
settles a deviation where it is tracked, by adding `af:accepted` or
`af:rejected`; the next reconcile does the rest.

The reconcile's ledger line has kind `reconcile`, outcome `reconciled`, and
`adopted` (issues of the adopt file that the session gave a kind), `closed`
(issues open before the step and closed after it) and `settled` (deviations
accepted or rejected). `result.open_deviations` lists the open deviations
nobody has settled (`number`, `title`, `url`, `created_at`), oldest first,
and stderr prints them. A dry run names a due reconcile as its next step
(`next_step.kind` `reconcile`), lists the issues it would hand over in
`result.would_adopt`, and adds the deviation rules' changes to
`result.would_change`.

## Repairs

A repair is a step of the loop that fixes one issue: one session on a branch
of its own, merged into the base branch, with the issue closed. After every
reconcile `specrun` builds the repair queue from the forge's labels and runs
it before the next package:

- every open `af:defect` with exactly one `af:severity-*` label whose severity
  is in `--repair-on`, and every open `af:untested` item when `--repair-on`
  holds `untested`;
- never an issue marked `af:repair-failed`, and never a security defect
  unless `--repair-security` is given;
- most severe first (`security`, `data-loss`, `correctness`, `minor`, then
  `untested`), then oldest first, at most `--repair-max` (default 5; 0
  repairs nothing after a reconcile).

The state holds the queue (`repair_queue`), each issue leaving it as its step
starts, so a restart goes on with the rest. Each step starts

```
claude -p "/af-impl --repair <issue number>" …
```

with the flags, process group, stream files and stall of every session.

**With `--repair`**, where the stop rule would stop after a landing (or at
the next start), the defects it names are repaired instead, most severe first
then oldest first, with no cap, before the next package; then the stop check
is made again, and a defect still open stops the loop as the stop rule does.
A security defect without `--repair-security`, or a defect whose repair
already failed, is left to a person: the loop stops as the stop rule does,
before any repair.

**What the session left** is read from the repository and the forge, not
from the session's account. The base branch must be checked out and the tree
clean; otherwise the loop stops (reason `not on the base branch` or `working
tree not clean`, outcome `stopped`). Then the issue decides:

| The issue | Outcome | The loop |
|---|---|---|
| closed, and no commit the base branch gained in the step names it (`#N` in its message, or an `AF-Run:` trailer whose `repair.issue` is N) | `stopped` | stops with reason `issue closed with no commit that names it`: closing an issue repairs nothing |
| closed, and the `AF-Run:` trailer of the commit at the tip of the base branch holds `{"repair": {"issue": N, "outcome": "already_fixed"}}` for it | `already_fixed` | goes on |
| closed, any other way | `fixed` | goes on |
| open, with `af:repair-failed` | `failed` | stops with reason `repair failed` (exit 1, stage `defect`, the issue in `result.stopped.issues`) when its severity is in `--stop-on`; goes on otherwise |
| open, without `af:repair-failed` | `stopped` | stops with reason `issue neither closed nor marked failed` |

The step's ledger line has kind `repair`, the issue number as its subject and
that outcome. A repair recorded as running at the start of a run is done,
with a ledger line of outcome `fixed` and no session, when its issue is
closed by then and a commit since the repair began names it; let go, with
no ledger line and no session, when the issue is closed and no such commit
exists (someone closed it; nothing was repaired); `failed`, as above, when it carries `af:repair-failed`;
dropped, without a ledger line, when it is a security defect this run's
flags do not allow; and run again otherwise. The rest of a queue left in the state is checked when
it runs, after the label rules owed and the stop check: an issue closed
since, marked `af:repair-failed`, or a security defect that this run's
flags do not allow is left out, without a session.

## What it runs

At the start of a run `specrun` logs on stderr, and puts in
`result.versions`: its own version; the af-impl `SKILL.md` a session in this
repository loads (`<repository>/.claude/skills/af-impl/SKILL.md` when it
exists, else `~/.claude/skills/af-impl/SKILL.md`) with its SHA-256; the hash
it was built with; and what `claude --version` and `issue --version` print. An
`issue` that is not installed is `not installed`, and stops nothing.

`make build` embeds the SHA-256 of the af-impl `SKILL.md` as
`internal/skillgen` renders it for Claude Code from the tree being built
(`go run ./internal/skillgen --source skills --sha256 af-impl`), which is what
`make install-skills` writes. When the installed skill's hash differs from it
the run warns `skill_mismatch`; when no af-impl skill is installed,
`skill_not_installed`; the run goes on. With `--strict-skills` either, and a
`specrun` built with no embedded hash (`go build`, not `make build`; its
`built_skill_sha256` is `unknown`), refuses to start at stage `preflight`.

## State and resume

The state is one JSON file, `agent-fox/specrun/<repository key>.json` under
the user's state directory (`$XDG_STATE_HOME`, else `~/.local/state`), written
through a temporary file that is renamed after every change. It holds the
steps that landed and the step running, with its package, when it started, the
commit `HEAD` was at, the process id of `specrun` and the run that started it.
An implement step also records, before each phase begins, the `phase`
(`implement`, `review`, `rework`, `land` or `issues`), the review `round` it
belongs to, the result `files` it has read and writes, the `work_tip` a
landing merges, the `binding_findings` of each review so far, the
`rework_items` (the open items of each rework), and the `sessions` no
ledger line has counted yet. The open items a landing still owes
their issues are `owed_issues`:

```json
{
  "done": [
    { "kind": "implement", "subject": "01_cache", "ended_at": "2026-11-12T18:00:47Z" }
  ],
  "running": {
    "kind": "implement",
    "subject": "02_search",
    "spec_dir": ".specs/02_search",
    "started_at": "2026-11-12T18:00:47Z",
    "head": "4b1f0c2…",
    "pid": 0,
    "run_id": "20261112T180047Z-7f3a",
    "sessions": [
      { "kind": "implement", "stream": "~/.cache/agent-fox/specrun/widgets/runs/20261112T180047Z-7f3a/0002-implement-02_search.jsonl", "minutes": 41 }
    ],
    "phase": "review",
    "round": 2,
    "files": {
      "result": "…/0002-implement-02_search-result.json",
      "review_result": "…/0002-implement-02_search-review-2-result.json",
      "findings": "…/0002-implement-02_search-rework-1-findings.json",
      "rework_result": "…/0002-implement-02_search-rework-1.json"
    },
    "binding_findings": [1]
  }
}
```

A step that stops or stalls stays as `running`, its `pid` 0, so that the next
run takes it up; its stop says how it stands and what to do first
([A stopped step explained](#a-stopped-step-explained)). From its first step to its end, a loop also records itself as
`owner`, with its run ID as `owner_run`, so that a second `specrun` is refused
between steps too; the refusal names that run. Started again, after a stop, a crash, a kill or a reboot,
`specrun` reads the file and, once the base branch is up to date, checks the
running step against the repository before it chooses one:

- an implement step that records its `phase` is taken up there, its round
  and files as recorded, and no earlier phase runs again: an implement or a
  review on the work branch taken up as step 3 of [the loop](#the-loop)
  takes it up (one that diverged stops the step), a rework on origin's work
  tip with the branch here reset to it, and the issues without a session. A
  landing taken up merges nothing twice: when origin's base branch holds a
  merge of the recorded `work_tip`, the package landed, and the step goes on
  to its issues; otherwise the base branch here goes back to origin's (a
  merge it holds was neither checked nor pushed) and the step lands again.
  Its ledger line names the run that started it as `resumed_from`;
- a step written by a `specrun` that recorded no phase is taken up as
  before: a package with no open task, whose base branch moved past the
  recorded commit, landed: its ledger line is written with outcome `landed` and no
  session starts for it (it is not counted in this run's `landed`, nor against
  `--max`); the line carries this run's `run_id` and, as `resumed_from`, the
  run that started the step, whose directory holds its session's files. A
  package that dropped a task is held to the check of its dropped tasks
  first, and one that requires evidence to [the check of its
  evidence](#verifying-the-evidence): when it does not pass, the run
  stops with its reason, nothing is recorded, and the step stays the one to
  take up;
- a package that still exists is run again: its work branch is taken up,
  where af-impl finds the tasks it finished done;
- a package that no longer exists is dropped, and the next one is chosen.

A state file that cannot be parsed refuses the start at stage `state`, naming
the file and `--reset-state`; so does one whose running step, or whose
`owner`, records a process that is alive and is a `specrun` (`ps` names it),
since two loops would switch branches under each other. A recorded process
that has ended, or whose id now belongs to another program, as after a reboot,
refuses nothing. The file is left as it is.

The state file and the default log directory are named by the repository's
key: the name of its directory, a hyphen, and the first eight hex digits of
the SHA-256 of its path with symbolic links resolved (`spec-41bfac89`). Two
clones in directories of the same name each have their own (ADR 39). A
repository that is moved or renamed starts with an empty state and a new log
directory; rename the old ones to the new key to keep them.

A state file or log directory written before the key held the hash is named
by the directory alone (`spec.json`, `spec/`). Where only that one exists,
the first run that writes renames it to the key, and `--dry-run` and
`--ledger` read it where it is. Of two clones that shared one, the first to
run takes it over and the other starts empty.

`specrun --reset-state` removes the state file and does nothing else; with no
file it says so.

## Verifying the evidence

Every landing waits for the evidence of every package to hold on the merged
tree, whether or not the landing package requires evidence itself: a later
package can break the evidence of an earlier one it does not depend on, by
deleting a test or changing the behaviour it checks
([ADR 41](adr/41-check-the-evidence-of-every-package-at-a-landing.md)).
Once the work branch is merged and `speca <spec_dir> --gate full` passed on
the merge, `specrun` runs

```
speca --verify-evidence --all
```

with the `speca` on its `PATH`, in the repository's root, in a process group
of its own, and reads `result.evidence_check_all` from the envelope
([speca.md](speca.md#every-package-speca---verify-evidence---all)). The full
gate runs the same way, and reads `result.gate`.

| Answer | What `specrun` does |
|---|---|
| `verdict` `pass` | pushes the merge, and records `evidence: "pass"` on the package's ledger line, and the flaky tests the check found, if any, in `flaky` and `flaky_tests` |
| `verdict` `not_run`, `reason` `no package requires evidence` | pushes the merge, and records no `evidence` key, as a landing in a repository whose packages close no task on evidence |
| `verdict` `fail` | undoes the merge and sends the binding finding `gate-R` to a rework: its text `speca --verify-evidence --all failed on the merge of <branch> into <base>`, its `output` each fault on a line: each test that is not `pass`, with its package's `spec_dir`, its status, task and criterion (`.specs/05_x: ./calc:TestAdd is missing (task 1, REQ-1.1)`), each task that is unverified (`.specs/06_y: task 2 is unverified (forced)`), and the check's reason when more than three tests were flaky |
| anything else | undoes the merge and sends `gate-R` with `could not check the evidence` and the cause in `output`: `speca` is not on the `PATH`, it exited with another code than 0 (its `error.message` when it gave one), its output was no envelope with an `evidence_check_all`, it answered `not_run` for another reason (that reason), or it was still running after 30 minutes and was ended with every process it started, the tests `speca` runs in process groups of their own included |

With no rework round left, the step stops with `review unresolved`, and
`result.stopped.detail` holds the finding and its output. The rework is told
what failed; when the test that fails belongs to another package and the
change was meant, the way on is a package whose criterion amends the
criteria that test covers, so that the test is listed `amended` and not run
([speca.md](speca.md#the-verify-form-speca-spec---verify-evidence)).

A landing found on restart in the repository, by a step whose state records
no phase, is checked the same way before it is recorded: `evidence failed`
or `evidence not run` stops the run with what the check found in
`result.stopped.detail`, writes no ledger line, and keeps the step to take
up again. A dry run starts nothing and names the call in
`next_step.verifies`; for a landing that waits for its evidence it names the
package as the step to take up again (`resumes: true`).

## A stopped step explained

A step that stops and stays in the state as `running` is diagnosed from
git ([ADR 27](adr/27-diagnose-a-stopped-step-and-say-how-to-continue.md)).
This covers an implement, repair or reconcile step that failed a check,
stalled, was interrupted or ended in an error. The words of a check say
where the session left the work; the diagnosis says why.

- `result.diagnosis` holds:
  - the branch checked out (`branch`), whether the tree is `clean`, and the
    first `uncommitted` paths;
  - the base branch (`base`, `base_head`, and `base_at_start`, the commit
    the step started from);
  - `base_since_start`: `unchanged`; `advanced`, when it still holds that
    commit; `rewritten`, when it does not; or `missing`;
  - `base_vs_origin`: `same`, `ahead`, `behind`, `diverged` or `unrelated`;
  - `base_last_move`, the newest reflog entry, when the base branch was
    rewritten or stands apart from origin's. A move with no reflog message
    was a direct write of the ref;
  - for an implement step, `work_branch`, the package's
    `specrun/<NN_name>`: `exists`, `head`, `pushed`, `merged`, and
    `tasks_done` of `tasks_total`, read from the branch's own
    `progress.json`.

  Its `cause` words all this as one sentence, the base branch first, and
  `error.message` ends with it.
- `result.recovery` is what to do, in order. Each step has `do`, the command
  as `run` when there is one, and `decide` when the step discards or
  publishes something, so that a person makes the call. The steps are: clean
  the working tree (on the package's branch, by setting the unfinished task
  aside with `git stash push --include-untracked`); put a rewritten, diverged or unrelated base branch back
  on origin's (`git branch -f main origin/main`, or `git reset --hard
  origin/main` when it is checked out); then `specrun`, which takes the step
  up again at the phase its state records, and says which.
- `result.stopped.session_report` is the first paragraph of the session's
  final message, on one line, and `result.stopped.log` the file that holds
  all of it.
- `error.resumable` is `true`: running `specrun` again continues the step.

stderr says the same for a person (a session, of the tests' fake `claude`,
that finished `01_a` on its work branch while someone replaced `main`; git's
hints are cut):

```
specrun: 0001-implement-01_a stopped in 0.0 min: merge failed: the base branch main could not be brought up to date: git pull --quiet --ff-only origin main: hint: Diverging branches can't be fast-forwarded, you need to either:
…
fatal: Not possible to fast-forward, aborting.
specrun:   cause: the base branch main was rewritten during the step: it no longer holds ac3350f, the commit the step started from (now aa21d5c, with no history shared with origin/main); it last moved to aa21d5c at 2026-12-22 04:44:32 +0100, by a direct write of the ref, with no reflog message; 01_a is finished on specrun/01_a (3 of 3 tasks done, pushed) but not merged into main
specrun:   the session said: 01_a is finished and pushed on specrun/01_a. Its result is written.
specrun:   its last report: ~/.cache/agent-fox/specrun/widgets/runs/20261222T034431Z-8425/0001-implement-01_a.log
specrun: to continue:
specrun:   1. [your call] put main back on origin/main, which discards the commits only the local main holds (git log origin/main..main lists them, and the reflog keeps them): specrun pulls main with --ff-only and lands on top of origin's
specrun:        $ git branch -f main origin/main
specrun:   2. take up 01_a again: specrun continues the step at its land phase, round 1, on specrun/01_a
specrun:        $ specrun
```

A working tree that is not clean, and a base branch that cannot be checked
out or pulled with `--ff-only`, are diagnosed the same way at the preflight,
for the step the state keeps to take up again when there is one. The changes
an interrupted task leaves on its package's branch get their own first step,
`git stash push --include-untracked`: af-impl starts that task again from the
branch's last commit, so they are set aside, and `git stash drop` discards
them for good. specrun never moves the base branch or the working tree
itself to get past a refusal: what they hold may be someone's work. Its
landing does move them, as [the loop](#the-loop) says: it undoes a merge
that failed its checks, puts the base branch back on origin's after a
refused push and when it takes up a landing cut short, and checks out the
work branch at origin's tip before a rework; the reflog keeps what they
held.

## Watching a session

`specrun` reads the session's stdout line by line as it arrives. When no line
arrives for `--stall` (default 30 minutes), it ends the session's process
group, stops reading its output (even when a process that left the group still
holds it open), records the step as `stalled`, and stops the loop with exit
code 1 at stage `stall`.

An interrupt (Ctrl-C) asks the loop to stop between steps
([ADR 29](adr/29-stop-the-loop-between-steps-on-an-interrupt.md)). specrun
says `stopping once the step in progress ends; interrupt again to stop now`,
lets the session finish, and starts no further step: no implement, reconcile
or repair session. It ends with exit code 0, `result.stopped_as_asked`, and
the summary `specrun: stopped as asked, before <the step it did not start>;
landed <n>`. The state holds nothing to take up again, and the next start
goes on where the loop would have: a due reconcile, the repair queue, the
next package. The session and the `git` commands specrun runs are in process
groups of their own, so the terminal's interrupt reaches specrun alone.

A second interrupt, or a termination (`SIGTERM`), stops at once: it ends the
session's process group the same way as a stall, records the step as
`stopped` with the reason `interrupted`, and stops at stage `interrupt`; the
step is taken up by the next run. What the task in progress had not
committed stays in the working tree, and the next start refuses it until it
is set aside ([A stopped step explained](#a-stopped-step-explained)). The session's exit code decides nothing: the
checks of its result and the repository do, and an error the session ended
with only explains a check that failed (see step 3 above; the review, rework, reconcile and repair
sessions are read the same way). What a session leaves running when it exits is ended with
its group.

While a session runs, `specrun` also checks the base branch every 30
seconds. No session moves it: the implement, review and rework sessions work
on the work branch, and `specrun` merges. When the branch no longer holds the
commit the session started from, or is gone, specrun warns at once: code
`base_rewritten`, on stderr and in the envelope, with the command that puts
it back. The step cannot land on that branch and would find out only at its
landing. The session is not ended: its committed work stands, and the branch
can be put back before the landing.

## Logs and the ledger

The log directory is `--log-dir`, else `agent-fox/specrun/<repository key>`
(the key of [State and resume](#state-and-resume)) under the user's cache directory (`$XDG_CACHE_HOME`, else the platform's:
`~/Library/Caches` on macOS, `~/.cache` on Linux). A directory inside the
repository's working tree is refused as a usage error, exit code 2, since
af-impl refuses a dirty tree; one that cannot be created or written stops the
run at stage `preflight`.

```
<log dir>/
  ledger.jsonl                          every step of every run
  runs/
    20261112T180047Z-7f3a/              one run
      run.json
      0001-implement-01_cache.jsonl                 the implementing session
      0001-implement-01_cache.log
      0001-implement-01_cache.stderr
      0001-implement-01_cache-result.json           its result
      0001-implement-01_cache-review-1.jsonl        the first review, .log and .stderr too
      0001-implement-01_cache-review-1.json         its findings
      0001-implement-01_cache-review-1-result.json  its result
      0001-implement-01_cache-rework-1.jsonl        the first rework, .log and .stderr too
      0001-implement-01_cache-rework-1-findings.json  the findings it answers
      0001-implement-01_cache-rework-1.json         its result
      0002-implement-02_search.…
    20261113T091502Z-c01e/              the next run
      run.json
      0003-reconcile-reconcile.…
```

The two JSON files `specrun` writes there have a JSON Schema each, in
`specification/schemas/`:

| File | Schema | It describes |
|---|---|---|
| `ledger.jsonl` | `specrun-ledger.v1.json` | one line: a step |
| `runs/<run ID>/run.json` | `specrun-run.v1.json` | the whole file: a run |

Neither file names its schema. The ledger's `gate` and `open_items` are
copied from a trailer and the run's `envelope.result` is specrun's own (see
[The output](#the-output)): the schemas leave the three open. The result and
findings files are af-impl's, and validate against `af-impl-result.v1.json`
and `af-impl-findings.v1.json`, which `specrun` holds them to. The other files
have no schema: `<step>.jsonl` is the stream as `claude` wrote it, and
`<step>.log`, `<step>.stderr` and a reconcile's report are text.

### Runs

Every loop is a run, and has a run ID: the UTC time it started, to the second,
then the milliseconds as three digits and one hex digit drawn at random
(`20261112T180047Z-0427`, started 42 ms past the second), so that the runs
sort by when they started, two in the same second included. Once the log directory is ready the run makes
its directory, `runs/<run ID>`, and says on stderr where it is
(`specrun: run 20261112T180047Z-7f3a; its logs are in …`). A dry run, the
ledger table and `--reset-state` are no run: they get no ID and make no
directory. Logs written before runs had IDs stay where they are, in the log
directory itself.

`run.json` is written when the run starts, with `run_id`, `started_at`, the
`pid`, the `settings` it runs with (each flag as its variable and default
resolved it, and the log directory) and the `versions`. It is written again
when the run ends, with `ended_at` and the whole `envelope` the run wrote to
stdout. A `run.json` with no `ended_at` belongs to a run that never ended, as
after a crash, a kill or a reboot.

### Step files and the ledger

- Each session's stream is saved, every line in order, as `<step>.jsonl` in
  the directory of the run that started the session, where `<step>` is the
  step's number in the ledger, its kind and its subject
  (`0001-implement-01_cache`); a review's and a rework's carry the round
  (`0001-implement-01_cache-review-2`). A step's number counts across runs,
  so a file name is the same in every run's directory it could be in and
  matches the ledger. `<step>.log` holds the `result` text of the
  stream's last event of type `result`, and is empty when there is none.
  `<step>.stderr` holds what the session wrote to stderr: a `claude` that
  fails at once, for want of a login, says so there.
- Each step appends one JSON line to `ledger.jsonl`, which stays one file for
  every run, since the median, the reconcile that is due and the stop a
  restart repeats are read from all of it:

  ```json
  {"run_id":"20261112T180047Z-7f3a","kind":"implement","subject":"01_cache","started_at":"2026-11-12T18:00:47Z","ended_at":"2026-11-12T18:00:47Z","wall_minutes":0,"outcome":"landed","claude_session_id":"5f0c…"}
  ```

  `run_id` is the run that wrote the line. `outcome` is `landed`, `stopped`
  or `stalled`; `wall_minutes` is `ended_at` less `started_at`, in minutes.
  `claude_session_id` is the first `session_id` the session's stream gave
  (its `init` event), which `claude --resume` takes to open the session
  again; it is absent when the stream gave none. A line that records what a
  session of an earlier run did, a landing or a repair found on restart, or
  an implement step taken up at its phase, holds that run as
  `resumed_from`. The line of a landed package holds
  `evidence`, `pass`: the verdict of the check of every package's evidence
  the landing waited for, absent when no package requires evidence. When that
  check found flaky tests (they failed and then passed run again alone),
  the line holds `flaky`, how many tests (one that several packages
  recorded counted once), and `flaky_tests`, each `{spec_dir,
  test}`; neither key when it found none. A landed package's line also holds
  `gate` and `open_items`, copied as they are from the `AF-Run:` trailer of
  its merge commit, which `specrun` writes from the implementing result's
  `run` object:

  ```
  AF-Run: {"gate":{"full":{"runs":3,"seconds":412.5,"reused":1},"task":{"runs":9,"seconds":95,"reused":0},"baseline_full_seconds":130.2,"last_full_seconds":141},"open_items":{"opened":{"awaits":1,"defect:minor":2},"closed":{},"passed_on":{},"reclassified":{}}}
  ```

  `gate` is what `speca <package> --gate-report` counted; `open_items` holds
  `opened`, `closed`, `passed_on` and `reclassified`, each counts by kind, a
  defect as `defect:<severity>`. Other keys of the trailer are ignored. A
  merge commit with no `AF-Run:` trailer, or one whose value is not one JSON
  object, still counts as landed: its line holds neither object, and a low
  `trailer_missing` warning names the commit.

  An implement step's line, landed or stopped, also holds `review_rounds`,
  the reviews whose result `specrun` took; `binding_findings`, the binding
  findings of each, in order (absent when it took none); `rework_rounds`, the
  rework sessions it ran; and `sessions`, what each of its sessions spent, in
  the order they ran: its `kind` (`implement`, `review` or `rework`), its
  `minutes` by the clock from its start to its end, and, read from its stream
  when the line is written, `tool_calls`, its `tool_use` blocks (a
  subagent's included, since its events are in the same stream), and
  `speca`, `specr`, `git` and `issue`, how many of its Bash calls ran each as
  a command word: at the start of the command or after `;`, `&&`, `||`, `|`
  or `(`, by its name or a path ending in `/<name>`, one call counted once
  for each program it runs. A stream that cannot be read leaves that
  session's five counts out, with a low `session_unmeasured` warning naming
  the file. `review_rounds`, `binding_findings` and `rework_rounds` count the
  whole step, a step taken up from an earlier run included, so that they
  agree with the merge commit's `Reviews:` line; `sessions` holds only the
  sessions no earlier line counted, so that a sum over the ledger counts each
  once. A step taken up after a run that wrote no line for it counts that
  run's sessions too. These members of the line of the tests' end-to-end
  landing, a package reviewed twice with one rework between:

  ```json
  {"review_rounds":2,"binding_findings":[1,0],"rework_rounds":1,"sessions":[{"kind":"implement","minutes":1,"tool_calls":5,"speca":1,"specr":0,"git":2,"issue":0},{"kind":"review","minutes":1,"tool_calls":2,"speca":0,"specr":1,"git":0,"issue":0},{"kind":"rework","minutes":1,"tool_calls":1,"speca":0,"specr":0,"git":1,"issue":0},{"kind":"review","minutes":1,"tool_calls":0,"speca":0,"specr":0,"git":0,"issue":0}]}
  ```
- After each step the line is printed short on stderr, a landed package's
  with its trailer's counts (`landed in 12.0 min; gate 3 full in 412.5s, 1
  reused; 3 opened`). When a landed package
  took more than twice the median wall minutes of the packages that landed
  before it in the ledger, a warning line follows; stopped and stalled steps
  are no part of the median.

`specrun --ledger` prints the ledger as a table on stdout, skipping a line that
does not parse, and starts nothing. `RUN` is `-` for a line written before runs
had IDs, and `REVIEWS` is an implement step's review rounds, empty for other
steps and for lines written before it:

```
STEP  RUN                    KIND       SUBJECT    STARTED               MINUTES  OUTCOME  REVIEWS
0001  20261112T180047Z-7f3a  implement  01_cache   2026-11-12T18:00:47Z  0.0      landed   1
0002  20261112T180047Z-7f3a  implement  02_search  2026-11-12T18:00:47Z  0.0      landed   2
```

With no ledger it prints one sentence: `no step is recorded in <path>`.
`specrun --ledger --run <run ID>` prints only that run's steps, each keeping
its number in the whole ledger; with none it prints
`no step of run <run ID> is recorded in <path>`.

A run over two packages, the second depending on the first, writes on stderr
(the installed skill being older than the tree `specrun` was built from):

```
specrun: v1.5.1-57-g25ce0b9 (commit 25ce0b9, built 2026-11-12T18:00:42Z); af-impl ~/.claude/skills/af-impl/SKILL.md sha256 cd159ab9… (built with d41f18c7…); claude 2.1.322 (Claude Code); issue issue 76b8216 (commit 76b8216, built 2026-10-23T09:42:50Z)
specrun: warning: the installed af-impl skill is not the one specrun was built with; make install-skills installs this tree's: ~/.claude/skills/af-impl/SKILL.md has sha256 cd159ab9…, specrun was built with d41f18c7…
specrun: run 20261112T180047Z-7f3a; its logs are in ~/.cache/agent-fox/specrun/widgets/runs/20261112T180047Z-7f3a
specrun: 0001-implement-01_cache landed in 0.0 min
specrun: 0002-implement-02_search landed in 0.0 min
```

## Configuration

Every setting is a flag, and an environment variable of the same name in upper
case with `-` as `_`, prefixed `SPECRUN_`, sets its default; the flag wins.

| Flag | Variable | Default | Effect |
|---|---|---|---|
| `--max N` | `SPECRUN_MAX` | no limit | land at most N packages in this run; a whole number greater than zero |
| `--stall D` | `SPECRUN_STALL` | `30m` | end a session that writes no event for D, a Go duration greater than zero |
| `--rework-rounds N` | `SPECRUN_REWORK_ROUNDS` | `2` | the reworks of one package whose review finds, a whole number from 0 to 5; a review that still finds after them stops the loop with `review unresolved`, and `0` stops at the first review that finds. `run.json` records it in `settings` |
| `--log-dir DIR` | `SPECRUN_LOG_DIR` | `agent-fox/specrun/<repository key>` under the cache directory | where the streams, the final messages and the ledger go; never inside the working tree |
| `--reconcile-every N` | `SPECRUN_RECONCILE_EVERY` | `5` | run a reconcile after every N landed packages; `0` leaves only the reconcile at the end |
| `--stop-on LIST` | `SPECRUN_STOP_ON` | `security,data-loss` | stop after a package that left an open defect of one of these severities (`security`, `data-loss`, `correctness`, `minor`, comma-separated); `''` never stops |
| `--repair` | `SPECRUN_REPAIR` | off | after a package that left an open defect of a severity in `--stop-on`, repair each instead of stopping ([Repairs](#repairs)); off stops as the stop rule does |
| `--repair-on LIST` | `SPECRUN_REPAIR_ON` | `security,data-loss,correctness,minor,untested` | what a reconcile queues for repair: defects of these severities, and `untested` items, comma-separated; `''` queues nothing |
| `--repair-max N` | `SPECRUN_REPAIR_MAX` | `5` | the most repairs after one reconcile, 0 or more; `0` repairs nothing after a reconcile (the repairs of `--repair` have no cap) |
| `--repair-security` | `SPECRUN_REPAIR_SECURITY` | off | repair security defects too; off, a security defect is never repaired, and `--repair` stops on one as the stop rule does |
| `--strict-handoffs` | `SPECRUN_STRICT_HANDOFFS` | off | before a package's session, validate it in process (`afspec.ValidateInRoot`: its own rules and the cross-spec rules) with every inbound handoff no task takes as an error (`afspec.StrictHandoffs`); a package that does not validate is not started, and the loop stops (exit 1, stage `validate`) with `result.stopped.reason` `package does not validate: ` and each failing rule with its message. A dry run lists such a package in `result.would_stop` as `{spec_dir, reason}` instead. Off, af-impl's own refusal of an invalid package is the only check |
| `--strict-skills` | `SPECRUN_STRICT_SKILLS` | off | refuse to start when the installed af-impl skill is not the one `specrun` was built with |
| `--dry-run` | | | say what the next step would be and change nothing |
| `--ledger` | | | print the ledger as a table and start nothing |
| `--run ID` | | | with `--ledger`, print only the steps of the run with this ID |
| `--reset-state` | | | remove the state file and do nothing else |
| `--version` | | | print the build identity |

A variable whose value its flag would refuse is a usage error naming the
variable (`SPECRUN_STALL=soon`, a `SPECRUN_LOG_DIR` inside the working tree). An unknown flag, a positional argument, a
`--max` or `--stall` that is not greater than zero, a `--rework-rounds` that
is not a whole number from 0 to 5, two of `--dry-run`,
`--ledger` and `--reset-state` together, and a `--run` without `--ledger` or
with no ID are usage errors with exit code 2.

### The dry run

`specrun --dry-run` changes nothing: no branch is checked out, nothing is
pulled, no session starts, and no state or log is written. It reports the next
step and the package `afspec` would choose, or the waiting packages, and exits
0:

```json
{
  "tool": "specrun",
  "ok": true,
  "status": "done",
  "exit_code": 0,
  "summary": "specrun: dry run; the next step is implement .specs/01_cache",
  "result": {
    "landed": [],
    "all_done": false,
    "waiting": [
      {
        "spec_dir": ".specs/02_search",
        "spec_id": "02",
        "waits_on": ["01"],
        "reason": "it depends on packages that are not finished: 01 is not finished"
      }
    ],
    "dry_run": true,
    "next_step": { "kind": "implement", "spec_dir": ".specs/01_cache" }
  }
}
```

With a forge client, a dry run also reports what the label rules would
change as the labels now stand, for the last package that landed and for
every `af:awaits` issue, and the issues the stop rule would name, writing
nothing: `result.would_change` lists each change with `issue`, `rule`
(`incomplete-labels`, `awaits-finished`), `add` and `remove`, and
`result.would_stop` the defects as `result.stopped.issues` names them; both
are `[]` when there are none, and absent without a forge. Under
`--strict-handoffs`, `result.would_stop` also holds, with or without a forge,
an entry `{spec_dir, reason}` for a next package that does not validate. `result.repair_queue`
lists the repair queue the labels give now, as a reconcile would build it,
each issue with `number`, `title`, `url`, `severity` (or `untested`) and
`created_at`, in order and capped by `--repair-max`; `[]` when it is empty,
and absent without a forge.

A step an earlier run stopped at, and keeps to take up again, comes before
anything else, as in the loop. The dry run reads it from the state file,
without writing it, and reports it with its [diagnosis and
recovery](#a-stopped-step-explained). For an implement step the next start
would run again, `next_step` is that package with `resumes: true`, and the
summary is `specrun: dry run; the next step takes up implement <spec_dir>
again: <cause>`. A dry run is how to see where a stopped run stands.

## The output

The run above ends with:

```json
{
  "tool": "specrun",
  "version": "v1.5.1-57-g25ce0b9 (commit 25ce0b9, built 2026-11-12T18:00:42Z)",
  "ok": true,
  "status": "done",
  "exit_code": 0,
  "summary": "specrun: every package is done, landed 2",
  "warnings": [
    { "code": "skill_mismatch", "severity": "high", "stage": "preflight",
      "message": "the installed af-impl skill is not the one specrun was built with; make install-skills installs this tree's: ~/.claude/skills/af-impl/SKILL.md has sha256 cd159ab9…, specrun was built with d41f18c7…" }
  ],
  "result": {
    "landed": ["01_cache", "02_search"],
    "all_done": true,
    "versions": {
      "specrun": "v1.5.1-57-g25ce0b9 (commit 25ce0b9, built 2026-11-12T18:00:42Z)",
      "skill_path": "~/.claude/skills/af-impl/SKILL.md",
      "skill_sha256": "cd159ab9…",
      "built_skill_sha256": "d41f18c7…",
      "claude": "2.1.322 (Claude Code)",
      "issue": "issue 76b8216 (commit 76b8216, built 2026-10-23T09:42:50Z)"
    },
    "run_id": "20261112T180047Z-7f3a",
    "run_dir": "~/.cache/agent-fox/specrun/widgets/runs/20261112T180047Z-7f3a"
  },
  "duration_ms": 405,
  "started_at": "2026-11-12T18:00:47Z"
}
```

(The samples are the command's output, run against the fake `claude` of the
tests; the home directory is written `~` and the hashes are cut short.)

| Field | Meaning |
|---|---|
| `landed` | the packages that landed in this run, by directory name, in order |
| `all_done` | true when no package is open |
| `waiting` | the open packages that cannot start, each with `spec_dir`, `spec_id`, `waits_on` and `reason` |
| `stopped` | the step the loop stopped at: `step` (`0003-implement-19_speca_gate`), `kind`, `subject` and `reason` (a check of [the loop](#the-loop), the error the session ended with, `stalled`, `interrupted`, or `the session could not start`); `detail`, what the check found, for `review unresolved` each finding, joined by `; `; `findings`, for `review unresolved`, each finding with `id`, `criterion` where it has one, and `text`, and `branch`, the work branch that holds the work; `session_report`, the first paragraph of the session's final message, and `log`, the file that holds it |
| `diagnosis`, `recovery` | for a stop of a step kept to take up again, a preflight that found the working tree not clean or could not check out or pull the base branch, or a dry run with such a step: where the repository stands and what to do, in order ([A stopped step explained](#a-stopped-step-explained)) |
| `dry_run`, `next_step` | under `--dry-run`: `true`, and the step it would take, `kind` and `spec_dir`, with `resumes: true` when it takes up a stopped step, and `verifies`, the check of every package's evidence the step's landing makes after the package's full gate, `speca --verify-evidence --all` |
| `versions` | what the run runs: `specrun`, `skill_path`, `skill_sha256`, `built_skill_sha256`, `claude`, `issue` |
| `stopped_as_asked` | true when an interrupt asked the loop to stop and it stopped between steps, with nothing to take up again |
| `run_id`, `run_dir` | the run's ID and its directory under the log directory; absent when the run stopped before the log directory was ready, and for a dry run |

A stopped run's `summary` is `specrun: stopped at <step>: <reason>; landed <n>`,
and its `error` names the stage: `land` for a check of an implement step,
its result, review, rework and landing included, `stall`, `interrupt`,
`session` (the session could not start, or ended with an error), or `forge`
for the issues a landing owes and the label rules. Its category is `api`, and `retryable` true, for an API error the
session ended with, and `input` for every other stop. `resumable` is true
when the stopped step is kept to take up again, and its `message` then ends
with the diagnosis's `cause`.

### Exit codes

| Code | `status` | Meaning |
|---|---|---|
| `0` | `done` | every package is done, `--max` packages landed, an interrupt asked the loop to stop and it stopped between steps, the dry run reported, the ledger was printed, or the state file was removed |
| `1` | `failed` | a step stopped (stage `land`, `stall`, `interrupt` or `session`), a label rule's forge call failed or the issues a landing owes could not be opened (`forge`), a landed package left a serious defect open or a repair of one failed (`defect`), the next package does not validate under `--strict-handoffs` (`validate`), no package can start (`waiting`, or `graph` for a cycle), the preflight failed (`preflight`: the base branch, `git`, `claude`, the log directory, `--strict-skills`), or the state file refused the start (`state`) |
| `2` | `usage` | a flag or variable that cannot hold, a positional argument, two operations, a `--run` without `--ledger` or with no ID, or a log directory inside the working tree |

### Warning codes

| Code | Severity | Stage | When |
|---|---|---|---|
| `skill_mismatch` | high | preflight | the installed af-impl skill's SHA-256 is not the one `specrun` was built with |
| `skill_not_installed` | high | preflight | no af-impl skill is installed where a session here would load it |
| `forge_unavailable` | low | preflight | a dry run has no forge client; it writes nothing to a forge anyway |
| `reconcile_report_missing` | low | reconcile | the reconcile session wrote no report |
| `deviation_conflict` | low | reconcile | a deviation carries both `af:accepted` and `af:rejected`, and is left alone |
| `trailer_missing` | low | land | a landed package's merge commit has no `AF-Run:` trailer holding one JSON object |
| `work_branch_kept` | low | land | a landed package's work branch could not be deleted on origin, and is kept there |
| `session_unmeasured` | low | ledger | a session's stream could not be read when its step's ledger line was written; the line keeps its kind and minutes without its counts |
| `base_rewritten` | high | land | while a session ran, the base branch stopped holding the commit the session started from, or was deleted |

## What it leaves out

It runs one package
at a time, in dependency order, and has no `--schema` self-description.
