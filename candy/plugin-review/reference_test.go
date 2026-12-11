package pluginreview

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A reference file is rendered WHOLE and BEFORE the PR body: the model must read
// the canonical design first, then judge the diff against it. A regression that
// appends the reference after the diffs (or drops it) fails here.
func TestRenderPlacesReferencesBeforeBody(t *testing.T) {
	c := &Context{
		Meta:       PRMeta{},
		Body:       "the pull request body",
		References: []Reference{{Path: "/tmp/DESIGN.md", Bytes: 12, Body: "# DESIGN\nrow\n"}},
	}
	out := render(c, Config{Repo: "o/r", PR: 1})

	iRef := strings.Index(out, "### REFERENCE: /tmp/DESIGN.md (12 bytes)")
	iBody := strings.Index(out, "## PR body")
	if iRef < 0 {
		t.Fatalf("the reference section is missing from the assembled context:\n%s", out)
	}
	if iBody < 0 {
		t.Fatalf("the PR body section is missing from the assembled context")
	}
	if iRef > iBody {
		t.Fatalf("the reference must render BEFORE the PR body (ref at %d, body at %d)", iRef, iBody)
	}
	if !strings.Contains(out, "# DESIGN\nrow") {
		t.Fatalf("the reference body must be rendered whole")
	}
}

// A named reference that is missing or empty FAILS CLOSED: a run told to use a
// reference but unable to read it must produce no verdict, never a pass.
func TestLoadReferencesFailsClosed(t *testing.T) {
	dir := t.TempDir()

	missing := filepath.Join(dir, "absent.md")
	if _, err := loadReferences([]string{missing}); err == nil || !strings.Contains(err.Error(), "inconclusive: context reference") {
		t.Fatalf("a missing reference must fail closed with the inconclusive class, got %v", err)
	}

	empty := filepath.Join(dir, "empty.md")
	if err := os.WriteFile(empty, []byte("  \n\t\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadReferences([]string{empty}); err == nil {
		t.Fatalf("an empty reference must fail closed")
	}

	good := filepath.Join(dir, "DESIGN.md")
	body := "# DESIGN\n\n| D-CODE-1 | a rule |\n"
	if err := os.WriteFile(good, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	refs, err := loadReferences([]string{good})
	if err != nil {
		t.Fatalf("a readable reference must load: %v", err)
	}
	if len(refs) != 1 || refs[0].Path != good || refs[0].Bytes != len(body) || refs[0].Body != body {
		t.Fatalf("reference not loaded whole: %+v", refs)
	}
}

// The env surface is the ONE constructor: AI_REVIEW_CONTEXT_FILES is parsed as a
// comma list, and an unset value yields no references (the default path).
func TestContextFilesFromEnv(t *testing.T) {
	t.Setenv("AI_REVIEW_CONTEXT_FILES", "/a/DESIGN.md, /b/CONTRACT.md")

	cfg := FromEnv()
	want := []string{"/a/DESIGN.md", "/b/CONTRACT.md"}
	if len(cfg.ContextFiles) != len(want) {
		t.Fatalf("ContextFiles = %v, want %v", cfg.ContextFiles, want)
	}
	for i := range want {
		if cfg.ContextFiles[i] != want[i] {
			t.Fatalf("ContextFiles = %v, want %v", cfg.ContextFiles, want)
		}
	}
}

// On the reference path the canonical text must render ABOVE the PR-state intro,
// so the intro never describes the reference as PR state. A regression that puts
// the reference under "Everything below is … this PR" fails here.
func TestRenderReferencePathIsNotPresentedAsPRState(t *testing.T) {
	c := &Context{
		Meta:       PRMeta{},
		Body:       "the body",
		References: []Reference{{Path: "/d/DESIGN.md", Bytes: 3, Body: "x\n"}},
	}
	out := render(c, Config{Repo: "o/r", PR: 1})

	iRef := strings.Index(out, "## Reference files")
	iIntro := strings.Index(out, "Everything below is the COMPLETE, CURRENT state of this PR")
	if iRef < 0 || iIntro < 0 {
		t.Fatalf("expected both the reference section and the PR-state intro:\n%s", out)
	}
	if iRef > iIntro {
		t.Fatalf("the reference must render BEFORE the PR-state intro (ref at %d, intro at %d)", iRef, iIntro)
	}
	// The authority claim is scoped to the reference sections and never lands in
	// the PR-state section, so the prompt carries no contradictory scoping of the
	// PR body.
	iAuth := strings.Index(out, "the authority a change is judged against")
	if iAuth < 0 || iAuth > iIntro {
		t.Fatalf("the authority claim must be scoped to the reference block (auth=%d intro=%d)", iAuth, iIntro)
	}
	if !strings.Contains(out, "Each `### REFERENCE:` section below is canonical") {
		t.Fatalf("the authority sentence must name the `### REFERENCE:` sections")
	}
}

// The provenance line is the control a caller leans on, so it must be emitted on
// BOTH paths and never gated by Debug (the helper has no cfg).
func TestProvenanceLineIsUnconditional(t *testing.T) {
	var buf bytes.Buffer
	if err := writeProvenance(&buf, nil); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); !strings.Contains(got, "plugin-review: context files=0 reference_bytes=0\n") {
		t.Fatalf("default-path provenance = %q", got)
	}
	buf.Reset()
	if err := writeProvenance(&buf, []Reference{{Path: "a", Bytes: 5}, {Path: "b", Bytes: 7}}); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); !strings.Contains(got, "plugin-review: context files=2 reference_bytes=12\n") {
		t.Fatalf("reference-path provenance = %q", got)
	}
}

// The wrapper fence must be longer than any run of backticks in the reference, so
// a design that itself contains fences stays inside one block.
func TestFenceForOutrunsInnerFences(t *testing.T) {
	cases := []struct{ body, want string }{
		{"no fences here", "```"},
		{"```go\nx\n```", "````"},
		{"````x````", "`````"},
	}
	for _, c := range cases {
		if got := fenceFor(c.body); got != c.want {
			t.Fatalf("fenceFor(%q) = %q, want %q", c.body, got, c.want)
		}
	}
}

func TestRenderReferenceFenceSurvivesInnerFences(t *testing.T) {
	body := "```go\nx := 1\n```\n"
	c := &Context{Meta: PRMeta{}, Body: "b", References: []Reference{{Path: "D", Bytes: len(body), Body: body}}}
	out := render(c, Config{Repo: "o/r", PR: 1})
	if !strings.Contains(out, "````\n"+body) {
		t.Fatalf("the reference must be wrapped in a fence longer than its own:\n%s", out)
	}
}

// The DEFAULT path (no references) must be byte-identical to the pre-change
// prompt: no reference section and no authority sentence. A regression that
// emits either unconditionally fails here.
func TestRenderDefaultPathHasNoReferenceText(t *testing.T) {
	c := &Context{Meta: PRMeta{}, Body: "the body"}
	out := render(c, Config{Repo: "o/r", PR: 1})
	if strings.Contains(out, "## Reference files") {
		t.Fatalf("the default path must not emit a reference section:\n%s", out)
	}
	if strings.Contains(out, "canonical project text") {
		t.Fatalf("the default path must not assert reference authority:\n%s", out)
	}
}
