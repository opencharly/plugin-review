package pluginreview

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestFilesRecoversOmittedPatchLive is the live proof for
// opencharly/plugin-review#20. Against the REAL opencharly/charly#625 — whose
// charly.yml carries an API-omitted per-file `patch` (`has_patch=false`, +60/-1697)
// — files() must return a NON-empty Patch for charly.yml, recovered from the PR's
// raw .diff. Live or skip: skipped when no GitHub credential is available, never a
// mock of the API.
func TestFilesRecoversOmittedPatchLive(t *testing.T) {
	if os.Getenv("GH_TOKEN") == "" && os.Getenv("GITHUB_TOKEN") == "" {
		t.Skip("GH_TOKEN/GITHUB_TOKEN unset — skipping the live GitHub read")
	}
	gh := newGHClient()
	files, err := gh.files(context.Background(), "opencharly/charly", 625)
	if err != nil {
		t.Fatalf("files(): %v", err)
	}
	var found bool
	for _, f := range files {
		if f.Path != "charly.yml" {
			continue
		}
		found = true
		if f.Additions+f.Deletions == 0 {
			t.Fatalf("charly.yml reports no changes — wrong PR?")
		}
		if f.Patch == "" {
			t.Fatalf("charly.yml Patch is EMPTY — the #20 recovery did not fill it")
		}
		if !contains(f.Patch, "diff --git") && !contains(f.Patch, "@@") {
			t.Fatalf("charly.yml Patch is not a unified diff (first 80: %q)", f.Patch[:min(80, len(f.Patch))])
		}
		t.Logf("recovered charly.yml patch: %d bytes, NoPatch=%v", len(f.Patch), f.NoPatch)
	}
	if !found {
		t.Fatalf("charly.yml not among the changed files")
	}
}

// TestAssembleLiveCarriesAuthorship is the live proof that the assembled context
// carries WHO opened the PR and WHO wrote EVERY comment kind (issue, review,
// inline review) — the authorship facts a sign-off check reads. Live or skip:
// skipped when no GitHub credential is available, never a mock of the API.
func TestAssembleLiveCarriesAuthorship(t *testing.T) {
	if os.Getenv("GH_TOKEN") == "" && os.Getenv("GITHUB_TOKEN") == "" {
		t.Skip("GH_TOKEN/GITHUB_TOKEN unset — skipping the live GitHub read")
	}
	cfg := Config{Repo: "opencharly/spec", PR: 181, ContextTokens: 1 << 20, ContextMarginTokens: 16 << 10}
	c, err := assemble(context.Background(), cfg, newGHClient())
	if err != nil {
		t.Fatalf("assemble(): %v", err)
	}
	if c.Meta.Author == "" || c.Meta.Author == "unknown" {
		t.Fatalf("PR author not carried: %q", c.Meta.Author)
	}
	kinds := map[string]bool{}
	for _, cm := range c.Comments {
		if cm.Author == "" {
			t.Fatalf("comment %d carries no author", cm.ID)
		}
		kinds[cm.Kind] = true
	}
	if !kinds["issue"] {
		t.Errorf("no issue comments carried (kinds=%v)", kinds)
	}
	if !strings.Contains(c.Assembled, "Opened by: @"+c.Meta.Author) {
		t.Errorf("assembled context does not name the PR author %q", c.Meta.Author)
	}
	t.Logf("PR author=%s comments=%d kinds=%v", c.Meta.Author, len(c.Comments), kinds)
}

// TestCommentsDropsTheNamedCommentsLive reads a REAL thread (opencharly/docs#264, which carries
// the gate's notices among its comments) and names two of its comment ids the way the gate
// names its own notices (AI_REVIEW_EXCLUDE_COMMENTS): comments() must return neither, and every
// other comment. Live or skip: skipped when no GitHub credential is available, never a mock of
// the API.
func TestCommentsDropsTheNamedCommentsLive(t *testing.T) {
	if os.Getenv("GH_TOKEN") == "" && os.Getenv("GITHUB_TOKEN") == "" {
		t.Skip("GH_TOKEN/GITHUB_TOKEN unset — skipping the live GitHub read")
	}
	gh := newGHClient()
	cli, err := gh.client()
	if err != nil {
		t.Fatalf("client(): %v", err)
	}
	const repo, pr = "opencharly/docs", 264
	raw, err := cli.PRComments(context.Background(), repo, pr)
	if err != nil {
		t.Fatalf("%s#%d PRComments(): %v", repo, pr, err)
	}
	if len(raw) < 3 {
		t.Fatalf("fixture PR %s#%d carries %d comments — the live assertion would be vacuous", repo, pr, len(raw))
	}
	exclude := map[int]bool{raw[0].ID: true, raw[1].ID: true}
	all, err := gh.comments(context.Background(), repo, pr, nil)
	if err != nil {
		t.Fatalf("%s#%d comments(): %v", repo, pr, err)
	}
	got, err := gh.comments(context.Background(), repo, pr, exclude)
	if err != nil {
		t.Fatalf("%s#%d comments(exclude): %v", repo, pr, err)
	}
	for _, c := range got {
		if exclude[c.ID] {
			t.Errorf("%s#%d: comments() returned a named comment (id=%d)", repo, pr, c.ID)
		}
	}
	if len(got) != len(all)-2 {
		t.Errorf("%s#%d: comments() returned %d of %d comments, want every one but the 2 named", repo, pr, len(got), len(all))
	}
	t.Logf("%s#%d: %d comments, %d with two named ids dropped", repo, pr, len(all), len(got))
}

// TestIssueThreadLive reads a REAL issue thread — opencharly/opencharly#1696, the HOP cutover's
// issue — the way a review reads the issues a description implements: its description and its
// comments. Live or skip: skipped when no GitHub credential is available, never a mock.
func TestIssueThreadLive(t *testing.T) {
	if os.Getenv("GH_TOKEN") == "" && os.Getenv("GITHUB_TOKEN") == "" {
		t.Skip("GH_TOKEN/GITHUB_TOKEN unset — skipping the live GitHub read")
	}
	th, err := newGHClient().issueThread(context.Background(), IssueRef{Repo: "opencharly/opencharly", Number: 1696}, nil)
	if err != nil {
		t.Fatalf("issueThread(): %v", err)
	}
	if !strings.Contains(th.Title, "HOP") || th.Body == "" || th.Author == "" || len(th.Comments) == 0 {
		t.Fatalf("the thread is not whole: title=%q body=%d bytes author=%q comments=%d", th.Title, len(th.Body), th.Author, len(th.Comments))
	}
	t.Logf("read %s: %q by @%s, %d bytes, %d comments", th.Ref, th.Title, th.Author, len(th.Body), len(th.Comments))
}

// TestAssembleLiveReadsOnlyTheNamedThreads is the live proof of the caller's two lists on a REAL
// pull request (opencharly/opencharly#1828, whose description implements #1819): with
// AI_REVIEW_ISSUES naming #1819 the context carries that issue's thread, with
// AI_REVIEW_EXCLUDE_COMMENTS naming a comment the context drops it, and with neither named the
// engine reads no issue from the description itself. Live or skip: skipped when no GitHub
// credential is available, never a mock of the API.
func TestAssembleLiveReadsOnlyTheNamedThreads(t *testing.T) {
	if os.Getenv("GH_TOKEN") == "" && os.Getenv("GITHUB_TOKEN") == "" {
		t.Skip("GH_TOKEN/GITHUB_TOKEN unset — skipping the live GitHub read")
	}
	base := Config{Repo: "opencharly/opencharly", PR: 1828, ContextTokens: 1 << 20, ContextMarginTokens: 16 << 10}
	plain, err := assemble(context.Background(), base, newGHClient())
	if err != nil {
		t.Fatalf("assemble(): %v", err)
	}
	if !strings.Contains(plain.Body, "#1819") {
		t.Fatalf("fixture description does not name #1819 — the assertion would be vacuous")
	}
	if len(plain.Issues) != 0 {
		t.Errorf("with no AI_REVIEW_ISSUES the engine read %d issue thread(s) from the description", len(plain.Issues))
	}
	if len(plain.Comments) == 0 {
		t.Fatalf("fixture PR carries no comment — the exclusion would be vacuous")
	}
	dropped := plain.Comments[0].ID
	named := base
	named.Issues = []string{"opencharly/opencharly#1819"}
	named.ExcludeComments = []string{strconv.Itoa(dropped)}
	c, err := assemble(context.Background(), named, newGHClient())
	if err != nil {
		t.Fatalf("assemble(named): %v", err)
	}
	if len(c.Issues) != 1 || c.Issues[0].Ref.String() != "opencharly/opencharly#1819" || c.Issues[0].Err != "" || len(c.Issues[0].Comments) == 0 {
		t.Fatalf("the named issue thread is not carried whole: %+v", c.Issues)
	}
	if !strings.Contains(c.Assembled, `<issue_thread ref="opencharly/opencharly#1819">`) {
		t.Errorf("the assembled context does not carry the named issue thread")
	}
	for _, cm := range c.Comments {
		if cm.ID == dropped {
			t.Errorf("the named comment %d is still in the context", dropped)
		}
	}
	if len(c.Comments) != len(plain.Comments)-1 {
		t.Errorf("comments: %d with one named, %d without", len(c.Comments), len(plain.Comments))
	}
	t.Logf("issue thread %s: %d comments; PR comments %d -> %d with id %d named", c.Issues[0].Ref, len(c.Issues[0].Comments), len(plain.Comments), len(c.Comments), dropped)
}
