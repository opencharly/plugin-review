package pluginreview

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// config.go — THE single configuration surface for the review engine.
//
// One struct, one constructor (FromEnv), one place every knob is named. Every
// field maps to exactly one AI_REVIEW_* env var; the values arrive through the
// PROCESS ENVIRONMENT (charly's commandExecEnv passes the ambient env to an
// out-of-process plugin), so an operator sets them as GitHub Actions org/repo
// variables or in the shell.
//
// Every var is also DECLARED in the candy's charly.yml (env_accept, with default
// var: values) as the documented surface and single source of truth. NOTE: charly
// does not yet INJECT a candy var: block into a command plugin's environment (the
// dispatch env is the ambient environ + CHARLY_BIN); wiring that is the charly
// env-injection cutover. Until then the charly.yml declaration documents the
// surface and TestConfigSurfaceMatchesCharlyYML asserts the declaration list
// EQUALS what FromEnv reads, so a knob cannot silently drift out of lockstep.

// Config is the fully-resolved review configuration.
type Config struct {
	// ── identity ────────────────────────────────────────────────────────────
	PR   int    // PR number (required)
	Repo string // owner/repo (required)

	// ── provider / model ────────────────────────────────────────────────────
	Provider string
	Model    string
	BaseURL  string
	APIKey   string

	// ── model behaviour (every one env-configurable) ────────────────────────
	// Every request parameter below is sent ONLY when its environment variable is
	// set: an unset or empty variable omits the field, so a provider is never sent a
	// value nobody configured (and one that rejects a field is served by leaving its
	// variable unset). The org workflow forwards an unset var as "", which omits it.
	//
	// ReasoningEffort selects the thinking depth (AI_REVIEW_REASONING_EFFORT): the
	// provider's effort word (low | medium | high | max | none). Thinking is
	// disabled only by the explicit word `none`; omitting the field leaves the
	// provider's own default.
	ReasoningEffort string
	// MaxTokens is the SHARED reasoning+answer budget (AI_REVIEW_MAX_TOKENS), also
	// the output reserve of the context guard. 0, unset, omits it.
	MaxTokens int64
	// MaxCompletionTokens is the answer-only budget for providers that separate
	// it (AI_REVIEW_MAX_COMPLETION_TOKENS). Nil omits the field.
	MaxCompletionTokens *int64
	// Temperature (AI_REVIEW_TEMPERATURE). Nil omits the field.
	Temperature *float64
	// TopP is the nucleus-sampling probability mass (AI_REVIEW_TOP_P). Nil, the
	// default, sends no top_p: a provider that rejects it (Anthropic answers 400)
	// is served with the variable unset, and one that tunes it sets it.
	TopP *float64
	// Seed forces determinism where the provider supports it (AI_REVIEW_SEED).
	Seed *int64
	// Stop sequences (AI_REVIEW_STOP, comma-separated).
	Stop []string
	// FrequencyPenalty / PresencePenalty (AI_REVIEW_FREQUENCY_PENALTY /
	// AI_REVIEW_PRESENCE_PENALTY). Nil, the default, sends neither.
	FrequencyPenalty *float64
	PresencePenalty  *float64

	// ── timeouts ────────────────────────────────────────────────────────────
	// StreamIdleTimeout bounds SILENCE between streamed chunks — the primary
	// bound for a streaming provider (AI_REVIEW_STREAM_IDLE_TIMEOUT seconds).
	StreamIdleTimeout time.Duration
	// AttemptTimeout is the whole-request cap (AI_REVIEW_ATTEMPT_TIMEOUT
	// seconds). Optional; unset leaves the request without a whole-request cap.
	AttemptTimeout time.Duration

	// ── context guard (fail-closed) ─────────────────────────────────────────
	// ContextTokens is the model's window (AI_REVIEW_CONTEXT_TOKENS). The
	// assembled context + the output reserve must fit it, or the run fails hard
	// with an actionable class — a review is never silently truncated.
	ContextTokens int
	// ContextMarginTokens is the headroom kept below it (AI_REVIEW_CONTEXT_MARGIN).
	ContextMarginTokens int
	// ThreadMaxBytes bounds the assembled COMMENT THREAD only
	// (AI_REVIEW_CONTEXT_THREAD_MAX_BYTES). The PR body, every changed file's
	// full patch, and the commits are NEVER bounded — the prompt reviews every
	// file LINE BY LINE. The thread is the one section that grows without limit
	// (a long review round trip; the comments AI_REVIEW_EXCLUDE_COMMENTS names are dropped
	// from it), and on a real PR it measured ~116 KB of a 146 KB context — the size at
	// which the model entered a degenerate repetition collapse and returned no
	// verdict (see renderCommentThread). Optional; unset or 0 leaves the thread unbounded.
	ThreadMaxBytes int

	// ── references ──────────────────────────────────────────────────────────
	// ContextFiles are named LOCAL files read at run time and appended to the
	// model context BEFORE the PR body (AI_REVIEW_CONTEXT_FILES, comma-separated).
	// The caller supplies the project's DESIGN.md from `main` here (the gate
	// workflow is wired in its own change), so the C3 check judges the diff against
	// the requirement text, not the author's map. A named file that is missing or
	// empty fails the run closed (see loadReferences).
	ContextFiles []string

	// ── prompt ──────────────────────────────────────────────────────────────
	// Prompt is the review rulebook, REQUIRED from AI_REVIEW_PROMPT (an org
	// variable passed to the runner as an env var): nothing is embedded in the
	// binary, so the project's real template — its rulebook, its designated maintainer
	// logins — lives in configuration, never in the binary. There is exactly ONE
	// prompt mechanism: no file path, no append knob.
	Prompt string

	// ── the threads the caller names ────────────────────────────────────────
	// Issues are the issues the pull request implements, whose threads the context carries
	// (AI_REVIEW_ISSUES, comma-separated `owner/repo#n`). The caller reads them from the
	// description with the umbrella's HOP tools (`scripts/gh/cli.ts parse`): the engine
	// parses no HOP message itself.
	Issues []string
	// ExcludeComments are the ids of the comments the context leaves out
	// (AI_REVIEW_EXCLUDE_COMMENTS, comma-separated): the gate's own notices, which carry no
	// review finding, named by the caller with the same tools.
	ExcludeComments []string

	// ── effects ─────────────────────────────────────────────────────────────
	// OutPath writes the review body to a file (AI_REVIEW_OUT or --out). The verdict
	// comment is the caller's: the engine posts nothing.
	OutPath string

	// ── debug ───────────────────────────────────────────────────────────────
	// Debug emits the per-request trace AND dumps the full reasoning text
	// (AI_REVIEW_DEBUG). There is no separate reasoning knob: an RCA always needs
	// the reasoning, and the reasoning is exactly what a runaway diagnosis reads.
	Debug bool

	// ── session affinity (the engine's x-opencode-session header) ──────────
	SessionID string
}

// FromEnv builds the Config from the process environment. It is THE constructor:
// the command path, the tests and any embedder call it. It cannot fail — a
// missing or malformed value falls back to the documented default; the required
// identity is checked by Validate() before any network call.
func FromEnv() Config {
	c := Config{
		Provider:            envStr("AI_REVIEW_PROVIDER"),
		Model:               envStr("AI_REVIEW_MODEL"),
		BaseURL:             envStr("AI_REVIEW_BASE_URL"),
		APIKey:              envStr("AI_REVIEW_API_KEY"),
		ReasoningEffort:     envStr("AI_REVIEW_REASONING_EFFORT"),
		MaxTokens:           envInt64("AI_REVIEW_MAX_TOKENS"),
		StreamIdleTimeout:   envSeconds("AI_REVIEW_STREAM_IDLE_TIMEOUT"),
		AttemptTimeout:      envSeconds("AI_REVIEW_ATTEMPT_TIMEOUT"),
		ContextTokens:       envInt("AI_REVIEW_CONTEXT_TOKENS"),
		ContextMarginTokens: envInt("AI_REVIEW_CONTEXT_MARGIN"),
		ContextFiles:        envList("AI_REVIEW_CONTEXT_FILES"),
		Prompt:              envStr("AI_REVIEW_PROMPT"),
		Issues:              envList("AI_REVIEW_ISSUES"),
		ExcludeComments:     envList("AI_REVIEW_EXCLUDE_COMMENTS"),
		Debug:               envBool("AI_REVIEW_DEBUG"),
		SessionID:           sessionID(),
	}
	c.MaxCompletionTokens = envInt64Ptr("AI_REVIEW_MAX_COMPLETION_TOKENS")
	c.Temperature = envFloatPtr("AI_REVIEW_TEMPERATURE")
	c.TopP = envFloatPtr("AI_REVIEW_TOP_P")
	c.Seed = envInt64Ptr("AI_REVIEW_SEED")
	c.FrequencyPenalty = envFloatPtr("AI_REVIEW_FREQUENCY_PENALTY")
	c.PresencePenalty = envFloatPtr("AI_REVIEW_PRESENCE_PENALTY")
	c.Stop = envList("AI_REVIEW_STOP")
	// The thread bound is the ONE knob whose 0 is meaningful (disabled), so it
	// uses the pointer reader rather than envInt: an operator raising the bound
	// can also turn it OFF to reproduce the unbounded behaviour for an RCA.
	if p := envInt64Ptr("AI_REVIEW_CONTEXT_THREAD_MAX_BYTES"); p != nil && *p >= 0 {
		c.ThreadMaxBytes = int(*p)
	}

	// identity: PR_NUMBER then the pull_request event payload; --repo/args are
	// merged by the command parser after this returns.
	if v := envStr("PR_NUMBER"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			c.PR = n
		}
	}
	if c.PR == 0 {
		c.PR = prFromEventPath(envStr("GITHUB_EVENT_PATH"))
	}
	c.Repo = envStr("GITHUB_REPOSITORY")
	c.OutPath = envStr("AI_REVIEW_OUT")
	return c
}

// Validate checks the required identity and bounds. A failure is returned BEFORE
// any network call, so a misconfigured run costs nothing.
func (c Config) Validate() error {
	if c.PR <= 0 {
		return fmt.Errorf("no pull request: set PR_NUMBER, pass `pr <N>`, or run under a pull_request event")
	}
	if !strings.Contains(c.Repo, "/") {
		return fmt.Errorf("no repository: set GITHUB_REPOSITORY, pass --repo owner/repo")
	}
	// The engine ships NO defaults. Only what a request cannot be made without is
	// required: where to send it, which model, and the rulebook. Everything else —
	// the provider label, the API key (a local Ollama needs none), the timeouts, the
	// context limits and every request parameter — is optional and applies only when
	// its variable is set.
	var unset []string
	need := func(set bool, name string) {
		if !set {
			unset = append(unset, name)
		}
	}
	need(c.Model != "", "AI_REVIEW_MODEL")
	need(c.BaseURL != "", "AI_REVIEW_BASE_URL")
	need(c.Prompt != "", "AI_REVIEW_PROMPT")
	if len(unset) > 0 {
		return fmt.Errorf("required settings unset (the engine has no defaults): %s", strings.Join(unset, ", "))
	}
	if _, err := issueRefs(c.Issues); err != nil {
		return err
	}
	if _, err := commentIDs(c.ExcludeComments); err != nil {
		return err
	}
	return nil
}

// issueRefs parses AI_REVIEW_ISSUES: each item is `owner/repo#n`.
func issueRefs(items []string) ([]IssueRef, error) {
	var out []IssueRef
	for _, it := range items {
		m := issueItemRe.FindStringSubmatch(it)
		if m == nil {
			return nil, fmt.Errorf("AI_REVIEW_ISSUES: %q is not owner/repo#n", it)
		}
		n, _ := strconv.Atoi(m[2])
		out = append(out, IssueRef{Repo: m[1], Number: n})
	}
	return out, nil
}

var issueItemRe = regexp.MustCompile(`^([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)#([1-9][0-9]*)$`)

// commentIDs parses AI_REVIEW_EXCLUDE_COMMENTS: each item is a comment id.
func commentIDs(items []string) (map[int]bool, error) {
	out := map[int]bool{}
	for _, it := range items {
		n, err := strconv.Atoi(it)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("AI_REVIEW_EXCLUDE_COMMENTS: %q is not a comment id", it)
		}
		out[n] = true
	}
	return out, nil
}

// ---- env helpers (one spelling per type; no scattered os.Getenv) ----

func envStr(name string) string {
	if v, ok := os.LookupEnv(name); ok && strings.TrimSpace(v) != "" {
		return v
	}
	return ""
}

// envInt reads a POSITIVE int; a missing, unparsable or non-positive value is 0
// (unset): a count has no meaningful <=0 value. Its callers' settings are optional,
// so an unset one is not refused.
func envInt(name string) int {
	if v, ok := os.LookupEnv(name); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			return n
		}
	}
	return 0
}

// envInt64 reads a POSITIVE int64; a missing, unparsable or non-positive value is
// 0 (unset), so a stray "-5" never becomes the setting.
func envInt64(name string) int64 {
	if p := envInt64Ptr(name); p != nil && *p > 0 {
		return *p
	}
	return 0
}

func envInt64Ptr(name string) *int64 {
	if v, ok := os.LookupEnv(name); ok {
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			return &n
		}
	}
	return nil
}

// envSeconds reads a duration in seconds; a missing, unparsable or non-positive
// value is 0 (unset).
func envSeconds(name string) time.Duration {
	if v, ok := os.LookupEnv(name); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			return time.Duration(n) * time.Second
		}
	}
	return 0
}

func envFloatPtr(name string) *float64 {
	if v, ok := os.LookupEnv(name); ok {
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return &f
		}
	}
	return nil
}

// envBool reads a flag: only an explicit true word turns it on.
func envBool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func envList(name string) []string {
	v, ok := os.LookupEnv(name)
	if !ok || strings.TrimSpace(v) == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
