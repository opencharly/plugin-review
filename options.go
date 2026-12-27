package review

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/opencharly/plugin-review/params"
	"github.com/opencharly/spec/spec"
)

// options are the arguments of the command, which core has checked by its definition (D-CLI-8), and what the review
// reads from their text. A setting of the request that is not given is not sent, so the provider decides it.
type options struct {
	params.ReviewArgument

	pullRequest   thread
	issues        []thread
	idle, timeout time.Duration
}

func optionsOf(a params.ReviewArgument) (o options, err error) {
	o = options{ReviewArgument: a}
	if o.pullRequest, err = threadOf(a.Pull_request); err != nil {
		return o, err
	}
	for _, issue := range a.Issue {
		t, err := threadOf(issue)
		if err != nil {
			return o, err
		}
		o.issues = append(o.issues, t)
	}
	if o.idle, err = time.ParseDuration(string(a.Idle_timeout)); err != nil {
		return o, fmt.Errorf("--idle-timeout: %w", err)
	}
	if a.Timeout != "" {
		if o.timeout, err = time.ParseDuration(string(a.Timeout)); err != nil {
			return o, fmt.Errorf("--timeout: %w", err)
		}
	}
	return o, nil
}

// thread names a pull request or an issue.
type thread struct {
	Repo   string
	Number int
}

func (t thread) String() string { return fmt.Sprintf("%s#%d", t.Repo, t.Number) }

// threadOf reads owner/repo#number.
func threadOf(name params.Thread) (thread, error) {
	repo, number, _ := strings.Cut(string(name), "#")
	n, err := strconv.Atoi(number)
	if err != nil {
		return thread{}, fmt.Errorf("%s: %w", name, err)
	}
	return thread{Repo: repo, Number: n}, nil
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
func readInputs(o params.ReviewArgument, directory string) (inputs, error) {
	read := func(flag string, name spec.Text) (string, error) {
		path := string(name)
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
	if in.prompt, err = read("--prompt-file", o.Prompt_file); err != nil {
		return in, err
	}
	for _, path := range o.Context_file {
		body, err := read("--context-file", path)
		if err != nil {
			return in, err
		}
		in.reference = append(in.reference, reference{string(path), body})
	}
	return in, nil
}
