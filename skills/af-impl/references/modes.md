# The modes

Every argument the skill takes beside the package, what it needs, and the
reference that says what it does. Read the reference of each argument given
before §2. A usage error is said in the session, and nothing is read,
written or changed.

| Argument | Needs | What it does | Read |
|---|---|---|---|
| `--reconcile <adopt file> --report <report file>` | no package | adopts the commits and issues of the adopt file; implements no package | [references/reconcile.md](references/reconcile.md) |
| `--repair <issue>` | no package | fixes the one issue given; implements no package | [references/repair.md](references/repair.md) |
| `--unattended` | a package | runs each implement task in a subagent, and asks nothing | [references/unattended.md](references/unattended.md) |
| `--no-merge` | a package | implements it on the checked-out branch and ends when that branch is pushed, with `--unattended` or without | [references/no-merge.md](references/no-merge.md) |
| `--base <branch>` | `--no-merge`, `--rework` or `--review` | names the base branch, a branch of origin; origin's default branch when not given | the reference of the mode |
| `--rework <findings file>` | a package whose tasks are all done | changes its finished work in answer to findings; implies all no-merge.md says of the work branch, the base, the forge and ending at the push, and takes `--base`, `--result` and `--unattended` | [references/rework.md](references/rework.md) |
| `--review` | a package whose tasks are all done, `--findings` and `--result` | reviews the pushed branch that is checked out against the package, and changes nothing | [references/review-branch.md](references/review-branch.md) |
| `--findings <file>` | `--review` | where the review writes its findings | [references/review-branch.md](references/review-branch.md) |
| `--run-result <file>` | `--review` | the result file of the `--no-merge` run that implemented the branch, which the review reads | [references/review-branch.md](references/review-branch.md) |
| `--external-review` | `--no-merge` | leaves the conformance pass's answer for every criterion and its test to the caller's review | [references/no-merge.md](references/no-merge.md) |
| `--result <file>` | `--no-merge`, `--rework` or `--review` | writes the result file, valid against `af-impl-result.v1.json`, as the last thing the run does | the reference of the mode |

## Usage errors

Check them in this order, and say the first that holds:

1. `--result` without `--no-merge`, `--rework` or `--review`: say
   `--result needs --no-merge, --rework or --review`.
2. `--review` without `--findings` or without `--result`: say
   `--review needs --findings and --result`.
3. `--review` with `--no-merge`, `--rework`, `--unattended` or
   `--external-review`: say `--review takes none of --no-merge, --rework,
   --unattended and --external-review`.
4. `--external-review` without `--no-merge`: say
   `--external-review needs --no-merge`.
5. `--findings` or `--run-result` without `--review`: say
   `--findings and --run-result need --review`.
