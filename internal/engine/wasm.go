package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/wasmplugin"
)

// runWASMPlugins runs the WASM plugins the plugins_wasm input lists,
// after every registered plugin has stored its result. Each enabled one
// (plugin_<slug>) gets an envelope built once from what the registered
// plugins left, so a WASM plugin sees no other WASM plugin's result. A
// plugin whose manifest declares hosts sends its requests through
// network and always gets the envelope without private repositories. A
// plugin that declares no hosts gets it too unless plugins_wasm_private
// is set. A
// plugin's failure is stored under its slug, as a registered plugin's
// is; a module that cannot be used because of its path or slug is
// recorded with Data.AppendError.
func runWASMPlugins(ctx context.Context, pc *plugins.PluginContext, network *wasmplugin.Network) {
	paths := wasmplugin.Paths(pc.Inputs)
	if len(paths) == 0 {
		return
	}
	data := pc.Data
	envelopes := wasmEnvelopes{pc: pc}
	seen := map[string]bool{}
	for _, path := range paths {
		slug, err := wasmplugin.SlugFromPath(path)
		if err != nil {
			data.AppendError(err)
			continue
		}
		if _, registered := plugins.Get(slug); registered || seen[slug] {
			data.AppendError(fmt.Errorf("wasm plugin %s: slug %q is already a plugin", path, slug))
			continue
		}
		seen[slug] = true
		if !pluginutil.TruthyInput(pc.Inputs, "plugin_"+slug) {
			continue
		}
		data.AddExternalPlugin(slug)
		pc.Logger.Debug("running wasm plugin", "plugin", slug, "path", path)
		data.SetPlugin(slug, buildWASMPlugin(ctx, pc, path, &envelopes, network))
	}
}

// wasmEnvelopes builds the two envelopes WASM plugins get, each once:
// the full one, and the one without private repositories for plugins
// that get no private repository data (Module.PublicOnly).
type wasmEnvelopes struct {
	pc           *plugins.PluginContext
	full, public []byte
}

// get returns the public-only envelope when publicOnly is set, and the
// full one otherwise.
func (envs *wasmEnvelopes) get(ctx context.Context, publicOnly bool) ([]byte, error) {
	cached := &envs.full
	if publicOnly {
		cached = &envs.public
	}
	if *cached == nil {
		pc := envs.pc
		built, err := PluginEnvelope(ctx, pc.Data, pc.Provider, pc.Inputs, publicOnly)
		if err != nil {
			return nil, err
		}
		*cached = built
	}
	return *cached, nil
}

// buildWASMPlugin loads the module at path and calls its build,
// returning the result or the error to store in its place. The hosts a
// module declares are logged at Info, so the run's log shows what
// enabling it allowed, or at Warn with the reason when the run refuses
// its requests.
func buildWASMPlugin(
	ctx context.Context, pc *plugins.PluginContext, path string, envelopes *wasmEnvelopes, network *wasmplugin.Network,
) any {
	module, err := wasmplugin.Load(ctx, path, pc.Logger)
	if err != nil {
		return err
	}
	hosts := module.Manifest().Hosts
	if len(hosts) > 0 {
		if reason := network.Disabled(); reason != "" {
			pc.Logger.Warn("wasm plugin network access refused",
				"plugin", module.Slug, "hosts", strings.Join(hosts, ", "), "reason", reason)
		} else {
			pc.Logger.Info("wasm plugin network access", "plugin", module.Slug, "hosts", strings.Join(hosts, ", "))
		}
	}
	allowPrivate := pluginutil.TruthyInput(pc.Inputs, wasmplugin.PrivateInputKey)
	envelope, err := envelopes.get(ctx, module.PublicOnly(allowPrivate))
	if err != nil {
		return fmt.Errorf("wasm plugin %s: envelope: %w", module.Slug, err)
	}
	res, err := module.Build(ctx, envelope, pc.Inputs, network, allowPrivate)
	if err != nil {
		return err
	}
	return res
}

// wasmNetworkDisabled returns why the run refuses WASM plugins'
// requests, or "" when it allows them: plugins_wasm_network must be
// set, and a run on mocked data must not reach the network.
func wasmNetworkDisabled(inputs map[string]any, deps Deps) string {
	if pluginutil.TruthyInput(inputs, "use_mocked_data") ||
		(deps.REST != nil && deps.REST.TokenKind() == githubapi.TokenMocked) {
		return "the run uses mocked data"
	}
	if !pluginutil.TruthyInput(inputs, wasmplugin.NetworkInputKey) {
		return wasmplugin.NetworkInputKey + " is not set"
	}
	return ""
}
