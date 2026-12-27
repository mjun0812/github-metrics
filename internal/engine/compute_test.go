// Package engine_test — compute_test.go covers Compute branches:
// JSON output format, empty Login error, template not found error.
package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/mjun0812/github-metrics/internal/engine"
	xerrors "github.com/mjun0812/github-metrics/internal/errors"

	// Side-effect imports register the classic template + core plugin so
	// engine.Compute can resolve them.
	_ "github.com/mjun0812/github-metrics/internal/plugins/achievements"
	_ "github.com/mjun0812/github-metrics/internal/plugins/base"
	_ "github.com/mjun0812/github-metrics/internal/plugins/core"
	_ "github.com/mjun0812/github-metrics/internal/templates/classic"
)

// TestCompute_EmptyLogin_ReturnsInputError asserts that Compute
// returns an *InputError (not nil) when the Login field is empty.
func TestCompute_EmptyLogin_ReturnsInputError(t *testing.T) {
	t.Parallel()

	deps := newPerPluginTestDeps()
	_, err := engine.Compute(context.Background(), engine.Request{
		Login:    "",
		Template: "classic",
		Format:   "json",
		Inputs:   map[string]any{"use_mocked_data": true},
	}, deps)
	if err == nil {
		t.Fatal("expected error for empty Login, got nil")
	}
	var ie *xerrors.InputError
	if !errors.As(err, &ie) {
		t.Errorf("expected *InputError, got %T: %v", err, err)
	}
}

// TestCompute_TemplateNotFound_ReturnsError asserts that Compute
// returns an error when a non-existent template name is requested.
func TestCompute_TemplateNotFound_ReturnsError(t *testing.T) {
	t.Parallel()

	deps := newPerPluginTestDeps()
	_, err := engine.Compute(context.Background(), engine.Request{
		Login:    "octocat",
		Template: "no-such-template-xyz",
		Format:   "json",
		Inputs:   map[string]any{"use_mocked_data": true},
	}, deps)
	if err == nil {
		t.Fatal("expected error for unknown template, got nil")
	}
}

func TestCompute_JSON(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"json", ""} {
		res, err := engine.Compute(context.Background(), engine.Request{
			Login: "octocat", Format: format,
			Inputs: map[string]any{"use_mocked_data": true},
		}, newPerPluginTestDeps())
		if err != nil {
			t.Fatalf("Compute(format=%q): %v", format, err)
		}
		if res.MIME != "application/json" || !json.Valid(res.Output) {
			t.Errorf("format %q: MIME %q, output %s, want JSON", format, res.MIME, res.Output)
		}
	}
}

// TestCompute_MockedContributions checks the offline demo answers every
// contribution total, so the base and achievements plugins collect their
// data without an error, and that base_indepth sums more than one year.
func TestCompute_MockedContributions(t *testing.T) {
	t.Parallel()
	yearly := map[string]float64{}
	for _, indepth := range []bool{false, true} {
		res, err := engine.Compute(context.Background(), engine.Request{
			Login: "octocat", Format: "json",
			Inputs: map[string]any{
				"use_mocked_data":     true,
				"chrome_activity":     true,
				"plugin_achievements": true,
				"base_indepth":        indepth,
			},
		}, engine.MockedDeps())
		if err != nil {
			t.Fatalf("Compute(base_indepth=%v): %v", indepth, err)
		}
		var out struct {
			Errors  []any `json:"errors"`
			Plugins struct {
				Achievements struct {
					Ranks map[string]string `json:"ranks"`
				} `json:"achievements"`
			} `json:"plugins"`
			User struct {
				ContributionsCollection map[string]any `json:"contributionsCollection"`
			} `json:"user"`
		}
		if err := json.Unmarshal(res.Output, &out); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		if len(out.Errors) != 0 {
			t.Errorf("base_indepth=%v: errors = %v, want none", indepth, out.Errors)
		}
		for _, id := range []string{"contributor", "reviewer"} {
			if rank := out.Plugins.Achievements.Ranks[id]; rank == "" || rank == "X" {
				t.Errorf("base_indepth=%v: %s ranked %q, want it earned", indepth, id, rank)
			}
		}
		for _, field := range []string{
			"totalCommitContributions",
			"totalPullRequestReviewContributions",
			"totalPullRequestContributions",
			"totalIssueContributions",
			"restrictedContributionsCount",
		} {
			// The trailing year must exceed 0, and the lifetime the year.
			total, _ := out.User.ContributionsCollection[field].(float64)
			if total <= yearly[field] {
				t.Errorf("base_indepth=%v: %s = %v, want more than %v", indepth, field, out.User.ContributionsCollection[field], yearly[field])
			}
			yearly[field] = total
		}
	}
}
