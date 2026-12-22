package review

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/opencharly/plugin-review/params"
	"github.com/opencharly/sdk/plugintest"
	pb "github.com/opencharly/spec/proto"
	"github.com/opencharly/spec/spec"
)

// core is core's side of a call: it answers `get secret` with the secrets it has.
type core struct {
	pb.UnimplementedCharlyServer
	secret map[spec.Name]string
}

func (c core) Get(_ context.Context, in *pb.GetInput) (*pb.GetOutput, error) {
	var key spec.StoreKeyWire
	if err := json.Unmarshal(in.GetGet(), &key); err != nil {
		return nil, err
	}
	value, ok := c.secret[key.Secret]
	if !ok {
		return nil, status.Errorf(codes.FailedPrecondition, "unmet: secret %q: this host has none", key.Secret)
	}
	answer, err := json.Marshal(spec.StoreValueWire{Secret: spec.Base64(base64.StdEncoding.EncodeToString([]byte(value)))})
	return &pb.GetOutput{Get: answer}, err
}

// call runs `charly review` in a process of its own, with an empty environment, as if typed in directory.
func call(t *testing.T, plugin pb.CharlyClient, directory string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	stream, err := plugin.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	input, err := json.Marshal(map[string]any{"config": params.ReviewSubcommand{Args: args}, "directory": directory})
	if err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 32)
	header := `{"call_id":"` + id + `","key":"subcommand:review","project":"sha256:` + strings.Repeat("b", 64) + `","deadline":"20m"}`
	if err := stream.Send(&pb.TerminalFrame{HeaderJson: []byte(header), CallId: id, InputJson: input}); err != nil {
		t.Fatal(err)
	}
	output := map[string]string{}
	for {
		frame, err := stream.Recv()
		if err != nil {
			t.Fatalf("receive: %v", err)
		}
		var message struct {
			Chunk struct {
				Stream string
				Data   []byte
			}
			Exit *struct {
				Status int `json:"exit_status"`
			}
		}
		if err := json.Unmarshal(frame.GetStreamJson(), &message); err != nil {
			t.Fatal(err)
		}
		if message.Exit != nil {
			return output["stdout"], output["stderr"], message.Exit.Status
		}
		output[message.Chunk.Stream] += string(message.Chunk.Data)
	}
}

func write(t *testing.T, file, text string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestHelpIsPrinted(t *testing.T) {
	out, errs, code := call(t, plugintest.Start(t, "./cmd/serve", nil), t.TempDir(), "--help")
	if code != 0 || errs != "" || !strings.Contains(out, "owner/repo#number") || !strings.Contains(out, "--prompt-file") {
		t.Errorf("exit %d, stderr %q, stdout:\n%s", code, errs, out)
	}
}

func TestACallThatLacksSomethingIsRefusedByName(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "rules.md"), "Review.")
	write(t, filepath.Join(dir, "empty.md"), " \n")
	settings := []string{"opencharly/plugin-review#1", "--model=m", "--base-url=http://127.0.0.1:1/v1"}
	with := func(more ...string) []string { return append(settings[:len(settings):len(settings)], more...) }
	none := plugintest.Start(t, "./cmd/serve", core{})
	keyOnly := plugintest.Start(t, "./cmd/serve", core{secret: map[spec.Name]string{"ai-review-api-key": "k"}})
	for _, c := range []struct {
		plugin pb.CharlyClient
		args   []string
		want   string
	}{
		{none, nil, "missing flags: --base-url=STRING, --model=STRING, --prompt-file=STRING"},
		{none, []string{"--model=m", "--base-url=x", "--prompt-file=y"}, "<pull-request>"},
		{none, []string{"12"}, `"12" is not owner/repo#number`},
		{none, with(), "--prompt-file"},
		{none, with("--prompt-file=gone.md"), "--prompt-file: open " + filepath.Join(dir, "gone.md")},
		{none, with("--prompt-file=rules.md", "--context-file=empty.md"), "--context-file: empty.md is empty"},
		{none, with("--prompt-file=rules.md"), `secret "ai-review-api-key"`},
		{keyOnly, with("--prompt-file", filepath.Join(dir, "rules.md")), `secret "github-token"`},
	} {
		out, errs, code := call(t, c.plugin, dir, c.args...)
		if code != 1 || out != "" || !strings.Contains(errs, c.want) {
			t.Errorf("review %q: exit %d, stdout %q, stderr %q; want %q", c.args, code, out, errs, c.want)
		}
	}
}

// live is a plugin whose core holds the GitHub token of the environment, which GitHub itself checks.
func live(t *testing.T, key string) pb.CharlyClient {
	t.Helper()
	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		t.Skip("GITHUB_TOKEN is not set: GitHub is not read")
	}
	return plugintest.Start(t, "./cmd/serve", core{secret: map[spec.Name]string{"ai-review-api-key": key, "github-token": token + "\n"}})
}

// Pull request 70 of this repository is merged, so what is read of it is settled. Nothing listens at the
// provider's address: the log shows the request that could not be sent.
func TestThePullRequestIsReadFromGitHub(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "rules.md"), "The rulebook.")
	write(t, filepath.Join(dir, "design.md"), "The design.")
	out, errs, code := call(t, live(t, "the-key"), dir, "opencharly/plugin-review#70", "--model=m", "--base-url=http://127.0.0.1:1/v1",
		"--prompt-file=rules.md", "--context-file=design.md", "--issue=opencharly/plugin-review#69", "--issue=opencharly/plugin-review#999999",
		"--exclude-comment=7839880650", "--debug")
	if code != 1 || out != "" {
		t.Errorf("exit %d, stdout %q", code, out)
	}
	for _, want := range []string{
		"Review pull request opencharly/plugin-review#70 — ", "3 changed files)", "### REFERENCE: design.md", "The design.",
		`<issue_thread ref="opencharly/plugin-review#69">`, "The issue could not be read: github: ", "## Changed files (3 total)", "```diff\n@@ ", "### Comment ",
		"inputs — system=", "connection refused",
	} {
		if !strings.Contains(errs, want) {
			t.Errorf("the log does not have %q", want)
		}
	}
	for _, secret := range []string{"the-key", os.Getenv("GITHUB_TOKEN"), "### Comment 7839880650 "} {
		if strings.Contains(errs, secret) {
			t.Error("the log has a credential, or the excluded comment")
		}
	}
}

// GitHub's list of the files of this pull request leaves the diff of its largest file out.
func TestADiffGitHubLeavesOutIsReadFromTheWholeDiff(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "rules.md"), "The rulebook.")
	_, errs, _ := call(t, live(t, "k"), dir, "opencharly/charly#625", "--model=m", "--base-url=http://127.0.0.1:1/v1", "--prompt-file=rules.md", "--debug")
	if !strings.Contains(errs, "```diff\ndiff --git ") || strings.Contains(errs, "patch omitted by the GitHub API (per-file diff too large)") {
		t.Errorf("the log has no diff from the whole diff, or says that one is missing: %d bytes", len(errs))
	}
}

// REVIEW_MODEL and REVIEW_BASE_URL name a provider that takes no key, such as an Ollama on this host.
func TestAModelReviewsAPullRequest(t *testing.T) {
	model, address := os.Getenv("REVIEW_MODEL"), os.Getenv("REVIEW_BASE_URL")
	if model == "" || address == "" {
		t.Skip("REVIEW_MODEL and REVIEW_BASE_URL are not set: no model is asked")
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, "rules.md"), "Review the pull request in at most three sentences. The last line is exactly `Verdict: PASS` or `Verdict: BLOCK`.")
	out, errs, code := call(t, live(t, ""), dir, "opencharly/distro-arch#2", "--model", model, "--base-url", address, "--prompt-file=rules.md", "--format=json")
	var got params.ReviewResult
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || errs != "" {
		t.Fatalf("exit %d, %v, stderr %q, stdout %q", code, err, errs, out)
	}
	if got.Verdict != "PASS" && got.Verdict != "BLOCK" || !strings.Contains(got.Text, "Verdict: "+got.Verdict) {
		t.Errorf("the review is %+v", got)
	}
	t.Logf("%s:\n%s", got.Verdict, got.Text)
}
