# Agent Instructions

@.specs/steering.md

The steering holds the rules for design, tests and documentation. This file
holds how to work here.

## Before you change code

- Read the ADRs in `docs/adr/` that concern the area. They hold decisions the
  code does not show.
- Read only files git tracks. Ignored files are private notes and secrets.

Work from a brief you were handed without repeating these steps.

## Specs

Packages live in `.specs/NN_name/`; finished ones in `.specs/archive/`, for
reference only.

- Read a package with `specr`, and check it and move its tasks with `speca`.
  Never edit `progress.json`, `spec.md` or an activated package's
  `requirements.json` and `tasks.json` by hand.
- Check the signatures in `external_apis` against the installed library.

## Checks

<!-- Replace the commands with the project's own. -->

- While working: the tests of the code you change.
- Closing a spec's task: `speca <package> --gate task`.
- Before merging into `main`: `make check`. It must pass.

## Git

- Branch from `main` as `feature/<name>`. Never commit to `main` directly.
- Conventional commits (`feat:`, `fix:`, `docs:`, ...), holding only files of
  the change. Never add `Co-Authored-By` or any other AI attribution.
- One coherent change per branch, without unrelated fixes.
- When done: push the branch, merge it into `main`, push `main` and stay on
  it with a clean tree. Report what was done and what remains.
