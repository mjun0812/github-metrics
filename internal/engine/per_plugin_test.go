package engine_test

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/engine"
	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/render"

	_ "github.com/mjun0812/github-metrics/internal/plugins/core"
	_ "github.com/mjun0812/github-metrics/internal/plugins/header"
	_ "github.com/mjun0812/github-metrics/internal/plugins/languages"
	_ "github.com/mjun0812/github-metrics/internal/plugins/stars"
	_ "github.com/mjun0812/github-metrics/internal/templates/classic"
)

// newPerPluginTestDeps returns the mocked-data engine.Deps the
// per-plugin tests run on (they set use_mocked_data).
func newPerPluginTestDeps() engine.Deps {
	return engine.MockedDeps()
}

// TestComputePerPlugin_HonorsTruthyGates verifies that only truthy
// `plugin_<slug>=true` gates produce an SVG, one result per plugin, and
// that explicit `false` gates are excluded.
func TestComputePerPlugin_HonorsTruthyGates(t *testing.T) {
	t.Parallel()
	req := engine.Request{
		Login:  "octocat",
		Format: "svg",
		Inputs: map[string]any{
			"user":             "octocat",
			"use_mocked_data":  true,
			"optimize":         []string{"css", "xml"},
			"plugin_header":    true,
			"plugin_languages": true,
			"plugin_stars":     false,
		},
	}
	results, _, err := engine.ComputePerPlugin(context.Background(), req, newPerPluginTestDeps())
	if err != nil {
		t.Fatalf("ComputePerPlugin: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("want 2 results (header+languages), got %d", len(results))
	}
	slugs := make(map[string]bool)
	for _, pr := range results {
		if pr.Error != nil {
			t.Errorf("plugin %q: unexpected error: %v", pr.Plugin, pr.Error)
		}
		if len(pr.Output) == 0 {
			t.Errorf("plugin %q: empty output", pr.Plugin)
		}
		slugs[pr.Plugin] = true
	}
	for _, want := range []string{"header", "languages"} {
		if !slugs[want] {
			t.Errorf("missing result for plugin %q", want)
		}
	}
	if slugs["stars"] {
		t.Error("stars=false should have been excluded")
	}
}

// requestCounter counts the requests sent through it and answers each
// with an error.
type requestCounter struct{ requests atomic.Int64 }

func (counter *requestCounter) RoundTrip(*http.Request) (*http.Response, error) {
	counter.requests.Add(1)
	return nil, errors.New("requestCounter: no network")
}

// TestComputePerPlugin_UnknownTemplateFailsBeforeFetching asserts an
// unknown template name fails both per-plugin entry points before any
// GitHub API request is sent.
func TestComputePerPlugin_UnknownTemplateFailsBeforeFetching(t *testing.T) {
	t.Parallel()
	for name, compute := range map[string]func(context.Context, engine.Request, engine.Deps) error{
		"svg": func(ctx context.Context, req engine.Request, deps engine.Deps) error {
			_, _, err := engine.ComputePerPlugin(ctx, req, deps)
			return err
		},
		"markdown": func(ctx context.Context, req engine.Request, deps engine.Deps) error {
			_, _, err := engine.ComputeMarkdownBundle(ctx, req, deps, "")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			counter := &requestCounter{}
			opts := httpx.Options{Transport: counter, DisableRetries: true}
			token := config.NewToken("ghp_test")
			rest, err := githubapi.NewREST(token, "http://api.localhost", opts)
			if err != nil {
				t.Fatal(err)
			}
			gql, err := githubapi.NewGraphQL(token, "http://api.localhost/graphql", opts)
			if err != nil {
				t.Fatal(err)
			}
			deps := engine.Deps{REST: rest, GraphQL: gql, Render: render.NewFakeRenderer()}
			req := engine.Request{
				Login:    "octocat",
				Template: "no-such-template-xyz",
				Inputs:   map[string]any{"user": "octocat", "plugin_header": true},
			}
			err = compute(context.Background(), req, deps)
			var notFound *xerrors.NotFoundError
			if !errors.As(err, &notFound) {
				t.Fatalf("err = %v, want a *xerrors.NotFoundError", err)
			}
			if got := counter.requests.Load(); got != 0 {
				t.Errorf("sent %d API requests before failing, want 0", got)
			}
		})
	}
}
