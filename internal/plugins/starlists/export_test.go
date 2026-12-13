package starlists

import "github.com/mjun0812/github-metrics/internal/plugins"

// NewPluginWithShuffle returns a starlists plugin that reorders each
// list's repositories with shuffle instead of a random one, so tests
// get a fixed order.
func NewPluginWithShuffle(shuffle func(n int, swap func(i, j int))) plugins.Plugin {
	return &starlistsPlugin{shuffle: shuffle}
}

// FetchSizes returns the lists and repositories per list the GraphQL
// navigator for pc fetches.
func FetchSizes(pc *plugins.PluginContext) (lists, repositories int) {
	nav := pickNavigator(pc, "octocat", parseInputs(pc.Inputs)).(*graphqlNavigator)
	return nav.listsFirst, nav.itemsFirst
}
