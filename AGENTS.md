# AGENTS.md — plugin-review

Only what this repository adds to the umbrella's `AGENTS.md`.

- **The org's gate runs the `review` that its release of charly carries**, by the workflow `pr-validator.yml`
  in `opencharly/.github`. A change to an option the workflow passes, to an exit status or to an
  `inconclusive:` line needs a change of the workflow, which lands with the release that carries the new
  `review`.
- **A new setting is one field of `#ReviewArgument`** (`schema/review.cue`). Its comment is its help text and its
  documentation. `go test ./params -update` writes the Go type.
- **The live tests** read GitHub when `GITHUB_TOKEN` is set, and ask a model when `REVIEW_MODEL` and
  `REVIEW_BASE_URL` name a provider that takes no key. Without them they are skipped; run both before a push,
  with `go test -count=1 ./...` in the root of the repository.
