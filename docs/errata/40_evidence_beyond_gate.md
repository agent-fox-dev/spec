# Erratum: spec 40, evidence beyond the gate

Where the implementation of `.specs/40_evidence_beyond_gate` differs from
the spec, and why.

## Design decision 12: the replay does not export with git archive

**Spec:** design decision 12 of the PRD, and step 5.4 of task 5, export a
failing run's commit with `git archive` piped to `tar` before applying its
patch.

**Code:** `exportCommit` in `cmd/speca/replay.go` reads the commit into an
index of its own (`git read-tree` with `GIT_INDEX_FILE` in a temporary
directory) and checks its files out with `git checkout-index --all
--prefix=<dir>/`. `git archive` applies the `export-ignore` and
`export-subst` attributes of `.gitattributes`: in a repository that uses
them it leaves files out or expands their placeholders, and the replay then
answered `tree_matches: false`, or `not_run` when the patch did not apply,
for a run that was sound. ADR 42 records the decision. Issue #213.

**Test of the delivered behaviour:** `TestReplay_RebuildsTheCommitsOwnFiles`
(`cmd/speca/replay_test.go`): a commit with an `export-ignore` file and an
`export-subst` file is replayed `reproduced` with `tree_matches` true.
