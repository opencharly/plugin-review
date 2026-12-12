package pluginreview

import (
	"reflect"
	"testing"
)

// gateNoticeInconclusive is the gate's INCONCLUSIVE notice as it posts it: an `RCA` from
// `pr-validator`, with the <details> Diagnostics tail that carries ~65 KB of a degenerate
// "Hmm." line in the live failure.
const gateNoticeInconclusive = "## RCA\n\nFrom: pr-validator\nHead: 0123456789abcdef0123456789abcdef01234567\n" +
	"Harness: GitHub Actions\nSession: 48910275116\n\n" +
	"**validator INCONCLUSIVE** — no review verdict was produced (not a BLOCK; no code finding)\n\n" +
	"- class: provider-timeout\n" +
	"- review exit code: 3\n\n" +
	"<details><summary>Diagnostics (tail of the review log)</summary>\n\n" +
	"~~~\nplugin-review[debug]: FAILED after 10m26s: LLM: empty completion (finish_reason=\"length\")\nHmm. Hmm. Hmm. Hmm. Hmm.\n~~~\n\n</details>\n"

// gateNoticeAutoClosed is the gate's round-limit notice as it posts it: an `ASK` from
// `pr-validator` to the author.
const gateNoticeAutoClosed = "## ASK\n\nFrom: pr-validator\nTo: docs-hive\nHarness: GitHub Actions\nSession: 48926458743\n\n" +
	"**Auto-closed:** 5 counting verdict(s) on this thread — open a clean PR from scratch.\n"

// TestIsGateNotice pins the match: the gate's own notices (an `RCA` or `ASK` from
// `pr-validator`) are recognised, and nothing else is.
func TestIsGateNotice(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool // true = a gate notice that must be EXCLUDED
	}{
		{"INCONCLUSIVE RCA notice", gateNoticeInconclusive, true},
		{"auto-close ASK notice", gateNoticeAutoClosed, true},
		{"unarmed-landing ASK notice", "## ASK\n\nFrom: pr-validator\nTo: a\nHead: x\n\n**Auto-merge was NOT armed** for head `x`.", true},
		{"notice with leading blank lines + indent", "\n\n  ## RCA\n\nFrom: pr-validator\n\nbody", true},
		{"BLOCK verdict is KEPT", "## BLOCK\n\nFrom: pr-validator\nTo: a\nHead: x\n\n1. `foo.go:12` is wrong\n\nVerdict: BLOCK", false},
		{"PASS verdict is KEPT", "## PASS\n\nFrom: pr-validator\nTo: a\nHead: x\n\nLooks good.\n\nVerdict: PASS", false},
		{"an author's RCA is KEPT", "## RCA\n\nFrom: sync-client\n\nmine", false},
		{"a heading that is not a HOP verb is KEPT", "## validator INCONCLUSIVE — no review verdict was produced\n\nbody", false},
		{"normal human comment is KEPT", "This needs a test for the empty-input case — see #42.", false},
		{"empty body is KEPT", "", false},
		{"prose mention of the notice is KEPT", "See the earlier ## RCA from pr-validator? Provider timeout, not a finding.", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isGateNotice(tc.body); got != tc.want {
				t.Errorf("isGateNotice(%q) = %v, want %v", tc.body, got, tc.want)
			}
		})
	}
}

// TestFilterGateNoticesExcludesOnlyMachineNotices is the integration proof: the
// exact slice the context assembler receives drops the gate's two notices and
// keeps the verdict and the human comment. It MUST FAIL without the filter (both
// notice rows would survive and the want-slice would differ).
func TestFilterGateNoticesExcludesOnlyMachineNotices(t *testing.T) {
	in := []Comment{
		{ID: 1, Kind: "issue", Author: "github-actions[bot]", Body: gateNoticeInconclusive},
		{ID: 2, Kind: "issue", Author: "atrawog", Body: "Please rebase — the base moved."},
		{ID: 3, Kind: "issue", Author: "github-actions[bot]", Body: gateNoticeAutoClosed},
		{ID: 4, Kind: "issue", Author: "github-actions[bot]", Body: "## BLOCK\n\nFrom: pr-validator\nTo: a\nHead: x\n\n1. `x.go:1` is wrong\n\nVerdict: BLOCK"},
	}
	want := []Comment{
		{ID: 2, Kind: "issue", Author: "atrawog", Body: "Please rebase — the base moved."},
		{ID: 4, Kind: "issue", Author: "github-actions[bot]", Body: "## BLOCK\n\nFrom: pr-validator\nTo: a\nHead: x\n\n1. `x.go:1` is wrong\n\nVerdict: BLOCK"},
	}
	got := filterGateNotices(in)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("filterGateNotices mismatch:\n got=%+v\nwant=%+v", got, want)
	}
	// The caller's slice must not be mutated in place (the backing array is shared
	// with `out` in comments()).
	if len(in) != 4 {
		t.Fatalf("filterGateNotices mutated its input (len=%d, want 4)", len(in))
	}
}
