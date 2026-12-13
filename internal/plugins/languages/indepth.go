// Package languages — indepth.go implements the "languages.indepth"
// sub-mode of the M4 languages plugin. It walks
// base.Computed.RepositoryList, shallow clones each repo with go-git,
// runs go-enry against every blob in HEAD's tree, and aggregates byte
// counts per language across all repos.
//
// Like recent.go, the runtime is unconditionally compiled — only the
// fixture-heavy tests sit behind //go:build heavy.
package languages

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"golang.org/x/sync/errgroup"

	enry "github.com/go-enry/go-enry/v2"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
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
	Errors    []string               `json:"errors,omitempty"`
	// AnalyzedCount counts every analyzed repository, including the
	// private ones Analyzed leaves out unless repositories_private is
	// show, for the card's "N analyzed repositories".
	AnalyzedCount int `json:"-"`
}

// IsSkipped lets the classic dispatcher detect the skipped path.
func (r *IndepthResult) IsSkipped() bool { return r != nil && r.Skipped }

// LanguageBytes carries per-language byte and line totals.
type LanguageBytes struct {
	Bytes map[string]int64 `json:"bytes"`
	Lines map[string]int64 `json:"lines,omitempty"`
}

// IndepthCloner abstracts the shallow-clone step so tests can substitute
// a local-filesystem fixture without going through a real git server.
// Production code never sees this interface; only the heavy test file
// injects a custom implementation via IndepthClonerKey.
type IndepthCloner interface {
	Clone(ctx context.Context, dst, url string) (string, error)
}

// gitCloner is the production cloner backed by go-git PlainCloneContext.
type gitCloner struct{}

// Clone makes a bare clone: analyzeRepository reads the HEAD tree from
// the object store, so writing a working tree would be wasted I/O. It
// also means no path is ever written, so names a filesystem would
// refuse (aux.rs, docs/con.rst, which go-git rejects on every OS) do
// not fail the clone.
func (gitCloner) Clone(ctx context.Context, dst, url string) (string, error) {
	_, err := gogit.PlainCloneContext(ctx, dst, true, &gogit.CloneOptions{
		URL:               url,
		Depth:             1,
		SingleBranch:      true,
		ShallowSubmodules: true,
		NoCheckout:        true,
		Progress:          io.Discard,
	})
	if err != nil {
		return "", err
	}
	return dst, nil
}

// IndepthClonerKey is the inputs map key tests use to inject a custom
// IndepthCloner. The key is intentionally exported-only-for-tests; the
// dotted-leading-underscore shape keeps it from colliding with the
// user-facing `plugin_languages_*` input namespace.
const IndepthClonerKey = "_test_languages_indepth_cloner"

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
	repos := resolveRepositoryList(ctx, pc)
	if len(repos) == 0 {
		return &IndepthResult{
			Repositories: map[string]LanguageBytes{},
			Total:        LanguageBytes{Bytes: map[string]int64{}, Lines: map[string]int64{}},
			Analyzed:     []string{},
		}, nil
	}

	cln := pickIndepthCloner(pc.Inputs)
	hidePrivate := pluginutil.HidePrivate(pc.Inputs)

	overall, overallCancel := context.WithTimeout(ctx, in.timeoutTotal)
	defer overallCancel()

	logger := pc.Logger
	if logger == nil {
		logger = slog.Default()
	}
	start := time.Now()
	logger.Info("languages.indepth: analyzing repositories",
		"repositories", len(repos), "concurrency", in.concurrency,
		"timeout_repository", in.timeoutRepo, "timeout_total", in.timeoutTotal)

	var (
		mu       sync.Mutex
		bytesSum = map[string]int64{}
		linesSum = map[string]int64{}
		perRepo  = map[string]LanguageBytes{}
		errs     []string
		analyzed []string
		count    int
		finished int
	)
	// Progress is logged at Info every progressStep finished
	// repositories (about every 5%), so a long run shows it is moving.
	progressStep := max(len(repos)/20, 1)
	// finish records one repository's outcome and logs it, without the
	// repository's name or clone URL. hideName keeps the name out of
	// the output too. err is nil on success. It must be called with mu
	// held.
	finish := func(repo plugins.Repository, hideName bool, stage string, repoStart time.Time, err error) {
		finished++
		name := repo.NameWithOwner
		elapsed := time.Since(repoStart).Round(time.Millisecond)
		if err != nil {
			msg := fmt.Sprintf("%s: %s: %v", name, stage, err)
			if hideName {
				msg = pluginutil.RedactRepoName(msg, name)
			}
			errs = append(errs, msg)
			logger.Warn("languages.indepth: repository failed",
				"stage", stage, "elapsed", elapsed,
				"finished", finished, "repositories", len(repos),
				"err", errForLog(repo, err))
		} else {
			count++
			if !hideName {
				analyzed = append(analyzed, name)
			}
			logger.Debug("languages.indepth: repository analyzed",
				"elapsed", elapsed,
				"finished", finished, "repositories", len(repos))
		}
		if finished%progressStep == 0 && finished < len(repos) {
			logger.Info("languages.indepth: progress",
				"finished", finished, "repositories", len(repos),
				"analyzed", count, "failed", len(errs),
				"elapsed", time.Since(start).Round(time.Second))
		}
	}

	var group errgroup.Group
	group.SetLimit(in.concurrency)

	for _, repo := range repos {
		repo := repo
		hideName := hidePrivate && repo.IsPrivate()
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
				finish(repo, hideName, "mkdir", repoStart, err)
				mu.Unlock()
				return nil
			}
			defer func() {
				if rerr := os.RemoveAll(tmp); rerr != nil {
					logger.Warn("languages.indepth: temporary clone not removed",
						"dir", tmp, "err", rerr)
				}
			}()

			// A repository timeout of 0 disables it, as upstream.
			repoCtx, cancel := ctx, context.CancelFunc(func() {})
			if in.timeoutRepo > 0 {
				repoCtx, cancel = context.WithTimeout(ctx, in.timeoutRepo)
			}
			defer cancel()

			cloneURL := repoCloneURL(repo)
			cloneDir, err := cln.Clone(repoCtx, tmp, cloneURL)
			if err != nil {
				mu.Lock()
				finish(repo, hideName, "clone", repoStart, err)
				mu.Unlock()
				return nil
			}

			langs, err := analyzeRepository(repoCtx, cloneDir, logger)
			if err != nil {
				mu.Lock()
				finish(repo, hideName, "analyze", repoStart, err)
				mu.Unlock()
				return nil
			}

			mu.Lock()
			if !hideName {
				perRepo[repo.NameWithOwner] = langs
			}
			for lang, n := range langs.Bytes {
				bytesSum[lang] += n
			}
			for lang, n := range langs.Lines {
				linesSum[lang] += n
			}
			finish(repo, hideName, "", repoStart, nil)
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
		"repositories", len(repos), "analyzed", count, "failed", failed,
		"not_started", len(repos)-finished, "elapsed", time.Since(start).Round(time.Second))

	sort.Strings(analyzed)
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
	favorites, other := rankIndepth(aliasTotals(ranked, langIn.aliases), repos, langIn)
	bytesSum = aliasTotals(bytesSum, langIn.aliases)
	linesSum = aliasTotals(linesSum, langIn.aliases)
	return &IndepthResult{
		Repositories:  perRepo,
		Total:         LanguageBytes{Bytes: bytesSum, Lines: linesSum},
		Favorites:     favorites,
		Other:         other,
		Analyzed:      analyzed,
		Errors:        errs,
		AnalyzedCount: count,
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

// rankIndepth ranks the indepth byte totals exactly like the standard
// aggregation (rankLanguages). Colors come from the repositories'
// GraphQL language edges since the linguist walk carries none.
func rankIndepth(totals map[string]int64, repos []plugins.Repository, in inputs) ([]plugins.LanguageStat, plugins.LanguageStat) {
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
	favorites, other, _ := rankLanguages(accs, in)
	return favorites, other
}

// largeFileSize is the size above which analyzeRepository counts a
// file's bytes under the language of its extension, without reading it
// for content detection or lines.
const largeFileSize = 1 << 20

// analyzeRepository walks HEAD's tree of the given clone directory and
// returns language byte and line totals computed via go-enry over each
// blob. A blob it cannot read is skipped with a warning on logger, and
// one warning tells how many large files were counted by extension.
func analyzeRepository(ctx context.Context, dir string, logger *slog.Logger) (LanguageBytes, error) {
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		return LanguageBytes{}, fmt.Errorf("open repo: %w", err)
	}
	headRef, err := repo.Head()
	if err != nil {
		return LanguageBytes{}, fmt.Errorf("head: %w", err)
	}
	commit, err := repo.CommitObject(headRef.Hash())
	if err != nil {
		return LanguageBytes{}, fmt.Errorf("commit: %w", err)
	}
	tree, err := commit.Tree()
	if err != nil {
		return LanguageBytes{}, fmt.Errorf("tree: %w", err)
	}

	langs := LanguageBytes{Bytes: map[string]int64{}, Lines: map[string]int64{}}
	largeFiles, largeBytes := 0, int64(0)
	err = tree.Files().ForEach(func(f *object.File) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		// Skip enormous files; go-enry filename mode handles most
		// signals cheaply, but reading multi-MB blobs into memory is
		// wasted work.
		if f.Size > largeFileSize {
			largeFiles++
			largeBytes += f.Size
			lang, _ := enry.GetLanguageByExtension(f.Name)
			if lang != "" {
				langs.Bytes[lang] += f.Size
			}
			return nil
		}
		content, readErr := f.Contents()
		if readErr != nil {
			// Unreadable blob (corrupt object, etc.) → skip this file
			// but keep walking. The other blobs in the tree still
			// contribute to the per-language totals. The blob is logged
			// by hash, as a private repository's file paths can say
			// what it holds.
			logger.Warn("languages.indepth: unreadable blob skipped", "blob", f.Hash.String(), "err", readErr)
			return nil
		}
		lang := enry.GetLanguage(filepath.Base(f.Name), []byte(content))
		if lang == "" {
			return nil
		}
		langs.Bytes[lang] += int64(len(content))
		langs.Lines[lang] += countLines(content)
		return nil
	})
	if err != nil {
		return LanguageBytes{}, err
	}
	// Once per repository, so one with many large files is not noisy.
	if largeFiles > 0 {
		logger.Warn("languages.indepth: large files counted by extension only, without lines",
			"files", largeFiles, "bytes", largeBytes, "size_over", largeFileSize)
	}
	return langs, nil
}

func countLines(content string) int64 {
	if content == "" {
		return 0
	}
	n := int64(bytes.Count([]byte(content), []byte{'\n'}))
	if !strings.HasSuffix(content, "\n") {
		n++
	}
	return n
}

// errForLog returns err for a log record about repo. The log is as
// public as the workflow run, so repo's name and clone URL, which an
// error often quotes, are replaced by <repository>. A *url.Error is
// given as its operation and cause.
func errForLog(repo plugins.Repository, err error) string {
	msg := err.Error()
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		msg = urlErr.Op + ": " + urlErr.Err.Error()
	}
	return strings.NewReplacer(
		repoCloneURL(repo), "<repository>",
		repo.NameWithOwner, "<repository>",
	).Replace(msg)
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
