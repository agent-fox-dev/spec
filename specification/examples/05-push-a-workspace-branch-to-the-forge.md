<!-- Generated from 05-push-a-workspace-branch-to-the-forge.prd.json. Do not edit: change that file and render it again. -->
# Push a workspace branch to the forge

## Intent

A branch pushed to hub's git server lives in the workspace's trunk and nowhere else until the workspace is archived. For a `standard` workspace there is no way to get a branch from hub to the forge short of archiving, and a pull request on the forge needs the branch there. Hub pushes one named branch of the workspace's trunk to the workspace's `origin`, on request, with the stored credential, serialized like every other git operation on the trunk.

## Goals

- **G-1** The owner, or a credential with `workspaces:write`, can push one branch of a `standard` workspace from hub to `origin` in one request, and learns the SHA that went and whether `origin` already had it.
- **G-2** The push uses the workspace's `GIT_PAT` or username and password, resolved as the archive's push resolves them, and the credential appears nowhere in the response, the audit event or the log.
- **G-3** A push never rewrites history on the forge unless asked: it is a fast-forward push by default and `force` is explicit, audited and refused for the workspace's own branch.
- **G-4** On a `carry_patch` workspace a registered patch branch is not pushed by this route, and the integration branch never is.
- **G-5** A person can do it from `afc`.

## Non-goals

- **NG-1** **Automatic mirroring of every branch.** It would make hub's git server a proxy for the forge and change what "pushed to hub" means. Lands in: a later PRD (`PUSH_BRANCHES_TO_ORIGIN` with a prefix list).
- **NG-2** **Pushing to `upstream`.** The upstream of a carry-patch workspace is never pushed to by hub.
- **NG-3** **Deleting a branch on the forge.** `afc` users have the forge.
- **NG-4** **Pull requests.** Lands in: docs/prd/02-serve-the-forge-for-a-workspace.md.

## Background

The agent-fox service lands a fix on a `standard` workspace as a branch pushed to hub, the only remote it has a credential for, followed by a pull request through hub's forge API. Between the two, the branch has to reach the forge, with the workspace's credential, which only hub holds. For carry-patch workspaces `PUSH_PATCHES_TO_ORIGIN` already mirrors or forwards registered patch branches.

| Piece | Where | What it does today |
|---|---|---|
| The archive's push | `internal/workspace/clone.go` | `defaultArchiveOpenAndPushFn` opens the trunk with go-git and pushes `refs/heads/*` to `git_url` with the resolved credential; a failure is logged and the archive proceeds |
| Credential resolution | `internal/workspace/clone.go` | `ResolveCloneAuth(store, slug)`: `GIT_PAT`, else `GIT_USERNAME` and `GIT_PASSWORD`, else none |
| The workspace lock | `internal/wslock` | serializes every operation that touches the trunk; handlers answer 409 `workspace_busy` when it is held |
| Carry-patch push control | `internal/carrypatch/push_control.go` | the pre-receive and post-push hooks that reject, forward or mirror pushes to registered patch branches |
| Branch resolution | `internal/gitcmd/branch.go` | ref-name validation and local branch lookup |
| Audit | `internal/audit/emitter.go` | `audit.Emitter`: the event shape and the SSE stream; `hub.git.push` for pushes received |

Checks: `make test`, `make lint`.

## Requirements

Actors: **caller** (program): The owner of the workspace, or a credential with `workspaces:write`: an API key, the admin token, or a PAT, a bound PAT for this slug among them.; **person** (person): Someone at a shell with `afc` configured.; **afc** (component); **hub** (component); **forge** (external): The service hosting the workspace's `origin`.

### Surfaces

- **S-1** (http, new) `POST /api/v1/workspaces/:slug/branches/:name/push`

  Request `{force?: false}`, response 200:
  
  ```jsonc
  {
    "branch": "fix/42-nil-map",
    "sha": "a3f9c1e…",
    "remote": "origin",
    "remote_url": "https://github.com/acme/widgets.git",   // userinfo removed
    "result": "pushed" | "up_to_date" | "forced"
  }
  ```

- **S-2** (event, new) `hub.branch.push`

  `branch`, `sha`, `result`, `force`, the actor, `workspace`, and the remote URL with userinfo removed.

- **S-3** (cli, new) `afc workspace push <slug> <branch> [--force]`

### The operation

*AREA-1, serves G-1, G-2, G-3, G-4*

**BEH-1.1 Push one branch, fast-forward.** While the workspace is `active`, its clone is `ready`, and `refs/heads/<name>` exists in the trunk, the caller sends `POST /api/v1/workspaces/:slug/branches/:name/push`. Hub takes the workspace lock, pushes `refs/heads/<name>:refs/heads/<name>` to `origin` with the credential `ResolveCloneAuth` resolves, releases the lock, and emits `hub.branch.push`.

Observed (S-1, S-2):

- 200 with `branch`, `sha`, `remote`, `remote_url` without userinfo, and `result` `pushed`
- the branch is on the forge at the same SHA

Failures:

- **F1** when `:name` is not a valid ref name or does not exist in the trunk: 404 `branch_not_found`; nothing sent to the forge.
- **F2** when the forge refuses the push as a non-fast-forward: 409 `non_fast_forward`, with the remote's SHA when the forge reports it; the forge's branch unchanged.
- **F3** when the branch is the integration branch of a `carry_patch` workspace: 400 `integration_branch`, naming `REBUILD_PUSH_INTEGRATION_BRANCH`; nothing sent to the forge.
- **F4** when the branch is a registered patch branch of a `carry_patch` workspace: 400 `patch_branch`, naming `PUSH_PATCHES_TO_ORIGIN`; nothing sent to the forge.
- **F5** when the workspace is not `active` or its clone is not `ready`: 400; nothing sent to the forge.
- **F6** when the workspace has no credential and the forge refuses the anonymous push: 502 `forge_unauthenticated`.
- **F7** when the workspace lock is held, a rebuild's fetch or final phase included: 409 `workspace_busy`; nothing sent to the forge.
- **F8** when the credential is a PAT with `workspaces:read` only: 403.
- **F9** when the credential is a PAT bound to another slug: 404.

Boundaries:

- `origin` already has the branch at that SHA: 200 with `result` `up_to_date`; no objects are sent.
- a branch name with a slash, `fix/42-nil-map`: one path segment, escaped as the secrets routes escape keys.
- an unregistered branch of a `carry_patch` workspace: pushed as on a `standard` workspace.

Constraint: C-1.

**BEH-1.2 Force the push when asked.** While as BEH-1.1, and the forge's branch has commits the trunk's does not, the caller sends the request with `{force: true}`. Hub pushes `+refs/heads/<name>:refs/heads/<name>`.

Observed (S-1, S-2):

- 200 with `result` `forced`
- the `hub.branch.push` event carries `force: true`

Failures:

- **F1** when the branch is the workspace's own `branch`: 400 `protected_branch`; nothing sent to the forge.

**BEH-1.3 The credential stays in hub.** Always: For any push, the request the forge receives carries the workspace's credential, and nothing hub returns or records does.

Observed (S-1, S-2):

- the response, the `hub.branch.push` event and the log carry neither the token nor the URL's userinfo

No failure: It is an invariant over every outcome of BEH-1.1 and BEH-1.2; a violation is a defect, not an answer a caller gets.

### The CLI

*AREA-2, serves G-5*

**BEH-2.1 Push from the shell.** the person runs `afc workspace push <slug> <branch>`. `afc` calls the route and prints its response.

Observed (S-3):

- one JSON document on stdout
- exit code 0

Failures:

- **F1** when the route answers with an error: a non-zero exit code, apikit's, with the error type.

Boundaries:

- `--force`: a one-line warning on stderr before the request is sent.

### End-to-end flows

**FLOW-1 A caller lands a branch on the forge** (through BEH-1.1, BEH-1.3)

Given a bare repository stands in for the forge, over the file transport go-git supports in tests; the workspace holds a `GIT_PAT`.

1. **caller** pushes `fix/42-nil-map` to hub's git server
2. **caller** sends `POST .../branches/fix%2F42-nil-map/push`
3. **hub** takes the lock, resolves the credential and pushes the one refspec
4. **forge** accepts the push
5. **hub** emits `hub.branch.push` and answers 200 `pushed`
6. **caller** sends the same request again and is answered `up_to_date`

At the end: the forge has the branch at the trunk's SHA; the request the forge received carried the credential; the response, the audit event and the captured log carry neither the token nor the userinfo.

**FLOW-2 A person pushes a branch with afc** (through BEH-2.1, BEH-1.1)

1. **person** runs `afc workspace push widgets fix/42-nil-map`
2. **afc** calls the route
3. **hub** pushes the branch and answers
4. **afc** prints the response and exits 0

At the end: stdout is the response document; the forge has the branch.

### Constraints

- **C-1** Constraint: The push is the one the archive already performs, for one refspec: the function is shared with the archive, which gains nothing and loses nothing.

## Design Decisions

1. **One branch per request.** One branch or several per request? A service landing one fix pushes once; a batch is a loop. Given up: A batch push.
2. **No. The service calls the route; a person uses `afc` or the forge.** Does hub forward pushes on standard workspaces by itself? Forwarding changes what "pushed to hub" means. Given up: Automatic forwarding.
3. **Fast-forward only; `force` is explicit.** What is the default when the forge has diverged? It is the right default for a credential a service holds. Given up: A legitimate rewrite of a work-in-progress branch is refused until the caller says `force`.

## Open Questions

> This PRD is a draft. The spec step refuses it until every question is a decision.

- **Q-1** What does the caller observe when the forge is unreachable or the push runs past its deadline, and how long is the deadline? Proposed: A 2-minute deadline, configured with the other git deadlines; 504 `forge_timeout` past it and 502 `forge_unreachable` when the connection fails, the lock released in both. Blocks BEH-1.1.
- **Q-2** Is `hub.branch.push` emitted for an `up_to_date` result and for a refused push? Proposed: For `pushed`, `forced` and `up_to_date`; a refusal emits nothing. Blocks S-2.

## Dependencies

- `docs/prd/02-serve-the-forge-for-a-workspace.md` (prd, builds on): The pull request that follows the push goes through its forge API.
- `docs/prd/03-bind-a-personal-access-token-to-a-workspace.md` (prd, builds on): A bound PAT for the slug qualifies as the caller.
- `docs/prd/04-let-org-members-read-org-workspaces.md` (prd, builds on): The caller is the owner, not a member.

## Documentation

| Update | Change |
|---|---|
| `docs/api.md` | `POST /api/v1/workspaces/:slug/branches/:name/push` (new) |
| `docs/cli.md` | `afc workspace push <slug> <branch> [--force]` (new) |
| `docs/openapi.yaml` | the route, the errors, the event |
| `docs/architecture.md` | the shared push function and the lock |
| `docs/carry_patch_workflow.md` | the carry-patch refusals, one paragraph under "Where patch branches live" |
