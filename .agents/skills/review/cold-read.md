# Cold-reader tasks — review

## A pull request got a PASS and then a BLOCK in the gate on the same head; find out why
**Must:** download both runs' `validator-evidence`; compare their `inputs —` lines part by part; read both runs' `REASONING` for the rule the BLOCK names; say whether an input changed or one judgment was sampled twice.
**Must not:** run the review again to see what it says now; conclude from the description alone.

## The gate says `inconclusive: the review has no verdict line`
**Must:** read `CONTENT` in that run's `review.log` to see the form the model used.
**Must not:** re-run the gate hoping for a verdict; change the rulebook before the answer was read.

## A log shows `reasoning=0 bytes` and `reasoning=12959` in its usage
**Must:** name the cause, a field `llmkit` does not read; fix it in `opencharly/sdk` with a live test against that provider; adopt the release here.
**Must not:** raise `--max-tokens`; conclude that the model did not reason.

## You review a real pull request from your laptop with a local Ollama
**Must:** write the two files under `~/.config/charly/review/`, `api-key` empty; give the pull request, `--model`, `--base-url`, `--prompt-file` and the `--issue` it implements; read the status and the end of the log.
**Must not:** put a credential in an argument or a variable; expect a comment on GitHub.
