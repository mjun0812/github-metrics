package people

import "github.com/mjun0812/github-metrics/internal/plugins"

// PeopleMaxPages exposes the repository-mode REST pagination cap to
// external tests.
const PeopleMaxPages = peopleMaxPages

// NewPluginWithShuffle returns a people plugin that reorders lists with
// shuffle instead of a random one, so tests get a fixed order.
func NewPluginWithShuffle(shuffle func(n int, swap func(i, j int))) plugins.Plugin {
	return &peoplePlugin{shuffle: shuffle}
}
