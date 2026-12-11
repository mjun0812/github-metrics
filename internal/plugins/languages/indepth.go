// Package languages — indepth.go implements the "languages.indepth"
// sub-mode of the M4 languages plugin. It walks
// base.Computed.RepositoryList, clones each repo's default branch with
// its history using go-git, counts the lines added by the commits that
// commits_authoring marks as the user's, by the go-enry language of each
// file, and aggregates byte and line counts per language across all
// repos.
//
// Like recent.go, the runtime is unconditionally compiled — only the
// fixture-heavy tests sit behind //go:build heavy.
package languages

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	gogit "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/utils/diff"
	"github.com/sergi/go-diff/diffmatchpatch"
	"golang.org/x/sync/errgroup"

	enry "github.com/go-enry/go-enry/v2"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/privacy"
)

// IndepthName is the canonical plugin slug for the indepth sub-mode.
const IndepthName = "languages.indepth"

// IndepthPlugin is the singleton registered with the global plugin
// registry.
var IndepthPlugin plugins.Plugin = &indepthPlugin{}

func init() {
	plugins.Register(IndepthPlugin)
}

type indepthPlugin struct{}

func (p *indepthPlugin) Name() string { return IndepthName }

// IndepthResult is the JSON payload published under
// data.Plugins["languages.indepth"]. Field set mirrors data-model E-012.
type IndepthResult struct {
	Skipped       bool                     `json:"skipped,omitempty"`
	SkippedReason string                   `json:"-"`
	Repositories  map[string]LanguageBytes `json:"repositories"`
	Total         LanguageBytes            `json:"total"`
	// Favorites / Other are Total ranked with the languages plugin's
	// limit / other / aliases / ignored inputs, so the card's size,
	// percentage, bar and order all come from this one aggregation
	// (upstream replaces languages.stats with the indepth result).
	Favorites []plugins.LanguageStat `json:"favorites,omitempty"`
	Other     plugins.LanguageStat   `json:"other,omitempty"`
	Analyzed  []string               `json:"analyzed"`
	// Partial names the analyzed repositories whose analysis reached
	// plugin_languages_analysis_timeout_repositories, so only their
	// commits counted by then are in the totals.
	Partial []string `json:"partial,omitempty"`
	Errors  []string `json:"errors,omitempty"`
}

// ForJSON leaves the entries of private repositories out of
// Repositories, Analyzed and Errors under privacy.Omit.
func (result *IndepthResult) ForJSON(mode privacy.Mode) any {
	if result == nil || mode != privacy.Omit {
		return result
	}
	shown := *result
	shown.Repositories = plugins.OmitPrivateEntries(result.Repositories)
	shown.Analyzed = plugins.OmitPrivateNames(result.Analyzed)
	shown.Partial = plugins.OmitPrivateNames(result.Partial)
	shown.Errors = plugins.OmitPrivateMessages(result.Errors)
	return &shown
}

// counted reports whether the analysis counted any added byte, in a
// language or missed.
func (result *IndepthResult) counted() bool {
	return len(result.Total.Bytes) > 0 || result.Total.Missed.Bytes > 0
}

// IsSkipped lets the classic dispatcher detect the skipped path.
func (result *IndepthResult) IsSkipped() bool { return result != nil && result.Skipped }

// LanguageBytes carries per-language byte and line totals, and those of
// the added lines no language was found for.
type LanguageBytes struct {
	Bytes  map[string]int64 `json:"bytes"`
	Lines  map[string]int64 `json:"lines,omitempty"`
	Missed Missed           `json:"missed"`
}

// Missed totals the added lines of the files left out of the languages:
// vendored, documentation, generated and unrecognized files, which
// upstream's analyzer files under "<unknown>".
type Missed struct {
	Bytes int64 `json:"bytes"`
	Lines int64 `json:"lines"`
}

// IndepthCloner abstracts the clone step so tests can substitute
// a local-filesystem fixture without going through a real git server.
// Production code never sees this interface; only the heavy test file
// injects a custom implementation via IndepthClonerKey.
type IndepthCloner interface {
	// Clone clones url into dst and returns the clone's directory. With
	// tags, the repository's tags are fetched too, for a :commits range
	// to name.
	Clone(ctx context.Context, dst, url string, tags bool) (string, error)
}

// gitCloner is the production cloner backed by go-git PlainCloneContext.
type gitCloner struct{}

// Clone makes a bare clone of the default branch with its full history,
// which analyzeRepository walks commit by commit. analyzeRepository
// reads only the object store, so writing a working tree would be
// wasted I/O. It also means no path is ever written, so names a
// filesystem would refuse (aux.rs, docs/con.rst, which go-git rejects
// on every OS) do not fail the clone. A single-branch clone stores no
// tags in go-git, so with tags every tag is fetched afterwards, with
// what it points to.
func (gitCloner) Clone(ctx context.Context, dst, url string, tags bool) (string, error) {
	repo, err := gogit.PlainCloneContext(ctx, dst, true, &gogit.CloneOptions{
		URL:               url,
		SingleBranch:      true,
		Tags:              gogit.NoTags,
		ShallowSubmodules: true,
		NoCheckout:        true,
		Progress:          io.Discard,
	})
	if err != nil {
		return "", err
	}
	if tags {
		err = repo.FetchContext(ctx, &gogit.FetchOptions{
			RefSpecs: []gitconfig.RefSpec{"+refs/tags/*:refs/tags/*"},
			Tags:     gogit.NoTags,
			Progress: io.Discard,
		})
		if err != nil && !errors.Is(err, gogit.NoErrAlreadyUpToDate) {
			return "", fmt.Errorf("fetch tags: %w", err)
		}
	}
	return dst, nil
}

// IndepthClonerKey is the inputs map key tests use to inject a custom
// IndepthCloner. The key is intentionally exported-only-for-tests; the
// dotted-leading-underscore shape keeps it from colliding with the
// user-facing `plugin_languages_*` input namespace.
const IndepthClonerKey = "_test_languages_indepth_cloner"

// IndepthClockKey is the inputs map key tests use to inject the clock,
// a func() time.Time, that the repository timeout reads.
const IndepthClockKey = "_test_languages_indepth_clock"

type indepthInputs struct {
	timeoutRepo  time.Duration
	timeoutTotal time.Duration
	concurrency  int
	// categories limits the ranked most-used languages to these linguist
	// types (plugin_languages_categories); the headline total keeps
	// every language, as upstream's analyzer does.
	categories map[string]struct{}
}

func (p *indepthPlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	if pc == nil || pc.Data == nil {
		return nil, nil
	}
	// Gate: like languages.recent, the indepth sub-mode is enabled only
	// when the parent languages plugin AND the dedicated indepth input
	// are both truthy. This keeps the plugin silent (no Data.Errors
	// pollution) when never requested.
	if !pluginutil.Truthy(pc.Inputs["plugin_languages"]) {
		return &IndepthResult{
			Skipped:       true,
			SkippedReason: "plugin_languages not enabled",
			Repositories:  map[string]LanguageBytes{},
			Total:         LanguageBytes{Bytes: map[string]int64{}, Lines: map[string]int64{}},
			Analyzed:      []string{},
		}, nil
	}
	if !pluginutil.Truthy(pc.Inputs["plugin_languages_indepth"]) {
		return &IndepthResult{
			Skipped:       true,
			SkippedReason: "plugin_languages_indepth not enabled",
			Repositories:  map[string]LanguageBytes{},
			Total:         LanguageBytes{Bytes: map[string]int64{}, Lines: map[string]int64{}},
			Analyzed:      []string{},
		}, nil
	}
	if !pluginutil.ExtrasEnabled(pc.Inputs, "extras.metrics.cpu.overuse") ||
		!pluginutil.ExtrasEnabled(pc.Inputs, "extras.metrics.run.git") ||
		!pluginutil.ExtrasEnabled(pc.Inputs, "extras.metrics.run.linguist") {
		return &IndepthResult{
			Skipped:       true,
			SkippedReason: "indepth extras not satisfied",
			Repositories:  map[string]LanguageBytes{},
			Total:         LanguageBytes{Bytes: map[string]int64{}, Lines: map[string]int64{}},
			Analyzed:      []string{},
		}, nil
	}
	in := parseIndepthInputs(pc.Inputs)
	authoring := pluginutil.ReadCommitsAuthoring(pc.Inputs)
	logger := pc.Logger
	if logger == nil {
		logger = slog.Default()
	}
	// A failure to list the contributed repositories leaves them out
	// and is reported; the other repositories are still analyzed.
	var errs []string
	targets, err := indepthTargets(ctx, pc, resolveRepositoryList(ctx, pc), logger)
	if err != nil {
		logger.Warn("languages.indepth: contributed repositories not listed", "err", err)
		errs = append(errs, err.Error())
	}
	if len(targets) == 0 {
		return &IndepthResult{
			Repositories: map[string]LanguageBytes{},
			Total:        LanguageBytes{Bytes: map[string]int64{}, Lines: map[string]int64{}},
			Analyzed:     []string{},
			Errors:       errs,
		}, nil
	}
	repos := make([]plugins.Repository, 0, len(targets))
	for _, target := range targets {
		repos = append(repos, target.repo)
	}

	cln := pickIndepthCloner(pc.Inputs)
	clock, _ := pc.Inputs[IndepthClockKey].(func() time.Time)

	overall, overallCancel := context.WithTimeout(ctx, in.timeoutTotal)
	defer overallCancel()

	start := time.Now()
	logger.Info("languages.indepth: analyzing repositories",
		"repositories", len(repos), "concurrency", in.concurrency,
		"timeout_repository", in.timeoutRepo, "timeout_total", in.timeoutTotal,
		"commits_authoring", len(authoring))
	if len(authoring) == 0 {
		logger.Warn("languages.indepth: commits_authoring is empty, so no commit is counted")
	}

	var (
		mu       sync.Mutex
		bytesSum = map[string]int64{}
		linesSum = map[string]int64{}
		missed   Missed
		perRepo  = map[string]LanguageBytes{}
		analyzed []string
		partial  []string
		finished int
	)
	// Progress is logged at Info every progressStep finished
	// repositories (about every 5%), so a long run shows it is moving.
	progressStep := max(len(repos)/20, 1)
	// finish records one repository's outcome and logs it. err is nil on
	// success. It must be called with mu held. A private repository is
	// named by its alias (privacy.Alias).
	finish := func(repo plugins.Repository, stage string, repoStart time.Time, err error) {
		finished++
		name := repo.NameWithOwner
		elapsed := time.Since(repoStart).Round(time.Millisecond)
		logged := slog.String("repository", name)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %s: %v", name, stage, err))
			logger.Warn("languages.indepth: repository failed",
				logged, "stage", stage, "elapsed", elapsed,
				"finished", finished, "repositories", len(repos), "err", err)
		} else {
			analyzed = append(analyzed, name)
			logger.Debug("languages.indepth: repository analyzed",
				logged, "elapsed", elapsed,
				"finished", finished, "repositories", len(repos))
		}
		if finished%progressStep == 0 && finished < len(repos) {
			logger.Info("languages.indepth: progress",
				"finished", finished, "repositories", len(repos),
				"analyzed", len(analyzed), "failed", len(errs),
				"elapsed", time.Since(start).Round(time.Second))
		}
	}

	var group errgroup.Group
	group.SetLimit(in.concurrency)

	for _, target := range targets {
		repo := target.repo
		group.Go(func() error {
			// The overall timeout stops new repositories from starting.
			// One already started runs on under its own timeout instead
			// of being cut off, so the work done on it is not lost.
			if overall.Err() != nil {
				return nil
			}
			repoStart := time.Now()

			tmp, err := os.MkdirTemp("", "metrics-indepth-")
			if err != nil {
				mu.Lock()
				finish(repo, "mkdir", repoStart, err)
				mu.Unlock()
				return nil
			}
			defer func() {
				if rerr := os.RemoveAll(tmp); rerr != nil {
					logger.Warn("languages.indepth: temporary clone not removed",
						"repository", repo.NameWithOwner, "dir", tmp, "err", rerr)
				}
			}()

			// The repository timeout bounds the clone too, which upstream
			// leaves unbounded, so a stalled clone cannot hold its worker
			// for the rest of the run. A timeout of 0 disables it, as
			// upstream.
			cloneCtx, cancel := ctx, context.CancelFunc(func() {})
			if in.timeoutRepo > 0 {
				cloneCtx, cancel = context.WithTimeout(ctx, in.timeoutRepo)
			}
			defer cancel()

			cloneURL := target.cloneURL
			if cloneURL == "" {
				cloneURL = repoCloneURL(repo)
			}
			// A private repository is named by its alias; the provider
			// recorded where to clone it.
			if privateURL := pc.Data.PrivateRepos().CloneURL(repo.NameWithOwner); privateURL != "" {
				cloneURL = privateURL
			}
			cloneDir, err := cln.Clone(cloneCtx, tmp, cloneURL, target.commits != "")
			if err != nil {
				mu.Lock()
				finish(repo, "clone", repoStart, err)
				mu.Unlock()
				return nil
			}

			analysis := repositoryAnalysis{authoring: authoring, commits: target.commits, timeout: in.timeoutRepo, now: clock}
			langs, cut, err := analyzeRepository(ctx, cloneDir, analysis, logger.With("repository", repo.NameWithOwner))
			if err != nil {
				mu.Lock()
				finish(repo, "analyze", repoStart, err)
				mu.Unlock()
				return nil
			}

			mu.Lock()
			if cut {
				partial = append(partial, repo.NameWithOwner)
			}
			perRepo[repo.NameWithOwner] = langs
			for lang, n := range langs.Bytes {
				bytesSum[lang] += n
			}
			for lang, n := range langs.Lines {
				linesSum[lang] += n
			}
			missed.Bytes += langs.Missed.Bytes
			missed.Lines += langs.Missed.Lines
			finish(repo, "", repoStart, nil)
			mu.Unlock()
			return nil
		})
	}

	_ = group.Wait()

	// Repositories not started before the overall timeout, or before
	// the caller canceled, are in neither analyzed nor errs; report them
	// so the output and the log show the analysis was cut short.
	done, failed := logger.Info, len(errs)
	if notStarted := len(repos) - finished; notStarted > 0 {
		done = logger.Warn
		reason := fmt.Sprintf("analysis timeout (%v) reached", in.timeoutTotal)
		if cause := context.Cause(ctx); cause != nil {
			reason = cause.Error()
		}
		errs = append(errs, fmt.Sprintf("%d of %d repositories not analyzed: %s",
			notStarted, len(repos), reason))
	}
	done("languages.indepth: finished",
		"repositories", len(repos), "analyzed", len(analyzed), "failed", failed,
		"not_started", len(repos)-finished, "elapsed", time.Since(start).Round(time.Second))

	sort.Strings(analyzed)
	sort.Strings(partial)
	if perRepo == nil {
		perRepo = map[string]LanguageBytes{}
	}
	langIn := parseInputs(pc.Inputs)
	ranked := map[string]int64{}
	for lang, n := range bytesSum {
		if categoryAllowed(lang, in.categories) {
			ranked[lang] = n
		}
	}
	favorites, other := rankIndepth(aliasTotals(ranked, langIn.aliases), missed, repos, langIn)
	bytesSum = aliasTotals(bytesSum, langIn.aliases)
	linesSum = aliasTotals(linesSum, langIn.aliases)
	return &IndepthResult{
		Repositories: perRepo,
		Total:        LanguageBytes{Bytes: bytesSum, Lines: linesSum, Missed: missed},
		Favorites:    favorites,
		Other:        other,
		Analyzed:     analyzed,
		Partial:      partial,
		Errors:       errs,
	}, nil
}

// aliasTotals folds per-language totals under their aliased names.
func aliasTotals(in map[string]int64, aliases map[string]string) map[string]int64 {
	out := make(map[string]int64, len(in))
	for name, n := range in {
		out[canonicalLanguage(name, aliases)] += n
	}
	return out
}

// rankIndepth ranks the indepth byte totals as upstream does when
// indepth is on: the largest languages up to the limit, then, with
// plugin_languages_other, an "Other" holding the missed bytes, which
// takes the last place when the limit is reached and adds that
// language's bytes. Languages past the limit are not shown, and each
// share is of the bytes shown. Colors come from the repositories'
// GraphQL language edges since the linguist walk carries none.
func rankIndepth(totals map[string]int64, missed Missed, repos []plugins.Repository, in inputs) ([]plugins.LanguageStat, plugins.LanguageStat) {
	colors := map[string]string{}
	for _, repo := range repos {
		for _, lang := range repo.Languages {
			name := canonicalLanguage(lang.Name, in.aliases)
			if _, ok := colors[name]; !ok && lang.Color != "" {
				colors[name] = lang.Color
			}
		}
	}
	accs := map[string]*acc{}
	for name, n := range totals {
		if _, drop := in.ignored[name]; drop || name == "" {
			continue
		}
		color := colors[name]
		if override, ok := in.colors[name]; ok {
			color = override
		}
		accs[name] = &acc{size: int(n), color: color}
	}
	favorites, _, _ := rankLanguages(accs, in)
	other := plugins.LanguageStat{Name: "Other", Color: "#cccccc"}
	if in.other && missed.Bytes > 0 {
		other.Size = int(missed.Bytes)
		if count := len(favorites); count > 0 && count == in.limit {
			other.Size += favorites[count-1].Size
			favorites = favorites[:count-1]
		}
	}
	shown := other.Size
	for _, stat := range favorites {
		shown += stat.Size
	}
	if shown > 0 {
		for index := range favorites {
			favorites[index].Value = float64(favorites[index].Size) / float64(shown)
		}
		other.Value = float64(other.Size) / float64(shown)
	}
	return favorites, other
}

// largeFileSize is the size above which a file's language is taken
// from its extension, without content detection.
const largeFileSize = 1 << 20

// binarySniffSize is how much of a file git reads to decide it is
// binary: one holding a NUL byte there has no line diff.
const binarySniffSize = 8000

// diffTimeout bounds the line diff of one modified file. Past it the
// rest of the file is counted as replaced, which overcounts that one
// file instead of stalling the repository.
const diffTimeout = 10 * time.Second

// repositoryAnalysis says which commits analyzeRepository counts and
// for how long.
type repositoryAnalysis struct {
	// authoring identifies the user's commits (see authoredBy).
	authoring []string
	// commits, when set, keeps only the commits of a git rev-list range
	// (see commitRange).
	commits string
	// timeout, when over 0, stops the analysis before its next commit
	// once it has run longer, as upstream's repository timeout does.
	timeout time.Duration
	// now reads the clock; nil is time.Now.
	now func() time.Time
}

// analyzeRepository returns the language byte and line totals of the
// lines added by the user's own commits in the clone at dir, as
// upstream's indepth analyzer counts them. A commit is the user's when
// it is not a merge and its author or message contains one of
// analysis.authoring (see authoredBy); with analysis.commits it must
// also be in that range. Each commit is diffed against its parent, and
// only added lines count (see countAdded). A path's language is detected
// once, at the newest selected commit that changes it, and vendored,
// documentation, generated and unrecognized files go to langs.Missed. A
// blob it cannot read is skipped with a warning on logger, as is a
// commit it cannot diff.
//
// Once the commits are selected, analysis.timeout starts: when it is
// reached, the commits not yet analyzed are left out, the totals of
// those done are returned and partial is true.
func analyzeRepository(ctx context.Context, dir string, analysis repositoryAnalysis, logger *slog.Logger) (langs LanguageBytes, partial bool, err error) {
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		return LanguageBytes{}, false, fmt.Errorf("open repo: %w", err)
	}
	headRef, err := repo.Head()
	if err != nil {
		return LanguageBytes{}, false, fmt.Errorf("head: %w", err)
	}
	var inRange map[plumbing.Hash]struct{}
	if analysis.commits != "" {
		if inRange, err = commitRange(repo, headRef.Hash(), analysis.commits); err != nil {
			return LanguageBytes{}, false, fmt.Errorf("commits %q: %w", analysis.commits, err)
		}
	}
	history, err := repo.Log(&gogit.LogOptions{From: headRef.Hash(), Order: gogit.LogOrderCommitterTime})
	if err != nil {
		return LanguageBytes{}, false, fmt.Errorf("log: %w", err)
	}
	var selected []*object.Commit
	err = history.ForEach(func(commit *object.Commit) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if !authoredBy(commit, analysis.authoring) {
			return nil
		}
		if _, ok := inRange[commit.Hash]; inRange != nil && !ok {
			return nil
		}
		selected = append(selected, commit)
		return nil
	})
	if err != nil {
		return LanguageBytes{}, false, fmt.Errorf("log: %w", err)
	}
	logger.Debug("languages.indepth: commits selected", "commits", len(selected))

	now := analysis.now
	if now == nil {
		now = time.Now
	}
	start := now()
	langs = LanguageBytes{Bytes: map[string]int64{}, Lines: map[string]int64{}}
	pathLanguages := map[string]string{}
	for done, commit := range selected {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return LanguageBytes{}, false, ctxErr
		}
		if elapsed := now().Sub(start); analysis.timeout > 0 && elapsed > analysis.timeout {
			logger.Warn("languages.indepth: repository timeout reached, remaining commits not analyzed",
				"timeout", analysis.timeout, "analyzed", done, "commits", len(selected))
			return langs, true, nil
		}
		if commitErr := analyzeCommit(ctx, commit, pathLanguages, &langs, logger); commitErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return LanguageBytes{}, false, ctxErr
			}
			logger.Warn("languages.indepth: commit skipped", "commit", commit.Hash.String(), "err", commitErr)
		}
	}
	return langs, false, nil
}

// commitRange returns the commits `git rev-list --boundary <spec>` lists
// in repo, as upstream keeps only those of a custom repository's
// :commits range. spec holds revisions separated by spaces: rev (its
// ancestry), ^rev (excluding its ancestry), rev1..rev2 (^rev1 rev2) and
// rev1...rev2 (both, excluding their merge bases); an empty side of ..
// or ... is HEAD, at head. The boundary commits, those excluded whose
// child is listed, are returned too, as upstream's pattern picks them
// out of rev-list's output.
func commitRange(repo *gogit.Repository, head plumbing.Hash, spec string) (map[plumbing.Hash]struct{}, error) {
	resolve := func(revision string) (*object.Commit, error) {
		if revision == "" {
			return repo.CommitObject(head)
		}
		hash, err := repo.ResolveRevision(plumbing.Revision(revision))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", revision, err)
		}
		return repo.CommitObject(*hash)
	}
	var included, excluded []*object.Commit
	for _, field := range strings.Fields(spec) {
		if from, to, symmetric := strings.Cut(field, "..."); symmetric {
			left, err := resolve(from)
			if err != nil {
				return nil, err
			}
			right, err := resolve(to)
			if err != nil {
				return nil, err
			}
			bases, err := left.MergeBase(right)
			if err != nil {
				return nil, fmt.Errorf("merge base of %s: %w", field, err)
			}
			included = append(included, left, right)
			excluded = append(excluded, bases...)
			continue
		}
		if from, to, isRange := strings.Cut(field, ".."); isRange {
			left, err := resolve(from)
			if err != nil {
				return nil, err
			}
			right, err := resolve(to)
			if err != nil {
				return nil, err
			}
			included = append(included, right)
			excluded = append(excluded, left)
			continue
		}
		negated := strings.HasPrefix(field, "^")
		commit, err := resolve(strings.TrimPrefix(field, "^"))
		if err != nil {
			return nil, err
		}
		if negated {
			excluded = append(excluded, commit)
		} else {
			included = append(included, commit)
		}
	}
	if len(included) == 0 {
		return nil, errors.New("no revision to list")
	}
	hidden := map[plumbing.Hash]bool{}
	for _, commit := range excluded {
		if err := object.NewCommitPreorderIter(commit, hidden, nil).ForEach(func(ancestor *object.Commit) error {
			hidden[ancestor.Hash] = true
			return nil
		}); err != nil {
			return nil, fmt.Errorf("excluded history: %w", err)
		}
	}
	listed := map[plumbing.Hash]struct{}{}
	// stop ends each walk at the hidden commits and those already listed.
	stop := maps.Clone(hidden)
	for _, commit := range included {
		if stop[commit.Hash] {
			continue
		}
		if err := object.NewCommitPreorderIter(commit, stop, nil).ForEach(func(ancestor *object.Commit) error {
			stop[ancestor.Hash] = true
			listed[ancestor.Hash] = struct{}{}
			for _, parent := range ancestor.ParentHashes {
				if hidden[parent] {
					listed[parent] = struct{}{}
				}
			}
			return nil
		}); err != nil {
			return nil, fmt.Errorf("history: %w", err)
		}
	}
	return listed, nil
}

// authoredBy reports whether upstream's `git log --no-merges
// --regexp-ignore-case` with `--author` or `--grep` selects commit for
// one of authoring: it is not a merge, and its author ("Name <email>")
// or its message contains the identifier, case ignored. authoring is
// lowercased, as pluginutil.ReadCommitsAuthoring returns it.
func authoredBy(commit *object.Commit, authoring []string) bool {
	if commit.NumParents() > 1 {
		return false
	}
	author := strings.ToLower(commit.Author.Name + " <" + commit.Author.Email + ">")
	message := strings.ToLower(commit.Message)
	for _, identifier := range authoring {
		if strings.Contains(author, identifier) || strings.Contains(message, identifier) {
			return true
		}
	}
	return false
}

// analyzeCommit adds the lines commit adds to langs, by the language of
// each path. pathLanguages caches each path's language across commits;
// "" marks a path whose lines are missed.
func analyzeCommit(ctx context.Context, commit *object.Commit, pathLanguages map[string]string, langs *LanguageBytes, logger *slog.Logger) error {
	tree, err := commit.Tree()
	if err != nil {
		return fmt.Errorf("tree: %w", err)
	}
	// A root commit is diffed against an empty tree, and so is the
	// oldest commit of a shallow clone, whose parent is not there.
	var parentTree *object.Tree
	if commit.NumParents() == 1 {
		parent, parentErr := commit.Parent(0)
		switch {
		case errors.Is(parentErr, plumbing.ErrObjectNotFound):
		case parentErr != nil:
			return fmt.Errorf("parent: %w", parentErr)
		default:
			if parentTree, err = parent.Tree(); err != nil {
				return fmt.Errorf("parent tree: %w", err)
			}
		}
	}
	changes, err := object.DiffTreeWithOptions(ctx, parentTree, tree, object.DefaultDiffTreeOptions)
	if err != nil {
		return fmt.Errorf("diff: %w", err)
	}
	for _, change := range changes {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		analyzeChange(change, pathLanguages, langs, logger)
	}
	return nil
}

// analyzeChange adds the lines one changed file adds to langs. A blob it
// cannot read is logged by hash, as a private repository's file paths
// can say what it holds.
func analyzeChange(change *object.Change, pathLanguages map[string]string, langs *LanguageBytes, logger *slog.Logger) {
	// change.To.Name is the full path; a File's Name is only its base.
	path := change.To.Name
	from, to, err := change.Files()
	if err != nil {
		logger.Warn("languages.indepth: unreadable blob skipped", "blob", change.To.TreeEntry.Hash.String(), "err", err)
		return
	}
	// A deleted file adds nothing, and a submodule has no file.
	if to == nil {
		return
	}
	added, err := to.Contents()
	if err != nil {
		logger.Warn("languages.indepth: unreadable blob skipped", "blob", to.Hash.String(), "err", err)
		return
	}
	previous := ""
	if from != nil {
		if previous, err = from.Contents(); err != nil {
			logger.Warn("languages.indepth: unreadable blob skipped", "blob", from.Hash.String(), "err", err)
			return
		}
	}
	if isBinary(added) || isBinary(previous) {
		return
	}
	lang, cached := pathLanguages[path]
	if !cached {
		lang = detectLanguage(path, added)
		pathLanguages[path] = lang
	}
	if previous != "" {
		added = addedLines(previous, added)
	}
	addedBytes, addedCount := countAdded(added)
	if lang == "" {
		langs.Missed.Bytes += addedBytes
		langs.Missed.Lines += addedCount
		return
	}
	langs.Bytes[lang] += addedBytes
	langs.Lines[lang] += addedCount
}

// isBinary reports whether git would treat content as binary.
func isBinary(content string) bool {
	return strings.IndexByte(content[:min(len(content), binarySniffSize)], 0) >= 0
}

// detectLanguage returns the language of the file at path holding
// content, or "" for a vendored, documentation, generated or
// unrecognized file, which upstream's linguist-js does not place either. A file
// over largeFileSize takes its extension's language, and whether it is
// generated is judged by its path.
func detectLanguage(path, content string) string {
	if enry.IsVendor(path) || enry.IsDocumentation(path) {
		return ""
	}
	if len(content) > largeFileSize {
		if enry.IsGenerated(path, nil) {
			return ""
		}
		lang, _ := enry.GetLanguageByExtension(path)
		return lang
	}
	if enry.IsGenerated(path, []byte(content)) {
		return ""
	}
	return enry.GetLanguage(filepath.Base(path), []byte(content))
}

// addedLines returns the lines of current that a line diff from
// previous marks as inserted, each ending in a newline but perhaps the
// file's last.
func addedLines(previous, current string) string {
	var added strings.Builder
	for _, edit := range diff.DoWithTimeout(previous, current, diffTimeout) {
		if edit.Type == diffmatchpatch.DiffInsert {
			added.WriteString(edit.Text)
		}
	}
	return added.String()
}

// countAdded measures added lines as upstream reads them from `git log
// --patch`: a line's leading whitespace is stripped and its UTF-8 bytes
// counted, and an empty line is not counted. Upstream's pattern keeps
// the last character of a line that is all whitespace, so such a line
// counts with that one character.
func countAdded(added string) (addedBytes, addedCount int64) {
	for line := range strings.SplitSeq(added, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		content := strings.TrimLeftFunc(line, unicode.IsSpace)
		if content == "" {
			_, size := utf8.DecodeLastRuneInString(line)
			content = line[len(line)-size:]
		}
		addedBytes += int64(len(content))
		addedCount++
	}
	return addedBytes, addedCount
}

// repoCloneURL returns the HTTPS clone URL the indepth path uses for
// PlainCloneContext. Falls back to the upstream `URL` when present.
func repoCloneURL(r plugins.Repository) string {
	if r.URL != "" {
		// GitHub: `https://github.com/owner/name` → `.git`.
		if strings.HasSuffix(r.URL, ".git") {
			return r.URL
		}
		return r.URL + ".git"
	}
	return "https://github.com/" + r.NameWithOwner + ".git"
}

func parseIndepthInputs(in map[string]any) indepthInputs {
	out := indepthInputs{
		timeoutRepo:  7*time.Minute + 30*time.Second,
		timeoutTotal: 15 * time.Minute,
		concurrency:  4,
		categories:   map[string]struct{}{"markup": {}, "programming": {}},
	}
	if cats := pluginutil.ReadCSV(in, "plugin_languages_categories"); len(cats) > 0 {
		out.categories = map[string]struct{}{}
		for _, c := range cats {
			out.categories[strings.ToLower(c)] = struct{}{}
		}
	}
	if v, ok := in["plugin_languages_analysis_timeout_repositories"]; ok {
		if d, ok := parseDurationLoose(v); ok {
			out.timeoutRepo = d
		}
	}
	if v, ok := in["plugin_languages_analysis_timeout"]; ok {
		if d, ok := parseDurationLoose(v); ok {
			out.timeoutTotal = d
		}
	}
	return out
}

// parseDurationLoose accepts numeric (seconds), strings like "30s",
// "5min", "7.5min" — the upstream input shape used in metadata.yml.
func parseDurationLoose(v any) (time.Duration, bool) {
	switch x := v.(type) {
	case time.Duration:
		return x, true
	case int:
		return time.Duration(x) * time.Second, true
	case int64:
		return time.Duration(x) * time.Second, true
	case float64:
		return time.Duration(x * float64(time.Second)), true
	case string:
		s := strings.TrimSpace(x)
		// Translate upstream's "min" suffix to Go's "m".
		s = strings.ReplaceAll(s, "min", "m")
		if d, err := time.ParseDuration(s); err == nil {
			return d, true
		}
	}
	return 0, false
}

// pickIndepthCloner returns the test-injected cloner if present,
// otherwise the production gitCloner.
func pickIndepthCloner(in map[string]any) IndepthCloner {
	if v, ok := in[IndepthClonerKey]; ok {
		if c, ok := v.(IndepthCloner); ok {
			return c
		}
	}
	return gitCloner{}
}
