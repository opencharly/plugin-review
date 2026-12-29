---
name: review
description: |-
  Reviewing a pull request with `charly review`, and finding out from its log why it gave a verdict.
  Load before running a review, changing the command, or diagnosing a PASS, a BLOCK or an INCONCLUSIVE
  of the org's gate.
---

# review — reviewing a pull request, and reading why it got its verdict

## When to load

Before you run `charly review`, change `plugin-review`, or diagnose a verdict of the org's gate from its
run.

## Rules that never bend

1. **One call, one verdict.** The model reads the whole pull request in one message and is asked once.
   An answer without a line `Verdict: PASS` or `Verdict: BLOCK`, or with both, is no verdict.
2. **Nothing is cut silently.** A pull request that does not fit in `--context-tokens` is refused. Whole
   comments are left out when you ask for it: the oldest of a long thread with `--thread-max-bytes`, and
   the message says how many, or one with `--exclude-comment`.
3. **A verdict is diagnosed from its own run's log, never by reviewing again.** With `--debug` the log has
   what the model read, thought and answered. A second review is a new sample, not evidence about the
   first.
4. **The command posts nothing.** The gate posts the verdict with the umbrella's HOP tools.

## The procedure

1. **Give it the two credentials**, each in a file only you can read, under `$CHARLY_CONFIG_HOME/review/`
   (without that variable `$XDG_CONFIG_HOME/charly/review/`, so mostly `~/.config/charly/review/`): `api-key`, empty for a provider that takes no
   key, and `github-token`.
2. **Run it.** The pull request, `--model`, `--base-url` and `--prompt-file` are required;
   `charly review --help` lists the rest.

   ```sh
   charly review <owner>/<repo>#<n> --model <model> --base-url <url> --prompt-file rulebook.md \
     --context-file DESIGN.md --issue <owner>/<repo>#<issue> --debug > review.txt 2> review.log; echo rc=$?
   ```

   The prompt file is the whole instruction to the model, so it has to ask for the verdict line of rule 1.
   `--issue` names an issue the pull request implements, so that its thread is read; `--exclude-comment`
   leaves a comment out by its id, the number at the end of its address on GitHub.
   `--context-tokens` is the size of the model's window as the provider runs it; without it nothing checks
   whether the pull request fits. The status is 0 for one verdict, `BLOCK` included, and 1 for none: the
   log, which is standard error, ends with the reason.
3. **Get the log of a gate run.** `<owner>/<repo>` is the pull request's repository, and the run's id is in the
   address of its `validate / validate` check. The download holds the log as `review.log`; the gate runs with
   `--debug`:

   ```sh
   gh run download <run-id> -R <owner>/<repo> -n validator-evidence -D <dir>
   ```

   Repeat a run only to test a change of the rulebook or of the command, never to find out why it gave its
   verdict.

4. **Read the log in this order:** `request —` (the parameters that were sent and the size of the input),
   `inputs —` (a digest per part of it), `REQUEST USER` (the message itself), `response in` (sizes, tokens
   and why the model stopped), `REASONING`, and `CONTENT`, the answer before the verdict is read from it.
5. **Compare two verdicts on one head** by their `inputs —` lines. Parts with equal digests were the same
   for both. When all are equal, the two verdicts are two samples of one judgment.

## When it goes wrong

| Symptom | Cause | The ONE action |
|---|---|---|
| `unmet: secret "…": this host has no …` | The file of that credential does not exist | Write it (step 1) |
| `inconclusive: the review has no verdict line`, or `gives both verdicts` | The answer has the verdict in another form, or both of them | Read `CONTENT` in the log before you change the rulebook or the parser |
| `inconclusive: the model produced no answer` | The model spent its tokens on reasoning | More `--max-tokens`, or less `--reasoning-effort` |
| `inconclusive: the model repeats itself` | The model fell into a loop, and the call was ended there | Ask for the review again; a larger `--max-tokens` only makes the loop longer |
| `inconclusive: the pull request is too large for one review` | The input and the room for the answer exceed `--context-tokens` | Split the pull request |
| `reasoning=0 bytes` while `usage` counts reasoning tokens | The provider sends its reasoning in a field `llmkit` does not read | Add the field to `llmkit` in `opencharly/sdk`, prove it with its live test against that provider, then adopt the release |
| A PASS and a later BLOCK on one head | Another input, or another sample | Step 5, then each run's `REASONING` for the rule only one of them applied |
| 401 or 403 from the provider | The key does not fit the address or the model | Correct `api-key`, `--base-url` or `--model`; for the gate, ask the keeper |

## References

None. What follows a verdict is `/charly-internals:git-workflow`.
