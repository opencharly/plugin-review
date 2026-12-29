package review

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/opencharly/sdk/githubkit"
	"github.com/opencharly/sdk/llmkit"
	"github.com/opencharly/spec/spec"
)

// reviewer is one review: the options and files it was asked with, and the credentials of the call.
type reviewer struct {
	options
	inputs

	key    string // of the model's provider; empty for one that takes none
	github *githubkit.Client
	log    io.Writer
}

// review reads the pull request, calls the model once and takes the verdict from its answer. A failed
// call is not repeated: the same request would most likely fail the same way, at the same cost.
func (r *reviewer) review(ctx context.Context) (result, error) {
	pr, err := r.fetch(ctx)
	if err != nil {
		return result{}, err
	}
	message := r.message(pr)
	// The provider counts the tokens only after the call. English text and code have about 0.29 per byte.
	if err := r.fits(int64(float64(len(r.prompt)+len(message)) * 0.30)); err != nil {
		return result{}, err
	}
	if err := r.logRequest(pr, message); err != nil {
		return result{}, err
	}

	start := time.Now()
	answer, err := llmkit.Chat(ctx, r.request(), llmkit.ToSDKMessages([]llmkit.Message{
		{Role: "system", Content: &r.prompt},
		{Role: "user", Content: &message},
	}), nil)
	if err != nil {
		return result{}, errors.Join(r.explain(err), r.debug("FAILED after %v, reasoning:\n%s\nend failed reasoning", time.Since(start), reasoningOf(err)))
	}
	var text string
	if answer.Content != nil {
		text = *answer.Content
	}
	var used llmkit.Usage
	if answer.Usage != nil {
		used = *answer.Usage
	}
	if err := r.debug("response in %v — content=%d bytes reasoning=%d bytes finish_reason=%q usage=(prompt=%d completion=%d total=%d reasoning=%d)\nREASONING\n%s\nend reasoning\nCONTENT\n%s\nend content",
		time.Since(start), len(text), len(answer.Reasoning), answer.FinishReason,
		used.PromptTokens, used.CompletionTokens, used.TotalTokens, used.ReasoningTokens, answer.Reasoning, text); err != nil {
		return result{}, err
	}
	if err := r.fits(int64(used.PromptTokens)); err != nil {
		return result{}, err
	}
	verdict, err := verdictOf(text)
	return result{Verdict: verdict, Text: text}, err
}

// request is the model's configuration. A parameter without an option given is not sent.
func (r *reviewer) request() llmkit.Config {
	c := llmkit.Config{
		BaseURL:     string(r.Base_url),
		Model:       string(r.Model),
		APIKey:      r.key,
		IdleTimeout: r.idle,
		Timeout:     r.timeout,
		Params: spec.LLMParams{
			Temperature:           r.Temperature,
			Top_p:                 r.Top_p,
			Frequency_penalty:     r.Frequency_penalty,
			Presence_penalty:      r.Presence_penalty,
			Seed:                  r.Seed,
			Reasoning_effort:      string(r.Reasoning_effort),
			Max_tokens:            r.Max_tokens,
			Max_completion_tokens: r.Max_completion_tokens,
		},
	}
	if len(r.Stop) > 0 {
		c.Params.Stop = texts(r.Stop)
	}
	if string(r.Session_id) != "" {
		c.Headers = map[string]string{"x-opencode-session": string(r.Session_id)}
	}
	return c.Normalize()
}

func texts(from []spec.Text) (to []string) {
	for _, text := range from {
		to = append(to, string(text))
	}
	return to
}

// fits refuses input that leaves no room for the answer in the model's window.
func (r *reviewer) fits(input int64) error {
	var answer int64
	if r.Max_tokens != nil {
		answer = *r.Max_tokens
	}
	if r.Context_tokens == 0 || input+answer+r.Context_margin <= r.Context_tokens {
		return nil
	}
	return fmt.Errorf("inconclusive: the pull request is too large for one review: about %d tokens of input, %d for the answer and %d of margin do not fit in the %d of --context-tokens; split the pull request",
		input, answer, r.Context_margin, r.Context_tokens)
}

// explain says what ended a call that the provider did not refuse. None of these is a verdict.
func (r *reviewer) explain(err error) error {
	var empty *llmkit.EmptyCompletionError
	var stall *llmkit.StallError
	var repetition *llmkit.RepetitionError
	var network net.Error
	switch {
	case errors.As(err, &repetition):
		return fmt.Errorf("inconclusive: the model repeats itself; ask for the review again: %w", err)
	case errors.As(err, &empty):
		return fmt.Errorf("inconclusive: the model produced no answer; give it more --max-tokens or less --reasoning-effort: %w", err)
	case errors.As(err, &stall):
		return fmt.Errorf("inconclusive: the provider stopped streaming: %w", err)
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("inconclusive: the request took longer than --timeout: %w", err)
	case errors.As(err, &network) && network.Timeout():
		return fmt.Errorf("inconclusive: the provider never answered: %w", err)
	}
	return err
}

// reasoningOf is what the model thought before a call failed.
func reasoningOf(err error) string {
	var empty *llmkit.EmptyCompletionError
	var stall *llmkit.StallError
	var repetition *llmkit.RepetitionError
	switch {
	case errors.As(err, &repetition):
		return repetition.Reasoning
	case errors.As(err, &empty):
		return empty.Reasoning
	case errors.As(err, &stall):
		return stall.Reasoning
	}
	return ""
}

var verdictLine = regexp.MustCompile(`(?m)^Verdict:[ \t]*(PASS|BLOCK)[ \t]*\r?$`)

// verdictOf reads the verdict from the lines that hold nothing else. An answer without one, or with
// both, is no verdict.
func verdictOf(text string) (string, error) {
	verdict := ""
	for _, m := range verdictLine.FindAllStringSubmatch(text, -1) {
		if verdict != "" && verdict != m[1] {
			return "", errors.New("inconclusive: the review gives both verdicts")
		}
		verdict = m[1]
	}
	if verdict == "" {
		return "", errors.New("inconclusive: the review has no verdict line")
	}
	return verdict, nil
}

// logRequest writes what the model is asked, and a digest of each part of it, so that two reviews of
// one head can be compared by what each of them read.
func (r *reviewer) logRequest(pr *pullRequest, message string) error {
	if !r.Debug {
		return nil
	}
	var digests strings.Builder
	for _, part := range []struct {
		name string
		text any
	}{
		{"system", r.prompt},
		{"description", pr.Body},
		{"files", pr.files},
		{"commits", pr.commits},
		{"comments", pr.comments},
		{"issues", issueParts(pr.issues)},
		{"references", r.reference},
		{"user", message},
	} {
		b, err := json.Marshal(part.text)
		if err != nil {
			return err
		}
		fmt.Fprintf(&digests, " %s=%.12x", part.name, sha256.Sum256(b))
	}
	asked := r.request()
	asked.APIKey = ""
	params, err := json.Marshal(asked.Params)
	if err != nil {
		return err
	}
	return r.debug("request — model=%s params=%s timeout=%v idle=%v context_bytes=(system=%d user=%d)\ninputs —%s\nREQUEST USER\n%s\nend request",
		asked.Model, params, asked.Timeout, asked.IdleTimeout, len(r.prompt), len(message), digests.String(), message)
}

// issueParts are the texts of the issues and their comments.
func issueParts(issues []issue) (parts []any) {
	for _, i := range issues {
		parts = append(parts, i.thread, i, i.comments)
	}
	return parts
}

func (r *reviewer) debug(format string, a ...any) error {
	if !r.Debug {
		return nil
	}
	_, err := fmt.Fprintf(r.log, "review[debug]: "+format+"\n", a...)
	return err
}
