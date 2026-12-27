package review

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/opencharly/sdk/githubkit"
)

// pullRequest is what the model reads of a pull request.
type pullRequest struct {
	Title        string  `json:"title"`
	Body         string  `json:"body"`
	State        string  `json:"state"`
	User         account `json:"user"`
	ChangedFiles int     `json:"changed_files"`
	Head         struct {
		SHA string `json:"sha"`
		Ref string `json:"ref"`
	} `json:"head"`
	Base struct {
		SHA string `json:"sha"`
	} `json:"base"`

	files    []changedFile
	commits  []commit
	comments []comment
	issues   []issue
}

type account struct {
	Login string `json:"login"`
}

// changedFile is one changed file with its diff. GitHub leaves the diff of a large file out.
type changedFile struct {
	Path      string `json:"filename"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Patch     string `json:"patch"`
}

type commit struct {
	SHA    string `json:"sha"`
	Commit struct {
		Message string `json:"message"`
	} `json:"commit"`
}

// comment is one comment of a thread, a submitted review, or a comment on a line of the diff.
type comment struct {
	ID          int64   `json:"id"`
	User        account `json:"user"`
	CreatedAt   string  `json:"created_at"`
	SubmittedAt string  `json:"submitted_at"`
	State       string  `json:"state"`
	Body        string  `json:"body"`

	kind string
}

// issue is an issue the pull request implements. fault is why it could not be read: the model sees
// that and judges it.
type issue struct {
	Title string  `json:"title"`
	Body  string  `json:"body"`
	State string  `json:"state"`
	User  account `json:"user"`

	thread   thread
	comments []comment
	fault    error
}

// fetch reads the whole pull request. Each read is needed: a review of a part of it would be a review
// of something else.
func (r *reviewer) fetch(ctx context.Context) (*pullRequest, error) {
	t := r.pullRequest
	at := fmt.Sprintf("/repos/%s/pulls/%d", t.Repo, t.Number)
	pr := &pullRequest{}
	if err := r.github.Get(ctx, at, pr); err != nil {
		return nil, err
	}
	var err error
	if pr.files, err = r.files(ctx, at); err != nil {
		return nil, err
	}
	if pr.commits, err = githubkit.All[commit](ctx, r.github, at+"/commits"); err != nil {
		return nil, err
	}
	if pr.comments, err = r.comments(ctx, t); err != nil {
		return nil, err
	}
	reviews, err := r.list(ctx, at+"/reviews", "review")
	if err != nil {
		return nil, err
	}
	onLines, err := r.list(ctx, at+"/comments", "review-comment")
	if err != nil {
		return nil, err
	}
	pr.comments = append(append(pr.comments, reviews...), onLines...)

	for _, t := range r.issues {
		i := issue{thread: t}
		i.fault = r.github.Get(ctx, fmt.Sprintf("/repos/%s/issues/%d", t.Repo, t.Number), &i)
		if i.fault == nil {
			i.comments, i.fault = r.comments(ctx, t)
		}
		pr.issues = append(pr.issues, i)
	}
	return pr, nil
}

func (r *reviewer) comments(ctx context.Context, t thread) ([]comment, error) {
	return r.list(ctx, fmt.Sprintf("/repos/%s/issues/%d/comments", t.Repo, t.Number), "issue")
}

// list reads the comments at path without the ones the caller excludes.
func (r *reviewer) list(ctx context.Context, path, kind string) ([]comment, error) {
	all, err := githubkit.All[comment](ctx, r.github, path)
	if err != nil {
		return nil, err
	}
	return keep(all, r.Exclude_comment, kind), nil
}

// keep drops the excluded comments and says of the others where they come from.
func keep(all []comment, exclude []int64, kind string) []comment {
	var kept []comment
	for _, c := range all {
		if slices.Contains(exclude, c.ID) {
			continue
		}
		c.kind = kind
		if c.State != "" { // of a submitted review
			c.kind, c.CreatedAt = kind+":"+c.State, c.SubmittedAt
		}
		kept = append(kept, c)
	}
	return kept
}

// files reads the changed files. GitHub's list leaves the diff of a large file out, and the diff of
// the whole pull request has it. When GitHub refuses that one for its size, the message says so; any
// other failure ends the review, because the model would read less than there is.
func (r *reviewer) files(ctx context.Context, at string) ([]changedFile, error) {
	files, err := githubkit.All[changedFile](ctx, r.github, at+"/files")
	if err != nil || !slices.ContainsFunc(files, changedFile.lacksDiff) {
		return files, err
	}
	whole, err := r.github.Diff(ctx, at)
	return r.fill(files, whole, err)
}

// fill gives the files without a diff theirs from the whole diff, or from why there is none.
func (r *reviewer) fill(files []changedFile, whole string, err error) ([]changedFile, error) {
	if tooLarge(err) {
		_, err = fmt.Fprintf(r.log, "review: GitHub gives no whole diff: %v\n", err)
		return files, err
	}
	if err != nil {
		return nil, err
	}
	diffs := splitUnifiedDiff(whole)
	for i, f := range files {
		if f.lacksDiff() {
			files[i].Patch = diffs[f.Path]
		}
	}
	return files, nil
}

// tooLarge says that GitHub refused a diff because the pull request has too many lines or files.
func tooLarge(err error) bool {
	refused, ok := errors.AsType[*githubkit.Error](err)
	return ok && refused.Status == http.StatusNotAcceptable
}

// lacksDiff says that lines of the file changed and GitHub's list does not show them. A rename or a
// binary change has no lines.
func (f changedFile) lacksDiff() bool { return f.Patch == "" && f.Additions+f.Deletions > 0 }
