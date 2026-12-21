# The report

What §11 of `af-spec` reports at the end of a run, item by item.

- **The package**: its directory, `spec_id`, `spec_name`, title, status,
  profile, and the artifacts written.
- **The counts**: requirements, criteria, checks by kind and the ones shared
  with `same_as`, execution paths, tasks, and the criteria and paths covered,
  from `speca`'s `traceability`.
- **The review**: rounds, findings, answers (review.md §6); or that none ran,
  and why — `--non-adversarial`, or no fresh subagent.
- **The verdict**: `valid`, and where it is false every error by its rule.
  Then the warnings and the hints you left, each with why.
- **The decisions** this run made that the PRD had left open, the profile
  among them, and anything the person settled.
- **The dependencies**: each package named, with its status, and any that is
  neither sealed nor has its last task done — `af-impl` refuses to implement
  before such a package, so it belongs in the report, not in a footnote.
- **The external API**: what was verified, and what is `verified: false` for
  `af-impl` to confirm.
- **The split**, where §4 found one: the scopes that remain, in order, and
  that each is its own package.
- **The next steps**:

  ```sh
  speca <NN>                   # the package's state, its next task and its verdict
  speca <NN> --status active   # activate it, where it was left in draft
  specr <NN>                   # read it as a coder receives it
  {{invoke af-impl}} <NN>      # implement it
  ```
