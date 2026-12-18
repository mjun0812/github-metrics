package starlists

import (
	"math/rand/v2"

	"github.com/mjun0812/github-metrics/internal/plugins"
)

// NewPluginWithNavigator returns a starlists plugin that fetches with
// nav instead of GitHub.
func NewPluginWithNavigator(nav Navigator) plugins.Plugin {
	return &starlistsPlugin{shuffle: rand.Shuffle, navigator: fixedNavigator(nav)}
}

// NewPluginWithShuffle returns a starlists plugin that fetches with nav
// and reorders each list's repositories with shuffle instead of a
// random one, so tests get a fixed order.
func NewPluginWithShuffle(nav Navigator, shuffle func(n int, swap func(i, j int))) plugins.Plugin {
	return &starlistsPlugin{shuffle: shuffle, navigator: fixedNavigator(nav)}
}

func fixedNavigator(nav Navigator) func(*plugins.PluginContext, string, starlistsInputs) Navigator {
	return func(*plugins.PluginContext, string, starlistsInputs) Navigator { return nav }
}

// FetchSizes returns the lists and repositories per list the GraphQL
// navigator for pc fetches.
func FetchSizes(pc *plugins.PluginContext) (lists, repositories int) {
	nav := graphqlNavigatorFor(pc, "octocat", parseInputs(pc.Inputs)).(*graphqlNavigator)
	return nav.listsFirst, nav.itemsFirst
}
