package topics

import "github.com/mjun0812/github-metrics/internal/plugins"

// NewPluginWithNavigator returns a topics plugin that reads the topics
// page with nav instead of from GitHub.
func NewPluginWithNavigator(nav Navigator) plugins.Plugin {
	return &topicsPlugin{navigator: func(*plugins.PluginContext) Navigator { return nav }}
}
