package pluginreview

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// TestConfigSurfaceMatchesCharlyYML asserts the candy's declared env surface
// (charly.yml) EQUALS the env the engine reads (config.go FromEnv). It keeps the
// two lists in lockstep, so a NEW knob cannot be added to the code without being
// declared (and vice versa). The values themselves arrive via the process
// environment (charly passes the ambient env to a command plugin); the charly.yml
// declaration is the documented surface and the home the future charly
// env-injection capability will populate.
func TestConfigSurfaceMatchesCharlyYML(t *testing.T) {
	declared := declaredEnv(t, "charly.yml")
	read := readsEnv(t)

	missingDecl := diff(read, declared)
	if len(missingDecl) > 0 {
		t.Errorf("the engine reads env vars NOT declared in charly.yml (the host will not pass them): %v", missingDecl)
	}
	declaredNotRead := diff(declared, read)
	if len(declaredNotRead) > 0 {
		t.Errorf("charly.yml declares env vars the engine never reads (dead surface): %v", declaredNotRead)
	}
}

// allowedUnread are vars that are read by the SHARED layer (ghkit) or by GitHub
// Actions itself, so they are declared for the container but not referenced in
// this package's source.
var allowedUnread = map[string]bool{
	"GH_TOKEN": true, "GITHUB_TOKEN": true, "GITHUB_OUTPUT": true,
	"GITHUB_EVENT_PATH": true, "GITHUB_SERVER_URL": true, "GITHUB_RUN_ID": true,
	"GITHUB_REPOSITORY": true, "PR_NUMBER": true,
}

// readsEnv scans the package source for os.LookupEnv / envStr / envInt / envBool
// / envSeconds / envList / envFloatPtr / envInt64Ptr / getenvAny / os.Getenv
// literals. It is deliberately a source scan: it catches a NEW knob the moment it
// is added, before any runtime test could.
func readsEnv(t *testing.T) map[string]bool {
	t.Helper()
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?:LookupEnv|Getenv|envStr|envInt|envInt64|envInt64Ptr|envSeconds|envFloatPtr|envBool|envList)\("([A-Z][A-Z0-9_]+)"`)
	anyRe := regexp.MustCompile(`getenvAny\(([^)]*)\)`)
	strRe := regexp.MustCompile(`"([A-Z][A-Z0-9_]+)"`)
	out := map[string]bool{}
	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		b, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			out[m[1]] = true
		}
		for _, m := range anyRe.FindAllStringSubmatch(string(b), -1) {
			for _, s := range strRe.FindAllStringSubmatch(m[1], -1) {
				out[s[1]] = true
			}
		}
	}
	return out
}

// declaredEnv extracts the env_accept names from charly.yml.
func declaredEnv(t *testing.T, path string) map[string]bool {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`- name: ([A-Z][A-Z0-9_]+)`)
	out := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(string(b), -1) {
		out[m[1]] = true
	}
	return out
}

func diff(a, b map[string]bool) []string {
	var out []string
	for k := range a {
		if !b[k] && !allowedUnread[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// TestCandyDeclaresNoDefaults pins that charly.yml has no var: block: the engine
// ships no defaults, so a declared one would silently reach a provider that never
// configured it. Required settings are env_require entries.
func TestCandyDeclaresNoDefaults(t *testing.T) {
	b, err := os.ReadFile("charly.yml")
	if err != nil {
		t.Fatal(err)
	}
	if regexp.MustCompile(`(?m)^\s+var:\s*$`).Match(b) {
		t.Error("charly.yml declares a var: block — the engine ships no defaults; required settings are env_require")
	}
}

// TestFromEnvSendsOnlyWhatIsSet pins the FromEnv application: with every request
// parameter variable unset, nothing is resolved; with one set, exactly it is.
func TestFromEnvSendsOnlyWhatIsSet(t *testing.T) {
	for _, k := range []string{"AI_REVIEW_TEMPERATURE", "AI_REVIEW_TOP_P", "AI_REVIEW_FREQUENCY_PENALTY",
		"AI_REVIEW_PRESENCE_PENALTY", "AI_REVIEW_REASONING_EFFORT", "AI_REVIEW_MAX_TOKENS",
		"AI_REVIEW_MAX_COMPLETION_TOKENS", "AI_REVIEW_SEED"} {
		t.Setenv(k, "")
		if err := os.Unsetenv(k); err != nil {
			t.Fatal(err)
		}
	}
	c := FromEnv()
	if c.Temperature != nil || c.TopP != nil || c.FrequencyPenalty != nil || c.PresencePenalty != nil ||
		c.MaxCompletionTokens != nil || c.Seed != nil || c.ReasoningEffort != "" || c.MaxTokens != 0 {
		t.Errorf("unset environment resolved a request parameter: %+v", c)
	}
	t.Setenv("AI_REVIEW_MAX_COMPLETION_TOKENS", "12345")
	c = FromEnv()
	if c.MaxCompletionTokens == nil || *c.MaxCompletionTokens != 12345 {
		t.Errorf("set: *MaxCompletionTokens = %v, want 12345", c.MaxCompletionTokens)
	}
}

// TestVerdictMatching pins the line-anchored verdict contract the gate parses.
func TestVerdictMatching(t *testing.T) {
	cases := []struct {
		in       string
		wantN    int
		wantPass string
	}{
		{"## Review — PASS\n\nVerdict: PASS\n", 1, "PASS"},
		{"Verdict: BLOCK\n", 1, "BLOCK"},
		{"Verdict:  PASS  \n", 1, "PASS"},
		{"a mention of Verdict: PASS inside prose\n", 0, ""}, // line-anchored: prose is NOT a verdict
		{"no verdict\n", 0, ""},
		{"Verdict: PASS\nVerdict: BLOCK\n", 2, ""},
	}
	for _, c := range cases {
		_, distinct, n := extractVerdict(c.in)
		if n != c.wantN {
			t.Errorf("extractVerdict(%q): n=%d want %d", c.in, n, c.wantN)
		}
		if c.wantPass != "" && (len(distinct) != 1 || distinct[0] != c.wantPass) {
			t.Errorf("extractVerdict(%q): distinct=%v want [%s]", c.in, distinct, c.wantPass)
		}
	}
}
