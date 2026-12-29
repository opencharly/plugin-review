package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/opencharly/plugin-review/params"
	"github.com/opencharly/sdk/llmkit"
	"github.com/opencharly/sdk/plugintest"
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
	limit := int64(100)
	r := reviewer{options: options{ReviewArgument: params.ReviewArgument{Context_tokens: 1000, Context_margin: 50, Max_tokens: &limit}}}
	if err := r.fits(850); err != nil {
		t.Errorf("850 + 100 + 50 of 1000: %v", err)
	}
	if err := r.fits(851); err == nil || !strings.Contains(err.Error(), "inconclusive: the pull request is too large") {
		t.Errorf("851 + 100 + 50 of 1000: %v", err)
	}
	r.Context_tokens = 0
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
		{&llmkit.RepetitionError{}, "the model repeats itself"},
		{fmt.Errorf("chat: %w", context.DeadlineExceeded), "longer than --timeout"},
		{os.ErrDeadlineExceeded, "the provider never answered"},
	} {
		err := r.explain(c.err)
		if !strings.HasPrefix(err.Error(), "inconclusive: ") || !strings.Contains(err.Error(), c.want) || !errors.Is(err, c.err) {
			t.Errorf("%v is explained as %q, want %q", c.err, err, c.want)
		}
	}
	if got := reasoningOf(fmt.Errorf("chat: %w", &llmkit.RepetitionError{Reasoning: "again and again"})); got != "again and again" {
		t.Errorf("the log keeps %q of a model that repeats itself, not its reasoning", got)
	}
	if refused := errors.New("401 Unauthorized"); r.explain(refused) != refused {
		t.Error("a refusal of the provider is not its own message")
	}
}

// asked are the options of a call whose config is that of a minimal one and more.
func asked(t *testing.T, more string) (options, error) {
	t.Helper()
	var a params.ReviewArgument
	if err := json.Unmarshal([]byte(`{"pull_request":"o/r#7","model":"m","base_url":"http://x/v1","prompt_file":"p","idle_timeout":"3m"`+more+`}`), &a); err != nil {
		t.Fatal(err)
	}
	return optionsOf(a)
}

func TestASettingReachesTheRequestAndOneNotGivenIsNotSent(t *testing.T) {
	o, err := asked(t, "")
	if err != nil {
		t.Fatal(err)
	}
	if o.pullRequest != (thread{"o/r", 7}) {
		t.Errorf("the pull request is %v", o.pullRequest)
	}
	c := (&reviewer{options: o}).request()
	p := c.Params
	if p.Temperature != nil || p.Top_p != nil || p.Frequency_penalty != nil || p.Presence_penalty != nil || p.Seed != nil ||
		p.Max_tokens != nil || p.Max_completion_tokens != nil || p.Reasoning_effort != "" || p.Stop != nil {
		t.Errorf("a setting nobody gave is sent: %+v", p)
	}
	if c.IdleTimeout.String() != "3m0s" || c.Headers != nil {
		t.Errorf("the request goes out as %+v", c)
	}

	o, err = asked(t, `,"temperature":0,"top_p":0.9,"frequency_penalty":-0.5,"presence_penalty":0.1,"seed":-3,"max_tokens":10,
		"max_completion_tokens":20,"reasoning_effort":"high","stop":["a,b","c"],"idle_timeout":"2m","timeout":"900s","session_id":"s","issue":["o/r#8"]`)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.issues) != 1 || o.issues[0] != (thread{"o/r", 8}) {
		t.Errorf("the issues are %v", o.issues)
	}
	c = (&reviewer{options: o, key: "k"}).request()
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

// TestASettingTooLargeIsRefused: the definition says which form a value has, and not how large the number in it is.
func TestASettingTooLargeIsRefused(t *testing.T) {
	const large = "99999999999999999999"
	for _, more := range []string{`"pull_request":"o/r#` + large + `"`, `"issue":["o/r#` + large + `"]`, `"idle_timeout":"` + large + `h"`, `"timeout":"` + large + `h"`} {
		if _, err := asked(t, ","+more); err == nil || !strings.Contains(err.Error(), large) {
			t.Errorf("%s: %v", more, err)
		}
	}
}

func TestTheDefinitionTakesASetting(t *testing.T) {
	const minimal = `{pull_request:"o/r#7",model:"m",base_url:"x",prompt_file:"p"`
	takes := map[string]bool{minimal + `}`: true, `{model:"m",base_url:"x",prompt_file:"p"}`: false, `{pull_request:"o/r#7"}`: false}
	for _, more := range []string{`temperature:0`, `temperature:0.7`, `seed:-3`, `max_tokens:10`, `timeout:"900s"`, `issue:["o/r#1","a/b#2"]`, `exclude_comment:[5]`, `debug:true`} {
		takes[minimal+`,`+more+`}`] = true
	}
	for _, more := range []string{`temperature:"warm"`, `max_tokens:-1`, `timeout:"900"`, `timeout:"-1s"`, `idle_timeout:"-1s"`, `issue:["12"]`,
		`issue:["o/r#0"]`, `exclude_comment:["first"]`, `context_tokens:-5`, `format:"json"`, `no_such_option:1`} {
		takes[minimal+`,`+more+`}`] = false
	}
	plugintest.Schema(t, map[string]map[string]bool{"#ReviewArgument": takes})
}
