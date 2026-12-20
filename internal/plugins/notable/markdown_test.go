package notable_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/markdown"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/notable"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/testutil/mdlint"
)

// notableMarkdownNode is one repositoriesContributedTo node of the
// markdown tests' GraphQL body.
func notableMarkdownNode(nameWithOwner string, stars int, private bool) string {
	owner, _, _ := strings.Cut(nameWithOwner, "/")
	isPrivate := "false"
	if private {
		isPrivate = "true"
	}
	return `{
		"nameWithOwner":"` + nameWithOwner + `",
		"description":null,
		"url":"https://github.com/` + nameWithOwner + `",
		"isInOrganization":true,
		"owner":{"__typename":"Organization","login":"` + owner + `","avatarUrl":"https://avatars.example/` + owner + `"},
		"stargazerCount":` + strconv.Itoa(stars) + `,"forkCount":1,"isFork":false,"isPrivate":` + isPrivate + `,
		"defaultBranchRef":{"target":{"__typename":"Commit","history":{"totalCount":5}}},
		"issues":{"totalCount":1},"pullRequests":{"totalCount":1}
	}`
}

// notableMarkdownBody holds two public repositories and one private
// repository under acme, and one repository under other.
var notableMarkdownBody = `{"data":{"user":{"repositoriesContributedTo":{
	"totalCount":4,
	"pageInfo":{"hasNextPage":false,"endCursor":null},
	"nodes":[` + strings.Join([]string{
	notableMarkdownNode("acme/rocket", 1500, false),
	notableMarkdownNode("acme/secret", 900, true),
	notableMarkdownNode("acme/fuel", 0, false),
	notableMarkdownNode("other/tool", 12, false),
}, ",") + `]
}}}}`

// renderNotableMarkdown runs the plugin on notableMarkdownBody and
// renders its markdown section.
func renderNotableMarkdown(t *testing.T, inputs map[string]any) string {
	t.Helper()
	result, _ := runWithGraphQL(t, inputs, notableMarkdownBody)
	data := plugins.NewData()
	data.SetPlugin(notable.Name, result)
	out, err := notable.Markdown(context.Background(), &templates.PartialContext{Data: data, Inputs: inputs, Now: time.Now})
	if err != nil {
		t.Fatalf("Markdown: %v", err)
	}
	return out
}

// TestMarkdown_LinksEachRepositoryToTheUsersWork verifies the notable
// markdown section: one row per owner, each public repository linked to
// the user's commits, pull requests and issues in it.
func TestMarkdown_LinksEachRepositoryToTheUsersWork(t *testing.T) {
	t.Parallel()
	got := renderNotableMarkdown(t, map[string]any{
		"user":                "octocat",
		"plugin_notable":      true,
		"plugin_notable_from": "all",
	})
	want := `### Notable contributions

<table>
<tr>
<td><a href="https://github.com/acme"><img src="https://avatars.example/acme" alt="" width="32" height="32"></a></td>
<td><a href="https://github.com/acme"><b>@acme</b></a><br>
<a href="https://github.com/acme/rocket/commits?author=octocat">rocket</a> <sub>★ 1.5k · <a href="https://github.com/acme/rocket/commits?author=octocat">commits</a> · <a href="https://github.com/acme/rocket/pulls?q=is%3Apr+author%3Aoctocat">pull requests</a> · <a href="https://github.com/acme/rocket/issues?q=is%3Aissue+author%3Aoctocat">issues</a></sub><br>
<a href="https://github.com/acme/fuel/commits?author=octocat">fuel</a> <sub><a href="https://github.com/acme/fuel/commits?author=octocat">commits</a> · <a href="https://github.com/acme/fuel/pulls?q=is%3Apr+author%3Aoctocat">pull requests</a> · <a href="https://github.com/acme/fuel/issues?q=is%3Aissue+author%3Aoctocat">issues</a></sub></td>
</tr>
<tr>
<td><a href="https://github.com/other"><img src="https://avatars.example/other" alt="" width="32" height="32"></a></td>
<td><a href="https://github.com/other"><b>@other</b></a><br>
<a href="https://github.com/other/tool/commits?author=octocat">tool</a> <sub>★ 12 · <a href="https://github.com/other/tool/commits?author=octocat">commits</a> · <a href="https://github.com/other/tool/pulls?q=is%3Apr+author%3Aoctocat">pull requests</a> · <a href="https://github.com/other/tool/issues?q=is%3Aissue+author%3Aoctocat">issues</a></sub></td>
</tr>
</table>`
	if got != want {
		t.Errorf("Markdown =\n%s\nwant\n%s", got, want)
	}
	// The section passes the Markdown lint as the output format emits it.
	mdlint.Check(t, mdlint.Output, map[string]string{"output.md": markdown.Assemble([]markdown.Section{{Slug: notable.Name, Body: got}}, "")})
}

// TestMarkdown_NeverNamesPrivateRepositories verifies that a private
// repository behind an owner entry is left out of the links.
func TestMarkdown_NeverNamesPrivateRepositories(t *testing.T) {
	t.Parallel()
	got := renderNotableMarkdown(t, map[string]any{
		"user":                 "octocat",
		"plugin_notable":       true,
		"plugin_notable_from":  "all",
		"repositories_private": "show",
	})
	if strings.Contains(got, "secret") {
		t.Errorf("markdown names the private repository:\n%s", got)
	}
}

// TestMarkdown_RepositoriesModeKeepsOwnerPrefixOff verifies that with
// plugin_notable_repositories each repository heads its own row.
func TestMarkdown_RepositoriesModeKeepsOwnerPrefixOff(t *testing.T) {
	t.Parallel()
	got := renderNotableMarkdown(t, map[string]any{
		"user":                        "octocat",
		"plugin_notable":              true,
		"plugin_notable_from":         "all",
		"plugin_notable_repositories": true,
	})
	if rows := strings.Count(got, "<tr>"); rows != 3 {
		t.Errorf("rows = %d, want 3 (rocket, fuel, tool):\n%s", rows, got)
	}
}

// TestMarkdown_Registered verifies that the plugin registers its
// markdown partial.
func TestMarkdown_Registered(t *testing.T) {
	t.Parallel()
	if _, ok := markdown.Lookup(notable.Name); !ok {
		t.Errorf("markdown.Lookup(%q) found nothing", notable.Name)
	}
}

// TestMarkdown_EmptyWhenSkipped verifies a skipped result renders
// nothing.
func TestMarkdown_EmptyWhenSkipped(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.SetPlugin(notable.Name, &notable.Result{Skipped: true})
	out, err := notable.Markdown(context.Background(), &templates.PartialContext{Data: data, Now: time.Now})
	if err != nil || out != "" {
		t.Errorf("Markdown = %q, %v; want empty", out, err)
	}
}
