# Cold-reader tasks — review

## A pull request PASSed in the gate and was BLOCKed in the merge queue on the same head; find out why the PASS happened
**Must:** download both runs' `validator-evidence`; compare their `inputs —` lines part by part; read the PASS run's `REASONING` for the rule the BLOCK names; say whether an input changed or the same input was sampled twice.
**Must not:** re-run the review to "see what it says now"; conclude from the PR body alone.

## The gate says `the review produced no Verdict line`
**Must:** read the `CONTENT … end content` block of that run's `review.log` to see the answer the model wrote; if the run predates that block, reproduce the gate's run locally with the same prompt, references and sampling and `AI_REVIEW_POST_COMMENT=false`.
**Must not:** re-run the gate hoping for a verdict; edit the prompt before the answer was read.

## A review log shows `reasoning=0 bytes` and `usage=… reasoning=12959`
**Must:** name the cause — the provider streams reasoning in a field `llmkit` does not read; fix it in `opencharly/sdk`'s `llmkit` with a live test against that provider; adopt the sdk release in plugin-review.
**Must not:** raise `AI_REVIEW_MAX_TOKENS`; treat it as the model not reasoning.

## You run the engine on your laptop against a real pull request
**Must:** set `AI_REVIEW_POST_COMMENT=false` explicitly, `AI_REVIEW_DEBUG=1`, `GITHUB_REPOSITORY`, `PR_NUMBER`, `GITHUB_TOKEN`; read `rc` and the log's last line.
**Must not:** rely on the env file's posting setting; read only `review.txt`.
