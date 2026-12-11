package pluginreview

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// hop.go — the posted verdict as a HOP message (the umbrella's HOP.md, section 5).
//
// The comment the gate posts is `## PASS` or `## BLOCK`, `From: pr-validator`, `To:` the pull
// request's author, `Head:` the reviewed head, and the gate's header fields; the model's review is
// its body, unchanged — so a reader of the review text (the gate's `Verdict:` parse, its round
// counter) finds the review's own lines in it, and a HOP reader (the umbrella's watcher) reads its
// verb and head.
// The engine writes the header itself, deterministically: the model never writes it.

// ValidatorSlug is the slug the gate's messages carry in `From:`.
const ValidatorSlug = "pr-validator"

// verdictConfidence is the tier a verdict rests on (HOP.md section 9). A review reads the pull
// request — its description, diff, commits and threads — and never runs the change, so its claim
// is the reading tier, not a tier that would need the reviewed code executed.
const verdictConfidence = "documentation reviewed"

var (
	slugRe        = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	commitRe      = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
	trailerFromRe = regexp.MustCompile(`(?m)^From: ([a-z][a-z0-9]*(?:-[a-z0-9]+)*)[ \t]*$`)
	footerAgentRe = regexp.MustCompile("\\*Agent: `([^`]+)`")
	nonSlugRe     = regexp.MustCompile(`[^a-z0-9]+`)
)

// AuthorSlug is the slug a pull request's description names as its author: the `From:` of its
// HOP trailer block, else the `Agent:` slug of its session footer, else the opening account's
// login written as a slug. The last match wins, because the attribution ends the description.
func AuthorSlug(description, login string) string {
	if m := trailerFromRe.FindAllStringSubmatch(description, -1); len(m) > 0 {
		return m[len(m)-1][1]
	}
	if m := footerAgentRe.FindAllStringSubmatch(description, -1); len(m) > 0 {
		if s := m[len(m)-1][1]; slugRe.MatchString(s) {
			return s
		}
	}
	s := strings.Trim(nonSlugRe.ReplaceAllString(strings.ToLower(login), "-"), "-")
	if s == "" || !slugRe.MatchString(s) {
		return "author"
	}
	return s
}

// HopVerdict writes the review as the HOP verdict message on `head`, addressed to `to`.
// `verdict` is PASS or BLOCK; a head that is not a full commit id is left out of the header
// rather than written malformed.
func HopVerdict(cfg Config, verdict, to, head, review string) string {
	lines := []string{"## " + verdict, "", "From: " + ValidatorSlug, "To: " + to}
	if commitRe.MatchString(head) {
		lines = append(lines, "Head: "+head)
	}
	lines = append(lines, "Harness: charly review")
	if cfg.RunID != "" {
		lines = append(lines, "Session: "+cfg.RunID)
	}
	if cfg.Model != "" {
		lines = append(lines, "Model: "+strings.TrimSpace(cfg.Provider+" "+cfg.Model))
	}
	lines = append(lines, "Confidence: "+verdictConfidence)
	return strings.Join(lines, "\n") + "\n\n" + strings.TrimRight(review, "\n") + "\n"
}

// IssueRef names one issue a pull request implements.
type IssueRef struct {
	Repo   string
	Number int
}

func (r IssueRef) String() string { return fmt.Sprintf("%s#%d", r.Repo, r.Number) }

// issueRefRe finds the issues a description implements: a closing keyword or HOP's
// "Implements", then `owner/repo#n`, `#n`, or the issue's URL.
var issueRefRe = regexp.MustCompile(`(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?|implements)\s*:?\s+(?:https://github\.com/([\w.-]+/[\w.-]+)/issues/|([\w.-]+/[\w.-]+)?#)(\d+)\b`)

// maxIssueThreads bounds how many issue threads one review reads.
const maxIssueThreads = 5

// IssueRefs lists the issues `description` implements, in order, each once; a bare `#n` is in
// `repo`.
func IssueRefs(description, repo string) []IssueRef {
	var out []IssueRef
	seen := map[IssueRef]bool{}
	for _, m := range issueRefRe.FindAllStringSubmatch(description, -1) {
		r := IssueRef{Repo: repo}
		if m[1] != "" {
			r.Repo = m[1]
		} else if m[2] != "" {
			r.Repo = m[2]
		}
		r.Number, _ = strconv.Atoi(m[3])
		if r.Number == 0 || seen[r] {
			continue
		}
		seen[r] = true
		out = append(out, r)
		if len(out) == maxIssueThreads {
			break
		}
	}
	return out
}

// isHopGateNotice reports whether body is a HOP message the gate posts about itself — an `RCA`
// (a run with no verdict) or an `ASK` (a round limit, an unarmed landing) from `pr-validator`.
// Its verdicts, `PASS` and `BLOCK`, are review history and stay in the thread.
func isHopGateNotice(body string) bool {
	lines := strings.Split(strings.TrimLeft(body, " \t\r\n"), "\n")
	if len(lines) < 3 {
		return false
	}
	verb := strings.TrimRight(lines[0], " \t\r")
	if verb != "## RCA" && verb != "## ASK" {
		return false
	}
	for _, l := range lines[1:] {
		l = strings.TrimRight(l, " \t\r")
		if l == "" {
			continue
		}
		return l == "From: "+ValidatorSlug
	}
	return false
}
