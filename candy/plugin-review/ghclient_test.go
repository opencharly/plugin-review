package pluginreview

import (
	"reflect"
	"testing"
)

// TestWithoutCommentsDropsOnlyTheNamedIds is the proof of the exclusion: the exact slice the
// context assembler receives drops the comments whose ids the caller named
// (AI_REVIEW_EXCLUDE_COMMENTS — the gate's own notices, read with the umbrella's HOP tools) and
// keeps every other one, a verdict included. It MUST FAIL without the filter (both named rows
// would survive and the want-slice would differ).
func TestWithoutCommentsDropsOnlyTheNamedIds(t *testing.T) {
	in := []Comment{
		{ID: 1, Kind: "issue", Author: "github-actions[bot]", Body: "**validator INCONCLUSIVE** — no review verdict was produced"},
		{ID: 2, Kind: "issue", Author: "atrawog", Body: "Please rebase — the base moved."},
		{ID: 3, Kind: "issue", Author: "github-actions[bot]", Body: "**Auto-closed:** 5 counting verdict(s) on this thread"},
		{ID: 4, Kind: "issue", Author: "github-actions[bot]", Body: "1. `x.go:1` is wrong"},
	}
	want := []Comment{
		{ID: 2, Kind: "issue", Author: "atrawog", Body: "Please rebase — the base moved."},
		{ID: 4, Kind: "issue", Author: "github-actions[bot]", Body: "1. `x.go:1` is wrong"},
	}
	got := withoutComments(in, map[int]bool{1: true, 3: true})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("withoutComments mismatch:\n got=%+v\nwant=%+v", got, want)
	}
	// The caller's slice must not be mutated in place (the backing array is shared
	// with `out` in comments()).
	if len(in) != 4 {
		t.Fatalf("withoutComments mutated its input (len=%d, want 4)", len(in))
	}
	if got := withoutComments(in, nil); !reflect.DeepEqual(got, in) {
		t.Fatalf("no named id keeps every comment: got=%+v", got)
	}
}
