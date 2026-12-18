---
name: review
description: |-
  The `charly review` engine that produces the org gate's PR verdict: running it, configuring it,
  and reading a review's log to find why a verdict was reached. Load before running a review,
  changing the engine, or diagnosing a PASS, a BLOCK or an INCONCLUSIVE.
---

# review — the PR review engine, and reading its evidence

## When to load

Before you run `charly review`, change `candy/plugin-review`, or diagnose a verdict of the
`charly/pr-validator` gate from its run.

## Rules that never bend

1. **One path, one call.** The engine assembles the whole pull request into ONE message, makes
   ONE model call, and parses exactly one `Verdict: PASS|BLOCK` line from the answer. No retry:
   an answer it cannot parse is an INCONCLUSIVE, never a guess.
2. **The input is never truncated.** A pull request that does not fit the window fails closed
   ("PR too large to review in one context"); split the pull request or raise
   `AI_REVIEW_CONTEXT_TOKENS`.
3. **A named reference that does not load fails the run.** Every path in
   `AI_REVIEW_CONTEXT_FILES` is read whole; the engine prints `context files=N reference_bytes=M`,
   and the gate discards a verdict when that line is missing.
4. **A verdict is diagnosed from its own run's log, never by reviewing again.** With
   `AI_REVIEW_DEBUG=1` the log carries the inputs, the request, the reasoning and the answer;
   a second review is a new sample of a stochastic judge, not evidence about the first.
5. **The engine posts nothing.** It writes `--out` and `$GITHUB_OUTPUT`; the gate posts the
   verdict as HOP's message with the umbrella's HOP tools, so a local run leaves the pull request
   untouched.

## The procedure

1. **Configure.** The engine ships no defaults. Only `AI_REVIEW_MODEL`, `AI_REVIEW_BASE_URL`
   and `AI_REVIEW_PROMPT` are required. A request parameter (temperature, `top_p`, penalties,
   reasoning effort, token caps, seed) is sent only when its variable is set, so a provider that
   rejects one is served by leaving it unset, and a local Ollama needs no key. The optional
   variables are `AI_REVIEW_TEMPERATURE`, `AI_REVIEW_TOP_P`, `AI_REVIEW_FREQUENCY_PENALTY`,
   `AI_REVIEW_PRESENCE_PENALTY`, `AI_REVIEW_REASONING_EFFORT`, `AI_REVIEW_MAX_TOKENS`,
   `AI_REVIEW_MAX_COMPLETION_TOKENS` and `AI_REVIEW_SEED`.
   Every knob is an `AI_REVIEW_*` variable: `config.go` reads them, and the gate forwards the
   org variables.
   - `AI_REVIEW_PROMPT` holds the rulebook's text, not a path (required; nothing is embedded).
     The gate supplies the org rulebook there; outside the gate, set it from a file with
     `AI_REVIEW_PROMPT="$(cat rulebook.md)"`.
   - `AI_REVIEW_CONTEXT_FILES` names the reference files. The gate supplies `DESIGN.md` and
     `HOP.md` from the umbrella's `main`.
   - `AI_REVIEW_ISSUES` names the issues whose threads the context carries, and
     `AI_REVIEW_EXCLUDE_COMMENTS` the comment ids it leaves out. The gate reads both from the
     description and the threads with the umbrella's `scripts/gh/cli.ts parse`.
2. **Run it on a pull request** (the plugin binary, or `charly review` with the plugin loaded):

   ```sh
   AI_REVIEW_DEBUG=1 GITHUB_REPOSITORY=<owner>/<repo> PR_NUMBER=<n> \
     GITHUB_TOKEN="$(gh auth token)" AI_REVIEW_OUT=review.txt <engine> > review.log 2>&1; echo rc=$?
   ```

   `rc=0` is one verdict — PASS or BLOCK, the last line of `review.txt`; `rc=1` is no verdict
   (an INCONCLUSIVE or an error, named by the log's last line); `rc=2` is two different verdict
   lines.
3. **Reproduce the gate's run exactly** when you diagnose one: the same `AI_REVIEW_PROMPT` (the
   org rulebook at the commit the run used), the same references, the same `AI_REVIEW_ISSUES`
   and `AI_REVIEW_EXCLUDE_COMMENTS` (the review step's environment in the run log), the same
   sampling variables.
   The run's `validator-evidence` artifact holds its `review.log` and `manifest.txt` (engine
   tag, model, provider):

   ```sh
   gh run download <run-id> -R <owner>/<repo> -n validator-evidence -D <dir>
   ```

4. **Read the log in this order:**
   - `request —` — the sampling knobs and the size of each half of the input;
   - `inputs —` — a 12-hex sha256 per input part: `system`, `description`, `files`, `commits`,
     `comments`, `issues`, each reference, and `user` (the whole message);
   - `REQUEST USER … end request` — the message exactly as sent;
   - `response in` — content, reasoning and usage sizes, and `finish_reason`;
   - `REASONING … end reasoning` — why the model decided;
   - `CONTENT … end content` — the answer exactly as written, before the verdict parse.
5. **Compare two verdicts on one head** by their `inputs —` lines: an equal digest means the
   model saw the same part; the parts whose digests differ are the only inputs that changed.
   Equal inputs with different verdicts are sampling variance, not a changed pull request.

## When it goes wrong

| Symptom | Cause | The ONE action |
|---|---|---|
| `reasoning=0 bytes` while `usage` reports reasoning tokens | The provider streams reasoning in a delta field `llmkit` does not read | Add the field to `llmkit`'s reasoning field list in `opencharly/sdk`, prove it with `TestLive_ReasoningDeltaShape` against that provider, then adopt the release here |
| `inconclusive: the review produced no Verdict line` | The answer has no line-anchored `Verdict: PASS` or `Verdict: BLOCK` | Read `CONTENT` in the run's log for the form the model used; reproduce with step 3 before changing the prompt or the parser |
| A PASS and a later BLOCK on the same head | Two samples of the same judgment, or a changed input | Compare the two `inputs —` lines (step 5); read each run's `REASONING` for the rule one sample applied and the other did not |
| `PR too large to review in one context` | Input plus output reserve exceeds `AI_REVIEW_CONTEXT_TOKENS` | Split the pull request |
| The run has no `context files=` line | A stale engine that ignores `AI_REVIEW_CONTEXT_FILES` | The gate discards the verdict; run the current release |
| A 401 or 403 from the provider | The API key or the provider variables | The keeper's to fix: the key and the `AI_REVIEW_*` variables are org configuration |

## References

None. The landing flow that acts on a verdict is `/charly-internals:git-workflow`; the gate's
workflow is `pr-validator.yml` in `opencharly/.github`.
