// The `review` command: what core passes it in the `config` of a `run` request (#RunInput of spec),
// and what it prints as JSON.
package schema

// #ReviewSubcommand — the arguments after the word `review`. `charly review --help` lists them.
#ReviewSubcommand: {args!: [...string]}

// #ReviewResult — what `review --format json` prints.
#ReviewResult: {
	verdict!: "PASS" | "BLOCK"
	text!:    string // the review as the model wrote it, its verdict line included
}
