package action

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/engine"
)

// TestRunWith_LoginUnresolved asserts a run without a user input fails
// when the token cannot read its owner and no repository is known.
func TestRunWith_LoginUnresolved(t *testing.T) {
	t.Parallel()
	err := runWith(context.Background(), runOptions{
		Env: []string{
			"INPUT_TOKEN=ghp_mock_pat_valid",
			"INPUT_COMBINED=yes",
			"INPUT_OUTPUT_ACTION=none",
		},
		Stdout:    io.Discard,
		OutputDir: t.TempDir(),
		BuildDeps: buildTestDeps(t, newFakeREST()),
	})
	if !errors.Is(err, errLoginUnresolved) {
		t.Fatalf("err = %v, want errLoginUnresolved", err)
	}
}

// TestRunWith_CommitterSuccess exercises the non-dryrun commit path and
// metrics_url output using only mocked REST/GraphQL deps.
func TestRunWith_CommitterSuccess(t *testing.T) {
	outDir := t.TempDir()
	t.Setenv("GITHUB_OUTPUT", filepath.Join(outDir, "github_output"))

	rest := newFakeREST()
	err := runWith(context.Background(), runOptions{
		Env: []string{
			"GITHUB_REPOSITORY=mjun0812/test-repo",
			"GITHUB_ACTOR=octocat",
			"INPUT_USER=octocat",
			"INPUT_TEMPLATE=classic",
			"INPUT_TOKEN=ghp_mock_pat_valid",
			"INPUT_OUTPUT_ACTION=commit",
			"INPUT_DRYRUN=no",
			// Per-plugin mode is now the default; this test exercises
			// the single-file commit path, so opt into combined mode.
			"INPUT_COMBINED=yes",
		},
		Stdout:    io.Discard,
		OutputDir: outDir,
		BuildDeps: buildTestDeps(t, rest),
	})
	if err != nil {
		t.Fatalf("runWith: %v", err)
	}
	if len(rest.putBodies) != 1 {
		t.Fatalf("PUT captures = %d, want 1", len(rest.putBodies))
	}
	outBody, err := os.ReadFile(filepath.Join(outDir, "github_output"))
	if err != nil {
		t.Fatalf("ReadFile github_output: %v", err)
	}
	if !strings.Contains(string(outBody), "metrics_url=https://github.com/o/r/blob/main/github-metrics.svg") {
		t.Fatalf("metrics_url output is not GitHub's html_url: %q", outBody)
	}
}

// TestRunWith_ComputeError wraps engine failures from invalid deps.
// We trigger the error by requesting an unregistered template, which
// engine.Compute rejects up-front with a template-lookup error.
func TestRunWith_ComputeError(t *testing.T) {
	t.Parallel()
	err := runWith(context.Background(), runOptions{
		Env: []string{
			"GITHUB_REPOSITORY=mjun0812/test-repo",
			"GITHUB_ACTOR=octocat",
			"INPUT_USER=octocat",
			"INPUT_TOKEN=ghp_mock_pat_valid",
			"INPUT_USE_MOCKED_DATA=yes",
			"INPUT_DRYRUN=yes",
			"INPUT_TEMPLATE=nonexistent-template-405",
			// Force combined mode so engine.Compute (not ComputePerPlugin)
			// rejects the unregistered template with the expected wording.
			"INPUT_COMBINED=yes",
		},
		Stdout:    io.Discard,
		OutputDir: t.TempDir(),
		BuildDeps: func(context.Context, *Invocation) (engine.Deps, error) {
			return engine.MockedDeps(), nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "engine.Compute") {
		t.Fatalf("expected engine.Compute error, got %v", err)
	}
}

// TestRunWith_WriteOutputError covers output write failures after compute.
func TestRunWith_WriteOutputError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	err := runWith(context.Background(), runOptions{
		Env: []string{
			"GITHUB_REPOSITORY=mjun0812/test-repo",
			"GITHUB_ACTOR=octocat",
			"INPUT_USER=octocat",
			"INPUT_TOKEN=ghp_mock_pat_valid",
			"INPUT_OUTPUT_ACTION=none",
			// Combined mode so we exercise writeOutput (the test's
			// blocker path is a file, breaking mkdir on the single
			// output path with the expected "write output" wording).
			"INPUT_COMBINED=yes",
		},
		Stdout:    io.Discard,
		OutputDir: blocker,
		BuildDeps: buildTestDeps(t, newFakeREST()),
	})
	if err == nil || !strings.Contains(err.Error(), "write output") {
		t.Fatalf("expected write output error, got %v", err)
	}
}

// TestRunWith_BuildDepsError verifies dependency construction failures are
// wrapped before token validation or compute.
func TestRunWith_BuildDepsError(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("boom")
	err := runWith(context.Background(), runOptions{
		Env: []string{
			"GITHUB_REPOSITORY=mjun0812/test-repo",
			"GITHUB_ACTOR=octocat",
			"INPUT_USER=octocat",
			"INPUT_TOKEN=ghp_mock_pat_valid",
			"INPUT_DRYRUN=yes",
		},
		Stdout:    io.Discard,
		OutputDir: t.TempDir(),
		BuildDeps: func(context.Context, *Invocation) (engine.Deps, error) {
			return engine.Deps{Now: time.Now}, errBoom
		},
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want wrapped boom", err)
	}
}

// TestRunWith_QuotaInsufficientSkips exercises the Action-mode quota skip
// branch before banner, compute, or output writes.
func TestRunWith_QuotaInsufficientSkips(t *testing.T) {
	t.Parallel()
	rest := newFakeREST()
	rest.rateBody = `{"resources":{"core":{"remaining":0,"limit":5000,"reset":0},"graphql":{"remaining":5000,"limit":5000,"reset":0},"search":{"remaining":30,"limit":30,"reset":0}}}`
	outDir := t.TempDir()
	err := runWith(context.Background(), runOptions{
		Env: []string{
			"GITHUB_REPOSITORY=mjun0812/test-repo",
			"GITHUB_ACTOR=octocat",
			"INPUT_USER=octocat",
			"INPUT_TOKEN=ghp_mock_pat_valid",
			"INPUT_DRYRUN=yes",
			"INPUT_OUTPUT_DIR=" + outDir,
		},
		Stdout:    io.Discard,
		OutputDir: outDir,
		BuildDeps: buildTestDeps(t, rest),
	})
	if err != nil {
		t.Fatalf("runWith: %v", err)
	}
	if len(rest.putBodies) != 0 {
		t.Fatalf("PUT should not run on quota skip: %v", rest.putBodies)
	}
}

// TestRunCLIWith_NonDryrunCommitterInitError reaches the CLI committer
// branch. CLI mode has no GITHUB_REPOSITORY owner/name wiring, so commit
// mode fails after output writing when initializing the committer.
func TestRunCLIWith_NonDryrunCommitterInitError(t *testing.T) {
	t.Parallel()
	out := filepath.Join(t.TempDir(), "github-metrics.svg")
	err := runCLIWith(context.Background(), &CLIFlags{
		User:     "octocat",
		Template: "classic",
		Output:   "svg",
		Filename: out,
		Dryrun:   false,
		Plugins:  map[string]string{},
	}, runOptions{
		Env:       []string{"GITHUB_TOKEN=ghp_mock_pat_valid"},
		OutputDir: t.TempDir(),
		BuildDeps: buildTestDeps(t, newFakeREST()),
	})
	if err == nil || !strings.Contains(err.Error(), "committer init") {
		t.Fatalf("expected committer init error, got %v", err)
	}
	if _, statErr := os.Stat(out); statErr != nil {
		t.Fatalf("output should be written before committer init: %v", statErr)
	}
}
