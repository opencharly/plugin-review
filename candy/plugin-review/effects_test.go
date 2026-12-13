package pluginreview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEmitWritesOutputsAndBody is the coverage for the gate's OUTPUT surface
// (the removed e2e_test.go was its only test): $GITHUB_OUTPUT response/success/
// verdict, the --out file, and no comment when POST_COMMENT is false.
func TestEmitWritesOutputsAndBody(t *testing.T) {
	dir := t.TempDir()
	outPath := filepath.Join(dir, "review.txt")
	ghOut := filepath.Join(dir, "github_output")
	if err := os.WriteFile(ghOut, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_OUTPUT", ghOut)
	cfg := Config{OutPath: outPath}
	body := "## Review — BLOCK\n\nfindings\n\nVerdict: BLOCK\n"
	if err := Emit(context.Background(), cfg, Result{Text: body}); err != nil {
		t.Fatal(err)
	}
	// --out holds the body verbatim.
	got, err := os.ReadFile(outPath)
	if err != nil || string(got) != body {
		t.Fatalf("--out mismatch: err=%v got=%q", err, got)
	}
	// $GITHUB_OUTPUT holds response/success/verdict with the verdict extracted.
	raw, err := os.ReadFile(ghOut)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	for _, want := range []string{"success=true", "verdict=BLOCK"} {
		if !strings.Contains(s, want) {
			t.Errorf("$GITHUB_OUTPUT missing %q: %q", want, s)
		}
	}
	if !strings.Contains(s, "response<<") {
		t.Errorf("the multi-line response must use the heredoc form: %q", s)
	}
}

// TestEmitNoVerdictStillWritesSuccessFalse pins the output contract for a
// verdict-less body (Run turns this into a non-zero exit; Emit writes the state).
func TestEmitNoVerdictStillWritesSuccessFalse(t *testing.T) {
	ghOut := filepath.Join(t.TempDir(), "o")
	if err := os.WriteFile(ghOut, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_OUTPUT", ghOut)
	if err := Emit(context.Background(), Config{}, Result{Text: "nothing decisive"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(ghOut)
	if !strings.Contains(string(raw), "success=false") {
		t.Errorf("a verdict-less body must write success=false: %q", raw)
	}
}

// TestEmitOutWriteFailureIsFatal pins finding 2's fix: a failure to write --out is
// a REAL error (the workflow reads that file for the verdict), so Run's
// `if err != nil { return 2, err }` arm is live.
func TestEmitOutWriteFailureIsFatal(t *testing.T) {
	cfg := Config{OutPath: "/proc/does-not-exist/review.txt"}
	t.Setenv("GITHUB_OUTPUT", "")
	if err := Emit(context.Background(), cfg, Result{Text: "Verdict: PASS\n"}); err == nil {
		t.Fatal("a failed --out write must be a real error, not a silent continue")
	}
}

// parseGHOutput reads a $GITHUB_OUTPUT file by the runner's grammar: one `name=value` line, or
// a `name<<DELIM` line, the value's lines, and a line that is exactly DELIM.
func parseGHOutput(t *testing.T, text string) map[string]string {
	t.Helper()
	out := map[string]string{}
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if l == "" {
			continue
		}
		if name, delim, ok := strings.Cut(l, "<<"); ok && !strings.Contains(name, "=") {
			var val []string
			for i++; i < len(lines) && lines[i] != delim; i++ {
				val = append(val, lines[i])
			}
			if i == len(lines) {
				t.Fatalf("output %q: no closing delimiter %q", name, delim)
			}
			out[name] = strings.Join(val, "\n")
			continue
		}
		name, val, ok := strings.Cut(l, "=")
		if !ok {
			t.Fatalf("not an output line: %q", l)
		}
		out[name] = val
	}
	return out
}

// TestEmitOutputsSurviveALaterWriter: the gate appends its own outputs to $GITHUB_OUTPUT
// after the engine; every engine output keeps its value, and the gate's output reads alone.
func TestEmitOutputsSurviveALaterWriter(t *testing.T) {
	ghOut := filepath.Join(t.TempDir(), "github_output")
	if err := os.WriteFile(ghOut, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_OUTPUT", ghOut)
	body := "## Review\n\nVerdict: PASS\n"
	if err := Emit(context.Background(), Config{}, Result{Text: body}); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(ghOut, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("review_rc=0\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(ghOut)
	if err != nil {
		t.Fatal(err)
	}
	got := parseGHOutput(t, string(raw))
	want := map[string]string{"verdict": "PASS", "success": "true", "review_rc": "0", "response": body}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("output %q = %q, want %q", k, got[k], v)
		}
	}
}

// TestEmitFailsWhenTheOutputFileCannotBeWritten: the gate reads these outputs; a write that
// fails is an error of the run, never a silent gap.
func TestEmitFailsWhenTheOutputFileCannotBeWritten(t *testing.T) {
	t.Setenv("GITHUB_OUTPUT", filepath.Join(t.TempDir(), "missing-dir", "github_output"))
	err := Emit(context.Background(), Config{}, Result{Text: "Verdict: PASS\n"})
	if err == nil || !strings.Contains(err.Error(), "GITHUB_OUTPUT") {
		t.Fatalf("a failed GITHUB_OUTPUT write must fail Emit naming it, got: %v", err)
	}
}
