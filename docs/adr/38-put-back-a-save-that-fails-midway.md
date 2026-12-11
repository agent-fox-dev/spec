# 38. Put back a save that fails midway

**Status:** accepted
**Date:** 2026-12-12
**Related:** [ADR 14](14-commit-the-rendered-package-beside-its-json.md), [ADR 37](37-compare-the-progress-file-before-writing-it.md)

## Context

A save writes up to six files of a package: `prd.md`, `requirements.json`,
`tasks.json`, `progress.json`, `architecture.md` when there is one, and the
render `spec.md`. The format calls this one all-or-nothing write. The library
wrote each file to a temporary file and then renamed them one by one
([critical review](../critical-review.md), defect D6):

- a rename that failed after others had succeeded left new and old files
  side by side, and the save returned its error with nothing put back;
- the temporary files are created with mode `0600`, and the rename kept that
  mode, so every save turned a package's files private, whatever mode they
  had in the repository.

A file system has no rename of several files at once. One atomic step would
need the package to be one directory swapped for another, which changes the
directory's identity under every reader and under git, or a journal that
every reader has to replay. Both are a larger change than the fault.

## Decision

- **A save that fails puts the package back.** Once every new file is
  written and synced, the save keeps what is there, a hard link to each file
  it is about to replace (its bytes, where the file system has no links).
  A rename that fails renames the links back over the files already
  replaced and removes the files the save created. The error says so when
  that itself fails, and names the files left new.
- **A written file keeps the mode of the file it replaces.** A file the save
  creates gets `0644`.
- **The directory is synced after the renames**, where the platform can sync
  a directory, so the renames reach the disk together.
- **A save cut short by the death of the process is not undone.** The files
  renamed before it stay new and the rest old. The render is the last file
  renamed, so where the files differ in anything the render shows, a package
  in that state has a `spec.md` that is not the render of its artifacts.
  Rule `rendered` reports that as an error for a draft or active package.
  `speca <package> --render` is not the repair: the artifacts are checked
  out again from git, or the change is made again.
  The format (§3) says this.

## Consequences

- `afspec` has one function, `replaceFiles`, that both `Save` and
  `SaveProgress` write through.
- A package's files keep the mode git checked them out with; the advice to
  `chmod` them after an activation is gone from the documentation.
- A save leaves, for the time between its first and its last rename, one
  `<name>.bak.<random>` link per replaced file beside the `<name>.tmp.<random>`
  files; both are removed on every way out.
- What the render leaves out is the progress, and that is one file: a save
  that changes only task states changes `progress.json` alone, in one
  rename, so no crash leaves it half done.
- Nothing detects a crash for certain. A reader that needs to know compares
  the package with version control.
