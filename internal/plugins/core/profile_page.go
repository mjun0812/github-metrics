package core

import (
	"context"
	"errors"
	"slices"

	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/wasmplugin"
)

// hasProfilePage reports whether github.com has a profile page of the
// account: it is a user of github.com, not an organization, a
// repository, or an account of another GitHub server.
func hasProfilePage(pc *plugins.PluginContext) bool {
	return pc.Provider != nil && pc.Data.Account == plugins.AccountUser &&
		pluginutil.UsesGitHubDotCom(pc.Inputs) && pluginutil.LoginFromInputs(pc.Inputs) != ""
}

// wasmPluginEnabled reports whether plugins_wasm lists a plugin that
// plugin_<slug> enables.
func wasmPluginEnabled(inputs map[string]any) bool {
	return slices.ContainsFunc(wasmplugin.Paths(inputs), func(path string) bool {
		slug, err := wasmplugin.SlugFromPath(path)
		return err == nil && pluginutil.TruthyInput(inputs, "plugin_"+slug)
	})
}

// deferProfileORCID queues the fixup that reads the profile page for the
// user's ORCID iD, which GitHub's APIs do not expose. The provider keeps
// the page, which the profile timezone fixup shares, and the JSON
// document takes the iD from there. Only the json and yaml outputs, and
// the envelope WASM plugins get, carry it.
func deferProfileORCID(pc *plugins.PluginContext) {
	if !hasProfilePage(pc) {
		return
	}
	formats := []string{"json"}
	if wasmPluginEnabled(pc.Inputs) {
		formats = nil
	}
	pc.Provider.Defer(plugins.Fixup{
		Name:    "profile ORCID iD",
		Stage:   plugins.FixupMissingData,
		Formats: formats,
		Run: func(ctx context.Context) {
			if _, err := pc.Provider.ProfilePage(ctx); err != nil && pc.Logger != nil {
				login := pluginutil.LoginFromInputs(pc.Inputs)
				if errors.Is(err, httpx.ErrOffline) {
					pc.Logger.Debug("core: profile ORCID iD not fetched on mocked data", "login", login)
					return
				}
				pc.Logger.Warn("core: profile ORCID iD unavailable; leaving it out", "login", login, "err", err)
			}
		},
	})
}
