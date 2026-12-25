// Package core hosts the special "core" plugin. Unlike data-source
// plugins, core is responsible for translating user-supplied
// configuration into the Computed-side fields of plugins.Data, and it
// also owns the parallel runner that drives every other plugin.
package core

import (
	"context"
	"fmt"
	"time"

	"github.com/mjun0812/github-metrics/internal/locale"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// Name returns the canonical plugin name.
const Name = "core"

// Plugin is the singleton exported by this package so that engine code
// (or test setup) can call core.Plugin.Run directly without going
// through the registry.
var Plugin plugins.Plugin = &corePlugin{}

func init() {
	plugins.Register(Plugin)
}

type corePlugin struct{}

func (p *corePlugin) Name() string { return Name }

func (p *corePlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	d := pc.Data
	if d == nil {
		return nil, nil
	}

	cfg := plugins.ComputedConfig{
		Display:    pluginutil.ReadStringDefault(pc.Inputs, "config_display"),
		Animations: pluginutil.ReadBoolDefault(pc.Inputs, "config_animations"),
		Base64:     pluginutil.ReadBoolDefault(pc.Inputs, "config_base64"),
		DebugFlags: pluginutil.ReadCSV(pc.Inputs, "debug_flags"),
	}
	timezoneName := pluginutil.ReadStringDefault(pc.Inputs, "config_timezone")
	cfg.Timezone = resolveTimezone(timezoneName)
	dateLocale, err := locale.ResolveDateTime(pluginutil.ReadStringDefault(pc.Inputs, "config_locale_datetime"))
	cfg.DateTimeLocale = plugins.DateTimeLocaleConfig{Locale: dateLocale, Error: err}

	d.Config = cfg
	if timezoneName == "" {
		deferProfileTimezone(pc)
	}
	deferProfileORCID(pc)

	// Zero-init Computed.Repositories so downstream plugins can blindly
	// increment its counters without nil-checking maps.
	if d.Computed.Repositories.Languages == nil {
		d.Computed.Repositories.Languages = map[string]int{}
	}

	return nil, nil
}

// resolveTimezone parses the user-supplied IANA name, or a fixed
// offset written as the profile timezone warning suggests it, such as
// "UTC+05:30", and returns the Computed-side TimezoneConfig. Invalid
// names fall back to UTC and
// surface the error via TimezoneConfig.Error. Go's special "Local" name
// is rejected: it is not an IANA zone, and it would make the output
// depend on (and reveal) the runner's own timezone.
func resolveTimezone(name string) plugins.TimezoneConfig {
	if name == "" {
		return plugins.TimezoneConfig{Name: "UTC", Location: time.UTC}
	}
	if name == "Local" {
		err := fmt.Errorf("invalid timezone %q: not an IANA timezone name", name)
		return plugins.TimezoneConfig{Name: "UTC", Error: err, Location: time.UTC}
	}
	if timezone, ok := fixedOffsetTimezone(name); ok {
		return timezone
	}
	location, err := time.LoadLocation(name)
	if err != nil {
		return plugins.TimezoneConfig{Name: "UTC", Error: err, Location: time.UTC}
	}
	return plugins.TimezoneConfig{Name: name, Location: location}
}
