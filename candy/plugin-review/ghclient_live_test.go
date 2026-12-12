package pluginreview

import (
	"context"
	"os"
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

// TestCommentsExcludesGateNoticesLive is the live proof that comments() drops the gate's own
// notices from REAL threads: opencharly/docs#264 carries the gate's `ASK`s (a round limit, an
// unarmed landing) and opencharly/action-review#66 its INCONCLUSIVE `RCA`s. comments() must
// return none, while the RAW PRComments read still contains them (so the assertion is not
// vacuous: the filter is doing the work, not an empty PR). Live or skip: skipped when no GitHub
// credential is available, never a mock of the API.
func TestCommentsExcludesGateNoticesLive(t *testing.T) {
	if os.Getenv("GH_TOKEN") == "" && os.Getenv("GITHUB_TOKEN") == "" {
		t.Skip("GH_TOKEN/GITHUB_TOKEN unset — skipping the live GitHub read")
	}
	gh := newGHClient()
	cli, err := gh.client()
	if err != nil {
		t.Fatalf("client(): %v", err)
	}
	for _, f := range []struct {
		repo string
		pr   int
	}{{"opencharly/docs", 264}, {"opencharly/action-review", 66}} {
		// The RAW issue comments — the unfiltered source comments() reads.
		raw, err := cli.PRComments(context.Background(), f.repo, f.pr)
		if err != nil {
			t.Fatalf("%s#%d PRComments(): %v", f.repo, f.pr, err)
		}
		rawNotices := 0
		for _, c := range raw {
			if isGateNotice(c.Body) {
				rawNotices++
			}
		}
		if rawNotices == 0 {
			t.Fatalf("fixture PR %s#%d carries no gate notice — the live assertion would be vacuous", f.repo, f.pr)
		}
		got, err := gh.comments(context.Background(), f.repo, f.pr)
		if err != nil {
			t.Fatalf("%s#%d comments(): %v", f.repo, f.pr, err)
		}
		for _, c := range got {
			if isGateNotice(c.Body) {
				t.Errorf("%s#%d: comments() returned a gate notice (id=%d): %.80q", f.repo, f.pr, c.ID, c.Body)
			}
		}
		if len(got) >= len(raw) {
			t.Errorf("%s#%d: comments() returned %d comments, raw has %d — the %d gate notice(s) were not dropped", f.repo, f.pr, len(got), len(raw), rawNotices)
		}
		t.Logf("%s#%d: raw issue comments=%d (gate notices=%d), filtered comments()=%d", f.repo, f.pr, len(raw), rawNotices, len(got))
	}
}

// TestIssueThreadLive reads a REAL issue thread — opencharly/opencharly#1696, the HOP cutover's
// issue — the way a review reads the issues a description implements: its description and its
// comments. Live or skip: skipped when no GitHub credential is available, never a mock.
func TestIssueThreadLive(t *testing.T) {
	if os.Getenv("GH_TOKEN") == "" && os.Getenv("GITHUB_TOKEN") == "" {
		t.Skip("GH_TOKEN/GITHUB_TOKEN unset — skipping the live GitHub read")
	}
	th, err := newGHClient().issueThread(context.Background(), IssueRef{Repo: "opencharly/opencharly", Number: 1696})
	if err != nil {
		t.Fatalf("issueThread(): %v", err)
	}
	if !strings.Contains(th.Title, "HOP") || th.Body == "" || th.Author == "" || len(th.Comments) == 0 {
		t.Fatalf("the thread is not whole: title=%q body=%d bytes author=%q comments=%d", th.Title, len(th.Body), th.Author, len(th.Comments))
	}
	t.Logf("read %s: %q by @%s, %d bytes, %d comments", th.Ref, th.Title, th.Author, len(th.Body), len(th.Comments))
}
