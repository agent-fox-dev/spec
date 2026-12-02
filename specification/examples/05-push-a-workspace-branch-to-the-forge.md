<!-- Generated from 05-push-a-workspace-branch-to-the-forge.prd.json. Do not edit: change that file and render it again. -->
# Push a workspace branch to the forge

## Intent

A branch pushed to hub's git server lives in the workspace's trunk and nowhere else until the workspace is archived. For a `standard` workspace there is no way to get a branch from hub to the forge short of archiving, and a pull request on the forge needs the branch there. Hub pushes one named branch of the workspace's trunk to the workspace's `origin`, on request, with the stored credential, serialized like every other git operation on the trunk.

## Goals

- The owner, or a credential with `workspaces:write`, can push one branch of a `standard` workspace from hub to `origin` in one request, and learns the SHA that went and whether `origin` already had it.
- The push uses the workspace's `GIT_PAT` or username and password, resolved as the archive's push resolves them, and the credential appears nowhere in the response, the audit event or the log.
- A push never rewrites history on the forge unless asked: it is a fast-forward push by default and `force` is explicit, audited and refused for the workspace's own branch.
- On a `carry_patch` workspace a registered patch branch is not pushed by this route, and the integration branch never is.
- A person can do it from `afc`.

## Non-goals

- **Automatic mirroring of every branch.** It would make hub's git server a proxy for the forge and change what "pushed to hub" means. A later PRD may add `PUSH_BRANCHES_TO_ORIGIN` with a prefix list once the explicit operation has been used.
- **Pushing to `upstream`.** The upstream of a carry-patch workspace is never pushed to by hub.
- **Deleting a branch on the forge.** `afc` users have the forge.
- **Pull requests.** Hub PRD 02. (`docs/prd/02-serve-the-forge-for-a-workspace.md`)

## Background

The agent-fox service lands a fix on a `standard` workspace as a branch pushed to hub, the only remote it has a credential for, followed by a pull request through hub's forge API. Between the two, the branch has to reach the forge, with the workspace's credential, which only hub holds. For carry-patch workspaces `PUSH_PATCHES_TO_ORIGIN` already mirrors or forwards registered patch branches.

| Piece | Where | What it does today |
|---|---|---|
| The archive's push | `internal/workspace/clone.go`, `github.com/go-git/go-git/v5` v5.19.3 | `defaultArchiveOpenAndPushFn` opens the trunk with go-git and pushes `refs/heads/*` to `git_url` with the resolved credential; a failure is logged and the archive proceeds. |
| Credential resolution | `internal/workspace/clone.go` | `ResolveCloneAuth(store, slug)`: `GIT_PAT`, else `GIT_USERNAME` and `GIT_PASSWORD`, else none. |
| The workspace lock | `internal/wslock` | Every operation that touches the trunk is serialized; handlers answer 409 `workspace_busy` when it is held. |
| Carry-patch push control | `internal/carrypatch/push_control.go`, `internal/carrypatch/push_mirror.go` | The pre-receive and post-push hooks that reject, forward or mirror pushes to registered patch branches. |
| Branch resolution | `internal/gitcmd/branch.go`, `internal/gitcmd/refname.go` | Ref-name validation and local branch lookup. |
| Audit | `internal/audit/emitter.go` | `audit.Emitter`, and `hub.git.push` for pushes received: the event shape and the SSE stream. |

## Requirements

### The operation

```
POST /api/v1/workspaces/:slug/branches/:name/push     {force?: false}   → 200
```

```jsonc
{
  "branch": "fix/42-nil-map",
  "sha": "a3f9c1e…",
  "remote": "origin",
  "remote_url": "https://github.com/acme/widgets.git",   // userinfo removed
  "result": "pushed" | "up_to_date" | "forced"
}
```

**The branch.** `:name` is a branch name (`refs/heads/<name>` in the trunk); a name that is not a valid ref or does not exist in the trunk is 404 `branch_not_found`. The name is taken as given; `fix/42-nil-map` is one path segment with a slash and is escaped as the secrets routes escape keys.

**Fast-forward, or forced.** The push is `refs/heads/<name>:refs/heads/<name>`, fast-forward only. A non-fast-forward refusal from the forge is 409 `non_fast_forward` with the remote's SHA when the forge reports it. With `force: true` the push is `+refs/heads/<name>:…`, the result is `forced`, and the audit event says so.

**Refused before anything is sent.**

- a `carry_patch` workspace's integration branch: 400 `integration_branch` (it is machine-generated; `REBUILD_PUSH_INTEGRATION_BRANCH` is the way);
- a registered patch branch of a `carry_patch` workspace: 400 `patch_branch`, naming `PUSH_PATCHES_TO_ORIGIN`;
- the workspace's own `branch` with `force`: 400 `protected_branch`;
- a workspace that is not `active` or whose clone is not `ready`: 400;
- no credential and a forge that refuses the anonymous push: 502 `forge_unauthenticated`.

**Authentication.** API key, admin token, or a PAT with `workspaces:write`; the owner (hub PRD 04: owner, not member). A bound PAT (hub PRD 03) for this slug qualifies, which is how the service holds it.

**The lock.** Taken for the push, released after; 409 `workspace_busy` when held, including during a rebuild's fetch or final phase, as for sync.

Constraint: **The push itself.** The archive's go-git push with one refspec and the credential from `ResolveCloneAuth`. The function is shared with the archive, which gains nothing and loses nothing.

**Audit.** `hub.branch.push` with `branch`, `sha`, `result`, `force`, the actor, `workspace`; the remote URL with userinfo removed; never a credential. On the SSE stream like every hub event.

### The CLI

```
afc workspace push <slug> <branch> [--force]
```

One JSON document, apikit's exit codes; `--force` prints a one-line warning on stderr before sending.

### A caller lands a branch on the forge

Offline, with a bare repository standing in for the forge over the file transport go-git supports in tests.

1. The caller pushes a branch to hub's git server.
2. The caller sends `POST .../branches/<name>/push`.
3. Hub takes the lock, resolves the credential and pushes the one refspec.
4. The branch appears on the forge at the same SHA; the response says `pushed`.
5. A second call says `up_to_date` and sends no objects.

The request the stand-in forge receives carries the workspace's credential; the response, the audit event and the captured log carry neither the token nor the URL's userinfo.

### A person pushes with afc

`afc workspace push widgets fix/42-nil-map` prints the response and exits 0; with a non-fast-forward it exits non-zero with the error type.

## Design Decisions

1. **One branch per request.** A service landing one fix pushes once; nothing needs more, and a batch is a loop.
2. **No. The service calls the route; a person uses `afc` or the forge.** Forwarding would change what "pushed to hub" means.
3. **Fast-forward only, which refuses a legitimate rewrite of a work-in-progress branch until the caller says `force`.** That is the right default for a credential a service holds.

## Dependencies

- The pull request that follows the push goes through its forge API. (`docs/prd/02-serve-the-forge-for-a-workspace.md`)
- A bound PAT for the slug qualifies as the caller. (`docs/prd/03-bind-a-personal-access-token-to-a-workspace.md`)
- The caller is the owner, not a member. (`docs/prd/04-let-org-members-read-org-workspaces.md`)

## Documentation

| Change | Update |
|---|---|
| the route, the errors, the event | `docs/api.md`, `docs/openapi.yaml` |
| `afc workspace push` | `docs/cli.md` |
| the shared push function and the lock | `docs/architecture.md` |
| the carry-patch refusals | `docs/carry_patch_workflow.md` (one paragraph under "Where patch branches live") |

## Open Questions

> A draft. The spec step does not take this PRD until each of these is a decision.

- **How long may the push take, and what does the caller see when it runs out or the forge is unreachable?** Suggested: A 2-minute deadline, configurable with the other git deadlines; 504 `forge_timeout` past it and 502 `forge_unreachable` when the connection fails.
- **Is `hub.branch.push` emitted for `up_to_date` and for a refused push?**
