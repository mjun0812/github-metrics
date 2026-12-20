package notable_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/plugins/notable"
)

func TestMatchFilter(t *testing.T) {
	t.Parallel()
	fields := map[string]any{
		"name":     "huggingface/transformers",
		"user":     "huggingface",
		"stars":    120000,
		"watchers": 50,
		"forks":    24000,
	}
	for _, tc := range []struct {
		query string
		want  bool
	}{
		{"", true},
		{"   ", true},
		{"stars:>500", true},
		{"stars:>200000", false},
		{"stars:>=120000", true},
		{"stars:<=119999", false},
		{"watchers:<51", true},
		{"stars:120000", true},
		{"stars:100000..130000", true},
		{"stars:1..5", false},
		{"stars:>500 forks:>100000", false},
		{"  stars:>500   forks:>100  ", true},
		{"stars:1,120000", true},
		{"stars:1,2", false},
		{"name:huggingface/transformers", true},
		{"user:huggingface", true},
		{"user:other", false},
		{"user:NOT other", true},
		{"user:NOT huggingface", false},
		{"-user:huggingface", false},
		{"NOT user:huggingface", false},
		{"-user:a,b", true},
		{"-stars:>500", false},
		{"NOT stars:>200000", true},
		{"commits.user%:>5", true},
		{"maintainer:true", true},
		{"stars", false},
		{"stars:", false},
		{"stars:abc", false},
		{"stars:>abc", false},
		{"stars:-5", false},
		{"stars:>=120000,<5", true},
		{"stars:>500,abc", true},
		{"stars:,,,", false},
		{"user:a,,huggingface", true},
		{"watchers:050", true},
		{"stars:130000..100000", false},
		{"stars:120000..120000", true},
		{"stars:..5", false},
		{"stars:5..", false},
		{"stars:1...5", false},
		{"stars:>", false},
		{"stars:>=", false},
		{"stars:> 500", false},
		{"user: huggingface", false},
		{"stars:>500:extra", true},
		{"stars:>200000:extra", false},
		{"user:HuggingFace", false},
		{"STARS:>200000", true},
		{"-unknown:x", true},
		{":5", true},
		{"-", true},
		{"NOT user:NOT huggingface", true},
		{"NOT user:NOT other", false},
		{"name:NOT other user:huggingface", true},
		{"stars:>500 user:huggingface name:huggingface/transformers forks:24000", true},
		{"stars:>500 user:huggingface name:huggingface/accelerate", false},
	} {
		if got := notable.MatchFilter(tc.query, fields); got != tc.want {
			t.Errorf("MatchFilter(%q) = %v, want %v", tc.query, got, tc.want)
		}
	}
}

func TestRun_Filter(t *testing.T) {
	t.Parallel()
	withWatchers := strings.Replace(notableGraphQLContributionsBody,
		`"forkCount": 900,`, `"forkCount": 900, "watchers": { "totalCount": 7 },`, 1)
	for _, tc := range []struct {
		name   string
		inputs map[string]any
		body   string
		want   []string
	}{
		{"stars", map[string]any{"plugin_notable_filter": "stars:>10000"}, "", []string{"huggingface/transformers"}},
		{"matches nothing", map[string]any{"plugin_notable_filter": "stars:>1000000"}, "", []string{}},
		{"unknown field passes", map[string]any{"plugin_notable_filter": "commits.user%:>5"}, "", []string{"huggingface/accelerate", "huggingface/transformers"}},
		{"user with from all", map[string]any{"plugin_notable_filter": "user:torvalds", "plugin_notable_from": "all"}, "", []string{"torvalds/linux"}},
		{"negated user", map[string]any{"plugin_notable_filter": "-user:huggingface", "plugin_notable_from": "all"}, "", []string{"torvalds/linux"}},
		{"from still applies", map[string]any{"plugin_notable_filter": "user:torvalds"}, "", []string{}},
		{"with skipped", map[string]any{"plugin_notable_filter": "stars:>5000", "plugin_notable_skipped": "huggingface/transformers"}, "", []string{"huggingface/accelerate"}},
		{"before limit", map[string]any{"plugin_notable_filter": "forks:>1000", "plugin_notable_from": "all", "plugin_notable_limit": 1}, "", []string{"huggingface/transformers"}},
		{"limit 2", map[string]any{"plugin_notable_from": "all", "plugin_notable_limit": 2}, "", []string{"huggingface/accelerate", "huggingface/transformers"}},
		{"limit 0 renders all fetched", map[string]any{"plugin_notable_from": "all", "plugin_notable_limit": 0}, "", []string{"huggingface/accelerate", "huggingface/transformers", "torvalds/linux"}},
		{"watchers from response", map[string]any{"plugin_notable_filter": "watchers:7"}, withWatchers, []string{"huggingface/accelerate"}},
		{"watchers missing is 0", map[string]any{"plugin_notable_filter": "watchers:0"}, withWatchers, []string{"huggingface/transformers"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inputs := map[string]any{
				"user":                        "octocat",
				"plugin_notable":              true,
				"plugin_notable_repositories": true,
			}
			maps.Copy(inputs, tc.inputs)
			body := tc.body
			if body == "" {
				body = notableGraphQLContributionsBody
			}
			r, _ := runWithGraphQL(t, inputs, body)
			if r.Skipped {
				t.Fatalf("Skipped: %s", r.SkippedReason)
			}
			names := make([]string, 0, len(r.List))
			for _, c := range r.List {
				names = append(names, c.Name)
			}
			if !slices.Equal(names, tc.want) {
				t.Errorf("List = %v, want %v", names, tc.want)
			}
		})
	}
}

// Upstream filters repositories before merging them into owner chips,
// so a filtered-out repository adds nothing to its owner's totals.
func TestRun_FilterBeforeOwnerChips(t *testing.T) {
	t.Parallel()
	r, _ := runWithGraphQL(t, map[string]any{
		"user":                   "octocat",
		"plugin_notable":         true,
		"plugin_notable_indepth": true,
		"plugin_notable_from":    "all",
		"plugin_notable_filter":  "stars:>10000",
	}, notableGraphQLContributionsBody)
	commits := map[string]int{}
	for _, c := range r.List {
		commits[c.Name] = c.Commits
	}
	want := map[string]int{"huggingface": 16000, "torvalds": 1200000}
	if !maps.Equal(commits, want) {
		t.Errorf("commits by chip = %v, want %v", commits, want)
	}
}
