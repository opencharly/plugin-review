// Package review is the `charly review` command (D-PLUG-1): it gives one pull request to a model and
// prints the review with its verdict.
//
// Core calls NewServer in its own process for the copy its binary carries, and cmd/serve starts the
// same server as a process of its own (D-CORE-4, D-PROTO-3). So the command takes everything it needs
// from its call: the settings are its arguments, and the two credentials come from core.
package review

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/opencharly/plugin-review/params"
	"github.com/opencharly/sdk"
	"github.com/opencharly/sdk/githubkit"
	pb "github.com/opencharly/spec/proto"
	"github.com/opencharly/spec/spec"
)

type server struct{ *sdk.Meta }

// NewServer is the plugin's method-table server.
func NewServer() pb.CharlyServer {
	d := spec.DescribeOutput{Module: "github.com/opencharly/plugin-review"}
	d.Method.Subcommand = map[string][]spec.Word{"review": {"run"}}
	return server{sdk.NewMeta(d)}
}

// Run answers the `run` row.
func (server) Run(stream pb.Charly_RunServer) error {
	return sdk.ServeCommandOf(stream, "review", run)
}

func run(ctx context.Context, c sdk.Command, arguments params.ReviewArgument) error {
	o, err := optionsOf(arguments)
	if err != nil {
		return err
	}
	in, err := readInputs(arguments, c.Directory)
	if err != nil {
		return err
	}
	core, err := sdk.ExecutorForInvoke(ctx, "")
	if err != nil {
		return fmt.Errorf("the credentials come from core: %w", err)
	}
	r := reviewer{options: o, inputs: in, log: c.Stderr}
	if r.key, err = secret(ctx, core, "ai-review-api-key"); err != nil {
		return err
	}
	token, err := secret(ctx, core, "github-token")
	if err != nil {
		return err
	}
	r.github = &githubkit.Client{Token: token}

	result, err := r.review(ctx)
	if err != nil {
		return err
	}
	if c.Format == "json" {
		return json.NewEncoder(c.Stdout).Encode(result)
	}
	_, err = fmt.Fprintln(c.Stdout, strings.TrimRight(result.Text, "\n"))
	return err
}

// secret reads one of the secrets the plugin's candy lists (D-CAP-10). A file that holds one may end
// with a newline, which is no part of the value.
func secret(ctx context.Context, core *sdk.Executor, name spec.Name) (string, error) {
	stored, err := core.Get(ctx, spec.StoreKeyWire{Secret: name})
	if err != nil {
		return "", err
	}
	value, err := base64.StdEncoding.DecodeString(string(stored.Secret))
	if err != nil {
		return "", fmt.Errorf("secret %q: %w", name, err)
	}
	return strings.TrimSpace(string(value)), nil
}

// result is what the command prints.
type result = params.ReviewResult
