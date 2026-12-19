package mocks

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/sourcecode"
)

// PluginContextOption is the functional-options surface for
// NewPluginContext.
type PluginContextOption func(*pluginContextConfig)

type pluginContextConfig struct {
	graphQLMux *GraphQLMux
	restMux    *RESTMux
	inputs     map[string]any
	data       *plugins.Data
	logger     *slog.Logger
	now        func() time.Time
}

// WithGraphQL installs the given mux as the PluginContext's GraphQL
// client.
func WithGraphQL(mux *GraphQLMux) PluginContextOption {
	return func(c *pluginContextConfig) { c.graphQLMux = mux }
}

// WithREST installs the given mux as the PluginContext's REST
// client.
func WithREST(mux *RESTMux) PluginContextOption {
	return func(c *pluginContextConfig) { c.restMux = mux }
}

// WithInputs overrides the default inputs map.
func WithInputs(in map[string]any) PluginContextOption {
	return func(c *pluginContextConfig) { c.inputs = in }
}

// WithData overrides the default empty Data envelope.
func WithData(d *plugins.Data) PluginContextOption {
	return func(c *pluginContextConfig) { c.data = d }
}

// WithNow overrides the default clock, time.Now.
func WithNow(now func() time.Time) PluginContextOption {
	return func(c *pluginContextConfig) { c.now = now }
}

// FixedClock returns a clock that always reads at.
func FixedClock(at time.Time) func() time.Time {
	return func() time.Time { return at }
}

// NewPluginContext bundles a *GraphQLMux + *RESTMux into a
// *plugins.PluginContext ready for `Plugin.Run`. Defaults:
//
//   - Inputs:     map[string]any{"user": "octocat"}
//   - Data:       plugins.NewData()
//   - Logger:     slog.New(slog.NewTextHandler(io.Discard, nil))
//   - GraphQL:    an empty mux, so any GraphQL call fails the test
//   - REST:       an empty mux, so every REST call answers 404
//   - HTTPClient: httpx.NewOffline, so every request fails
//   - Now:        time.Now
//   - HistoryClone: sourcecode.OfflineHistoryClone, so every clone fails
func NewPluginContext(t *testing.T, opts ...PluginContextOption) *plugins.PluginContext {
	t.Helper()
	cfg := pluginContextConfig{
		inputs: map[string]any{"user": "octocat"},
		data:   plugins.NewData(),
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		now:    time.Now,
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	if cfg.graphQLMux == nil {
		cfg.graphQLMux = NewGraphQLMux(t)
	}
	if cfg.restMux == nil {
		cfg.restMux = NewRESTMux(t)
	}

	return &plugins.PluginContext{
		Inputs:       cfg.inputs,
		Logger:       cfg.logger,
		Data:         cfg.data,
		HTTPClient:   httpx.NewOffline(),
		REST:         NewREST(t, cfg.restMux),
		GraphQL:      NewGraphQL(t, cfg.graphQLMux),
		Now:          cfg.now,
		HistoryClone: sourcecode.OfflineHistoryClone,
	}
}

// NewGraphQL returns a GraphQL client answered by mux.
func NewGraphQL(t *testing.T, mux *GraphQLMux) *githubapi.GraphQL {
	t.Helper()
	gql, err := githubapi.NewGraphQL(config.NewToken("MOCKED_TOKEN"), "http://mock.localhost/graphql",
		httpx.Options{Transport: mux, DisableRetries: true})
	if err != nil {
		t.Fatalf("mocks.NewGraphQL: %v", err)
	}
	return gql
}

// NewREST returns a REST client answered by mux.
func NewREST(t *testing.T, mux *RESTMux) *githubapi.REST {
	t.Helper()
	rest, err := githubapi.NewREST(config.NewToken("MOCKED_TOKEN"), "http://mock.localhost",
		httpx.Options{Transport: mux, DisableRetries: true})
	if err != nil {
		t.Fatalf("mocks.NewREST: %v", err)
	}
	return rest
}

// RunDisabledPlugin supplies working clients and a provider so only the
// plugin flag can prevent fetching data. Unregistered GraphQL calls fail.
func RunDisabledPlugin(t *testing.T, plugin plugins.Plugin) any {
	t.Helper()
	rest := NewRESTMux(t)
	pc := NewPluginContext(t, WithGraphQL(NewGraphQLMux(t)), WithREST(rest))
	pc.Provider = dataprovider.New("octocat", "", pc.GraphQL, pc.REST, pc.Logger, dataprovider.Options{})
	out, err := plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatal(err)
	}
	if calls := rest.TotalCalls(); calls != 0 {
		t.Errorf("disabled plugin made %d REST calls", calls)
	}
	return out
}

// NewUserGraphQL returns a GraphQL client that answers the User query
// with the given login and fails the test on any other operation.
func NewUserGraphQL(t *testing.T, login string) *githubapi.GraphQL {
	t.Helper()
	mux := NewGraphQLMux(t)
	mux.OnBody("User", http.StatusOK, fmt.Sprintf(`{"data":{"user":{"login":%q}}}`, login))
	return NewGraphQL(t, mux)
}

// NewEmptyREST returns a REST client that answers every request 404.
func NewEmptyREST(t *testing.T) *githubapi.REST {
	t.Helper()
	return NewREST(t, NewRESTMux(t))
}
