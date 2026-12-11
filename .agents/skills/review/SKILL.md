---
name: review
description: 'The `charly review` PR-review engine — assembles the complete PR context
  into

  ONE message and makes ONE model call for a deterministic Verdict: PASS|BLOCK.

  Use to review a PR.'
---

# charly review — PR review engine

`charly review` is OpenCharly's gate reviewer, served by `candy/plugin-review`
(`command:review`, out-of-process over gRPC).

## How it works

ONE path: assemble the COMPLETE PR context (the body, the threads of the issues it
implements, EVERY changed file's full unified diff, the commits, and the comment thread) →
ONE message → ONE model call → extract the deterministic `Verdict: PASS|BLOCK` line → emit
the effects (`--out`, `$GITHUB_OUTPUT`, ONE PR comment). The comment is HOP's verdict
message (the umbrella's `HOP.md`): `## PASS` or `## BLOCK`, `From: pr-validator`, `To:` the
author the description names, `Head:` the reviewed head and the gate's header fields, then
the review as its body; `--out` holds the review alone. The gate's own notices (`## RCA` or
`## ASK` from `pr-validator`, which the gate's HOP leg writes, and the `## validator
INCONCLUSIVE` and `## Auto-closed:` headers the gate writes today) are left out of every
thread read. The body, the per-file diffs and the commits are always whole; each thread keeps its
NEWEST comments whole and, when it exceeds `AI_REVIEW_CONTEXT_THREAD_MAX_BYTES`, summarises
the older ones rather than letting the thread dominate the context.

The prompt is EMBEDDED in the binary (`prompt.md`) — no external file is read at
run time, so a run cannot be redirected by an environment path. Every
model-behaviour knob is an `AI_REVIEW_*` env var, declared in `charly.yml`
(`env_accept`) and consumed in `config.go` — set them as Org/repo GitHub Actions
variables. `AI_REVIEW_DEBUG=1` emits the full request trace AND the model's
reasoning, which is what an RCA needs.

The engine can also be given **reference files** — named local paths supplied by
the caller through `AI_REVIEW_CONTEXT_FILES` (comma-separated). Each is read at run
time and rendered WHOLE, under `### REFERENCE:`, BEFORE the PR body, so the model
reads the canonical project text (the caller supplies the project's `DESIGN.md` from
`main`, wired in the gate workflow's own change) before it judges the diff; a named
file that is missing or empty fails the run closed. The unconditional
`plugin-review: context files=N reference_bytes=M` line is the control against a
stale engine silently ignoring the env — a fail-open: the caller greps
`reference_bytes=` and discards a verdict when a named reference was not loaded.
Each reference is wrapped in a backtick fence LONGER than any fence its own text
contains — a design document carries its own code fences — so the wrapper is never
closed early by its content.

The fail-closed context guard refuses a PR too large for the window rather than
truncating it: split the PR, or raise `AI_REVIEW_CONTEXT_TOKENS`.

## Cross-References

- `/charly-internals:git-workflow` — the PR-only landing + validator gate.
