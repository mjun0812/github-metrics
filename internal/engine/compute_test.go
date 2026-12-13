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
			Login: "octocat", Template: "noop", Format: format,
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
