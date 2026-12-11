package engine_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"

	// Registers the notable plugin, whose results the test reads.
	_ "github.com/mjun0812/github-metrics/internal/plugins/notable"
)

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
// from config_private_repositories: a private repository is named by its
// alias, without its description, unless the input is "show", and its
// entry is left out of the JSON under "omit".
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
		value   string
		want    []string
		notWant []string
	}{
		{"", []string{`"(private 77)"`}, []string{"acme/secret-tool", "Internal tool"}},
		{"redact", []string{`"(private 77)"`}, []string{"acme/secret-tool", "Internal tool"}},
		{"show", []string{`"acme/secret-tool"`, "Internal tool"}, []string{"(private 77)"}},
		{"omit", []string{`"huggingface/accelerate"`}, []string{"acme/secret-tool", "Internal tool", "(private 77)"}},
	} {
		inputs := map[string]any{
			"user":                        "octocat",
			"plugin_notable":              true,
			"plugin_notable_repositories": true,
		}
		if test.value != "" {
			inputs["config_private_repositories"] = test.value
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
		for _, notWant := range test.notWant {
			if strings.Contains(out, notWant) {
				t.Errorf("%q: JSON has %s: %s", test.value, notWant, out)
			}
		}
	}
}
