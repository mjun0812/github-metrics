package repositories

import "github.com/mjun0812/github-metrics/internal/plugins"

// NewPluginWithShuffle returns a repositories plugin that orders the
// Random section with shuffle instead of a random one, so tests get a
// fixed order.
func NewPluginWithShuffle(shuffle func(n int, swap func(i, j int))) plugins.Plugin {
	return &repositoriesPlugin{shuffle: shuffle}
}
