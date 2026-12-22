package review

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/opencharly/sdk"
	"github.com/opencharly/sdk/llmkit"
)

func TestAVerdictStandsAloneOnItsLine(t *testing.T) {
	for text, want := range map[string]string{
		"## Review\n\nVerdict: PASS\n":        "PASS",
		"Verdict:  BLOCK  \r\n":               "BLOCK",
		"Verdict: PASS\nMore.\nVerdict: PASS": "PASS",
		"":                                    "",
		"I cannot say.":                       "",
		"I would say Verdict: PASS":           "",
		"Verdict: PASS, mostly":               "",
		"Verdict: PASS\nVerdict: BLOCK\n":     "",
	} {
		got, err := verdictOf(text)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%q: verdict %q and error %v, want %q", text, got, err, want)
		}
		if err != nil && !strings.HasPrefix(err.Error(), "inconclusive: ") {
			t.Errorf("%q: the error is %q", text, err)
		}
	}
}

func TestAReviewFitsInTheWindow(t *testing.T) {
	limit := uint32(100)
	r := reviewer{options: options{ContextTokens: 1000, ContextMargin: 50, MaxTokens: &limit}}
	if err := r.fits(850); err != nil {
		t.Errorf("850 + 100 + 50 of 1000: %v", err)
	}
	if err := r.fits(851); err == nil || !strings.Contains(err.Error(), "inconclusive: the pull request is too large") {
		t.Errorf("851 + 100 + 50 of 1000: %v", err)
	}
	r.ContextTokens = 0
	if err := r.fits(1 << 40); err != nil {
		t.Errorf("without a window: %v", err)
	}
}

func TestWhatEndedACallIsNamed(t *testing.T) {
	var r reviewer
	for _, c := range []struct {
		err  error
		want string
	}{
		{&llmkit.EmptyCompletionError{FinishReason: "length"}, "the model produced no answer"},
		{&llmkit.StallError{}, "the provider stopped streaming"},
		{fmt.Errorf("chat: %w", context.DeadlineExceeded), "longer than --timeout"},
		{os.ErrDeadlineExceeded, "the provider never answered"},
	} {
		err := r.explain(c.err)
		if !strings.HasPrefix(err.Error(), "inconclusive: ") || !strings.Contains(err.Error(), c.want) || !errors.Is(err, c.err) {
			t.Errorf("%v is explained as %q, want %q", c.err, err, c.want)
		}
	}
	if refused := errors.New("401 Unauthorized"); r.explain(refused) != refused {
		t.Error("a refusal of the provider is not its own message")
	}
}

func parseArgs(t *testing.T, more ...string) (options, error) {
	t.Helper()
	o, _, err := parse(sdk.Command{Args: append([]string{"o/r#7", "--model=m", "--base-url=http://x/v1", "--prompt-file=p"}, more...)})
	return o, err
}

func TestASettingReachesTheRequestAndOneNotGivenIsNotSent(t *testing.T) {
	o, err := parseArgs(t)
	if err != nil {
		t.Fatal(err)
	}
	if o.PullRequest != (thread{"o/r", 7}) {
		t.Errorf("the pull request is %v", o.PullRequest)
	}
	p := (&reviewer{options: o}).request().Params
	if p.Temperature != nil || p.Top_p != nil || p.Frequency_penalty != nil || p.Presence_penalty != nil || p.Seed != nil ||
		p.Max_tokens != nil || p.Max_completion_tokens != nil || p.Reasoning_effort != "" || p.Stop != nil {
		t.Errorf("a setting nobody gave is sent: %+v", p)
	}

	o, err = parseArgs(t, "--temperature=0", "--top-p=0.9", "--frequency-penalty=-0.5", "--presence-penalty=0.1", "--seed=-3",
		"--max-tokens=10", "--max-completion-tokens=20", "--reasoning-effort=high", "--stop=a,b", "--stop=c",
		"--idle-timeout=2m", "--timeout=900s", "--session-id=s")
	if err != nil {
		t.Fatal(err)
	}
	c := (&reviewer{options: o, key: "k"}).request()
	p = c.Params
	if *p.Temperature != 0 || *p.Top_p != 0.9 || *p.Frequency_penalty != -0.5 || *p.Presence_penalty != 0.1 || *p.Seed != -3 ||
		*p.Max_tokens != 10 || *p.Max_completion_tokens != 20 || p.Reasoning_effort != "high" || fmt.Sprintf("%q", p.Stop) != `["a,b" "c"]` {
		t.Errorf("the request has %+v", p)
	}
	if c.Model != "m" || c.BaseURL != "http://x/v1" || c.APIKey != "k" || c.IdleTimeout.String() != "2m0s" || c.Timeout.String() != "15m0s" ||
		c.Headers["x-opencode-session"] != "s" || c.MaxRetries != 0 {
		t.Errorf("the request goes out as %+v", c)
	}
}

func TestAMalformedSettingIsRefused(t *testing.T) {
	for _, flag := range []string{
		"--temperature=warm", "--max-tokens=-1", "--timeout=900", "--timeout=-1s", "--idle-timeout=-1s", "--issue=12",
		"--issue=o/r#0", "--exclude-comment=first", "--format=yaml", "--context-tokens=-5", "--no-such-flag", "o/r#8",
	} {
		if _, err := parseArgs(t, flag); err == nil {
			t.Errorf("%s is taken", flag)
		}
	}
}
