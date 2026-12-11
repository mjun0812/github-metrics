package contributors_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	gogit "github.com/go-git/go-git/v5"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/contributors"
	"github.com/mjun0812/github-metrics/internal/privacy"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

// recordingClone clones src in place of the GitHub URL and records the
// URLs it was asked for.
type recordingClone struct {
	mu   sync.Mutex
	src  string
	err  error
	urls []string
}

func (c *recordingClone) clone(ctx context.Context, dst, url string) (*gogit.Repository, error) {
	c.mu.Lock()
	c.urls = append(c.urls, url)
	c.mu.Unlock()
	if c.err != nil {
		return nil, c.err
	}
	return contributors.CloneHistory(ctx, dst, c.src)
}

func runCategories(t *testing.T, clone *recordingClone, inputs map[string]any) (*contributors.Result, *plugins.Data) {
	t.Helper()
	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repos/octocat/hello-world/stats/contributors", http.StatusOK, `[
		{"total": 1, "weeks": [{"a": 1, "d": 0, "c": 1}], "author": {"login": "bob", "avatar_url": "https://avatars.example/bob.png"}},
		{"total": 3, "weeks": [{"a": 1, "d": 0, "c": 3}], "author": {"login": "alice", "avatar_url": "https://avatars.example/alice.png"}},
		{"total": 2, "weeks": [{"a": 1, "d": 0, "c": 2}], "author": {"login": "carol", "avatar_url": "https://avatars.example/carol.png"}}
	]`)
	data := plugins.NewData()
	data.Account = plugins.AccountRepository
	data.SetRepo(&plugins.Repo{Owner: "octocat", Name: "hello-world", DefaultBranch: "main"})
	in := map[string]any{"plugin_contributors": true}
	for k, v := range inputs {
		in[k] = v
	}
	pc := mocks.NewPluginContext(t, mocks.WithREST(rest), mocks.WithData(data), mocks.WithInputs(in))
	out, err := contributors.NewPluginWithClone(clone.clone).Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out.(*contributors.Result), data
}

func TestRun_Categories(t *testing.T) {
	t.Parallel()
	c := &recordingClone{src: contributors.NewHistoryFixture(t)}
	r, data := runCategories(t, c, map[string]any{
		"plugin_contributors_sections":   "contributors, categories",
		"plugin_contributors_categories": `{"Docs": ["README.md", "docs/**"], "Code": "src/**", "Tests": ["test/**"]}`,
	})
	if want := []string{"https://github.com/octocat/hello-world.git"}; !slices.Equal(c.urls, want) {
		t.Errorf("cloned %v, want %v", c.urls, want)
	}
	want := []contributors.Category{
		{Name: "Docs", Logins: []string{"alice"}},
		{Name: "Code", Logins: []string{"bob"}},
		{Name: "Tests", Logins: []string{}},
	}
	if !slices.EqualFunc(r.Categories, want, func(a, b contributors.Category) bool {
		return a.Name == b.Name && slices.Equal(a.Logins, b.Logins)
	}) {
		t.Errorf("Categories = %+v, want %+v", r.Categories, want)
	}
	if errs := data.SnapshotErrors(); len(errs) != 0 {
		t.Errorf("unexpected errors: %v", errs)
	}
}

func TestRun_CategoriesDefault(t *testing.T) {
	t.Parallel()
	c := &recordingClone{src: contributors.NewHistoryFixture(t)}
	r, _ := runCategories(t, c, map[string]any{"plugin_contributors_sections": []any{"categories"}})
	names := make([]string, 0, len(r.Categories))
	for _, cat := range r.Categories {
		names = append(names, cat.Name)
	}
	if want := []string{"📚 Documentation", "💻 Code", "#️⃣ Others"}; !slices.Equal(names, want) {
		t.Errorf("category names = %v, want %v", names, want)
	}
}

// The clone happens only when the categories section is requested and
// the extras it needs are allowed.
func TestRun_CategoriesNotRequestedSkipsClone(t *testing.T) {
	t.Parallel()
	for name, inputs := range map[string]map[string]any{
		"default sections":  {},
		"contributors only": {"plugin_contributors_sections": "contributors"},
		"git extra off": {
			"plugin_contributors_sections": "categories",
			"extras.metrics.run.git":       false,
		},
		"tempdir extra off": {
			"plugin_contributors_sections": "categories",
			"extras.metrics.run.tempdir":   "no",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := &recordingClone{err: errors.New("must not clone")}
			r, data := runCategories(t, c, inputs)
			if len(c.urls) != 0 {
				t.Errorf("cloned %v", c.urls)
			}
			if r.Categories != nil {
				t.Errorf("Categories = %+v, want nil", r.Categories)
			}
			if errs := data.SnapshotErrors(); len(errs) != 0 {
				t.Errorf("unexpected errors: %v", errs)
			}
		})
	}
}

func TestRun_CategoriesCloneFailure(t *testing.T) {
	t.Parallel()
	c := &recordingClone{err: errors.New("network down")}
	r, data := runCategories(t, c, map[string]any{"plugin_contributors_sections": "contributors,categories"})
	if r.Skipped || len(r.List) != 3 {
		t.Fatalf("the contributors list should survive a clone failure: %+v", r)
	}
	if r.Categories != nil {
		t.Errorf("Categories = %+v, want nil", r.Categories)
	}
	errs := data.SnapshotErrors()
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "network down") {
		t.Errorf("errors = %v, want one naming the clone failure", errs)
	}
}

func TestRun_CategoriesInvalidJSON(t *testing.T) {
	t.Parallel()
	c := &recordingClone{err: errors.New("must not clone")}
	_, data := runCategories(t, c, map[string]any{
		"plugin_contributors_sections":   "categories",
		"plugin_contributors_categories": "docs/**",
	})
	if len(c.urls) != 0 {
		t.Errorf("cloned %v despite invalid categories", c.urls)
	}
	errs := data.SnapshotErrors()
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "plugin_contributors_categories") {
		t.Errorf("errors = %v, want one naming the input", errs)
	}
}

func partialFor(t *testing.T, r *contributors.Result) (string, int) {
	t.Helper()
	d := plugins.NewData()
	d.SetPlugin(contributors.Name, r)
	got, h, err := contributors.Partial(context.Background(), &templates.PartialContext{Data: d})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	return got, h
}

func TestPartial_Categories(t *testing.T) {
	t.Parallel()
	list := []contributors.Contributor{
		{Login: "alice", AvatarURL: "https://avatars.example/alice.png"},
		{Login: "bob", AvatarURL: "https://avatars.example/bob.png"},
	}
	cats := []contributors.Category{
		{Name: "Docs & more", Logins: []string{"alice", "bob"}},
		{Name: "Empty", Logins: []string{}},
		{Name: "Code", Logins: []string{"bob"}},
	}
	plain, plainH := partialFor(t, &contributors.Result{List: list, Sections: []string{"contributors"}})
	got, h := partialFor(t, &contributors.Result{List: list, Sections: []string{"contributors", "categories"}, Categories: cats})
	for _, want := range []string{
		`<g data-login="alice"`,
		"Docs &amp; more",
		">Code<",
		`id="contributor-category-0-0"`,
		`id="contributor-category-0-1"`,
		`id="contributor-category-2-0"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(got, "Empty") || strings.Contains(got, "contributor-category-1-") {
		t.Errorf("an empty category must not render")
	}
	if n := strings.Count(got, `class="avatar"`) - strings.Count(plain, `class="avatar"`); n != 3 {
		t.Errorf("category avatars = %d, want 3", n)
	}
	if h <= plainH {
		t.Errorf("height %d should exceed %d without categories", h, plainH)
	}
}

func TestPartial_CategoriesWithoutContributorsSection(t *testing.T) {
	t.Parallel()
	got, _ := partialFor(t, &contributors.Result{
		List:       []contributors.Contributor{{Login: "alice", AvatarURL: "https://avatars.example/alice.png"}},
		Sections:   []string{"categories"},
		Categories: []contributors.Category{{Name: "Docs", Logins: []string{"alice"}}},
	})
	if strings.Contains(got, "data-login") {
		t.Errorf("the contributors list must not render without its section")
	}
	if !strings.Contains(got, ">Docs<") || !strings.Contains(got, "contributor-category-0-0") {
		t.Errorf("the categories section should render: %s", got)
	}
}

func TestPartial_NoSectionsRendersHeaderOnly(t *testing.T) {
	t.Parallel()
	got, h := partialFor(t, &contributors.Result{
		List:     []contributors.Contributor{{Login: "alice"}},
		Sections: []string{},
	})
	if strings.Contains(got, "data-login") || strings.Contains(got, "contributor-category") {
		t.Errorf("nothing but the header should render: %s", got)
	}
	if h <= 0 {
		t.Errorf("height = %d", h)
	}
}

// TestRun_PrivateRepositoryUsesIDAndRecordedCloneURL asserts the
// contributors of a private repository, which the provider names by its
// alias, are fetched by its ID, that it is cloned from the URL the
// provider recorded, and that errors name it by its alias.
func TestRun_PrivateRepositoryUsesIDAndRecordedCloneURL(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repositories/42/stats/contributors", http.StatusInternalServerError, `{"message":"oops"}`)
	rest.OnBody("/repositories/42/contributors", http.StatusOK, `[
		{"login":"alice","avatar_url":"https://avatars.example/alice.png","contributions":8}
	]`)
	private := privacy.New(privacy.GitHubID)
	alias := private.Name("octocat/secret", "42", true)
	private.SetCloneURL(alias, "https://github.com/octocat/secret.git")
	data := plugins.NewData()
	data.Account = plugins.AccountRepository
	data.SetPrivateRepos(private)
	data.SetRepo(&plugins.Repo{Owner: "octocat", Name: alias, DatabaseID: "42", DefaultBranch: "main"})
	pc := mocks.NewPluginContext(t, mocks.WithREST(rest), mocks.WithData(data), mocks.WithInputs(map[string]any{
		"plugin_contributors":          true,
		"plugin_contributors_sections": "contributors, categories",
	}))
	cloner := &recordingClone{src: contributors.NewHistoryFixture(t)}
	out, err := contributors.NewPluginWithClone(cloner.clone).Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	result := out.(*contributors.Result)
	if len(result.List) != 1 || result.List[0].Login != "alice" {
		t.Errorf("List = %+v, want alice from /repositories/42/contributors", result.List)
	}
	if want := []string{"https://github.com/octocat/secret.git"}; !slices.Equal(cloner.urls, want) {
		t.Errorf("cloned %v, want %v", cloner.urls, want)
	}
	errs := data.SnapshotErrors()
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "(private 42)") || strings.Contains(errs[0].Error(), "octocat/") {
		t.Errorf("errors = %v, want one naming (private 42) only", errs)
	}
}
