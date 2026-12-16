package reactions_test

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/reactions"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/testutil/golden"
)

// The -update flag is read by golden.Compare via flag.Lookup.
var _ = flag.Bool("update", false, "update golden files")

type fixedMux struct {
	mu      sync.Mutex
	body    string
	lastReq string
}

func (f *fixedMux) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	body := f.body
	if req.Body != nil {
		raw, _ := io.ReadAll(req.Body)
		f.lastReq = string(raw)
	}
	f.mu.Unlock()
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

func newGQL(t *testing.T, body string) *githubapi.GraphQL {
	t.Helper()
	gql, err := githubapi.NewGraphQL(
		config.NewToken("MOCKED_TOKEN"),
		"http://mock.localhost/graphql",
		httpx.Options{Transport: &fixedMux{body: body}, DisableRetries: true},
	)
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	return gql
}

func TestRun_AggregatesReactionContent(t *testing.T) {
	t.Parallel()
	// 2 issues + 3 issue comments scanned; reactions aggregated by
	// content: HEART x3, THUMBS_UP x2, ROCKET x1 (total 6).
	body := `{"data":{"user":{
		"issues":{"totalCount":2,"nodes":[
			{"reactions":{"totalCount":2,"nodes":[{"content":"HEART"},{"content":"HEART"}]}},
			{"reactions":{"totalCount":1,"nodes":[{"content":"ROCKET"}]}}
		]},
		"issueComments":{"totalCount":3,"nodes":[
			{"reactions":{"totalCount":1,"nodes":[{"content":"HEART"}]}},
			{"reactions":{"totalCount":2,"nodes":[{"content":"THUMBS_UP"},{"content":"THUMBS_UP"}]}},
			{"reactions":{"totalCount":0,"nodes":[]}}
		]}
	}}}`
	pc := &plugins.PluginContext{
		Data:    plugins.NewData(),
		Inputs:  map[string]any{"user": "octocat", "plugin_reactions": true},
		GraphQL: newGQL(t, body),
		Now:     time.Now,
	}
	out, _ := reactions.Plugin.Run(context.Background(), pc)
	r := out.(*reactions.Result)
	if r.Total != 6 {
		t.Errorf("Total = %d, want 6", r.Total)
	}
	if r.Comments != 5 {
		t.Errorf("Comments = %d, want 5", r.Comments)
	}
	if got := r.List["HEART"].Value; got != 3 {
		t.Errorf("HEART value = %d, want 3", got)
	}
	if got := r.List["THUMBS_UP"].Value; got != 2 {
		t.Errorf("THUMBS_UP value = %d, want 2", got)
	}
	if got := r.List["ROCKET"].Value; got != 1 {
		t.Errorf("ROCKET value = %d, want 1", got)
	}
	// absolute display: score == percentage == value/total.
	if got := r.List["HEART"].Score; got < 0.49 || got > 0.51 {
		t.Errorf("HEART score = %v, want ~0.5", got)
	}
}

// TestRun_IgnoredUsers asserts plugin_reactions_ignored and the global
// users_ignored (including its bot defaults) drop reactions by user,
// keeping reactions whose user is gone.
func TestRun_IgnoredUsers(t *testing.T) {
	t.Parallel()
	body := `{"data":{"user":{
		"issues":{"totalCount":1,"nodes":[
			{"reactions":{"totalCount":3,"nodes":[
				{"content":"HEART","user":{"login":"Hubot"}},
				{"content":"ROCKET","user":{"login":"dependabot[bot]"}},
				{"content":"EYES","user":null}
			]}}
		]},
		"issueComments":{"totalCount":1,"nodes":[
			{"reactions":{"totalCount":2,"nodes":[
				{"content":"THUMBS_UP","user":{"login":"octocat"}},
				{"content":"LAUGH","user":{"login":"renovate[bot]"}}
			]}}
		]}
	}}}`
	cases := []struct {
		name   string
		inputs map[string]any
		want   []string
	}{
		{"plugin_reactions_ignored adds to default users_ignored", map[string]any{"plugin_reactions_ignored": "hubot"}, []string{"EYES", "LAUGH", "THUMBS_UP"}},
		{"explicit users_ignored replaces the default", map[string]any{"users_ignored": "renovate[bot]"}, []string{"EYES", "HEART", "ROCKET", "THUMBS_UP"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inputs := map[string]any{"user": "octocat", "plugin_reactions": true}
			for k, v := range tc.inputs {
				inputs[k] = v
			}
			pc := &plugins.PluginContext{Data: plugins.NewData(), Inputs: inputs, GraphQL: newGQL(t, body), Now: time.Now}
			out, err := reactions.Plugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			got := slices.Sorted(maps.Keys(out.(*reactions.Result).List))
			if !slices.Equal(got, tc.want) {
				t.Errorf("reactions = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestRun_ClampsConnectionLimitTo100 guards #472: GitHub rejects a
// connection `first` above 100 with EXCESSIVE_PAGINATION, which fails
// the entire UserReactions query and blanks the card. The upstream
// plugin_reactions_limit default is 200, so the request must clamp it
// to GitHub's 100 ceiling.
func TestRun_ClampsConnectionLimitTo100(t *testing.T) {
	t.Parallel()
	mux := &fixedMux{body: `{"data":{"user":{"issues":{"totalCount":0,"nodes":[]},"issueComments":{"totalCount":0,"nodes":[]}}}}`}
	gql, err := githubapi.NewGraphQL(
		config.NewToken("MOCKED_TOKEN"),
		"http://mock.localhost/graphql",
		httpx.Options{Transport: mux, DisableRetries: true},
	)
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	pc := &plugins.PluginContext{
		Data:    plugins.NewData(),
		Inputs:  map[string]any{"user": "octocat", "plugin_reactions": true, "plugin_reactions_limit": 200},
		GraphQL: gql,
		Now:     time.Now,
	}
	if _, err := reactions.Plugin.Run(context.Background(), pc); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if strings.Contains(mux.lastReq, `"commentsFirst":200`) {
		t.Errorf("commentsFirst must be clamped to 100, not 200 (EXCESSIVE_PAGINATION); req=%s", mux.lastReq)
	}
	if !strings.Contains(mux.lastReq, `"commentsFirst":100`) {
		t.Errorf("commentsFirst should clamp to 100; req=%s", mux.lastReq)
	}
}

// TestRun_ZeroLimitSkipsConnection checks that, like upstream, a limit
// of 0 leaves its connection out of the query, and that with both at 0
// no request is sent.
func TestRun_ZeroLimitSkipsConnection(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		issues, limit int
		want          []string
		wantNoRequest bool
	}{
		{"issues", 0, 5, []string{`"withIssues":false`, `"withComments":true`}, false},
		{"comments", 5, 0, []string{`"withIssues":true`, `"withComments":false`}, false},
		{"both", 0, 0, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mux := &fixedMux{body: `{"data":{"user":{}}}`}
			gql, err := githubapi.NewGraphQL(
				config.NewToken("MOCKED_TOKEN"),
				"http://mock.localhost/graphql",
				httpx.Options{Transport: mux, DisableRetries: true},
			)
			if err != nil {
				t.Fatalf("NewGraphQL: %v", err)
			}
			pc := &plugins.PluginContext{
				Data: plugins.NewData(),
				Inputs: map[string]any{
					"user":                          "octocat",
					"plugin_reactions":              true,
					"plugin_reactions_limit":        tc.limit,
					"plugin_reactions_limit_issues": tc.issues,
				},
				GraphQL: gql,
				Now:     time.Now,
			}
			out, err := reactions.Plugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if r := out.(*reactions.Result); r.Total != 0 || r.Comments != 0 {
				t.Errorf("Total/Comments = %d/%d; want 0/0", r.Total, r.Comments)
			}
			if tc.wantNoRequest && mux.lastReq != "" {
				t.Errorf("expected no request; got %s", mux.lastReq)
			}
			for _, s := range tc.want {
				if !strings.Contains(mux.lastReq, s) {
					t.Errorf("request missing %s; req=%s", s, mux.lastReq)
				}
			}
		})
	}
}

func TestRun_RelativeDisplayScalesByMax(t *testing.T) {
	t.Parallel()
	// HEART x3 (max), THUMBS_UP x1. relative score = value/max.
	body := `{"data":{"user":{
		"issues":{"totalCount":0,"nodes":[]},
		"issueComments":{"totalCount":2,"nodes":[
			{"reactions":{"totalCount":3,"nodes":[{"content":"HEART"},{"content":"HEART"},{"content":"HEART"}]}},
			{"reactions":{"totalCount":1,"nodes":[{"content":"THUMBS_UP"}]}}
		]}
	}}}`
	pc := &plugins.PluginContext{
		Data:    plugins.NewData(),
		Inputs:  map[string]any{"user": "octocat", "plugin_reactions": true, "plugin_reactions_display": "relative"},
		GraphQL: newGQL(t, body),
		Now:     time.Now,
	}
	out, _ := reactions.Plugin.Run(context.Background(), pc)
	r := out.(*reactions.Result)
	if got := r.List["HEART"].Score; got != 1.0 {
		t.Errorf("HEART relative score = %v, want 1.0", got)
	}
	if got := r.List["THUMBS_UP"].Score; got < 0.32 || got > 0.34 {
		t.Errorf("THUMBS_UP relative score = %v, want ~0.333", got)
	}
}

func TestRun_DetailsParsed(t *testing.T) {
	t.Parallel()
	body := `{"data":{"user":{"issues":{"totalCount":0,"nodes":[]},"issueComments":{"totalCount":0,"nodes":[]}}}}`
	pc := &plugins.PluginContext{
		Data:    plugins.NewData(),
		Inputs:  map[string]any{"user": "octocat", "plugin_reactions": true, "plugin_reactions_details": "percentage, count"},
		GraphQL: newGQL(t, body),
		Now:     time.Now,
	}
	out, _ := reactions.Plugin.Run(context.Background(), pc)
	r := out.(*reactions.Result)
	if len(r.Details) != 2 || r.Details[0] != "percentage" || r.Details[1] != "count" {
		t.Errorf("Details = %v, want [percentage count]", r.Details)
	}
}

// TestRun_DetailsDeprecatedBoolean checks the deprecated true and
// false, as a boolean or as text, read as percentage and as nothing,
// each with a warning.
func TestRun_DetailsDeprecatedBoolean(t *testing.T) {
	t.Parallel()
	body := `{"data":{"user":{"issues":{"totalCount":0,"nodes":[]},"issueComments":{"totalCount":0,"nodes":[]}}}}`
	for name, tc := range map[string]struct {
		value any
		want  []string
	}{
		"boolean true":      {true, []string{"percentage"}},
		"boolean false":     {false, nil},
		"text true":         {"TRUE", []string{"percentage"}},
		"text false":        {"false", nil},
		"true beside count": {"count, true", []string{"count", "percentage"}},
		"true repeats":      {"percentage, true", []string{"percentage"}},
		"true after two":    {"count, percentage, true", []string{"count", "percentage"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			pc := &plugins.PluginContext{
				Data:    plugins.NewData(),
				Inputs:  map[string]any{"user": "octocat", "plugin_reactions": true, "plugin_reactions_details": tc.value},
				GraphQL: newGQL(t, body),
				Logger:  slog.New(slog.NewTextHandler(&logs, nil)),
			}
			out, _ := reactions.Plugin.Run(context.Background(), pc)
			if got := out.(*reactions.Result).Details; !slices.Equal(got, tc.want) {
				t.Errorf("Details = %v, want %v", got, tc.want)
			}
			if !strings.Contains(logs.String(), "deprecated") {
				t.Errorf("no deprecation warning logged:\n%s", logs.String())
			}
		})
	}
}

// TestRun_EmptyGraphQLResponsePropagatesError guards #732: when GitHub
// hits a secondary rate limit and replies with `{"data": null}` at 200
// OK, the GraphQL client must surface the swallowed condition as an
// error and reactions must propagate it (wrapped in RetryableError)
// instead of rendering an empty card from a zero-valued response.
func TestRun_EmptyGraphQLResponsePropagatesError(t *testing.T) {
	t.Parallel()
	body := `{"data":null}`
	pc := &plugins.PluginContext{
		Data:    plugins.NewData(),
		Inputs:  map[string]any{"user": "octocat", "plugin_reactions": true},
		GraphQL: newGQL(t, body),
		Now:     time.Now,
	}
	_, err := reactions.Plugin.Run(context.Background(), pc)
	if err == nil {
		t.Fatalf("expected error from empty GraphQL response, got nil")
	}
	if !errors.Is(err, githubapi.ErrEmptyGraphQLResponse) {
		t.Errorf("errors.Is(ErrEmptyGraphQLResponse) = false; err=%v", err)
	}
}

// TestRun_PluginDisabled_Skipped covers the gate-off path: when
// `plugin_reactions` is not truthy in the input map, Run must Skip
// before issuing any GraphQL call. The previous incarnation of this
// test was misnamed (`TestRun_NoLogin_Skipped`) — it relied on the
// gate-off behaviour rather than testing the no-login branch, so any
// regression in the login check passed silently.
func TestRun_PluginDisabled_Skipped(t *testing.T) {
	t.Parallel()
	body := `{"data":{"user":null}}`
	pc := &plugins.PluginContext{Data: plugins.NewData(), Inputs: map[string]any{}, GraphQL: newGQL(t, body), Now: time.Now}
	out, _ := reactions.Plugin.Run(context.Background(), pc)
	r := out.(*reactions.Result)
	if !r.Skipped {
		t.Errorf("missing plugin_reactions flag should yield Skipped")
	}
	if r.SkippedReason != "plugin disabled" {
		t.Errorf("SkippedReason = %q, want %q", r.SkippedReason, "plugin disabled")
	}
}

// TestRun_NoLogin_Skipped exercises the actual no-login branch:
// `plugin_reactions: true` (passing the gate) + no `user` set (so
// `LoginFromInputs` returns ""). The plugin must Skip
// with SkippedReason "no login", not "plugin disabled".
func TestRun_NoLogin_Skipped(t *testing.T) {
	t.Parallel()
	body := `{"data":{"user":null}}`
	pc := &plugins.PluginContext{
		Data:    plugins.NewData(),
		Inputs:  map[string]any{"plugin_reactions": true},
		GraphQL: newGQL(t, body),
		Now:     time.Now,
	}
	out, _ := reactions.Plugin.Run(context.Background(), pc)
	r := out.(*reactions.Result)
	if !r.Skipped {
		t.Errorf("missing login should yield Skipped")
	}
	if r.SkippedReason != "no login" {
		t.Errorf("SkippedReason = %q, want %q", r.SkippedReason, "no login")
	}
}

// TestPartial_Reactions_Golden locks the upstream 8-emoji gauge panel
// structure: one gauge SVG per reaction, a gauge-arc when score > 0, and
// the percentage detail span (plugin_reactions_details=percentage).
func TestPartial_Reactions_Golden(t *testing.T) {
	r := &reactions.Result{
		List: map[string]reactions.Reaction{
			"HEART":     {Value: 6, Percentage: 0.75, Score: 0.75},
			"THUMBS_UP": {Value: 2, Percentage: 0.25, Score: 0.25},
		},
		Total:    8,
		Comments: 200,
		Details:  []string{"percentage"},
		Days:     0,
	}
	data := plugins.NewData()
	data.SetPlugin(reactions.Name, r)
	pc := &templates.PartialContext{Data: data, Now: time.Now}
	got, _, err := reactions.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	golden.Compare(t, []byte(got), "classic/m4/reactions.svg")
}
