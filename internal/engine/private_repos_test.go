package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"

	// Registers the notable plugin, whose results the test reads.
	_ "github.com/mjun0812/github-metrics/internal/plugins/notable"
)

// randomAliasID matches a random alias, whose random number may hold
// the digits of a repository ID by chance.
var randomAliasID = regexp.MustCompile(`\(private #[1-9][0-9]{8}\)`)

// notableTransport answers the UserNotable query with a public and a
// private contribution, and every other GraphQL query with no data.
type notableTransport struct{}

func (notableTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	_ = req.Body.Close()
	var payload struct {
		OperationName string `json:"operationName"`
	}
	_ = json.Unmarshal(body, &payload)
	answer := `{"data":{}}`
	if payload.OperationName == "UserNotable" {
		answer = `{"data":{"user":{"repositoriesContributedTo":{
			"totalCount": 2,
			"pageInfo": {"hasNextPage": false, "endCursor": null},
			"nodes": [
				{"nameWithOwner": "huggingface/accelerate", "description": "Accelerate library", "isInOrganization": true,
				 "owner": {"__typename": "Organization", "login": "huggingface", "avatarUrl": ""}, "isPrivate": false},
				{"fullDatabaseId": "77", "nameWithOwner": "acme/secret-tool", "description": "Internal tool", "isInOrganization": true,
				 "owner": {"__typename": "Organization", "login": "acme", "avatarUrl": ""}, "isPrivate": true}
			]}}}}`
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(answer)),
		Request:    req,
	}, nil
}

// TestCompute_PrivateRepositoriesInput asserts Compute takes the mode
// from config_private_repository_id: a private repository is named by its
// alias, without its owner or description, unless the input is "slug",
// and its entry is left out of the JSON unless
// plugin_repositories_indepth_json_private is on.
func TestCompute_PrivateRepositoriesInput(t *testing.T) {
	t.Parallel()
	gql, err := githubapi.NewGraphQL(config.NewToken("ghp_test"), "", httpx.Options{
		Transport:      notableTransport{},
		DisableRetries: true,
	})
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	for _, test := range []struct {
		value       string
		jsonPrivate bool
		handles     bool
		want        []string
		notWant     []string
	}{
		{"", true, true, []string{`"(private 77)"`}, []string{"acme", "Internal tool"}},
		{"github_id", true, true, []string{`"(private 77)"`}, []string{"acme", "Internal tool"}},
		{"github_id", true, false, []string{`"(private 77)"`}, []string{"acme", "Internal tool"}},
		{"random", true, false, []string{`"(private `}, []string{"acme", "Internal tool", "77"}},
		{"slug", true, true, []string{`"acme/secret-tool"`, "Internal tool"}, []string{"(private 77)"}},
		{"github_id", false, true, nil, []string{"acme", "Internal tool", "(private"}},
		{"slug", false, true, nil, []string{"acme", "Internal tool", "(private"}},
	} {
		inputs := map[string]any{
			"user":                        "octocat",
			"plugin_notable":              true,
			"plugin_notable_repositories": test.handles,
		}
		if test.jsonPrivate {
			inputs["plugin_repositories_indepth_json_private"] = true
		}
		if test.value != "" {
			inputs["config_private_repository_id"] = test.value
		}
		res, err := engine.Compute(context.Background(), engine.Request{
			Login:    "octocat",
			Template: "noop",
			Format:   "json",
			Inputs:   inputs,
		}, engine.Deps{GraphQL: gql})
		if err != nil {
			t.Fatalf("%q: Compute: %v", test.value, err)
		}
		out := string(res.Output)
		if !strings.Contains(out, `"huggingface/accelerate"`) {
			t.Fatalf("%q: notable did not run: %s", test.value, out)
		}
		for _, want := range test.want {
			if !strings.Contains(out, want) {
				t.Errorf("%q: JSON lacks %s: %s", test.value, want, out)
			}
		}
		// A random alias is checked by its form alone; its random
		// number is left out of the search for what must not appear.
		withoutRandom := randomAliasID.ReplaceAllString(out, "(private #)")
		for _, notWant := range test.notWant {
			if strings.Contains(withoutRandom, notWant) {
				t.Errorf("%q: JSON has %s: %s", test.value, notWant, out)
			}
		}
	}
}

// privateErrorPlugin names a private repository and then fails with an
// error naming it.
type privateErrorPlugin struct{}

func (privateErrorPlugin) Name() string { return "private-error-stub" }

func (privateErrorPlugin) Run(_ context.Context, pc *plugins.PluginContext) (any, error) {
	pc.Data.PrivateRepos().Name("acme/secret", "77", true)
	return nil, errors.New("fetch acme/secret: not found")
}

// TestCompute_RedactsReturnedError asserts the error Compute returns,
// here a plugin's under plugins_errors_fatal, names a private repository
// only by its alias. It is not parallel, as it registers a plugin.
func TestCompute_RedactsReturnedError(t *testing.T) {
	plugins.RegisterForTest(t, privateErrorPlugin{})
	gql, err := githubapi.NewGraphQL(config.NewToken("ghp_test"), "", httpx.Options{
		Transport:      notableTransport{},
		DisableRetries: true,
	})
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	_, err = engine.Compute(context.Background(), engine.Request{
		Login:    "octocat",
		Template: "noop",
		Format:   "json",
		Inputs:   map[string]any{"user": "octocat"},
		Die:      true,
	}, engine.Deps{GraphQL: gql})
	if err == nil {
		t.Fatal("Compute: want the plugin's error")
	}
	if got := err.Error(); strings.Contains(got, "acme/secret") || !strings.Contains(got, "(private 77)") {
		t.Errorf("Compute error = %q, want the repository named by its alias", got)
	}
}
