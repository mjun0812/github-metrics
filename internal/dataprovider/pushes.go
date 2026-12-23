package dataprovider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// CommitFiles implements plugins.Provider.
func (p *Provider) CommitFiles(ctx context.Context, repo plugins.EventRepo, sha string) ([]plugins.ChangedFile, error) {
	got, err := p.fetchChanges(ctx, eventRepoPath(repo)+"/commits/"+sha)
	return got.Files, err
}

// PushFiles implements plugins.Provider. The compare API adds up every
// commit of the pushed range. The push of a new branch has an all-zero
// BeforeSHA to compare with, so its head commit alone is read.
func (p *Provider) PushFiles(ctx context.Context, push plugins.Event) ([]plugins.ChangedFile, int, error) {
	if push.HeadSHA == "" {
		return nil, 0, nil
	}
	if pluginutil.IsZeroSHA(push.BeforeSHA) {
		files, err := p.CommitFiles(ctx, push.Repo, push.HeadSHA)
		return files, 1, err
	}
	got, err := p.fetchChanges(ctx, fmt.Sprintf("%s/compare/%s...%s", eventRepoPath(push.Repo), push.BeforeSHA, push.HeadSHA))
	return got.Files, got.TotalCommits, err
}

// eventRepoPath returns the REST API path of repo, by ID when its name
// is hidden.
func eventRepoPath(repo plugins.EventRepo) string {
	if repo.Hidden != nil {
		return repo.Hidden.RESTPath()
	}
	return "/repos/" + repo.Name
}

// changes is the part of a commit or compare response plugins read.
// Only the compare API sets TotalCommits.
type changes struct {
	TotalCommits int                   `json:"total_commits"`
	Files        []plugins.ChangedFile `json:"files"`
}

// fetchChanges returns the response of the commit or compare API at path,
// fetching each path once.
func (p *Provider) fetchChanges(ctx context.Context, path string) (changes, error) {
	fetched, err := p.memoize(ctx, keyChanges+path, func(ctx context.Context) (any, error) {
		body, resp, err := p.rest.Get(ctx, path, nil)
		if err != nil {
			return changes{}, err
		}
		if resp == nil {
			return changes{}, errors.New("nil response")
		}
		if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
			return changes{}, fmt.Errorf("status %d", resp.StatusCode)
		}
		var got changes
		if err := json.Unmarshal(body, &got); err != nil {
			return changes{}, fmt.Errorf("decode changed files: %w", err)
		}
		return got, nil
	})
	return fetched.(changes), err
}
