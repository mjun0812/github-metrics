package action

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/metadata"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/render"
	"github.com/mjun0812/github-metrics/internal/wasmplugin"
)

// Invocation is the resolved per-run state Run hands off to the engine
// + committer pipeline. It is built from the merged inputs (INPUT_<UPPER>
// / INPUTS JSON / --config YAML / CLI flags).
type Invocation struct {
	Inputs            map[string]any
	Token             config.Token
	Template          string
	Login             string
	Format            string // "svg" / "png" / "jpeg" / "json" / "yaml" / "markdown"
	Dryrun            bool
	OutputAction      string
	OutputCondition   string
	OutputFilename    string
	OutputDir         string
	PerPlugin         bool   // true when in per-plugin SVG output mode
	MarkdownPath      string // per-plugin markdown mode: where the markdown file is written
	MarkdownTemplate  string // text of the `markdown` template file; empty renders the default document
	MarkdownCache     string // combined markdown mode: directory, relative to the markdown file, of the SVGs it embeds
	UseMockedData     bool
	NoticeReleases    bool
	RepoOwner         string
	RepoName          string
	RunID             string // GITHUB_RUN_ID; used by pull-request* head branch naming
	Branch            string // committer_branch, else the workflow's branch (GITHUB_REF); empty = default
	CommitterMessage  string
	CommitterAuthor   string
	CommitterEmail    string
	RetryPolicy       RetryPolicy // rendering (engine.Compute) retries
	OutputRetryPolicy RetryPolicy // output_action (committer) retries
	GitHubAPIRest     string
	GitHubAPIGraphQL  string
}

// Run is the unified entry point for the metrics-cli binary. It reads
// CLI flags from args AND env vars (INPUT_<UPPER> / INPUTS JSON) every
// invocation; CLI flags take precedence on conflict.
//
// Pipeline:
//
//  1. Skip detection — short-circuits when GITHUB_EVENT_PATH commit
//     message contains "[Skip GitHub Action]" or "Auto-generated
//     metrics for run #N".
//  2. Input assembly — merges env layer (INPUT_<UPPER> + INPUTS JSON,
//     unless --no-env), --config YAML overlay, and CLI flag overrides
//     (highest priority).
//  3. Output_action + repository-template + token gates run fail-fast
//     before any GitHub API call.
//  4. engine.Compute (wrapped in RetryPolicy).
//  5. Write output to OutputDir/OutputFilename (or stdout when
//     --filename -); --dryrun skips the file but keeps stdout.
//  6. Committer.Run (commit / pull-request*) unless --dryrun.
//  7. SetOutput metrics_url + metrics_sha to $GITHUB_OUTPUT (no-op
//     outside the GitHub Actions runner).
func Run(ctx context.Context, args []string) error {
	cwd, _ := os.Getwd()
	// Stdout is left nil so the unified pipeline routes the startup
	// banner to os.Stderr (the safe default — it never collides with
	// `--filename -`, which streams rendered bytes to stdout). Tests
	// inject their own opts.Stdout when they need to capture banner
	// output for assertions.
	return runWith(ctx, runOptions{
		Args:       args,
		Env:        os.Environ(),
		EventPath:  os.Getenv("GITHUB_EVENT_PATH"),
		OutputDir:  defaultOutputDir(cwd),
		WorkingDir: cwd,
	})
}

// runOptions captures everything Run touches in the real world so tests
// can inject deterministic values. Run fills these from os.Environ /
// os.Stdout / etc; tests construct them explicitly.
type runOptions struct {
	Env        []string
	Stdout     io.Writer
	Stderr     io.Writer // test seam: when non-nil, banner is written here instead of os.Stderr.
	EventPath  string
	OutputDir  string
	WorkingDir string
	Args       []string                                                        // CLI flag args; nil when no CLI invocation
	Flags      *CLIFlags                                                       // test seam: when non-nil, skips ParseFlags(opts.Args)
	BuildDeps  func(ctx context.Context, inv *Invocation) (engine.Deps, error) // optional override for tests
}

func runWith(ctx context.Context, opts runOptions) error {
	// 1. Skip detection.
	if opts.EventPath != "" {
		if skip, reason := shouldSkip(opts.EventPath); skip {
			slog.Info("metrics-cli skipped", "reason", reason)
			return nil
		}
	}

	// 2. Parse CLI flags (or use the test-injected ones).
	cf := opts.Flags
	if cf == nil {
		parsed, err := ParseFlags(opts.Args)
		if err != nil {
			return fmt.Errorf("action: cli flags: %w", err)
		}
		cf = parsed
	}

	// 3. Assemble inputs with source attribution.
	env := envSliceToMap(opts.Env)
	inputs, sources, err := assembleInputs(cf, env)
	if err != nil {
		return err
	}

	// 4. Build invocation.
	inv, ierr := newInvocation(inputs, env, opts.OutputDir)
	if ierr != nil {
		return ierr
	}
	if inv.Format == "markdown" {
		tmpl, terr := loadMarkdownTemplate(inputs, opts.WorkingDir)
		if terr != nil {
			return terr
		}
		inv.MarkdownTemplate = tmpl
		if !inv.PerPlugin {
			cache, cerr := readMarkdownCache(inputs)
			if cerr != nil {
				return cerr
			}
			inv.MarkdownCache = cache
		}
	}

	// 4b. Source attribution for the GITHUB_TOKEN fallback path.
	// newInvocation seeds inputs["token"] from env["GITHUB_TOKEN"] when
	// no INPUT_TOKEN was supplied; assembleInputs has already run by
	// then so the sources map misses the attribution. Patch it now so
	// the debug log records where the token actually came from
	// (PR #651 cap-1 review SHOULD-FIX #2).
	if _, hasTokenSource := sources["token"]; !hasTokenSource {
		if _, set := inputs["token"]; set && env["GITHUB_TOKEN"] != "" {
			sources["token"] = "env(GITHUB_TOKEN)"
		}
	}

	// 6. Output_action validation — fail-fast before any API call.
	if verr := DefaultRegistry().Validate(inv.OutputAction); verr != nil {
		return verr
	}

	// 6b. M7: repository template requires the `repo` input. Validate
	// before deps so SC-003 holds (5-second exit, zero API calls).
	if verr := validateRepositoryInput(inv); verr != nil {
		return verr
	}

	// 6c. Missing-token guard (#647). Surfaces the canonical
	// "set GITHUB_TOKEN" diagnostic before deps build so the user
	// does not see the deeper "token does not match recognized prefix"
	// returned by the auth layer.
	if terr := requireTokenUnlessMocked(inv); terr != nil {
		return terr
	}

	// 7. Source attribution debug log — names the layer each resolved
	// input came from (env / inputs_json / flag / config).
	// Emitted once per invocation; only fires when slog debug level is
	// enabled, so production runs pay no cost.
	logResolvedSources(sources)

	// 7b. Print the startup banner BEFORE deps build / token validation
	// so it reaches users even when those later stages fail. Always
	// goes to stderr so it can never contaminate the rendered output
	// stream — `--filename -` streams the SVG/PNG payload to stdout,
	// and a banner prepended to that stream would corrupt PNG bytes
	// outright and pollute committed SVG diffs. stderr keeps the banner
	// human-visible in a terminal (and in GitHub Actions logs, which
	// capture both streams) while leaving the data path clean for
	// redirection and pipelines.
	emitBanner(opts, inv, inputs)

	// 8. Build engine deps (real or mocked).
	var deps engine.Deps
	if opts.BuildDeps != nil {
		deps, err = opts.BuildDeps(ctx, inv)
	} else {
		deps, err = defaultBuildDeps(ctx, inv)
	}
	if err != nil {
		return fmt.Errorf("action: build deps: %w", err)
	}

	// 9. Token validation.
	if !inv.UseMockedData {
		validator := &TokenValidator{
			Token:         inv.Token,
			REST:          deps.REST,
			UseMockedData: inv.UseMockedData,
		}
		vRes, verr := validator.Validate(ctx)
		if verr != nil {
			return verr
		}
		if !vRes.QuotaSufficient {
			slog.Info("metrics-cli skipped: insufficient GitHub API quota",
				"reset", vRes.RateState.REST.Reset)
			return nil
		}
		if len(vRes.MissingScopes) > 0 {
			slog.Warn("token is missing some scopes; affected plugins will skip",
				"missing", vRes.MissingScopes)
		}
	}

	// 10. Account: an empty user input is the token owner, or the
	// repository owner, as upstream.
	if lerr := resolveLogin(ctx, inv, deps.REST); lerr != nil {
		return lerr
	}

	// Banner already emitted at step 7b above.

	// 11. Notice — best-effort newer-version hint.
	if inv.NoticeReleases && !inv.UseMockedData {
		if msg := CheckLatestRelease(ctx, deps.REST, "mjun0812/github-metrics", engine.Version()); msg != "" {
			slog.Info(msg)
		}
	}

	// 12. Compute + write output.
	// plugins_errors_fatal (default no): when enabled, a plugin error
	// aborts the run; otherwise the errors are surfaced on the result and
	// logged as warnings while rendering continues.
	errorsFatal := pluginutil.ReadBoolDefault(inv.Inputs, "plugins_errors_fatal")

	if inv.PerPlugin {
		if perr := runPerPluginDispatch(ctx, inv, deps, errorsFatal); perr != nil {
			return fmt.Errorf("action: per-plugin dispatch: %w", perr)
		}
		return nil
	}

	if inv.Format == "markdown" {
		return runCombinedMarkdown(ctx, inv, deps, errorsFatal)
	}

	var res *engine.Result
	cerr := generateWithRetries(ctx, inv.RetryPolicy, func(ctx context.Context) error {
		var computeErr error
		res, computeErr = engine.Compute(ctx, engineRequest(inv, errorsFatal), deps)
		return computeErr
	})
	if cerr != nil {
		return fmt.Errorf("action: engine.Compute: %w", cerr)
	}
	if res == nil {
		return errors.New("action: engine.Compute returned nil result")
	}
	logPluginErrors(res.Errors)

	// 13. Write output. ResolveOutputWriter handles both file targets and
	// the "-" stdout sentinel. Dryrun writes no file, matching upstream;
	// the "-" stdout stream is still emitted so a dry run can be previewed.
	if err := writeOutput(inv, res.Output); err != nil {
		return err
	}

	// 14. metrics_sha output (SVG only: it is the SVG render hash, which has
	// no meaning for json / png / jpeg bodies; set even on dryrun + skipped
	// Committer).
	if inv.Format == "svg" {
		sha, hashErr := render.Hash(string(res.Output))
		if hashErr != nil {
			slog.Warn("render.Hash failed; metrics_sha output skipped", "err", hashErr)
		} else if oerr := SetOutput("metrics_sha", sha); oerr != nil {
			slog.Warn("metrics_sha output write failed", "err", oerr)
		}
	}

	// 15. Committer — only when not dryrun and output_action != none.
	return runCommitter(ctx, inv, deps, res.Output, nil)
}

// runCommitter commits body, and files beside it, unless the run is a
// dry run or output_action is none.
func runCommitter(ctx context.Context, inv *Invocation, deps engine.Deps, body []byte, files []CommitFile) error {
	if !inv.Dryrun && inv.OutputAction != "none" {
		committer, nerr := NewCommitter(deps.REST, inv, body)
		if nerr != nil {
			return fmt.Errorf("action: committer init: %w", nerr)
		}
		committer.Files = files
		if len(files) > 0 {
			// Inner retries off: the branch update is a write, and the
			// committer's RetryPolicy owns its retries.
			gql, gerr := githubapi.NewGraphQL(inv.Token, inv.GitHubAPIGraphQL, httpx.Options{DisableRetries: true})
			if gerr != nil {
				return fmt.Errorf("action: committer init: %w", gerr)
			}
			committer.GraphQL = gql
		}
		cerr := committer.Run(ctx)
		// Written even when the committer fails, so a pull request whose
		// auto-merge failed is still reported.
		if committer.MetricsURL != "" {
			if oerr := SetOutput("metrics_url", committer.MetricsURL); oerr != nil {
				slog.Warn("metrics_url output write failed", "err", oerr)
			}
		}
		if cerr != nil {
			// A committer failure fails the action, as upstream.
			return fmt.Errorf("action: %w", cerr)
		}
	}

	return nil
}

func generateWithRetries(ctx context.Context, policy RetryPolicy, compute func(context.Context) error) error {
	ctx, counts := githubapi.WithRequestCounts(ctx)
	defer func() {
		rest, graphql := counts.Totals()
		slog.Info("GitHub API requests", "total", rest+graphql, "rest", rest, "graphql", graphql)
	}()
	return policy.Do(ctx, func() error { return compute(ctx) })
}

// emitBanner writes the startup banner to opts.Stderr (preferred test
// seam) / opts.Stdout (legacy test seam) / os.Stderr (production).
// Extracted from runWith so the early-exit paths and the post-deps
// path can share the same destination logic.
func emitBanner(opts runOptions, inv *Invocation, inputs map[string]any) {
	bannerOut := io.Writer(os.Stderr)
	switch {
	case opts.Stderr != nil:
		bannerOut = opts.Stderr
	case opts.Stdout != nil:
		bannerOut = opts.Stdout
	}
	PrintBanner(bannerOut, BannerInfo{
		Version:     engine.Version(),
		Template:    inv.Template,
		Plugins:     sortedTruthyPluginGates(inputs),
		TokenMasked: inv.Token.String(),
		GoVersion:   runtime.Version(),
		OSArch:      runtime.GOOS + "/" + runtime.GOARCH,
	})
}

// runCLIWith is a test-only seam that drives runWith with a pre-built
// CLIFlags. The unified pipeline normally constructs the flags via
// ParseFlags(opts.Args); tests skip that step so they can pin
// invocation shape directly without spelling out CLI arg strings.
func runCLIWith(ctx context.Context, cf *CLIFlags, opts runOptions) error {
	opts.Flags = cf
	return runWith(ctx, opts)
}

// assembleInputs merges the three input layers — env (INPUT_<UPPER> +
// INPUTS JSON), --config YAML, CLI flags — into a single map. CLI flags
// win.
//
// The sources map records the originating layer of each resolved key so
// logResolvedSources can emit the per-key attribution debug log.
func assembleInputs(cf *CLIFlags, env map[string]string) (map[string]any, map[string]string, error) {
	inputs := map[string]any{}
	sources := map[string]string{}

	// Layer 1: env (INPUT_<UPPER> + INPUTS JSON). Suppressed by --no-env.
	if !cf.NoEnv {
		parsed, err := ParseInputs(env)
		if err != nil {
			return nil, nil, fmt.Errorf("action: parse inputs: %w", err)
		}
		for k, v := range parsed {
			// Skip empty-string env values: a real GitHub Actions runner
			// emits `INPUT_<KEY>=` for every unset workflow input
			// (~30+ keys for this action), and recording them as
			// "from env" pollutes the source-attribution debug log
			// with values the user did not actually set. Pairs with the
			// same guard in cmd/metrics-cli/main.go::hasActionInputs.
			// PR #651 cap-1 review SHOULD-FIX #1.
			if s, ok := v.(string); ok && s == "" {
				continue
			}
			inputs[k] = v
			sources[k] = "env"
		}
		// INPUTS JSON wins over INPUT_<UPPER> on collision; re-mark
		// those keys so the source log distinguishes the two channels.
		if raw, ok := env["INPUTS"]; ok && raw != "" {
			var decoded map[string]any
			if err := json.Unmarshal([]byte(raw), &decoded); err == nil {
				for k := range decoded {
					sources[strings.ToLower(k)] = "inputs_json"
				}
			}
		}
	}

	// Layer 2: YAML overlay from --config, else from the `config` input
	// (beats env, loses to CLI flag). The `config` input's file must lie
	// in the workspace and cannot set workflowOnlyInputs.
	var fileInputs map[string]any
	if cf.Config != "" {
		loaded, err := LoadYAMLConfig(cf.Config)
		if err != nil {
			return nil, nil, err
		}
		fileInputs = loaded
	} else if path, _ := inputs["config"].(string); path != "" {
		loaded, err := loadWorkspaceConfig(workspaceDir(env), path)
		if err != nil {
			return nil, nil, err
		}
		dropWorkflowOnlyInputs(loaded, inputs, slog.Default())
		warnConfigConflicts(loaded, inputs, sources, slog.Default())
		fileInputs = loaded
	}
	for k, v := range fileInputs {
		inputs[k] = v
		sources[k] = "config"
	}

	// Layer 3: CLI flag overrides (highest priority).
	applied := cf.applyFlagsOver(inputs)
	for _, k := range applied {
		sources[k] = "flag"
	}

	metadata.WarnInputs(inputs, metadata.Inputs(), slog.Default())

	// Declared defaults for every input still unset, as the runner
	// supplies them from action.yml.
	for k, v := range inputDefaults() {
		if _, ok := inputs[k]; !ok {
			inputs[k] = v
			sources[k] = "default"
		}
	}

	ClampNumberInputs(inputs, metadata.Inputs(), slog.Default())

	return inputs, sources, nil
}

// workflowOnlyInputs are the inputs, besides every token, that the
// file the `config` input names cannot set: where the token is sent,
// where output is written, the switch that keeps a run from writing
// anything, the WASM plugin modules that run, and whether they may
// reach the network or read private repository data.
var workflowOnlyInputs = []string{"github_api_rest", "github_api_graphql", "dryrun", "filename", "output_dir", "markdown_cache", wasmplugin.InputKey, wasmplugin.NetworkInputKey, wasmplugin.PrivateInputKey}

// dropWorkflowOnlyInputs removes from fileInputs, with a warning, each
// token input (declared, or an undeclared input such as a WASM plugin's
// plugin_<slug>_token whose name ends in _token) and each of
// workflowOnlyInputs, so a file in the checkout
// cannot redirect a token, choose where output is written or lift the
// workflow's dryrun. It also removes an output_action other than none
// when the workflow sets output_action: none, which is not its default,
// so the file cannot turn on a push the workflow turned off.
func dropWorkflowOnlyInputs(fileInputs, inputs map[string]any, logger *slog.Logger) {
	decl := metadata.Inputs()
	for _, key := range slices.Sorted(maps.Keys(fileInputs)) {
		declared, known := decl[key]
		token := declared.Type == "token" || (!known && strings.HasSuffix(key, "_token"))
		if token || slices.Contains(workflowOnlyInputs, key) {
			delete(fileInputs, key)
			logger.Warn("input cannot be set in the config file; set it in the workflow instead", "input", key)
		}
	}
	if fileAction, ok := fileInputs["output_action"]; ok && isOutputActionNone(inputs["output_action"]) && !isOutputActionNone(fileAction) {
		delete(fileInputs, "output_action")
		logger.Warn("input cannot be changed by the config file while the workflow sets it to none", "input", "output_action")
	}
}

// isOutputActionNone reports whether value is the output_action none.
func isOutputActionNone(value any) bool {
	text, ok := value.(string)
	return ok && strings.EqualFold(strings.TrimSpace(text), "none")
}

// workspaceDir is the directory the `config` input's path is read
// under: GITHUB_WORKSPACE, else the working directory.
func workspaceDir(env map[string]string) string {
	if dir := env["GITHUB_WORKSPACE"]; dir != "" {
		return dir
	}
	return "."
}

// warnConfigConflicts logs a warning for each input that the file the
// `config` input names and the workflow both set, to different values;
// the file's value is used. An env value that equals the input's
// action.yml default is taken as the runner's, not the workflow's, so
// it never warns; a key from INPUTS JSON was always set on purpose.
// The values stay out of the log, as an input may be a token.
func warnConfigConflicts(fileInputs, inputs map[string]any, sources map[string]string, logger *slog.Logger) {
	decl := metadata.Inputs()
	keys := slices.Sorted(maps.Keys(fileInputs))
	for _, key := range keys {
		source := sources[key]
		if source != "env" && source != "inputs_json" {
			continue
		}
		in := decl[key]
		envValue := inputs[key]
		if source == "env" && metadata.SameValue(in, envValue, metadata.ActionDefault(key, in)) {
			continue
		}
		if metadata.SameValue(in, envValue, fileInputs[key]) {
			continue
		}
		logger.Warn("input set both in the workflow and in the config file; the config file's value is used",
			"input", key)
	}
}

// logResolvedSources emits a single slog.Debug record whose attrs name
// the originating layer of every resolved input key. The attrs are
// sorted alphabetically by key so log diffs stay deterministic across
// runs. Skipped silently when the resolved map is empty.
func logResolvedSources(sources map[string]string) {
	if len(sources) == 0 {
		return
	}
	keys := make([]string, 0, len(sources))
	for k := range sources {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	attrs := make([]any, 0, len(keys)*2)
	for _, k := range keys {
		attrs = append(attrs, k, sources[k])
	}
	slog.Debug("inputs resolved", attrs...)
}

// runPerPluginDispatch runs ComputePerPlugin (ComputeMarkdownBundle for
// markdown output) under inv.RetryPolicy, as the combined path does for
// Compute, and writes one SVG file per plugin into inv.OutputDir, plus
// the markdown file at inv.MarkdownPath (none under dryrun). Plugin-local failures (PerPluginResult.Error != nil)
// log a warning and skip that plugin's file but do not abort the others.
func runPerPluginDispatch(ctx context.Context, inv *Invocation, deps engine.Deps, errorsFatal bool) error {
	req := engineRequest(inv, errorsFatal)
	var results []*engine.PerPluginResult
	var markdownDoc []byte
	var pluginErrs []error
	err := generateWithRetries(ctx, inv.RetryPolicy, func(ctx context.Context) error {
		var computeErr error
		if inv.Format != "markdown" {
			results, pluginErrs, computeErr = engine.ComputePerPlugin(ctx, req, deps)
			return computeErr
		}
		svgDir, dirErr := markdownSVGDir(inv.MarkdownPath, inv.OutputDir)
		if dirErr != nil {
			return dirErr
		}
		var bundle *engine.MarkdownBundle
		bundle, pluginErrs, computeErr = engine.ComputeMarkdownBundle(ctx, req, deps, svgDir)
		if bundle != nil {
			results, markdownDoc = bundle.SVGs, bundle.Markdown
		}
		return computeErr
	})
	if err != nil {
		return err
	}
	logPluginErrors(pluginErrs)

	if inv.Dryrun {
		slog.Info("dryrun: per-plugin output files not written", "dir", inv.OutputDir)
	} else if mkErr := os.MkdirAll(inv.OutputDir, 0o755); mkErr != nil { //nolint:gosec
		return fmt.Errorf("mkdir -p %s: %w", inv.OutputDir, mkErr)
	}

	for _, pr := range results {
		writePerPluginSVG(inv, pr)
	}
	if markdownDoc != nil && !inv.Dryrun {
		writer, closeFn, oerr := ResolveOutputWriter(inv.MarkdownPath, inv.Format)
		if oerr != nil {
			return fmt.Errorf("action: write markdown: %w", oerr)
		}
		_, werr := writer.Write(markdownDoc)
		if cerr := closeFn(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return fmt.Errorf("action: write markdown %s: %w", inv.MarkdownPath, werr)
		}
	}
	return nil
}

// writePerPluginSVG writes one per-plugin SVG into inv.OutputDir (none
// under dryrun). A plugin-local failure (pr.Error != nil) or an empty
// render logs a warning and skips the file.
func writePerPluginSVG(inv *Invocation, pr *engine.PerPluginResult) {
	if pr.Error != nil {
		slog.Warn("per-plugin render failed; skipping file",
			"plugin", pr.Plugin, "err", pr.Error)
		return
	}
	if len(pr.Output) == 0 {
		slog.Warn("per-plugin render produced empty output; skipping file",
			"plugin", pr.Plugin)
		return
	}
	// Defense in depth: refuse to write a per-plugin file whose slug
	// could escape OutputDir. Plugin slugs coming from the in-process
	// registry are already safe; this guards against any future caller
	// that supplies a slug from an untrusted source.
	if !isValidPluginSlug(pr.Plugin) {
		slog.Warn("per-plugin slug rejected as unsafe; skipping file",
			"plugin", pr.Plugin)
		return
	}
	if inv.Dryrun {
		return
	}
	path := filepath.Join(inv.OutputDir, pr.Plugin+".svg")
	if werr := os.WriteFile(path, pr.Output, 0o600); werr != nil {
		slog.Warn("per-plugin write failed", "plugin", pr.Plugin, "path", path, "err", werr)
	}
}

// logPluginErrors logs the non-fatal plugin errors (plugins_errors_fatal:
// no) that reach a finished run, so a degraded card is not silently shipped.
func logPluginErrors(errs []error) {
	for _, perr := range errs {
		slog.Warn("plugin error (render continued)", "err", perr)
	}
}

// writeOutput writes the rendered body to targetOutputPath(inv). Under
// dryrun a file target is skipped and only the "-" stdout target is written.
func writeOutput(inv *Invocation, body []byte) error {
	target := targetOutputPath(inv)
	if inv.Dryrun && target != "-" {
		slog.Info("dryrun: output file not written", "path", target)
		return nil
	}
	writer, closeFn, oerr := ResolveOutputWriter(target, inv.Format)
	if oerr != nil {
		return fmt.Errorf("action: write output: %w", oerr)
	}
	if _, werr := writer.Write(body); werr != nil {
		_ = closeFn()
		return fmt.Errorf("action: write output: %w", werr)
	}
	if cerr := closeFn(); cerr != nil {
		return fmt.Errorf("action: write output: %w", cerr)
	}
	return nil
}

// targetOutputPath chooses the destination for the unified Write step.
// `-` (stdout) stays as is; otherwise the resolved filename is joined
// to OutputDir when it's relative.
func targetOutputPath(inv *Invocation) string {
	if inv.OutputFilename == "-" {
		return "-"
	}
	if filepath.IsAbs(inv.OutputFilename) {
		return inv.OutputFilename
	}
	return filepath.Join(inv.OutputDir, inv.OutputFilename)
}

// ---------- helpers ----------

// requireTokenUnlessMocked surfaces the canonical "set GITHUB_TOKEN"
// diagnostic when no token reached newInvocation through either
// inputs["token"] (= INPUT_TOKEN) or the env["GITHUB_TOKEN"] fallback.
//
// Runs before deps construction so the user sees the helpful
// "set GITHUB_TOKEN" guidance instead of the auth layer's deeper
// "token does not match recognized prefix" message (#647).
//
// `use_mocked_data` (offline demo) and MOCKED_TOKEN bypass the guard
// — the validator stage 1 path that handled this before still gates
// the deeper check on the same condition.
func requireTokenUnlessMocked(inv *Invocation) error {
	if inv == nil || inv.UseMockedData {
		return nil
	}
	if inv.Token.Reveal() != "" {
		return nil
	}
	return &InputError{
		Key: "token",
		Msg: tokenMissingMsg,
	}
}

// validateRepositoryInput enforces the M7 requirement that the
// `repository` template runs only when the user provided a non-empty
// `repo` input. Returns nil for non-repository templates so the
// classic + (future) other templates remain unaffected.
//
// Per spec SC-003 + research R-006, this runs before deps construction
// so we exit with code 1 in under 5 seconds without contacting the
// GitHub API.
func validateRepositoryInput(inv *Invocation) error {
	if inv == nil || inv.Template != "repository" {
		return nil
	}
	if stringInput(inv.Inputs, "repo", "") == "" {
		return &ConfigError{
			Key:   "repo",
			Value: "",
			Msg:   "template 'repository' requires --repo / INPUT_REPO (the GitHub repository name)",
		}
	}
	return nil
}

// accountForTemplate maps the action's template input to the
// plugins.AccountKind value the engine + base plugin use to branch
// between user-centric (M2/M4) and repository-centric (M7) flows.
// Unknown template names default to AccountUser to preserve the
// existing classic-template behavior.
func accountForTemplate(template string) plugins.AccountKind {
	if template == "repository" {
		return plugins.AccountRepository
	}
	return plugins.AccountUser
}

func defaultOutputDir(cwd string) string {
	// /renders exists when a `docker run` mounts a host directory
	// there, as the README's Docker example does. Otherwise, the Action
	// included, output goes to the working directory, which the runner
	// sets to the workspace for a Docker action.
	if _, err := os.Stat("/renders"); err == nil {
		return "/renders"
	}
	if cwd != "" {
		return cwd
	}
	return "."
}

func envSliceToMap(env []string) map[string]string {
	out := make(map[string]string, len(env))
	for _, kv := range env {
		idx := strings.IndexByte(kv, '=')
		if idx < 0 {
			continue
		}
		out[kv[:idx]] = kv[idx+1:]
	}
	return out
}

func newInvocation(inputs map[string]any, env map[string]string, outputDir string) (*Invocation, error) {
	// Materialize the `optimize` metadata default. The action / CLI
	// input layer (ParseInputs) only carries explicitly-provided
	// inputs — it does not apply metadata.yml defaults — so without
	// this the upstream default ("css, xml") never reaches the render
	// dispatch and CSS/XML optimization silently never runs (see
	// internal/engine/dispatch.go::optimizeEnabled and
	// assets/plugins/core/metadata.yml `optimize`). An explicitly empty
	// `optimize=` is preserved so callers can still opt out of it.
	if _, ok := inputs["optimize"]; !ok {
		inputs["optimize"] = pluginutil.DefaultCSV("optimize")
	}
	// The action.yml default for `config_output` is "auto" ("use the
	// template's default format"), and the Actions runner forwards
	// defaults as INPUT_CONFIG_OUTPUT=auto. Every adopted template
	// defaults to SVG, so resolve it here before the format reaches
	// filename resolution and template.CheckFormat.
	format := pluginutil.ReadStringDefault(inputs, "config_output")
	if format == "auto" {
		format = "svg"
	}
	inv := &Invocation{
		Inputs:           inputs,
		Template:         pluginutil.ReadStringDefault(inputs, "template"),
		Login:            stringInput(inputs, "user", ""),
		Format:           format,
		Dryrun:           pluginutil.ReadBoolDefault(inputs, "dryrun"),
		OutputAction:     pluginutil.ReadStringDefault(inputs, "output_action"),
		OutputCondition:  pluginutil.ReadStringDefault(inputs, "output_condition"),
		UseMockedData:    pluginutil.ReadBoolDefault(inputs, "use_mocked_data"),
		NoticeReleases:   pluginutil.ReadBoolDefault(inputs, "notice_releases"),
		Branch:           stringInput(inputs, "committer_branch", ""),
		CommitterMessage: pluginutil.ReadStringDefault(inputs, "committer_message"),
		CommitterAuthor:  pluginutil.ReadStringDefault(inputs, "committer_author"),
		CommitterEmail:   pluginutil.ReadStringDefault(inputs, "committer_email"),
		GitHubAPIRest:    pluginutil.ReadStringDefault(inputs, "github_api_rest"),
		GitHubAPIGraphQL: pluginutil.ReadStringDefault(inputs, "github_api_graphql"),
		OutputDir:        outputDir,
	}
	if inv.UseMockedData {
		// These operations bypass the GitHub API clients.
		inputs["extras.metrics.run.git"] = false
		inputs["extras.metrics.run.puppeteer.scrapping"] = false
		inv.OutputAction = "none"
	}
	// Token resolution chain (#647):
	//
	//  1. inputs["token"] — populated from INPUT_TOKEN via ParseInputs
	//     (Action runtime: `with: token:` becomes INPUT_TOKEN by runner
	//     convention; local CLI: user can still export INPUT_TOKEN).
	//  2. env["GITHUB_TOKEN"] — the canonical convention used by gh
	//     CLI, GitHub Actions, and most tooling. The fallback covers
	//     direct CLI invocations and workflow steps that set
	//     `env: GITHUB_TOKEN:` instead of the action input.
	//
	// Neither set is not fatal here — runWith surfaces the missing-token
	// diagnostic before deps build (the auth layer's "token does not
	// match recognized prefix" message would be less helpful than the
	// canonical "set GITHUB_TOKEN" guidance).
	tokenRaw := stringInput(inputs, "token", "")
	if tokenRaw == "" {
		tokenRaw = env["GITHUB_TOKEN"]
		if tokenRaw != "" {
			inputs["token"] = tokenRaw
		}
	}
	inv.Token = config.NewToken(tokenRaw)
	inv.RetryPolicy = RetryPolicy{
		Retries: pluginutil.ReadIntDefault(inputs, "retries"),
		Delay:   pluginutil.ReadDurationDefault(inputs, "retries_delay"),
	}
	inv.OutputRetryPolicy = RetryPolicy{
		Retries: pluginutil.ReadIntDefault(inputs, "retries_output_action"),
		Delay:   pluginutil.ReadDurationDefault(inputs, "retries_delay_output_action"),
	}

	// Resolve filename wildcard.
	rawFilename := pluginutil.ReadStringDefault(inputs, "filename")
	resolved, ferr := WildcardFilename(rawFilename, inv.Format)
	if ferr != nil {
		return nil, fmt.Errorf("action: filename: %w", ferr)
	}
	inv.OutputFilename = resolved

	// Per-plugin mode detection.
	// Combined mode is triggered by:
	//   1. explicit `combined: yes` input, OR
	//   2. an explicit non-default filename (i.e. the user passed --filename foo.svg), OR
	//   3. stdout mode (filename == "-"), OR
	//   4. a data output (json / yaml), which is one document.
	// Everything else defaults to per-plugin mode.
	//
	// Markdown output keeps per-plugin mode under an explicit filename:
	// the filename names the markdown file, and the per-plugin SVGs it
	// embeds still go to output_dir.
	filenameIsDefault := rawFilename == pluginutil.DefaultString("filename")
	filenameForcesCombined := !filenameIsDefault && inv.OutputFilename != "" && inv.Format != "markdown"
	combined := pluginutil.ReadBoolDefault(inputs, "combined") ||
		filenameForcesCombined ||
		inv.OutputFilename == "-" ||
		inv.Format == "json" || inv.Format == "yaml"
	inv.PerPlugin = !combined

	// Resolve per-plugin output directory.
	if inv.PerPlugin {
		inv.OutputDir = pluginutil.ReadStringDefault(inputs, "output_dir")
		if inv.Format == "markdown" {
			inv.MarkdownPath = markdownPath(inv.OutputFilename, filenameIsDefault, outputDir, inv.OutputDir)
		}
	}

	// Resolve repo + run id from GitHub Actions runner env vars. These
	// fields populate when the env var is set (Action runtime) and stay
	// empty otherwise (local CLI); the committer reads them when present.
	if repo, ok := env["GITHUB_REPOSITORY"]; ok && repo != "" {
		parts := strings.SplitN(repo, "/", 2)
		if len(parts) == 2 {
			inv.RepoOwner = parts[0]
			inv.RepoName = parts[1]
		}
	}
	inv.RunID = env["GITHUB_RUN_ID"]
	// committer_branch defaults to the branch the workflow runs on, as
	// upstream's github.context.ref; any other ref (a tag or pull
	// request) leaves it to the repository's default branch.
	if branch, ok := strings.CutPrefix(env["GITHUB_REF"], "refs/heads/"); ok && inv.Branch == "" {
		inv.Branch = branch
	}

	// Expand committer_message placeholders: ${filename} resolves to the
	// rendered output filename (upstream parity), ${run} to the workflow
	// run id (GITHUB_RUN_ID; port-local extension for the CLI default).
	// Both defaults (action.yml + CLI) embed these, so without expansion
	// commits would carry literal ${filename} / ${run}.
	inv.CommitterMessage = expandCommitterMessage(inv.CommitterMessage, inv.OutputFilename, inv.RunID)

	// An empty user is resolved once the REST client exists
	// (resolveLogin).

	// Per-plugin mode is incompatible with the committer (the committer is
	// single-file by construction). Fail fast so users do not silently lose
	// committed output after the default-mode flip. Users who want per-plugin
	// output must set `output_action: none` explicitly, or opt back into
	// combined mode via `combined: yes` / a non-default `filename`.
	if inv.PerPlugin && !inv.Dryrun && inv.OutputAction != "none" {
		return nil, fmt.Errorf("action: per-plugin mode is incompatible with output_action=%q; set `output_action: none` to write SVGs locally without committing, or set `combined: yes` to restore the single-file behaviour expected by the committer", inv.OutputAction)
	}

	return inv, nil
}

// markdownPath is where per-plugin markdown mode writes the markdown
// file: inside perPluginDir under the default filename, else filename
// itself, relative to baseDir (the combined-mode output directory).
func markdownPath(filename string, filenameIsDefault bool, baseDir, perPluginDir string) string {
	if filenameIsDefault {
		return filepath.Join(perPluginDir, filename)
	}
	if filepath.IsAbs(filename) {
		return filename
	}
	return filepath.Join(baseDir, filename)
}

// markdownSVGDir is the per-plugin SVG directory relative to the
// directory of the markdown file, with forward slashes, each segment
// URL-escaped, and a trailing "/" (or "" when they are the same
// directory), for `<img src>`.
func markdownSVGDir(mdPath, svgDir string) (string, error) {
	mdAbs, err := filepath.Abs(filepath.Dir(mdPath))
	if err != nil {
		return "", fmt.Errorf("markdown file directory: %w", err)
	}
	svgAbs, err := filepath.Abs(svgDir)
	if err != nil {
		return "", fmt.Errorf("output_dir: %w", err)
	}
	rel, err := filepath.Rel(mdAbs, svgAbs)
	if err != nil {
		return "", fmt.Errorf("output_dir relative to the markdown file: %w", err)
	}
	if rel == "." {
		return "", nil
	}
	return relativeURLDir(filepath.ToSlash(rel)), nil
}

// relativeURLDir is the relative URL of the directory rel, a relative
// path with forward slashes: each segment URL-escaped, with a trailing
// "/". A first segment holding ":", which a URL would read as a scheme,
// gets a "./" prefix.
func relativeURLDir(rel string) string {
	escaped := escapeSegments(rel) + "/"
	if first, _, _ := strings.Cut(rel, "/"); strings.Contains(first, ":") {
		escaped = "./" + escaped
	}
	return escaped
}

// readMarkdownCache reads the `markdown_cache` input: the directory,
// relative to the markdown file, that combined markdown mode writes and
// commits the embedded SVGs to. It must stay inside the repository, so
// an absolute path or one leaving the markdown file's directory is
// refused, as is one through a ".git" directory.
func readMarkdownCache(inputs map[string]any) (string, error) {
	raw := pluginutil.ReadStringDefault(inputs, "markdown_cache")
	cleaned := path.Clean(filepath.ToSlash(raw))
	if raw == "" || !filepath.IsLocal(filepath.FromSlash(cleaned)) {
		return "", &InputError{Key: "markdown_cache", Msg: fmt.Sprintf(
			"action: input 'markdown_cache': %q must be a relative path inside the markdown file's directory", raw)}
	}
	for segment := range strings.SplitSeq(cleaned, "/") {
		if strings.EqualFold(segment, ".git") {
			return "", &InputError{Key: "markdown_cache", Msg: fmt.Sprintf(
				"action: input 'markdown_cache': %q must not be inside a .git directory", raw)}
		}
	}
	return cleaned, nil
}

// runCombinedMarkdown renders combined markdown mode: one markdown file
// at the output filename, which embeds each plugin without a markdown
// form as its SVG under markdown_cache. The SVGs are written beside the
// markdown file and committed with it in one commit.
func runCombinedMarkdown(ctx context.Context, inv *Invocation, deps engine.Deps, errorsFatal bool) error {
	req := engineRequest(inv, errorsFatal)
	// The `<img src>` is a URL: each segment is escaped, so a "#" or "?"
	// in markdown_cache stays part of the path.
	svgDir := ""
	if inv.MarkdownCache != "." {
		svgDir = relativeURLDir(inv.MarkdownCache)
	}
	var bundle *engine.MarkdownBundle
	var pluginErrs []error
	cerr := generateWithRetries(ctx, inv.RetryPolicy, func(ctx context.Context) error {
		var computeErr error
		bundle, pluginErrs, computeErr = engine.ComputeMarkdownBundle(ctx, req, deps, svgDir)
		return computeErr
	})
	if cerr != nil {
		return fmt.Errorf("action: engine.ComputeMarkdownBundle: %w", cerr)
	}
	if bundle == nil {
		return errors.New("action: engine.ComputeMarkdownBundle returned nil bundle")
	}
	logPluginErrors(pluginErrs)
	for _, result := range bundle.SVGs {
		if result.Error != nil {
			slog.Warn("plugin SVG render failed; left out of the markdown",
				"plugin", result.Plugin, "err", result.Error)
		}
	}

	files := markdownCacheFiles(inv, bundle)
	if inv.OutputFilename != "-" {
		mdPath := path.Clean(filepath.ToSlash(inv.OutputFilename))
		for _, file := range files {
			if file.Path == mdPath {
				return &InputError{Key: "markdown_cache", Msg: fmt.Sprintf(
					"action: the SVG %s embedded through markdown_cache would overwrite the markdown file %s", file.Path, inv.OutputFilename)}
			}
		}
	}
	// The SVGs go first, so a refused or failed SVG write leaves the
	// markdown file as it was.
	if err := writeMarkdownCache(inv, files); err != nil {
		return err
	}
	if err := writeOutput(inv, bundle.Markdown); err != nil {
		return err
	}
	return runCommitter(ctx, inv, deps, bundle.Markdown, files)
}

// markdownCacheFiles returns the SVGs bundle's markdown embeds, at their
// repository paths: markdown_cache/<slug>.svg beside the markdown file.
func markdownCacheFiles(inv *Invocation, bundle *engine.MarkdownBundle) []CommitFile {
	outputs := make(map[string][]byte, len(bundle.SVGs))
	for _, result := range bundle.SVGs {
		outputs[result.Plugin] = result.Output
	}
	mdDir := path.Dir(filepath.ToSlash(inv.OutputFilename))
	files := make([]CommitFile, 0, len(bundle.Embedded))
	for _, slug := range bundle.Embedded {
		files = append(files, CommitFile{
			Path: path.Join(mdDir, inv.MarkdownCache, slug+".svg"),
			Body: outputs[slug],
		})
	}
	return files
}

// writeMarkdownCache writes the embedded SVGs into markdown_cache in the
// directory the markdown file is written to (none under dryrun). The
// markdown on stdout counts as written to the output directory. The
// writes go through an [os.Root] at that directory, so a symlink in
// the workspace cannot carry them outside it, and a symlink in
// markdown_cache, or at an SVG path, is refused, so none can point a
// write at another file inside it, such as the markdown file. A
// markdown path that names one of the SVGs, through a symlink (even one
// to an SVG not yet written) or a hard link, is refused too. Every
// check runs before the first write.
func writeMarkdownCache(inv *Invocation, files []CommitFile) error {
	if len(files) == 0 {
		return nil
	}
	if inv.Dryrun {
		slog.Info("dryrun: markdown cache files not written", "dir", inv.MarkdownCache)
		return nil
	}
	mdDir := inv.OutputDir
	if target := targetOutputPath(inv); target != "-" {
		mdDir = filepath.Dir(target)
	}
	if err := os.MkdirAll(mdDir, 0o755); err != nil { //nolint:gosec // the markdown file's directory
		return fmt.Errorf("action: write markdown cache: %w", err)
	}
	root, err := os.OpenRoot(mdDir)
	if err != nil {
		return fmt.Errorf("action: write markdown cache: %w", err)
	}
	defer func() { _ = root.Close() }()
	cacheDir := filepath.FromSlash(inv.MarkdownCache)
	if err := refuseSymlinks(root, mdDir, cacheDir); err != nil {
		return err
	}
	locals := make([]string, 0, len(files))
	for _, file := range files {
		local := filepath.Join(cacheDir, path.Base(file.Path))
		if err := refuseSymlinks(root, mdDir, local); err != nil {
			return err
		}
		locals = append(locals, local)
	}
	if err := refuseMarkdownOnSVG(targetOutputPath(inv), root, mdDir, locals); err != nil {
		return err
	}
	if err := root.MkdirAll(cacheDir, 0o755); err != nil { //nolint:gosec // the cache directory beside the markdown file
		return fmt.Errorf("action: write markdown cache %s: %w", filepath.Join(mdDir, cacheDir), err)
	}
	for idx, file := range files {
		if err := root.WriteFile(locals[idx], file.Body, 0o600); err != nil {
			return fmt.Errorf("action: write markdown cache %s: %w", filepath.Join(mdDir, locals[idx]), err)
		}
	}
	return nil
}

// refuseMarkdownOnSVG reports an InputError when the markdown path
// target names one of the SVG paths locals, under root (opened at
// mdDir): the same existing file, through a symlink or a hard link, or
// a dangling symlink that would create one of them.
func refuseMarkdownOnSVG(target string, root *os.Root, mdDir string, locals []string) error {
	if target == "-" {
		return nil
	}
	refuse := func(local string) error {
		return &InputError{Key: "markdown_cache", Msg: fmt.Sprintf(
			"action: the markdown file %s is the same file as the SVG %s embedded through markdown_cache",
			target, filepath.Join(mdDir, local))}
	}
	if mdInfo, err := os.Stat(target); err == nil {
		for _, local := range locals {
			if svgInfo, statErr := root.Stat(local); statErr == nil && os.SameFile(mdInfo, svgInfo) {
				return refuse(local)
			}
		}
		return nil
	}
	dangling, ok := danglingLinkTarget(target)
	if !ok {
		return nil
	}
	for _, local := range locals {
		if dangling == resolvedPath(filepath.Join(mdDir, local)) {
			return refuse(local)
		}
	}
	return nil
}

// maxLinkHops bounds the symlinks danglingLinkTarget follows.
const maxLinkHops = 40

// danglingLinkTarget returns, resolved, the missing path the symlink
// chain at name ends in, which writing name would create. ok is false
// when name is not a symlink or its chain does not end in a missing
// path.
func danglingLinkTarget(name string) (string, bool) {
	current := name
	for range maxLinkHops {
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			return resolvedPath(current), current != name
		}
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			return "", false
		}
		link, err := os.Readlink(current)
		if err != nil {
			return "", false
		}
		if !filepath.IsAbs(link) {
			link = filepath.Join(filepath.Dir(current), link)
		}
		current = link
	}
	return "", false
}

// resolvedPath is name made absolute with the symlinks of its deepest
// existing ancestor resolved, so two spellings of one path, existing or
// not, compare equal.
func resolvedPath(name string) string {
	abs, err := filepath.Abs(name)
	if err != nil {
		return filepath.Clean(name)
	}
	rest := ""
	for dir := abs; ; dir = filepath.Dir(dir) {
		if resolved, evalErr := filepath.EvalSymlinks(dir); evalErr == nil {
			return filepath.Join(resolved, rest)
		}
		if filepath.Dir(dir) == dir {
			return abs
		}
		rest = filepath.Join(filepath.Base(dir), rest)
	}
}

// refuseSymlinks reports an error when any existing component of rel,
// under root (opened at dir), is a symlink.
func refuseSymlinks(root *os.Root, dir, rel string) error {
	if rel == "." {
		return nil
	}
	prefix := ""
	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
		prefix = filepath.Join(prefix, part)
		info, err := root.Lstat(prefix)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("action: write markdown cache %s: %w", filepath.Join(dir, prefix), err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("action: write markdown cache: %s is a symlink; refusing to write through it",
				filepath.Join(dir, prefix))
		}
	}
	return nil
}

// engineRequest is the engine request of inv.
func engineRequest(inv *Invocation, errorsFatal bool) engine.Request {
	return engine.Request{
		Login:    inv.Login,
		Repo:     stringInput(inv.Inputs, "repo", ""),
		Account:  accountForTemplate(inv.Template),
		Template: inv.Template,
		Format:   inv.Format,
		Inputs:   inv.Inputs,
		Die:      errorsFatal,

		MarkdownTemplate: inv.MarkdownTemplate,
	}
}

// loadMarkdownTemplate reads the `markdown` input's template file,
// relative to workingDir. A missing file under the default name renders
// the default document; a missing file the user named is an error, as
// is a remote URL, which this port does not fetch.
func loadMarkdownTemplate(inputs map[string]any, workingDir string) (string, error) {
	name := pluginutil.ReadStringDefault(inputs, "markdown")
	if name == "" {
		return "", nil
	}
	if strings.HasPrefix(name, "http://") || strings.HasPrefix(name, "https://") {
		return "", &InputError{Key: "markdown", Msg: "action: input 'markdown': remote markdown templates are not supported; use a path in the repository"}
	}
	path := name
	if !filepath.IsAbs(path) {
		path = filepath.Join(workingDir, path)
	}
	body, err := os.ReadFile(path) //nolint:gosec // user-chosen template path
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && name == pluginutil.DefaultString("markdown") {
			slog.Debug("markdown template not found; rendering the default document", "path", path)
			return "", nil
		}
		return "", &InputError{Key: "markdown", Msg: fmt.Sprintf("action: input 'markdown': %v", err)}
	}
	return string(body), nil
}

func defaultBuildDeps(_ context.Context, inv *Invocation) (engine.Deps, error) {
	if inv.UseMockedData {
		return engine.MockedDeps(), nil
	}
	// REST keeps the inner retryablehttp loop off: the action-level
	// RetryPolicy owns retries there, and the committer issues
	// non-idempotent writes (duplicate commits on a 5xx after a
	// successful server-side write would be worse than failing).
	rest, err := githubapi.NewREST(
		inv.Token,
		inv.GitHubAPIRest,
		httpx.Options{DisableRetries: true},
	)
	if err != nil {
		return engine.Deps{}, fmt.Errorf("new REST: %w", err)
	}
	// GraphQL keeps the inner retries on: every operation through this
	// client is a read-only query (the committer builds its own client
	// for its updateRefs mutation), so retrying is always safe, and httpx's rate-limit
	// aware backoff honors Retry-After — bursts of contributionsCollection
	// requests routinely trip GitHub's secondary rate limit for
	// ~30-60s, which would otherwise blank the affected cards.
	gql, err := githubapi.NewGraphQL(
		inv.Token,
		inv.GitHubAPIGraphQL,
		httpx.Options{},
	)
	if err != nil {
		return engine.Deps{}, fmt.Errorf("new GraphQL: %w", err)
	}
	return engine.Deps{
		REST:       rest,
		GraphQL:    gql,
		HTTPClient: httpx.New(httpx.Options{}),
	}, nil
}

func sortedTruthyPluginGates(inputs map[string]any) []string {
	var out []string
	for k, v := range inputs {
		if !strings.HasPrefix(k, "plugin_") {
			continue
		}
		// Top-level gate only — sub-options (plugin_<slug>_<opt>)
		// would clutter the banner.
		if strings.Count(k, "_") > 1 {
			continue
		}
		if isTruthy(v) {
			out = append(out, strings.TrimPrefix(k, "plugin_"))
		}
	}
	sort.Strings(out)
	return out
}

// ---------- typed input readers ----------

func stringInput(in map[string]any, key, def string) string {
	v, ok := in[key]
	if !ok {
		return def
	}
	switch x := v.(type) {
	case string:
		if x == "" {
			return def
		}
		return x
	case fmt.Stringer:
		return x.String()
	default:
		return fmt.Sprintf("%v", x)
	}
}

// expandCommitterMessage substitutes the committer_message
// placeholders: every ${filename} becomes the resolved output filename
// (upstream's only documented placeholder) and every ${run} becomes the
// workflow run id — a port-local extension backing the CLI default
// message. Both replacements are global.
func expandCommitterMessage(msg, filename, runID string) string {
	msg = strings.ReplaceAll(msg, "${filename}", filename)
	msg = strings.ReplaceAll(msg, "${run}", runID)
	return msg
}

// writeOutputFile is the historical "mkdir -p + write 0o600" helper
// retained because helpers_test exercises it directly. The runtime
// pipeline now goes through ResolveOutputWriter to keep the stdout
// (`--filename -`) and file paths in a single code branch.
func writeOutputFile(path string, body []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // committer-style path under inv.OutputDir
		return err
	}
	return os.WriteFile(path, body, 0o600)
}

// pluginSlugPattern restricts user-supplied plugin slugs to a safe subset
// so that `filepath.Join(OutputDir, slug+".svg")` cannot escape OutputDir
// or write to a privileged path. Plugin registrations themselves follow
// this shape (lowercase ASCII, digits, '_', '-', leading letter).
var pluginSlugPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

func isValidPluginSlug(s string) bool {
	return pluginSlugPattern.MatchString(s)
}

func isTruthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		return s == "true" || s == "yes" || s == "1" || s == "on"
	case int:
		return x != 0
	case float64:
		return x != 0
	}
	return false
}
