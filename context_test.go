package review

import (
	"errors"
	"strings"
	"testing"
)

func TestTheMessageHoldsEverythingWhole(t *testing.T) {
	design := "# Design\n````\ncode\n````\n"
	long := strings.Repeat("+line\n", 5000)
	pr := &pullRequest{Title: "A title", Body: "The description.", State: "open", User: account{"author"}, ChangedFiles: 4}
	pr.Head.SHA, pr.Head.Ref, pr.Base.SHA = "headsha", "feat/x", "basesha"
	pr.files = []changedFile{
		{Path: "long.go", Status: "modified", Additions: 5000, Patch: long},
		{Path: "moved.png", Status: "renamed"},
		{Path: "huge.json", Status: "modified", Deletions: 9},
		{Path: "z.md", Status: "added", Additions: 1, Patch: "+last"},
	}
	pr.commits = []commit{{SHA: "0123456789abcdef"}}
	pr.commits[0].Commit.Message = "feat: subject\n\nbody of the commit"
	pr.comments = []comment{{ID: 5, User: account{"reader"}, CreatedAt: "2026", Body: "A comment.", kind: "issue"}}
	pr.issues = []issue{
		{thread: thread{"o/r", 1}, Title: "An issue", Body: "The issue's text.", State: "open", User: account{"filer"}},
		{thread: thread{"o/r", 2}, fault: errors.New("HTTP 404")},
	}
	r := reviewer{options: options{pullRequest: thread{"o/r", 7}}, inputs: inputs{reference: []reference{{"DESIGN.md", design}}}}
	got := r.message(pr)

	last := 0
	for _, part := range []string{
		`Review pull request o/r#7 — "A title".`, "Opened by: @author. Head SHA: `headsha` (branch: `feat/x`; base `basesha`; state `open`; 4 changed files)",
		"### REFERENCE: DESIGN.md (24 bytes)\n\n`````\n" + design + "\n`````\n",
		"COMPLETE, CURRENT state of this PR", "<pr_body>\nThe description.\n</pr_body>",
		`<issue_thread ref="o/r#1">`, "The issue's text.", `<issue_thread ref="o/r#2">`, "The issue could not be read: HTTP 404",
		"### FILE: long.go (modified, +5000/-0)\n\n```diff\n" + long,
		"### FILE: moved.png (renamed, +0/-0)\n\n<!-- no textual patch", "### FILE: huge.json (modified, +0/-9)\n\n<!-- patch omitted",
		"### FILE: z.md (added, +1/-0)\n\n```diff\n+last\n```",
		"- 0123456789ab feat: subject\n", "### Comment 5 [issue] by @reader at 2026\n\nA comment.\n", "end with exactly `Verdict: PASS`",
	} {
		at := strings.Index(got[last:], part)
		if at < 0 {
			t.Fatalf("the message does not have %.80q after byte %d", part, last)
		}
		last += at
	}
	if strings.Contains(got, "body of the commit") {
		t.Error("the message has more of a commit than its subject")
	}
}

func TestALongThreadKeepsItsNewestComments(t *testing.T) {
	var all []comment
	for _, body := range []string{"first", "second", "third"} {
		all = append(all, comment{Body: body + strings.Repeat(".", 100)})
	}
	for _, c := range []struct {
		most int64
		want string // the first letters of the comments that are written
		note string
	}{
		{0, "fst", ""},
		{10_000, "fst", ""},
		{320, "st", "… 1 older comments omitted"},
		{1, "t", "… 2 older comments omitted"},
	} {
		var b strings.Builder
		writeComments(&b, all, c.most)
		got := ""
		for _, body := range []string{"first.", "second.", "third."} {
			if strings.Contains(b.String(), body) {
				got += body[:1]
			}
		}
		if got != c.want || strings.Contains(b.String(), "omitted") != (c.note != "") || !strings.Contains(b.String(), c.note) {
			t.Errorf("with at most %d bytes the thread has %q, want %q and the note %q", c.most, got, c.want, c.note)
		}
	}
}

func TestAnExcludedCommentIsNotRead(t *testing.T) {
	got := keep([]comment{{ID: 1, CreatedAt: "a"}, {ID: 2}, {ID: 3, State: "APPROVED", SubmittedAt: "b"}}, []int64{2}, "review")
	if len(got) != 2 || got[0].kind != "review" || got[0].CreatedAt != "a" || got[1].kind != "review:APPROVED" || got[1].CreatedAt != "b" {
		t.Errorf("kept %+v", got)
	}
}
