// Package engine wires together the core plugin runner and the active
// template into a single Compute call. The engine owns no business
// logic of its own; it sequences pieces from internal/plugins,
// internal/templates, and internal/dataprovider.
package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/mjun0812/github-metrics/internal/dataprovider"
	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/core"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/render"
	"github.com/mjun0812/github-metrics/internal/sourcecode"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/wasmplugin"
)

// Request groups the per-call inputs the engine consumes.
type Request struct {
	// Login is the GitHub login the engine should compute metrics for.
	Login string
	// Repo is the repository name when Template == "repository" (M7).
	// Empty for the classic user / organization templates. Combined
	// with Login as `<Login>/<Repo>` to form the GitHub identifier.
	Repo string
	// Template is the registered template name to invoke for output.
	// Empty collects the data without rendering it: the output is the
	// JSON document.
	Template string
	// Format is "svg" / "png" / "jpeg" / "json" / "yaml" / "markdown"; the
	// active Template validates it via Check.
	Format string
	// MarkdownTemplate is the text of the markdown template file the
	// "markdown" format fills (templates.MarkdownOptions.Template).
	// Empty renders the default document.
	MarkdownTemplate string
	// Account hints the kind we are computing for; engine falls back
	// to AccountUser when empty.
	Account plugins.AccountKind
	// Inputs is the input map assembled by the action layer
	// (internal/action ParseInputs + assembleInputs).
	Inputs map[string]any
	// Parallel caps the number of plugin goroutines core.RunPlugins
	// spawns. Zero falls back to runtime.GOMAXPROCS.
	Parallel int
	// Die selects the per-plugin failure semantics: when true, the
	// first plugin error aborts the request; when false, errors are
	// collected in Result.Data.Plugins[name] and Compute still returns
	// nil (matching upstream `die=false`).
	Die bool
	// fixupFormat, when set, is the format the deferred fixups serve in
	// place of the output format: the per-plugin runs collect their data
	// as json but output svg, or markdown that embeds it.
	fixupFormat string
}

// Result is the engine's output.
type Result struct {
	// Data is the fully populated internal state. M2 onward consumes
	// it via the JSON marshaller and template render path.
	Data *plugins.Data
	// Errors aggregates non-fatal plugin errors when Die == false.
	Errors []error
	// Output is the serialized payload in the requested format.
	// Populated by Compute after the dispatch stage runs. Valid IANA
	// values for the corresponding MIME (see [Result.MIME]):
	//
	//   application/json   when Request.Format == "json"
	//   application/yaml   when Request.Format == "yaml"
	//   image/svg+xml      when Request.Format == "svg"  (Template.Run
	//                                                     output after
	//                                                     the decoration
	//                                                     pipeline; the
	//                                                     height is
	//                                                     already final)
	//   image/png          when Request.Format == "png"  (real PNG
	//                                                     bytes from the
	//                                                     resvg
	//                                                     rasterizer)
	//   image/jpeg         when Request.Format == "jpeg" (resvg PNG
	//                                                     re-encoded to
	//                                                     JPEG in Go)
	//   text/markdown      when Request.Format == "markdown"
	//
	// On Renderer failure for png / jpeg paths the dispatch returns
	// (nil, "") and appends the rasterization error to Result.Errors so
	// callers can detect the failure via the empty Output (FR-018).
	// For svg the dispatch returns the decorated SVG bytes directly.
	Output []byte
	// MIME is the IANA type that matches Output. Never empty when
	// Output is set; never set when Output is empty.
	MIME string
	// Provider is the dataprovider the engine constructed for the
	// request, returned so callers (integration tests, downstream
	// services) can resolve the canonical user / organization /
	// repository payloads after Compute finishes. The lifetime matches
	// the request scope; callers MUST NOT use it past ctx cancellation.
	Provider plugins.Provider
}

// Deps groups the long-lived collaborators the engine reuses across
// Compute calls. Construct one per process.
type Deps struct {
	Logger     *slog.Logger
	HTTPClient *httpx.Client
	REST       *githubapi.REST
	GraphQL    *githubapi.GraphQL
	// Now is the run's clock, which plugins and partials read the
	// current time from.
	Now func() time.Time
	// HistoryClone clones the repositories whose history a plugin
	// analyzes.
	HistoryClone plugins.HistoryCloneFunc
	// Render rasterizes the finalized SVG to PNG / JPEG and is consumed
	// only when Request.Format ∈ {"png","jpeg"} (svg output skips it).
	// Nil is permitted: when needed, Compute lazily allocates a default
	// *render.Resvg on first use. Tests should inject a
	// *render.FakeRenderer so they never run resvg. JSON- and
	// svg-format requests never read this field.
	Render render.Renderer
	// WASMTransport sends the requests of WASM plugins that declare
	// hosts; nil uses http.DefaultTransport. Tests set it to answer
	// from a local server.
	WASMTransport http.RoundTripper
}

// Compute drives a single end-to-end run.
func Compute(ctx context.Context, req Request, deps Deps) (*Result, error) {
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	if req.Login == "" {
		return nil, xerrors.NewInputError("user", errors.New("engine: login is required"))
	}

	// Template lookup happens before any expensive work. No template
	// goes straight from the plugins to the JSON output.
	var tmpl templates.Template
	if req.Template != "" {
		t, err := templates.MustGet(req.Template)
		if err != nil {
			return nil, fmt.Errorf("engine: template %q: %w", req.Template, err)
		}
		if err := t.Check(req.Inputs, string(req.Account), req.Format); err != nil {
			return nil, fmt.Errorf("engine: template %q check: %w", req.Template, err)
		}
		tmpl = t
	}

	privateMode, modeErr := pluginutil.ReadPrivateMode(req.Inputs)
	if modeErr != nil {
		return nil, xerrors.NewInputError("repositories_private", modeErr)
	}

	data := plugins.NewData()
	if req.Account != "" {
		data.Account = req.Account
	} else {
		data.Account = plugins.AccountUser
	}

	// Startup rate-limit gate (#529): refresh /rate_limit once (quota-free)
	// and, per config_rate_limit_guard, wait for reset or fail fast when a
	// pool is below the threshold — instead of starting a render that would
	// silently degrade mid-run (#522). No-op when the mode is "off"
	// (default), the token is mocked / NOT_NEEDED, or deps are absent. On a
	// fail/wait-cap verdict the returned error aborts Compute before any
	// plugin runs, so there is no partial Data to surface it through.
	if err := runRateGate(ctx, req.Inputs, deps); err != nil {
		return nil, err
	}

	inputs := mergeLogin(req.Inputs, req.Login)

	// dataprovider (#603) lazily memoizes the user/organization profile
	// + repository paging + indepth commit calendar fetches each plugin
	// shares. Construct once per Compute so concurrent plugin
	// goroutines collapse onto a single GraphQL call per resource. The
	// repo argument is set only for the M7 repository template
	// (req.Account == AccountRepository); the Provider uses it to
	// switch the Repositories/RepositorySummary accessors over to the
	// single-repo synthesized result.
	repoInput := repoFromInputs(inputs)
	providerRepo := ""
	if data.Account == plugins.AccountRepository {
		providerRepo = repoInput
	}
	provider := dataprovider.New(
		pluginutil.LoginFromInputs(inputs),
		providerRepo,
		deps.GraphQL,
		deps.REST,
		deps.Logger,
		dataprovider.Options{
			HTTPClient: deps.HTTPClient,
			// Only exclude drops private repositories from the totals;
			// hide counts them too. Both keep their names from plugins,
			// which leave out the rows of private repositories.
			SkipPrivate:  privateMode == pluginutil.PrivateExclude,
			HidePrivate:  privateMode != pluginutil.PrivateShow,
			SkippedBy:    func(nameWithOwner string) []string { return pluginutil.SkippedBy(inputs, nameWithOwner) },
			IncludeForks: pluginutil.TruthyInput(inputs, "repositories_forks"),
			Indepth:      pluginutil.TruthyInput(inputs, "base_indepth"),
		},
	)

	// Override AccountUser with AccountOrganization when the login is an
	// organization, so Data.Account (and the JSON `account`) say so.
	// A user input that does not exactly match the login GitHub stores
	// is replaced with that login, which queried data such as the logins
	// of watchers and stargazers uses, before any plugin compares
	// against it. Profile is memoized, so plugins reuse this lookup, and
	// an error is left for them to report.
	if data.Account != plugins.AccountRepository {
		if prof, err := provider.Profile(ctx); err == nil && prof != nil {
			if data.Account == plugins.AccountUser && prof.Kind == plugins.ProfileKindOrganization {
				data.Account = plugins.AccountOrganization
			}
			if login := profileLogin(prof); login != provider.Login() && strings.EqualFold(login, provider.Login()) {
				deps.Logger.Warn("engine: the user input does not exactly match the login GitHub returns; using the GitHub login",
					"user", provider.Login(), "login", login)
				inputs["user"] = login
				if err := provider.SetLogin(login); err != nil {
					return nil, fmt.Errorf("engine: %w", err)
				}
			}
		}
	}

	pc := &plugins.PluginContext{
		Inputs:       inputs,
		Logger:       deps.Logger,
		HTTPClient:   deps.HTTPClient,
		REST:         deps.REST,
		GraphQL:      deps.GraphQL,
		Data:         data,
		Imports:      plugins.NewImports(data),
		Provider:     provider,
		Now:          deps.Now,
		HistoryClone: deps.HistoryClone,
		Render:       deps.Render,
	}

	// Repository-template subject hydration (#605): when the request
	// targets a single repository the engine resolves the Repo payload
	// up-front and stores it on Data so the RepoRef()-based mode gates
	// (plugins.RequireUserMode / RequireRepoMode) and the repository
	// template partials reading pc.Data.Repo see the same value the
	// Provider memoized. This is NOT eager hydration of aggregated /
	// computed downstream data — Data.Repo is the request subject (the
	// resource being rendered), the same way Data.Account is. All other
	// shared profile/repository fields stay lazy and Provider-only.
	if data.Account == plugins.AccountRepository {
		if providerRepo == "" {
			return nil, xerrors.NewInputError("repo",
				errors.New("engine: repository template requires non-empty `repo` input"))
		}
		repo, err := provider.Repo(ctx)
		if err != nil {
			return nil, fmt.Errorf("engine: repo: %w", err)
		}
		data.SetRepo(repo)
		// Replace user and repo inputs that do not exactly match the
		// owner and name GitHub returns, as for an account.
		if (repo.Owner != provider.Login() || repo.Name != providerRepo) &&
			strings.EqualFold(repo.Owner, provider.Login()) && strings.EqualFold(repo.Name, providerRepo) {
			deps.Logger.Warn("engine: the user and repo inputs do not exactly match the repository GitHub returns; using the GitHub names",
				"repository", provider.Login()+"/"+providerRepo, "github", repo.Owner+"/"+repo.Name)
			inputs["user"], inputs["repo"] = repo.Owner, repo.Name
			if err := provider.SetLogin(repo.Owner); err != nil {
				return nil, fmt.Errorf("engine: %w", err)
			}
		}
	}

	// Stage 1: core plugin pulls the global config into Data.Config /
	// Data.Computed and is responsible for the per-request setup that
	// the parallel runner expects.
	if _, err := core.Plugin.Run(ctx, pc); err != nil {
		return nil, fmt.Errorf("engine: core: %w", err)
	}

	// Stage 2: the rest of the registered plugins, in parallel. The
	// runner records per-plugin errors under data.Plugins; we surface
	// them via Result.Errors.
	if err := core.RunPlugins(ctx, pc, req.Parallel); err != nil {
		return nil, fmt.Errorf("engine: run-plugins: %w", err)
	}

	res := &Result{Data: data, Provider: provider}
	res.Errors = collectPluginErrors(data)
	if req.Die && len(res.Errors) > 0 {
		return nil, res.Errors[0]
	}

	// Stage 2c: the costly, optional fetches, once every plugin has its
	// data, so a rate limit they hit leaves nothing a plugin needs out.
	// They are skipped when a plugin error under die already ends the
	// request.
	// The JSON and YAML outputs always write the repository totals, so
	// they are refined; an error fetching them is reported again when
	// the output reads them. YAML carries the JSON document, so it runs
	// the fixups of the json format.
	format := outputFormat(req, tmpl)
	if format == "yaml" {
		format = "json"
	}
	if format == "json" {
		provider.RefineRepositorySummary(ctx)
	}
	if req.fixupFormat != "" {
		format = req.fixupFormat
	}
	provider.RunDeferred(ctx, format)
	// A fixup can set the timezone, so results group dates by it only
	// now.
	data.ApplyTimezone()

	// Stage 2d: the WASM plugins, which read the registered plugins'
	// results from the envelope, so they run once those are all stored,
	// the fixups included, such as the timezone the profile gives.
	network := wasmplugin.NewNetwork(deps.Logger, wasmplugin.NetworkOptions{
		Transport: deps.WASMTransport,
		Disabled:  wasmNetworkDisabled(inputs, deps),
	})
	runWASMPlugins(ctx, pc, network)
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("engine: wasm plugins: %w", err)
	}

	res.Errors = collectPluginErrors(data)
	if req.Die && len(res.Errors) > 0 {
		return nil, res.Errors[0]
	}

	// Stage 3: dispatch the requested output format. [dispatchOutput]
	// routes "json" to the engine.Marshal path and "svg"/"png"/"jpeg" to Template.Run. The
	// Provider is propagated so partials can resolve the user /
	// organization / repository via the shared singleflight cache.
	pcPartial := &templates.PartialContext{
		Inputs:   pc.Inputs,
		Logger:   deps.Logger,
		Data:     data,
		Provider: provider,
		Now:      deps.Now,
	}
	output, mime, err := dispatchOutput(ctx, req, deps, tmpl, data, pcPartial, res)
	if err != nil {
		return nil, err
	}
	res.Output = output
	res.MIME = mime

	return res, nil
}

// profileLogin returns the login GitHub gives prof, or "" when it has
// none.
func profileLogin(prof *plugins.Profile) string {
	switch {
	case prof.Kind == plugins.ProfileKindUser && prof.User != nil:
		return prof.User.Login
	case prof.Kind == plugins.ProfileKindOrganization && prof.Organization != nil:
		return prof.Organization.Login
	default:
		return ""
	}
}

// mergeLogin injects req.Login into the inputs map so plugins that
// read inputs["user"] see the engine-supplied value. A blank user, as
// the Actions runner sends for an unset input, is replaced too. Returns
// a copy when inputs is non-nil; otherwise allocates a single-key map.
func mergeLogin(inputs map[string]any, login string) map[string]any {
	out := make(map[string]any, len(inputs)+1)
	for k, v := range inputs {
		out[k] = v
	}
	if user, _ := out["user"].(string); strings.TrimSpace(user) == "" {
		out["user"] = login
	}
	return out
}

// repoFromInputs returns the `repo` input value, or "" when unset.
// Mirrors the helper the legacy base plugin used; lives here now that
// the engine drives the Provider's repo-mode switch.
func repoFromInputs(inputs map[string]any) string {
	if inputs == nil {
		return ""
	}
	v, ok := inputs["repo"]
	if !ok {
		return ""
	}
	s, _ := v.(string)
	return s
}

// collectPluginErrors walks Data.Plugins looking for stored errors and
// returns them in registration order. Non-fatal errors plugins recorded
// via Data.AppendError (the M4 plumbing for degraded paths like the
// indepth GraphQL 5xx and the repositories paging batch-halving) are
// appended after the per-plugin slot errors.
func collectPluginErrors(d *plugins.Data) []error {
	if d == nil {
		return nil
	}
	var out []error
	if len(d.Plugins) > 0 {
		_ = plugins.Each(func(name string, _ plugins.Plugin) error {
			v, ok := d.GetPlugin(name)
			if !ok {
				return nil
			}
			if err, isErr := v.(error); isErr {
				out = append(out, fmt.Errorf("plugin %q: %w", name, err))
			}
			return nil
		})
		for _, name := range d.ExternalPlugins() {
			if v, ok := d.GetPlugin(name); ok {
				if err, isErr := v.(error); isErr {
					out = append(out, fmt.Errorf("plugin %q: %w", name, err))
				}
			}
		}
	}
	out = append(out, d.SnapshotErrors()...)
	return out
}

// MockedDeps returns the Deps of a run on mocked data: offline API
// clients answered from embedded fixtures, an HTTP client and a cloner
// that never reach the network, and a renderer that does not shell out.
func MockedDeps() Deps {
	return Deps{
		REST:         githubapi.NewMockREST(),
		GraphQL:      githubapi.NewMockGraphQL(),
		HTTPClient:   httpx.NewOffline(),
		Now:          time.Now,
		HistoryClone: sourcecode.OfflineHistoryClone,
		Render:       render.NewFakeRenderer(),
	}
}
