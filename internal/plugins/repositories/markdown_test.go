package repositories_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/markdown"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/repositories"
	"github.com/mjun0812/github-metrics/internal/testutil/mdlint"
)

func renderMarkdown(t *testing.T, r *repositories.Result) string {
	t.Helper()
	got, err := repositories.Markdown(context.Background(), newPC(t, r))
	if err != nil {
		t.Fatalf("Markdown: %v", err)
	}
	return got
}

// TestMarkdown_Row verifies one repository's row: linked name, fork
// mark and date, escaped description, and the info line with linked
// counts.
func TestMarkdown_Row(t *testing.T) {
	t.Parallel()
	got := renderMarkdown(t, &repositories.Result{Featured: []plugins.Repository{{
		NameWithOwner: "acme/rocket",
		Description:   "Fast *rockets* <3",
		IsFork:        true,
		CreatedAt:     time.Date(2020, 3, 4, 0, 0, 0, 0, time.UTC),
		Language:      &plugins.LanguageStat{Name: "Go"},
		License:       &plugins.RepositoryLicense{SpdxID: "MIT"},
		Stars:         1500,
		Forks:         1,
		Issues:        2,
		PullRequests:  0,
	}}})
	want := `### Featured repositories

<table>
<tr>
<td>
<a href="https://github.com/acme/rocket"><b>acme/rocket</b></a> <sub>fork · created 4 Mar 2020</sub><br>
Fast &#42;rockets&#42; &lt;3<br>
<sub>Go · MIT · <a href="https://github.com/acme/rocket/stargazers">★ 1.5k</a> · <a href="https://github.com/acme/rocket/forks">1 fork</a> · <a href="https://github.com/acme/rocket/issues">2 issues</a> · <a href="https://github.com/acme/rocket/pulls">0 pull requests</a></sub>
</td>
</tr>
</table>`
	if got != want {
		t.Errorf("Markdown =\n%s\nwant\n%s", got, want)
	}
	// The section passes the Markdown lint as the output format emits it.
	mdlint.Check(t, mdlint.Output, map[string]string{"output.md": markdown.Assemble([]markdown.Section{{Slug: repositories.Name, Body: got}}, "")})
}

// TestMarkdown_FollowsCardOrderAndDedupes verifies the markdown lists
// the repositories the SVG card shows: pinned first when the order says
// so, each once.
func TestMarkdown_FollowsCardOrderAndDedupes(t *testing.T) {
	t.Parallel()
	featured := plugins.Repository{NameWithOwner: "acme/featured"}
	pinned := plugins.Repository{NameWithOwner: "acme/pinned"}
	got := renderMarkdown(t, &repositories.Result{
		Featured: []plugins.Repository{featured, pinned},
		Pinned:   []plugins.Repository{pinned},
		Order:    []string{"pinned", "featured"},
	})
	first, second := strings.Index(got, "acme/pinned"), strings.Index(got, "acme/featured")
	if first < 0 || second < 0 || first > second {
		t.Errorf("want pinned before featured:\n%s", got)
	}
	if count := strings.Count(got, "<tr>"); count != 2 {
		t.Errorf("rows = %d, want 2:\n%s", count, got)
	}
}

// TestMarkdown_LeavesOutHiddenRepositories verifies a hidden private
// repository is not rendered, and that a section of only hidden ones
// renders nothing.
func TestMarkdown_LeavesOutHiddenRepositories(t *testing.T) {
	t.Parallel()
	got := renderMarkdown(t, &repositories.Result{Featured: []plugins.Repository{
		{Hidden: &plugins.HiddenRepository{}},
	}})
	if got != "" {
		t.Errorf("Markdown = %q, want empty", got)
	}
}

// TestMarkdown_Registered verifies the plugin registers its markdown
// partial.
func TestMarkdown_Registered(t *testing.T) {
	t.Parallel()
	if _, ok := markdown.Lookup(repositories.Name); !ok {
		t.Errorf("markdown.Lookup(%q) found nothing", repositories.Name)
	}
}
