// Package fixtures supplies the offline Octocat demo with GitHub responses.
package fixtures

import (
	"context"
	_ "embed"
	"encoding/json"

	"github.com/Khan/genqlient/graphql"
)

//go:embed user_octocat.json
var user []byte

// contributions holds the total of every UserContribution* operation; each
// decodes only its own field. They are the totals of one year, which the
// demo account repeats every year: base_indepth sums them once per year.
//
//go:embed user_contributions.json
var contributions []byte

//go:embed user_repositories_250.json
var repositories []byte

//go:embed repository_hello_world.json
var repository []byte

// Client answers GraphQL queries from the embedded fixtures.
type Client struct{}

// MakeRequest leaves operations without a fixture at their zero value.
func (Client) MakeRequest(_ context.Context, req *graphql.Request, resp *graphql.Response) error {
	switch req.OpName {
	case "User":
		return json.Unmarshal(user, resp)
	case "UserContributionCommits",
		"UserContributionPullRequestReviews",
		"UserContributionPullRequests",
		"UserContributionIssues",
		"UserContributionRestricted":
		return json.Unmarshal(contributions, resp)
	case "UserRepositories":
		return json.Unmarshal(repositories, resp)
	case "Repository":
		return json.Unmarshal(repository, resp)
	}
	return nil
}
