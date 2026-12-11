package pluginreview

import (
	"regexp"
	"strings"
	"testing"
)

// TestAuthorSlug pins where the verdict's To: comes from: the description's HOP trailer block,
// else its session footer, else the opening account written as a slug.
func TestAuthorSlug(t *testing.T) {
	cases := []struct {
		name, desc, login, want string
	}{
		{"HOP trailer block", "## Issue\nx\n\nFrom: sync-client\nHarness: Claude Code\n", "octo", "sync-client"},
		{"the last From: wins", "From: quoted-in-body\n\nFrom: real-author\nHarness: H\n", "octo", "real-author"},
		{"session footer", "body\n\n*Agent: `hop-cutover` · Claude Code session `s1`*\n*Assisted-by: x*", "octo", "hop-cutover"},
		{"account login", "no attribution", "Some_User", "some-user"},
		{"an empty login", "", "", "author"},
	}
	for _, c := range cases {
		if got := AuthorSlug(c.desc, c.login); got != c.want {
			t.Errorf("%s: AuthorSlug = %q, want %q", c.name, got, c.want)
		}
	}
}

var (
	hopVerbLine = regexp.MustCompile(`^## (PASS|BLOCK)$`)
	hopField    = regexp.MustCompile(`^(From|To|Head|Harness|Session|Model|Confidence): .+$`)
)

// TestHopVerdict pins the posted message's form (HOP.md section 2): the verb line, a blank
// line, From: pr-validator, To: the author, Head: the full commit, the gate's header fields,
// a blank line, then the review unchanged — its own Verdict: line included, so the gate's
// parse of the text still finds it.
func TestHopVerdict(t *testing.T) {
	head := strings.Repeat("ab", 20)
	review := "## Review — BLOCK\n\n### Blocks\n\n1. fix it\n\nVerdict: BLOCK\n"
	got := HopVerdict(Config{RunID: "4242", Provider: "ollama-cloud", Model: "deepseek-v4.1-flash"}, "BLOCK", "sync-client", head, review)
	lines := strings.Split(got, "\n")
	if !hopVerbLine.MatchString(lines[0]) || lines[1] != "" {
		t.Fatalf("the message must open with its verb line and a blank line: %q", got)
	}
	want := []string{"From: pr-validator", "To: sync-client", "Head: " + head, "Harness: charly review", "Session: 4242", "Model: ollama-cloud deepseek-v4.1-flash", "Confidence: analysed on a live system"}
	for i, w := range want {
		if lines[2+i] != w || !hopField.MatchString(lines[2+i]) {
			t.Errorf("header line %d = %q, want %q", i, lines[2+i], w)
		}
	}
	if lines[2+len(want)] != "" || !strings.HasSuffix(got, review) {
		t.Errorf("the review must follow the header after one blank line, unchanged: %q", got)
	}
	if _, distinct, n := extractVerdict(got); n != 1 || distinct[0] != "BLOCK" {
		t.Errorf("the message must keep exactly the review's Verdict line: n=%d distinct=%v", n, distinct)
	}
	if strings.Contains(HopVerdict(Config{}, "PASS", "a", "h1", "Verdict: PASS\n"), "Head:") {
		t.Error("a head that is not a full commit id must not be written")
	}
}

// TestIssueRefs pins which issues a description implements: closing keywords and HOP's
// Implements, in the three reference forms, each once, in order, bounded.
func TestIssueRefs(t *testing.T) {
	desc := "## Issue\n\nImplements opencharly/opencharly#1696 per its PLAN.\n\nCloses #12, fixes https://github.com/o/r/issues/7.\nResolves: opencharly/opencharly#1696\nMentions #99 only."
	got := IssueRefs(desc, "o/self")
	want := []string{"opencharly/opencharly#1696", "o/self#12", "o/r#7"}
	if len(got) != len(want) {
		t.Fatalf("IssueRefs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i].String() != want[i] {
			t.Errorf("ref %d = %s, want %s", i, got[i], want[i])
		}
	}
	many := "Closes #1 Closes #2 Closes #3 Closes #4 Closes #5 Closes #6 Closes #7"
	if n := len(IssueRefs(many, "o/r")); n != maxIssueThreads {
		t.Errorf("IssueRefs must stop at %d threads, got %d", maxIssueThreads, n)
	}
}

// TestHopGateNotice pins that the gate's own HOP notices (RCA, ASK from pr-validator) leave the
// thread, and its verdicts and every other author's messages stay.
func TestHopGateNotice(t *testing.T) {
	cases := []struct {
		body string
		want bool
	}{
		{"## RCA\n\nFrom: pr-validator\nHarness: charly review\n\nno verdict", true},
		{"\n## ASK\n\nFrom: pr-validator\nTo: author\n\nround limit", true},
		{"## RCA\n\nFrom: sync-client\n\nmine", false},
		{"## BLOCK\n\nFrom: pr-validator\nTo: a\nHead: x\n\nVerdict: BLOCK", false},
		{"## PASS\n\nFrom: pr-validator\n\nVerdict: PASS", false},
		{"## validator INCONCLUSIVE\n\nold form", true},
		{"a person's comment", false},
	}
	for _, c := range cases {
		if got := isGateNotice(c.body); got != c.want {
			t.Errorf("isGateNotice(%q) = %v, want %v", c.body, got, c.want)
		}
	}
}

// TestRenderIssueThreads pins the issue section: each thread whole with its comments, a read
// failure shown in place, and a description with no issue said so.
func TestRenderIssueThreads(t *testing.T) {
	var b strings.Builder
	renderIssueThreads(&b, []IssueThread{
		{Ref: IssueRef{"o/r", 5}, Title: "t", State: "open", Author: "u", Body: "## PLAN\n\nFrom: s\n\nthe plan", Comments: []Comment{{ID: 9, Kind: "issue", Author: "u", Body: "## CLAIM\n\nFrom: s"}}},
		{Ref: IssueRef{"o/r", 6}, Err: "404 Not Found"},
	}, 0)
	got := b.String()
	for _, want := range []string{`<issue_thread ref="o/r#5">`, "the plan", "## CLAIM", `<issue_thread ref="o/r#6">`, "could not be read: 404 Not Found", "(2 issues the description implements)"} {
		if !strings.Contains(got, want) {
			t.Errorf("issue section missing %q:\n%s", want, got)
		}
	}
	b.Reset()
	renderIssueThreads(&b, nil, 0)
	if !strings.Contains(b.String(), "names no issue") {
		t.Errorf("an empty issue list must be said: %q", b.String())
	}
}
