# plugin-review

The `charly review` command: it gives a pull request to a model and prints the review with its verdict,
`PASS` or `BLOCK`.

The model reads everything at once: the description, the whole diff of each changed file, the commits,
the comments, and the issues and files you name. It is asked once. With `--context-tokens`, a pull request
that does not fit in the model's context window is refused, not cut. Two options leave comments out:
`--thread-max-bytes` the oldest of a long thread, and `--exclude-comment` one by its id.

## What it provides

- `subcommand:review` — `charly review <owner/repo#number>`.

## Use it

Two files hold the credentials, each with the mode `600`. When `$CHARLY_CONFIG_HOME` is not set, it is
`$XDG_CONFIG_HOME/charly`, which is `~/.config/charly` on most machines.

| File | Holds |
|---|---|
| `$CHARLY_CONFIG_HOME/review/api-key` | the key of the model's provider; an empty file for a provider that takes none, such as a local Ollama |
| `$CHARLY_CONFIG_HOME/review/github-token` | a GitHub token that reads the repository |

```sh
charly review opencharly/charly#1 --prompt-file rulebook.md \
  --model gemma4 --base-url http://localhost:11434/v1
```

`rulebook.md` holds your instructions to the model: what to check, and that the answer has one line
`Verdict: PASS` or `Verdict: BLOCK`. The command adds none of its own.

The review goes to standard output, everything else to standard error. The exit status is 0 when there is
one verdict, `BLOCK` included, and 1 when there is none. `--format json` prints
`{"verdict": "PASS", "text": "…"}`, and nothing when there is no verdict. `charly review --help` lists every
option. Nothing is posted on GitHub.

## OpenCharly

- Documentation: https://opencharly.ai
- Development happens in the [opencharly/opencharly](https://github.com/opencharly/opencharly) umbrella: its README is the development setup, its `AGENTS.md` is the rulebook.
- Issues: file them in this repository, through the org issue form.
