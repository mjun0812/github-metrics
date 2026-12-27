// Package releases owns the "releases" plugin: the downloads of the
// assets attached to the GitHub releases of the account's repositories.
package releases

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// Name is the canonical plugin slug.
const Name = "releases"

// Plugin is the singleton registered with the global plugin registry.
var Plugin plugins.Plugin = &releasesPlugin{}

func init() {
	plugins.Register(Plugin)
}

type releasesPlugin struct{}

func (p *releasesPlugin) Name() string { return Name }

// Result is the JSON payload published under data.Plugins["releases"].
type Result struct {
	Skipped       bool   `json:"skipped,omitempty"`
	SkippedReason string `json:"-"`
	Mode          string `json:"mode,omitempty"`
	// Total covers every repository, including those Repositories
	// leaves out.
	Total Totals `json:"total"`
	// Repositories lists the repositories that may be named and have at
	// least one download, most downloaded first.
	Repositories []RepositoryDownloads `json:"repositories"`
	// Months holds the last chartMonths months, oldest first.
	Months []MonthDownloads `json:"months"`
}

// IsSkipped lets the classic dispatcher detect the skipped path.
func (r *Result) IsSkipped() bool { return r != nil && r.Skipped }

// Totals are the figures of all the counted repositories together.
type Totals struct {
	Downloads int `json:"downloads"`
	Releases  int `json:"releases"`
	// Repositories counts the repositories with at least one release.
	Repositories int `json:"repositories"`
}

// RepositoryDownloads is one repository's row.
type RepositoryDownloads struct {
	Name      string `json:"name"`
	Releases  int    `json:"releases"`
	Downloads int    `json:"downloads"`
	// Latest is the tag of the most recently published release.
	Latest string `json:"latest"`
}

// MonthDownloads is one month of the charts. GitHub reports only the
// downloads an asset has had so far, with no history, so a month holds
// the downloads of the releases published in it, whenever they happened.
type MonthDownloads struct {
	// Month is the first day of the month, UTC.
	Month     time.Time `json:"month"`
	Downloads int       `json:"downloads"`
	// Total is the downloads of every release published up to the end
	// of the month.
	Total int `json:"total"`
}

const (
	// chartMonths is the number of months the charts cover, ending with
	// the current one.
	chartMonths = 12
	// fetchConcurrency is how many repositories are read at once.
	fetchConcurrency = 8
)

// Run reads the releases of every repository GitHub counts one in and
// adds up their asset downloads. One failed repository skips the whole
// section, as a total missing a repository would read as the account's.
func (p *releasesPlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	result := &Result{
		Mode:         plugins.AggregationMode(pc.Data),
		Repositories: []RepositoryDownloads{},
		Months:       []MonthDownloads{},
	}
	if !pluginutil.TruthyInput(pc.Inputs, "plugin_releases") {
		result.Skipped = true
		result.SkippedReason = plugins.SkipReasonDisabled
		return result, nil
	}
	repos, err := pc.Provider.Repositories(ctx)
	if err != nil {
		result.Skipped = true
		result.SkippedReason = "repository list unavailable"
		pc.Data.AppendError(xerrors.NewRetryableError(fmt.Errorf("%s: %w", Name, err)))
		return result, nil
	}

	// Each goroutine fills only its own repository's slot.
	fetched := make([][]release, len(repos))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(fetchConcurrency)
	for idx, repo := range repos {
		if repo.Releases == 0 {
			continue
		}
		group.Go(func() error {
			var fetchErr error
			fetched[idx], fetchErr = fetchReleases(groupCtx, pc.REST, repo)
			return fetchErr
		})
	}
	if err := group.Wait(); err != nil {
		result.Skipped = true
		result.SkippedReason = "REST fetch failed"
		pc.Data.AppendError(xerrors.NewRetryableError(fmt.Errorf("%s: %w", Name, err)))
		return result, nil
	}

	now := pc.Now().UTC()
	firstMonth := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1-chartMonths, 0)
	monthly := make([]int, chartMonths)
	hidePrivate := pluginutil.HidePrivate(pc.Inputs)
	for idx, repo := range repos {
		if len(fetched[idx]) == 0 {
			continue
		}
		row := RepositoryDownloads{Name: repo.NameWithOwner, Releases: len(fetched[idx])}
		var latest time.Time
		for _, rel := range fetched[idx] {
			row.Downloads += rel.downloads
			if rel.published.After(latest) {
				latest, row.Latest = rel.published, rel.tag
			}
			published := rel.published.UTC()
			month := (published.Year()-firstMonth.Year())*12 + int(published.Month()) - int(firstMonth.Month())
			// A release dated past the current month, by a clock running
			// behind GitHub's, counts in the current one.
			if month = min(month, chartMonths-1); month >= 0 {
				monthly[month] += rel.downloads
			}
		}
		result.Total.Downloads += row.Downloads
		result.Total.Releases += row.Releases
		result.Total.Repositories++
		if row.Downloads > 0 && repo.Hidden == nil && (!hidePrivate || !repo.IsPrivate()) {
			result.Repositories = append(result.Repositories, row)
		}
	}
	slices.SortFunc(result.Repositories, func(a, b RepositoryDownloads) int {
		return cmp.Or(cmp.Compare(b.Downloads, a.Downloads), cmp.Compare(a.Name, b.Name))
	})

	// The releases published before the first month only raise the totals.
	total := result.Total.Downloads
	for _, downloads := range monthly {
		total -= downloads
	}
	for idx, downloads := range monthly {
		total += downloads
		result.Months = append(result.Months, MonthDownloads{
			Month:     firstMonth.AddDate(0, idx, 0),
			Downloads: downloads,
			Total:     total,
		})
	}
	return result, nil
}

// release is one published release.
type release struct {
	tag       string
	published time.Time
	// downloads adds up the release's assets.
	downloads int
}

// releasesPerPage is the REST page size, GitHub's largest.
const releasesPerPage = 100

// fetchReleases returns every published release of repo from the REST
// API, which lists all the assets of each release with their download
// counts. The GraphQL API is not used: on a repository with hundreds of
// assets per release it runs into GitHub's resource limits and answers
// with part of the counts missing. Drafts are left out, as they are not
// published. A repository whose name is hidden is read by its ID, and
// its errors are worded as hidden.Error does.
func fetchReleases(ctx context.Context, rest *githubapi.REST, repo plugins.Repository) ([]release, error) {
	repoPath := "/repos/" + repo.NameWithOwner
	wrap := func(err error) error { return err }
	if repo.Hidden != nil {
		repoPath = repo.Hidden.RESTPath()
		wrap = func(err error) error { return repo.Hidden.Error(err) }
	}
	var out []release
	for page := 1; ; page++ {
		path := fmt.Sprintf("%s/releases?per_page=%d&page=%d", repoPath, releasesPerPage, page)
		body, resp, err := rest.Get(ctx, path, nil)
		if err != nil {
			return nil, wrap(err)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, wrap(fmt.Errorf("GET %s: status %d", path, resp.StatusCode))
		}
		var entries []struct {
			TagName     string    `json:"tag_name"`
			Draft       bool      `json:"draft"`
			PublishedAt time.Time `json:"published_at"`
			Assets      []struct {
				DownloadCount int `json:"download_count"`
			} `json:"assets"`
		}
		if err := json.Unmarshal(body, &entries); err != nil {
			return nil, wrap(fmt.Errorf("GET %s: decode: %w", path, err))
		}
		for _, entry := range entries {
			if entry.Draft {
				continue
			}
			rel := release{tag: entry.TagName, published: entry.PublishedAt}
			for _, asset := range entry.Assets {
				rel.downloads += asset.DownloadCount
			}
			out = append(out, rel)
		}
		if len(entries) < releasesPerPage {
			return out, nil
		}
	}
}
