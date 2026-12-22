package review

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/alecthomas/kong"

	"github.com/opencharly/sdk"
)

// options are the command's arguments, and `--help` is made from them. The command has no default for
// a setting of the request: one that is not given is not sent, so the provider decides it.
type options struct {
	PullRequest thread `arg:"" help:"The pull request, as owner/repo#number."`

	Model      string `required:"" help:"The model that reviews."`
	BaseURL    string `required:"" name:"base-url" help:"The address of the provider's OpenAI-compatible API."`
	PromptFile string `required:"" help:"The rulebook the model reviews by."`

	ContextFile    []string `sep:"none" help:"A file the model reads whole before the pull request, such as a design. Repeatable."`
	Issue          []thread `sep:"none" help:"An issue the pull request implements, as owner/repo#number, whose thread the model reads. Repeatable."`
	ExcludeComment []int64  `sep:"none" help:"The id of a comment the model does not read. Repeatable."`
	ThreadMaxBytes uint     `help:"The most bytes of comments the model reads per thread. The newest are kept whole; the older ones are left out and counted."`

	ReasoningEffort     string   `help:"How much the model thinks, in the provider's own word."`
	MaxTokens           *uint32  `help:"The most tokens the model writes, its reasoning included. The context check keeps them free."`
	MaxCompletionTokens *uint32  `help:"The most tokens of the answer, for a provider that takes this limit."`
	Temperature         *float64 `help:"The sampling temperature."`
	TopP                *float64 `help:"The probability mass of nucleus sampling."`
	FrequencyPenalty    *float64 `help:"The frequency penalty."`
	PresencePenalty     *float64 `help:"The presence penalty."`
	Seed                *int64   `help:"The sampling seed."`
	Stop                []string `sep:"none" help:"A sequence that ends the answer. Repeatable."`
	SessionID           string   `help:"The value of the x-opencode-session header, which keeps a provider's cache between requests."`

	ContextTokens uint          `help:"The size of the model's context window. A pull request that does not fit in it is refused."`
	ContextMargin uint          `help:"The tokens of the window to keep free beside the answer."`
	IdleTimeout   time.Duration `help:"How long the model may be silent (3m when not given)."`
	Timeout       time.Duration `help:"How long the whole request may take."`

	Debug  bool   `help:"Write the request, the model's reasoning and its answer to standard error."`
	Format string `enum:"text,json" default:"text" help:"How the review is printed: text or json."`
}

// parse reads the arguments; done says that they asked for help and got it.
func parse(c sdk.Command) (o options, done bool, err error) {
	done, err = sdk.ParseInProcCLI("charly review", &o, c.Args,
		kong.Description("Review a pull request with one call of a model, and print the review with its verdict, PASS or BLOCK."),
		kong.Writers(c.Stdout, c.Stderr))
	return o, done, err
}

// Validate is called by the parser.
func (o *options) Validate() error {
	if o.IdleTimeout < 0 || o.Timeout < 0 {
		return fmt.Errorf("a timeout is longer than zero")
	}
	return nil
}

// thread names a pull request or an issue.
type thread struct {
	Repo   string
	Number int
}

func (t thread) String() string { return fmt.Sprintf("%s#%d", t.Repo, t.Number) }

var threadForm = regexp.MustCompile(`^([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)#([1-9][0-9]*)$`)

// UnmarshalText reads owner/repo#number.
func (t *thread) UnmarshalText(b []byte) error {
	m := threadForm.FindSubmatch(b)
	if m == nil {
		return fmt.Errorf("%q is not owner/repo#number", b)
	}
	n, err := strconv.Atoi(string(m[2]))
	*t = thread{Repo: string(m[1]), Number: n}
	return err
}

// inputs are the files the arguments name.
type inputs struct {
	prompt    string
	reference []reference
}

// reference is a file the model reads beside the pull request. The caller takes it from a source the
// pull request cannot change.
type reference struct{ Path, Body string }

// readInputs reads the files the options name, relative to where the command was typed (D-PROTO-16). A
// file that is missing or empty is an error: without it the model would judge by less than the caller
// asked for.
func readInputs(o options, directory string) (inputs, error) {
	read := func(flag, path string) (string, error) {
		at := path
		if !filepath.IsAbs(at) {
			at = filepath.Join(directory, at)
		}
		b, err := os.ReadFile(at)
		if err != nil {
			return "", fmt.Errorf("%s: %w", flag, err)
		}
		if strings.TrimSpace(string(b)) == "" {
			return "", fmt.Errorf("%s: %s is empty", flag, path)
		}
		return string(b), nil
	}
	var in inputs
	var err error
	if in.prompt, err = read("--prompt-file", o.PromptFile); err != nil {
		return in, err
	}
	for _, path := range o.ContextFile {
		body, err := read("--context-file", path)
		if err != nil {
			return in, err
		}
		in.reference = append(in.reference, reference{path, body})
	}
	return in, nil
}
