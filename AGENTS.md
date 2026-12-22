# AGENTS.md — plugin-review

Only what this repository adds to the umbrella's `AGENTS.md`.

- **The org's gate runs this command.** Its workflow, `pr-validator.yml` in `opencharly/.github`, passes the
  options, reads the verdict from standard output and sorts the failures by the `inconclusive:` line on
  standard error. A change to an option, to an exit status or to one of those lines changes the workflow
  too, and the two reach the gate together.
- **A new setting is one field of `options`** (`options.go`). Its help text is its documentation.
- **The live tests** read GitHub when `GITHUB_TOKEN` is set, and ask a model when `REVIEW_MODEL` and
  `REVIEW_BASE_URL` name a provider that takes no key. Without them they are skipped; run both before a push.
