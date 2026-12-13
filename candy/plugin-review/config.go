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
	// ReasoningEffort selects the thinking depth (AI_REVIEW_REASONING_EFFORT): the
	// provider's effort word (low | medium | high | max | none). Read with envStr,
	// so an unset OR empty value yields the declared default and an empty value
	// OMITS nothing — the org workflow forwards an unset var as "". (Empty IS
	// meaningful on one OTHER knob, deliberately: AI_REVIEW_SESSION_ID, where ""
	// disables affinity.) Thinking is disabled only by the explicit word `none`: omitting
	// the field does not disable it (Ollama Cloud then applies its own, unbounded,
	// default thinking).
	ReasoningEffort string
	// MaxTokens is the SHARED reasoning+answer budget (AI_REVIEW_MAX_TOKENS).
	// Ollama Cloud counts reasoning against it, so it must exceed what thinking
	// consumes. 0 disables.
	MaxTokens int64
	// MaxCompletionTokens is the answer-only budget for providers that separate
	// it (AI_REVIEW_MAX_COMPLETION_TOKENS). It defaults to
	// DefaultMaxCompletionTokens (384000); 0 disables the field.
	MaxCompletionTokens *int64
	// Temperature (AI_REVIEW_TEMPERATURE); Nil = the review default.
	Temperature *float64
	// TopP is the nucleus-sampling probability mass (AI_REVIEW_TOP_P). The
	// default is the model vendor's recommended value (see reviewTopP).
	TopP *float64
	// Seed forces determinism where the provider supports it (AI_REVIEW_SEED).
	Seed *int64
	// Stop sequences (AI_REVIEW_STOP, comma-separated).
	Stop []string
	// FrequencyPenalty / PresencePenalty (AI_REVIEW_FREQUENCY_PENALTY /
	// AI_REVIEW_PRESENCE_PENALTY).
	FrequencyPenalty *float64
	PresencePenalty  *float64

	// ── timeouts ────────────────────────────────────────────────────────────
	// StreamIdleTimeout bounds SILENCE between streamed chunks — the primary
	// bound for a streaming provider (AI_REVIEW_STREAM_IDLE_TIMEOUT seconds).
	StreamIdleTimeout time.Duration
	// AttemptTimeout is the whole-request cap (AI_REVIEW_ATTEMPT_TIMEOUT
	// seconds). 0 = no cap beyond the idle bound.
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
	// verdict (see renderCommentThread). 0 disables the bound.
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
	// Prompt is the review rulebook. The SHIPPED value is a fully GENERIC
	// default embedded in the binary (prompt.md beside charly.yml) — no
	// project-specific rule is baked in. An operator REPLACES the whole rulebook
	// with AI_REVIEW_PROMPT (an org variable passed to the runner as an env var),
	// so the project's real template — its rulebook, its designated maintainer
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

// Defaults — the single place the shipped values live.
const (
	DefaultProvider              = "ollama-cloud"
	DefaultModel                 = "deepseek-v4.1-flash"
	DefaultBaseURL               = "https://ollama.com/v1"
	DefaultReasoningEffort       = "high"
	DefaultMaxTokens       int64 = 262144
	// DefaultMaxCompletionTokens is the answer-only budget, the shipped default for
	// providers that separate it from the shared reasoning+answer budget. ollama.com
	// counts EVERYTHING against AI_REVIEW_MAX_TOKENS and ignores this field, so it is
	// inert there; it matters on a provider that honours the split, where the answer
	// must still have room after the reasoning. 0 disables.
	DefaultMaxCompletionTokens int64 = 384000
	DefaultStreamIdle                = 3 * time.Minute
	DefaultAttemptTimeout            = 15 * time.Minute
	DefaultContextTokens             = 1 << 20 // 1,048,576
	DefaultContextMargin             = 16 << 10
	// DefaultThreadMaxBytes bounds ONLY the assembled comment thread. On the
	// measured failing PR the thread was ~116 KB of a 146 KB context (80% of the
	// input) and the model entered a degenerate repetition collapse
	// (`finish_reason="length"`, 460 KB of reasoning, no verdict); the SAME review
	// over a thread trimmed to ~30 KB returned `finish_reason="stop"` + a clean
	// Verdict in 71 s. 48 KiB sits above the newest comments of a normal review
	// round and below the measured collapse size, and the omission is SUMMARISED
	// (renderCommentThread), never silently dropped.
	DefaultThreadMaxBytes = 48 << 10 // 49,152
	// The shipped, measured-BEST model-behaviour default set for
	// deepseek-v4.1-flash: the vendor's official sampling (1.0/0.95) PLUS the
	// frequency/presence penalties. The sampling alone is not enough on the
	// longest reviews; the full four-value set is the configuration that
	// measured zero collapses (26/26), versus one collapse in 17 at sampling
	// alone. One configuration, every value env-overridable.
	reviewTemperature       = 1.0
	reviewTopP              = 0.95
	defaultFrequencyPenalty = 0.5
	defaultPresencePenalty  = 1.0
)

// FromEnv builds the Config from the process environment. It is THE constructor:
// the command path, the tests and any embedder call it. It cannot fail — a
// missing or malformed value falls back to the documented default; the required
// identity is checked by Validate() before any network call.
func FromEnv() Config {
	c := Config{
		Provider:            envStr("AI_REVIEW_PROVIDER", DefaultProvider),
		Model:               envStr("AI_REVIEW_MODEL", DefaultModel),
		BaseURL:             envStr("AI_REVIEW_BASE_URL", DefaultBaseURL),
		APIKey:              envStr("AI_REVIEW_API_KEY", ""),
		ReasoningEffort:     envStr("AI_REVIEW_REASONING_EFFORT", DefaultReasoningEffort),
		MaxTokens:           envInt64("AI_REVIEW_MAX_TOKENS", DefaultMaxTokens),
		StreamIdleTimeout:   envSeconds("AI_REVIEW_STREAM_IDLE_TIMEOUT", DefaultStreamIdle),
		AttemptTimeout:      envSeconds("AI_REVIEW_ATTEMPT_TIMEOUT", DefaultAttemptTimeout),
		ContextTokens:       envInt("AI_REVIEW_CONTEXT_TOKENS", DefaultContextTokens),
		ContextMarginTokens: envInt("AI_REVIEW_CONTEXT_MARGIN", DefaultContextMargin),
		ContextFiles:        envList("AI_REVIEW_CONTEXT_FILES"),
		Prompt:              envStr("AI_REVIEW_PROMPT", embeddedPrompt),
		Issues:              envList("AI_REVIEW_ISSUES"),
		ExcludeComments:     envList("AI_REVIEW_EXCLUDE_COMMENTS"),
		Debug:               envBool("AI_REVIEW_DEBUG", false),
		SessionID:           sessionID(),
	}
	c.MaxCompletionTokens = envInt64Ptr("AI_REVIEW_MAX_COMPLETION_TOKENS")
	if c.MaxCompletionTokens == nil {
		d := DefaultMaxCompletionTokens
		c.MaxCompletionTokens = &d
	}
	c.Temperature = envFloatPtr("AI_REVIEW_TEMPERATURE")
	c.TopP = envFloatPtr("AI_REVIEW_TOP_P")
	if c.TopP == nil {
		def := reviewTopP
		c.TopP = &def
	}
	c.Seed = envInt64Ptr("AI_REVIEW_SEED")
	// The measured-BEST default set (see the const block): the penalties ship
	// defaulted with the official sampling, because that four-value combination
	// is the one that measured zero collapses (26/26) versus one in 17 at the
	// sampling alone. Both are env-overridable.
	c.FrequencyPenalty = envFloatPtr("AI_REVIEW_FREQUENCY_PENALTY")
	if c.FrequencyPenalty == nil {
		def := defaultFrequencyPenalty
		c.FrequencyPenalty = &def
	}
	c.PresencePenalty = envFloatPtr("AI_REVIEW_PRESENCE_PENALTY")
	if c.PresencePenalty == nil {
		def := defaultPresencePenalty
		c.PresencePenalty = &def
	}
	c.Stop = envList("AI_REVIEW_STOP")
	// The thread bound is the ONE knob whose 0 is meaningful (disabled), so it
	// uses the pointer reader rather than envInt: an operator raising the bound
	// can also turn it OFF to reproduce the unbounded behaviour for an RCA.
	if p := envInt64Ptr("AI_REVIEW_CONTEXT_THREAD_MAX_BYTES"); p != nil && *p >= 0 {
		c.ThreadMaxBytes = int(*p)
	} else {
		c.ThreadMaxBytes = DefaultThreadMaxBytes
	}

	// identity: PR_NUMBER then the pull_request event payload; --repo/args are
	// merged by the command parser after this returns.
	if v := envStr("PR_NUMBER", ""); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			c.PR = n
		}
	}
	if c.PR == 0 {
		c.PR = prFromEventPath(envStr("GITHUB_EVENT_PATH", ""))
	}
	c.Repo = envStr("GITHUB_REPOSITORY", "")
	c.OutPath = envStr("AI_REVIEW_OUT", "")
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
	if c.ContextTokens <= 0 {
		return fmt.Errorf("AI_REVIEW_CONTEXT_TOKENS must be positive")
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

func envStr(name, def string) string {
	if v, ok := os.LookupEnv(name); ok && strings.TrimSpace(v) != "" {
		return v
	}
	return def
}

// envInt reads a POSITIVE int; a missing, unparsable, or non-positive value falls
// back to def (a count has no meaningful <=0 value).
func envInt(name string, def int) int {
	if v, ok := os.LookupEnv(name); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
			return n
		}
	}
	return def
}

// envInt64 reads a POSITIVE int64; a missing, unparsable, or non-positive value
// falls back to def. Counts (budgets, turns) have no meaningful <=0 value, so a
// stray "-5" must not become the setting.
func envInt64(name string, def int64) int64 {
	if p := envInt64Ptr(name); p != nil && *p > 0 {
		return *p
	}
	return def
}

func envInt64Ptr(name string) *int64 {
	if v, ok := os.LookupEnv(name); ok {
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			return &n
		}
	}
	return nil
}

func envSeconds(name string, def time.Duration) time.Duration {
	if v, ok := os.LookupEnv(name); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			if n <= 0 {
				return 0 // explicit 0 = disabled
			}
			return time.Duration(n) * time.Second
		}
	}
	return def
}

func envFloatPtr(name string) *float64 {
	if v, ok := os.LookupEnv(name); ok {
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return &f
		}
	}
	return nil
}

func envBool(name string, def bool) bool {
	v, ok := os.LookupEnv(name)
	if !ok {
		return def
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off", "":
		return false
	}
	return def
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
