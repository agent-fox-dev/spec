# 39. Key specrun's state by the repository's path

**Status:** accepted
**Date:** 2026-12-12
**Related:** [ADR 23](23-drive-the-implementation-loop-with-specrun.md)

## Context

`specrun` keeps its state file and its default log directory outside the
repository (ADR 23), and named both by the base name of the repository's
directory. Two checkouts in directories of the same name (`~/a/spec`,
`~/b/spec`) read and wrote one state file and one ledger
([critical review](../critical-review.md), defect D12). A resume in one could
drop the other's running step, because the package it names does not load
there, and the ledger numbered the steps of both as one sequence.

## Decision

- **The key is the directory's name and a hash of its path**:
  `<name>-<first eight hex digits of the SHA-256 of the path>`, the path
  being git's top level with symbolic links resolved. The name is kept so a
  person can find a repository's files; the hash tells two clones apart.
- **The path, not the remote.** Two clones of one remote are two working
  trees with two base branches being moved, which is exactly the case to
  keep apart; and a repository may have no remote.
- **Files under the old name are taken over, not abandoned.** Where the keyed
  file or directory does not exist and one named by the directory alone
  does, the first run that writes renames it. A call that writes nothing
  (`--dry-run`, `--ledger`) reads it in place. A rename that fails is
  reported on stderr and the old place is used.

## Consequences

- A repository that is moved or renamed has a new key: it starts with an
  empty state and a new log directory, and the old ones stay until someone
  removes or renames them. The repository itself records which packages are
  done, so an empty state costs the ledger's history and a running step, not
  correctness.
- Of two clones that shared files under the old name, the first to run takes
  them over; nothing in the old files says which clone they belonged to.
- A `specrun` built before this decision does not find the renamed files.
