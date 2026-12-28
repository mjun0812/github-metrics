// Package effort owns the "effort" plugin. It clones the head
// commit of each of the account's repositories, counts its source lines
// with scc (internal/sourcecode), and estimates the effort, schedule,
// team size and cost of developing it with the COCOMO II, SEER-SEM and
// basic COCOMO 81 models. The per-repository estimates are rolled up by owner, so an
// organization's repositories, or those of each organization a user
// contributed to, get a subtotal, and into a total for the account.
package effort

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/sourcecode"
)

// Name is the canonical plugin slug.
const Name = "effort"

// Model slugs, as plugin_effort_models names them.
const (
	ModelCOCOMO = "cocomo"
	ModelSEER   = "seer"
	ModelBasic  = "basic"
)

// models lists the model slugs plugin_effort_models accepts.
var models = []string{ModelCOCOMO, ModelSEER, ModelBasic}

// PrivateOwner names the owner group of the repositories whose owner
// repositories_private hides.
const PrivateOwner = "private repositories"

// ClonerKey is the inputs map key tests use to inject a
// plugins.CloneFunc in place of the shallow git clone.
const ClonerKey = "_test_effort_cloner"

// contributedRepositoriesLimit is how many repositories on other
// accounts that the user committed to are estimated: one page,
// GitHub's largest.
const contributedRepositoriesLimit = 100

// concurrency is how many repositories are cloned and counted at once.
const concurrency = 4

// Plugin is the singleton registered with the global plugin registry.
var Plugin plugins.Plugin = &effortPlugin{}

func init() {
	plugins.Register(Plugin)
}

type effortPlugin struct{}

func (p *effortPlugin) Name() string { return Name }

// Result is the JSON payload published under data.Plugins["effort"].
type Result struct {
	Skipped       bool   `json:"skipped,omitempty"`
	SkippedReason string `json:"-"`
	// Models lists the models estimated, in plugin_effort_models
	// order.
	Models []string `json:"models"`
	// Subsets lists the code subsets plugin_effort_counted_code counts toward
	// the size, in the order of the subsets variable.
	Subsets []string `json:"subsets"`
	// Currency prefixes the costs; Costs is false when no salary is
	// set, so every cost is 0.
	Currency string `json:"currency"`
	Costs    bool   `json:"costs"`
	// Repositories are the estimated repositories, most code first,
	// less the private ones repositories_private hides.
	Repositories []RepositoryEstimate `json:"repositories"`
	// Owners rolls the estimated repositories up by owner, most code
	// first. A private repository whose owner is hidden counts toward
	// the PrivateOwner group.
	Owners []GroupEstimate `json:"owners"`
	// Total rolls up every estimated repository.
	Total GroupEstimate `json:"total"`
	// Partial names the repositories whose count reached
	// plugin_effort_analysis_timeout_repositories or
	// plugin_effort_analysis_timeout, so only the files counted by then
	// are in their estimate. PartialHidden counts those
	// of them whose names are hidden.
	Partial       []string `json:"partial,omitempty"`
	PartialHidden int      `json:"partial_hidden,omitempty"`
	Errors        []string `json:"errors,omitempty"`
}

// IsSkipped lets the classic dispatcher detect the skipped path.
func (r *Result) IsSkipped() bool { return r != nil && r.Skipped }

// Estimates holds each enabled model's estimate.
type Estimates struct {
	COCOMO *Estimate `json:"cocomo,omitempty"`
	SEER   *Estimate `json:"seer,omitempty"`
	Basic  *Estimate `json:"basic,omitempty"`
}

// add rolls other into estimates; see Estimate.add.
func (estimates *Estimates) add(other Estimates) {
	if other.COCOMO != nil {
		if estimates.COCOMO == nil {
			estimates.COCOMO = &Estimate{}
		}
		estimates.COCOMO.add(*other.COCOMO)
	}
	if other.SEER != nil {
		if estimates.SEER == nil {
			estimates.SEER = &Estimate{}
		}
		estimates.SEER.add(*other.SEER)
	}
	if other.Basic != nil {
		if estimates.Basic == nil {
			estimates.Basic = &Estimate{}
		}
		estimates.Basic.add(*other.Basic)
	}
}

// RepositoryEstimate is one repository's size and estimates.
type RepositoryEstimate struct {
	Name      string                      `json:"name"`
	Lines     sourcecode.Lines            `json:"lines"`
	Languages map[string]sourcecode.Lines `json:"languages"`
	Estimates
}

// GroupEstimate rolls up several repositories as projects running side
// by side: their efforts, staff and costs add up, and the schedule is
// the longest of theirs.
type GroupEstimate struct {
	Name         string           `json:"name,omitempty"`
	Repositories int              `json:"repositories"`
	Lines        sourcecode.Lines `json:"lines"`
	Estimates
	// folded marks the row shownOwners folds the owners past the
	// display limit into; its Name is a description, not a login.
	folded bool
}

func (group *GroupEstimate) add(lines sourcecode.Lines, estimates Estimates) {
	group.Repositories++
	group.Lines.Add(lines)
	group.Estimates.add(estimates)
}

// merge rolls other's repositories into group.
func (group *GroupEstimate) merge(other GroupEstimate) {
	group.Repositories += other.Repositories
	group.Lines.Add(other.Lines)
	group.Estimates.add(other.Estimates)
}

// shownOwners returns the owner subtotals to list: the limit owners with
// the most code, and the rest folded into one row when more than one
// owner is left over.
func shownOwners(owners []GroupEstimate, limit int) []GroupEstimate {
	if limit <= 0 {
		return nil
	}
	if len(owners) <= limit+1 {
		return owners
	}
	rest := GroupEstimate{Name: fmt.Sprintf("%d other owners", len(owners)-limit), folded: true}
	for _, owner := range owners[limit:] {
		rest.merge(owner)
	}
	return append(slices.Clone(owners[:limit]), rest)
}

// settings are the plugin's inputs.
type settings struct {
	models       []string
	subsets      []string
	cocomo       cocomo
	seer         seer
	basic        basicCOCOMO
	price        pricing
	currency     string
	contributed  bool
	timeoutRepo  time.Duration
	timeoutTotal time.Duration
}

func (cfg settings) estimate(sloc int64) Estimates {
	var estimates Estimates
	for _, model := range cfg.models {
		switch model {
		case ModelCOCOMO:
			estimate := cfg.cocomo.estimate(sloc, cfg.price)
			estimates.COCOMO = &estimate
		case ModelSEER:
			estimate := cfg.seer.estimate(sloc, cfg.price)
			estimates.SEER = &estimate
		case ModelBasic:
			estimate := cfg.basic.estimate(sloc, cfg.price)
			estimates.Basic = &estimate
		}
	}
	return estimates
}

// include reports whether lang belongs to a counted subset.
func (cfg settings) include(lang string) bool {
	return slices.Contains(cfg.subsets, subsetOf(lang))
}

func skipped(reason string) *Result {
	return &Result{
		Skipped:       true,
		SkippedReason: reason,
		Models:        []string{},
		Subsets:       []string{},
		Repositories:  []RepositoryEstimate{},
		Owners:        []GroupEstimate{},
	}
}

// Run counts and estimates every repository the account owns, and in
// user mode with plugin_effort_contributed_repositories those it contributed to,
// less the skipped ones. A repository that fails to clone or count is
// left out and named in Errors.
func (p *effortPlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	if pc == nil || pc.Data == nil {
		return nil, nil
	}
	if !pluginutil.TruthyInput(pc.Inputs, "plugin_"+Name) {
		return skipped(plugins.SkipReasonDisabled), nil
	}
	if !pluginutil.ExtrasEnabled(pc.Inputs, "extras.metrics.cpu.overuse") ||
		!pluginutil.ExtrasEnabled(pc.Inputs, "extras.metrics.run.git") {
		return skipped("effort extras not satisfied"), nil
	}
	logger := pc.Logger
	if logger == nil {
		logger = slog.Default()
	}
	cfg, err := readSettings(pc.Inputs)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", Name, err)
	}

	var errs []string
	repos, err := targets(ctx, pc, cfg)
	if err != nil {
		logger.Warn("effort: repositories not listed", "err", err)
		errs = append(errs, err.Error())
		pc.Data.AppendError(xerrors.NewRetryableError(fmt.Errorf("%s: %w", Name, err)))
	}

	result := &Result{
		Models:       cfg.models,
		Subsets:      cfg.subsets,
		Currency:     cfg.currency,
		Costs:        cfg.price.salary > 0,
		Repositories: []RepositoryEstimate{},
		Owners:       []GroupEstimate{},
	}
	hidePrivate := pluginutil.HidePrivate(pc.Inputs)
	clone := pickCloner(pc.Inputs)
	owners := map[string]*GroupEstimate{}

	overall, overallCancel := context.WithTimeout(ctx, cfg.timeoutTotal)
	defer overallCancel()
	start := time.Now()
	logger.Info("effort: counting repositories",
		"repositories", len(repos), "concurrency", concurrency,
		"timeout_repository", cfg.timeoutRepo, "timeout_total", cfg.timeoutTotal)

	var (
		resultLock sync.Mutex
		finished   int
	)
	var group errgroup.Group
	group.SetLimit(concurrency)
	for _, target := range repos {
		repo := target.repo
		hideName := repo.Hidden != nil || (hidePrivate && repo.IsPrivate())
		group.Go(func() error {
			// Repositories the overall timeout keeps from starting are
			// counted once all are done.
			if overall.Err() != nil {
				return nil
			}
			counts, partial, err := countRepository(ctx, overall, pc, repo, clone, cfg)
			resultLock.Lock()
			defer resultLock.Unlock()
			finished++
			if err != nil {
				if hideName {
					errs = append(errs, fmt.Sprintf("%s: %s", plugins.PrivateRepoLabel, errForLog(repo, err)))
				} else {
					errs = append(errs, fmt.Sprintf("%s: %v", repo.Label(), err))
				}
				logger.Warn("effort: repository failed", "err", errForLog(repo, err))
				return nil
			}
			lines := counts.Total()
			estimates := cfg.estimate(lines.Code)
			if !hideName {
				result.Repositories = append(result.Repositories, RepositoryEstimate{
					Name: repo.NameWithOwner, Lines: lines, Languages: counts.Languages, Estimates: estimates,
				})
				if partial {
					result.Partial = append(result.Partial, repo.NameWithOwner)
				}
			} else if partial {
				result.PartialHidden++
			}
			owner := ownerOf(repo)
			if hideName && target.contributed {
				// The owner of another account's private repository
				// would show the user contributes to it.
				owner = PrivateOwner
			}
			if owners[owner] == nil {
				owners[owner] = &GroupEstimate{Name: owner}
			}
			owners[owner].add(lines, estimates)
			result.Total.add(lines, estimates)
			return nil
		})
	}
	_ = group.Wait()

	done := logger.Info
	if notStarted := len(repos) - finished; notStarted > 0 {
		done = logger.Warn
		reason := fmt.Sprintf("analysis timeout (%v) reached", cfg.timeoutTotal)
		if cause := context.Cause(ctx); cause != nil {
			reason = cause.Error()
		}
		errs = append(errs, fmt.Sprintf("%d of %d repositories not counted: %s", notStarted, len(repos), reason))
	}
	done("effort: finished",
		"repositories", len(repos), "counted", result.Total.Repositories,
		"elapsed", time.Since(start).Round(time.Second))

	for _, owner := range owners {
		result.Owners = append(result.Owners, *owner)
	}
	slices.SortFunc(result.Repositories, func(left, right RepositoryEstimate) int {
		return cmp.Or(cmp.Compare(right.Lines.Code, left.Lines.Code), strings.Compare(left.Name, right.Name))
	})
	slices.SortFunc(result.Owners, func(left, right GroupEstimate) int {
		return cmp.Or(cmp.Compare(right.Lines.Code, left.Lines.Code), strings.Compare(left.Name, right.Name))
	})
	slices.Sort(result.Partial)
	result.Errors = errs
	return result, nil
}

// countRepository clones repo into a temporary directory and counts the
// tree of its head commit. The repository timeout and overall, which
// the overall timeout ends, bound the clone and the count together;
// partial is true when either cut the count short, so only the files
// counted by then are in counts. A done ctx, the caller's, fails the
// repository.
func countRepository(ctx, overall context.Context, pc *plugins.PluginContext, repo plugins.Repository, clone plugins.CloneFunc, cfg settings) (counts sourcecode.Counts, partial bool, err error) {
	tmp, err := os.MkdirTemp("", "metrics-effort-")
	if err != nil {
		return counts, false, fmt.Errorf("mkdir: %w", err)
	}
	defer func() {
		if rerr := os.RemoveAll(tmp); rerr != nil && pc.Logger != nil {
			pc.Logger.Warn("effort: temporary clone not removed", "dir", tmp, "err", rerr)
		}
	}()
	repoCtx, cancel := overall, context.CancelFunc(func() {})
	if cfg.timeoutRepo > 0 {
		repoCtx, cancel = context.WithTimeout(overall, cfg.timeoutRepo)
	}
	defer cancel()

	var dir string
	switch {
	case repo.Hidden != nil:
		if pc.Provider == nil {
			return counts, false, errors.New("clone: no provider for a hidden repository")
		}
		dir, err = pc.Provider.CloneHidden(repoCtx, repo.Hidden, tmp, clone)
	default:
		dir, err = clone(repoCtx, tmp, repo.CloneURL())
	}
	if err != nil {
		return counts, false, fmt.Errorf("clone: %w", err)
	}
	counts, err = sourcecode.CountTree(repoCtx, dir, cfg.include)
	switch {
	case err == nil:
		return counts, false, nil
	case errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil:
		return counts, true, nil
	default:
		return counts, false, fmt.Errorf("count: %w", err)
	}
}

// target is a repository to estimate; contributed is true for one on
// another account that the user committed to.
type target struct {
	repo        plugins.Repository
	contributed bool
}

// targets returns the repositories to estimate: the account's, then in
// user mode with plugin_effort_contributed_repositories the repositories on other
// accounts that the user committed to, less those plugin_effort_skipped
// and repositories_skipped name, each once. A failure to list the
// contributed repositories is returned with the others.
func targets(ctx context.Context, pc *plugins.PluginContext, cfg settings) ([]target, error) {
	skippedRepos := pluginutil.ReadSkippedRepos(pc.Inputs, "plugin_effort_skipped")
	seen := map[any]struct{}{}
	var out []target
	add := func(repo plugins.Repository, contributed bool) {
		var key any = "github:" + strings.ToLower(repo.NameWithOwner)
		if repo.Hidden != nil {
			key = repo.Hidden
			if repo.Hidden.ID != "" {
				key = "id:" + repo.Hidden.ID
			}
		}
		if _, dup := seen[key]; dup || skippedRepos.HasRepository(repo) {
			return
		}
		seen[key] = struct{}{}
		out = append(out, target{repo: repo, contributed: contributed})
	}
	owned, err := ownedRepositories(ctx, pc)
	if err != nil {
		return nil, err
	}
	for _, repo := range owned {
		add(repo, false)
	}
	if !cfg.contributed || pc.Provider == nil || !userMode(ctx, pc) {
		return out, nil
	}
	contributed, err := pc.Provider.ContributedRepositories(ctx, contributedRepositoriesLimit)
	for _, repo := range contributed {
		add(repo, true)
	}
	if err != nil {
		return out, fmt.Errorf("contributed repositories: %w", err)
	}
	return out, nil
}

// ownedRepositories returns the account's repositories, or the
// repository of the repository template, from the provider, or from
// Data for a context built without one.
func ownedRepositories(ctx context.Context, pc *plugins.PluginContext) ([]plugins.Repository, error) {
	if pc.Provider == nil {
		return pc.Data.Computed.RepositoryList, nil
	}
	repos, err := pc.Provider.Repositories(ctx)
	if err != nil {
		return nil, fmt.Errorf("repositories: %w", err)
	}
	return repos, nil
}

// userMode reports whether the account is a user, rendered with the
// classic template: an organization and a single repository have no
// contributed repositories.
func userMode(ctx context.Context, pc *plugins.PluginContext) bool {
	if plugins.AggregationMode(pc.Data) == plugins.ModeRepo {
		return false
	}
	if repo, _ := pc.Inputs["repo"].(string); strings.TrimSpace(repo) != "" {
		return false
	}
	profile, err := pc.Provider.Profile(ctx)
	return err == nil && profile != nil && profile.Kind == plugins.ProfileKindUser
}

// ownerOf returns the login owning repo, or PrivateOwner when
// repositories_private hides it.
func ownerOf(repo plugins.Repository) string {
	if repo.Hidden != nil {
		return PrivateOwner
	}
	owner, _, found := strings.Cut(repo.NameWithOwner, "/")
	if !found || owner == "" {
		return PrivateOwner
	}
	return owner
}

// errForLog returns err for a log record about repo, with the
// repository's name and clone URL replaced by <repository>, as the log
// is as public as the workflow run.
func errForLog(repo plugins.Repository, err error) string {
	msg := err.Error()
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		msg = urlErr.Op + ": " + urlErr.Err.Error()
	}
	if repo.Hidden != nil {
		return msg
	}
	return strings.NewReplacer(
		repo.CloneURL(), "<repository>",
		repo.NameWithOwner, "<repository>",
	).Replace(msg)
}

func pickCloner(in map[string]any) plugins.CloneFunc {
	if clone, ok := in[ClonerKey].(plugins.CloneFunc); ok {
		return clone
	}
	return sourcecode.ShallowClone
}

// readSettings reads the plugin's inputs. An unknown model, code
// subset, section or basic COCOMO project type, or a malformed scale
// factor list, is an error.
func readSettings(in map[string]any) (settings, error) {
	var err error
	cfg := settings{
		currency:     pluginutil.ReadStringDefault(in, "plugin_effort_currency_symbol"),
		contributed:  pluginutil.ReadBoolDefault(in, "plugin_effort_contributed_repositories"),
		timeoutRepo:  pluginutil.ReadDurationDefault(in, "plugin_effort_analysis_timeout_repositories"),
		timeoutTotal: pluginutil.ReadDurationDefault(in, "plugin_effort_analysis_timeout"),
		price: pricing{
			salary:   pluginutil.ReadFloatDefault(in, "plugin_effort_annual_salary"),
			overhead: pluginutil.ReadFloatDefault(in, "plugin_effort_salary_overhead"),
		},
		seer: seer{
			cte:        pluginutil.ReadFloatDefault(in, "plugin_effort_seer_technology_constant"),
			complexity: pluginutil.ReadFloatDefault(in, "plugin_effort_seer_staffing_complexity"),
		},
	}
	named := pluginutil.ReadCSV(in, "plugin_effort_models")
	if len(named) == 0 {
		named = pluginutil.DefaultCSV("plugin_effort_models")
	}
	for _, model := range named {
		model = strings.ToLower(strings.TrimSpace(model))
		if !slices.Contains(models, model) {
			return cfg, fmt.Errorf("plugin_effort_models: unknown model %q, want %s", model, strings.Join(models, ", "))
		}
		if !slices.Contains(cfg.models, model) {
			cfg.models = append(cfg.models, model)
		}
	}
	if cfg.subsets, err = readList(in, "plugin_effort_counted_code", subsets); err != nil {
		return cfg, err
	}
	if _, err = readList(in, "plugin_effort_sections", sections); err != nil {
		return cfg, err
	}
	model, err := newCOCOMO(
		pluginutil.ReadStringDefault(in, "plugin_effort_cocomo_scale_factors"),
		pluginutil.ReadFloatDefault(in, "plugin_effort_cocomo_effort_adjustment"),
	)
	if err != nil {
		return cfg, fmt.Errorf("plugin_effort_cocomo_scale_factors: %w", err)
	}
	cfg.cocomo = model
	projectType := strings.ToLower(strings.TrimSpace(pluginutil.ReadStringDefault(in, "plugin_effort_basic_project_type")))
	basic, known := basicCOCOMOModes[projectType]
	if !known {
		return cfg, fmt.Errorf("plugin_effort_basic_project_type: unknown project type %q, want organic, semi-detached or embedded", projectType)
	}
	cfg.basic = basic
	return cfg, nil
}
