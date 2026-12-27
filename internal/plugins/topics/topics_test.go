package topics_test

import (
	"context"
	"errors"
	"flag"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubhtml"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/topics"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/testutil/golden"
)

// The -update flag is read by golden.Compare via flag.Lookup.
var _ = flag.Bool("update", false, "update golden files in tests/golden/...")

// fakeTopics is a provider whose StarredTopics returns list or err. It
// records the sort order requested.
type fakeTopics struct {
	list    []topics.Topic
	err     error
	gotSort string
}

// run runs the plugin with inputs added to newPC's.
func (f *fakeTopics) run(t *testing.T, inputs map[string]any) (any, error) {
	t.Helper()
	provider := dataprovidertest.NewCountingMock()
	provider.StarredTopicsFn = func(_ context.Context, sort string) ([]topics.Topic, error) {
		f.gotSort = sort
		return f.list, f.err
	}
	pc := newPC(t, inputs)
	pc.Provider = provider
	return topics.Plugin.Run(context.Background(), pc)
}

func newPC(_ *testing.T, inputs map[string]any) *plugins.PluginContext {
	data := plugins.NewData()
	pc := &plugins.PluginContext{
		Inputs: map[string]any{
			"user":          "octocat",
			"plugin_topics": true,
		},
		Data: data,
		Now:  time.Now,
	}
	for k, v := range inputs {
		pc.Inputs[k] = v
	}
	return pc
}

// TestRun_Skipped_PuppeteerDisabled — extras toggle short-circuits
// before any fetch.
func TestRun_Skipped_PuppeteerDisabled(t *testing.T) {
	t.Parallel()
	source := &fakeTopics{list: []topics.Topic{{Name: "go"}}}
	out, err := source.run(t, map[string]any{
		"extras.metrics.run.puppeteer.scrapping": false,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*topics.Result)
	if !r.Skipped {
		t.Fatalf("Skipped = false, want true")
	}
}

// TestRun_Normal — happy path: 3 topics, limit not hit.
// Asserts the plugin preserves the page's own order (#672).
func TestRun_Normal(t *testing.T) {
	t.Parallel()
	source := &fakeTopics{list: []topics.Topic{
		{Name: "rust", URL: "/topics/rust", Icon: "/img/rust.png"},
		{Name: "Go", URL: "/topics/go", Icon: "/img/go.png"},
		{Name: "python", URL: "/topics/python", Icon: "/img/py.png"},
	}}
	out, err := source.run(t, nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*topics.Result)
	if r.Skipped {
		t.Fatalf("unexpected Skipped: %s", r.SkippedReason)
	}
	// absent plugin_topics_mode behaves as the metadata default `starred` (#672).
	if r.Mode != "starred" {
		t.Errorf("Mode = %q, want starred (metadata default)", r.Mode)
	}
	names := make([]string, 0, len(r.List))
	for _, top := range r.List {
		names = append(names, top.Name)
	}
	// Page order is preserved (#672): sorting is delegated to the
	// stars/topics page's own sort parameter, so no client-side
	// re-ordering happens.
	want := []string{"rust", "Go", "python"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("names = %v, want %v (page order preserved)", names, want)
	}
}

// TestRun_SortMapsToPageParameter pins the #672 fix: the declared
// plugin_topics_sort values map to the stars/topics page's server-side
// sort parameter, and the default is the declared "stars" (previously
// every declared value silently fell back to alphabetical).
func TestRun_SortMapsToPageParameter(t *testing.T) {
	t.Parallel()
	cases := []struct {
		sort  any // absent when nil
		param string
	}{
		{nil, "stars"},          // declared default
		{"activity", "updated"}, // Recently active
		{"starred", "created"},  // Recently starred
	}
	for _, tc := range cases {
		source := &fakeTopics{}
		inputs := map[string]any{}
		if tc.sort != nil {
			inputs["plugin_topics_sort"] = tc.sort
		}
		if _, err := source.run(t, inputs); err != nil {
			t.Fatalf("Run(sort=%v): %v", tc.sort, err)
		}
		if source.gotSort != tc.param {
			t.Errorf("sort=%v: requested %q, want %q", tc.sort, source.gotSort, tc.param)
		}
	}
}

// TestRun_TruncationAppendsMoreLabel pins the #672 fix: labels-mode
// truncation appends the upstream "and N more..." pseudo-label, while
// icons mode truncates silently (the icons renderer has nothing to
// draw for a text-only entry).
func TestRun_TruncationAppendsMoreLabel(t *testing.T) {
	t.Parallel()
	five := []topics.Topic{
		{Name: "a"}, {Name: "b"}, {Name: "c"}, {Name: "d"}, {Name: "e"},
	}
	// labels (default starred) mode: trailer appended.
	source := &fakeTopics{list: five}
	out, err := source.run(t, map[string]any{"plugin_topics_limit": "2"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*topics.Result)
	if len(r.List) != 3 {
		t.Fatalf("List len = %d, want 3 (2 kept + trailer): %+v", len(r.List), r.List)
	}
	if r.List[2].Name != "and 3 more..." {
		t.Errorf("trailer = %q, want 'and 3 more...'", r.List[2].Name)
	}
	// icons mode: plain truncation, no trailer.
	source = &fakeTopics{list: five}
	out, err = source.run(t, map[string]any{"plugin_topics_limit": "2", "plugin_topics_mode": "icons"})
	if err != nil {
		t.Fatalf("Run(icons): %v", err)
	}
	r = out.(*topics.Result)
	if len(r.List) != 2 {
		t.Errorf("icons List len = %d, want 2 (no trailer): %+v", len(r.List), r.List)
	}
}

// TestPartial_MasteredRendersIcons pins the #672 fix: `mastered` is the
// metadata alias for icons mode, so its body must be <img> entries, not
// text labels (previously only literal "icons" hit the image branch).
func TestPartial_MasteredRendersIcons(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.SetPlugin(topics.Name, &topics.Result{
		Mode: "mastered",
		List: []topics.Topic{{Name: "go", Icon: "/img/go.png"}},
	})
	got, _, err := topics.Partial(context.Background(), &templates.PartialContext{Data: data, Now: time.Now})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	if !strings.Contains(got, "Mastered technologies and topics") {
		t.Errorf("missing mastered heading in:\n%s", got)
	}
	if !strings.Contains(got, "<image href=") {
		t.Errorf("mastered mode should render icons (<image>); got:\n%s", got)
	}
	if strings.Contains(got, `class="label"`) {
		t.Errorf("mastered mode must not render text labels; got:\n%s", got)
	}
}

// TestPartial_IconsMode_AllIconsEmpty pins #747: when the topics page
// scrape yields a non-empty list but every Topic.Icon is empty, iconFlow
// must not reserve a 32px (topicIconPitch) blank row — the reported
// height must match the icon-less list case (header height only).
func TestPartial_IconsMode_AllIconsEmpty(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.SetPlugin(topics.Name, &topics.Result{
		Mode: "icons",
		List: []topics.Topic{{Name: "go"}, {Name: "rust"}},
	})
	got, height, err := topics.Partial(context.Background(), &templates.PartialContext{Data: data, Now: time.Now})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	if strings.Contains(got, "<image href=") {
		t.Errorf("no icons should be drawn when all Topic.Icon are empty; got:\n%s", got)
	}

	emptyData := plugins.NewData()
	emptyData.SetPlugin(topics.Name, &topics.Result{Mode: "icons", List: nil})
	_, wantHeight, err := topics.Partial(context.Background(), &templates.PartialContext{Data: emptyData, Now: time.Now})
	if err != nil {
		t.Fatalf("Partial (empty list): %v", err)
	}
	if height != wantHeight {
		t.Errorf("height = %d, want %d (header only, no reserved icon row); diff = %d", height, wantHeight, height-wantHeight)
	}
}

// TestRun_TimeoutWrapped — a failed fetch is wrapped as
// *RetryableError so the engine surfaces it on Result.Errors.
func TestRun_TimeoutWrapped(t *testing.T) {
	t.Parallel()
	source := &fakeTopics{err: errors.New("timeout")}
	_, err := source.run(t, nil)
	if err == nil {
		t.Fatalf("expected error")
	}
	var re *xerrors.RetryableError
	if !errors.As(err, &re) {
		t.Fatalf("err type = %T, want *xerrors.RetryableError; err=%v", err, err)
	}
	if !strings.Contains(err.Error(), "topics") {
		t.Errorf("err = %v, want topics-prefixed", err)
	}
}

// TestRun_NoTopicsIsNotRetryable checks a page without topics is an error
// that does not make the action run again, which could not change it.
func TestRun_NoTopicsIsNotRetryable(t *testing.T) {
	t.Parallel()
	_, err := (&fakeTopics{err: githubhtml.ErrNoTopics}).run(t, nil)
	if !errors.Is(err, githubhtml.ErrNoTopics) || !strings.HasPrefix(err.Error(), "topics: ") {
		t.Errorf("err = %v, want ErrNoTopics naming the plugin", err)
	}
	var retryable *xerrors.RetryableError
	if errors.As(err, &retryable) {
		t.Errorf("err = %v, want it not retryable", err)
	}
}

// TestPartial_Topics_Golden checks the SVG fragment shape against the
// committed golden file.
func TestPartial_Topics_Golden(t *testing.T) {
	r := &topics.Result{
		List: []topics.Topic{
			{Name: "go", Icon: "https://github.githubassets.com/topics/go.png", URL: "/topics/go"},
			{Name: "rust", Icon: "https://github.githubassets.com/topics/rust.png", URL: "/topics/rust"},
		},
		Mode:  "icons",
		Limit: 15,
		Sort:  "name",
	}
	data := plugins.NewData()
	data.SetPlugin(topics.Name, r)
	pc := &templates.PartialContext{Data: data, Now: time.Now}
	got, _, err := topics.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	golden.Compare(t, []byte(got), "classic/m4/topics.svg")
}
