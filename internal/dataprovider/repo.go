package dataprovider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/privacy"
)

// hiddenNameHint ends the message of a first-lookup error that does not
// name the repository, saying how to see the error in full.
const hiddenNameHint = "its name is hidden from the error while config_private_repository_id is not slug; " +
	"set it to slug to see the full error"

// fetchRepo populates a *plugins.Repo for the M7 repository template
// flow. It runs once per request (memoized under keyRepo) when the
// engine has selected the repository template and the user supplied a
// non-empty `repo` input.
//
// Sequence:
//
//  1. GraphQL `Repository(login, repo)` — owner / name / counts /
//     license / default branch / open-issue + open-PR totals.
//  2. REST `GET /repos/{owner}/{repo}/contributors?per_page=1` — the
//     count is extracted from the `Link` header so we don't paginate
//     the full contributor list when only the count is needed.
//  3. REST `GET /repos/{owner}/{repo}/commits?per_page=100&since=<30d>` —
//     count is the page length; "best-effort" (transient failures
//     keep the rest of the response intact + log a Warn).
//
// 404 is surfaced as a typed *xerrors.InputError on "repo" so the M6
// retry policy treats it as non-retryable (fail-fast).
func (p *Provider) fetchRepo(ctx context.Context) (*plugins.Repo, error) {
	if p.gql == nil {
		return nil, fmt.Errorf("dataprovider: fetchRepo: nil GraphQL client")
	}
	login, repo := p.login, p.repo
	if login == "" || repo == "" {
		return nil, fmt.Errorf("dataprovider: fetchRepo: login and repo required (got %q/%q)", login, repo)
	}

	// Until the lookup succeeds it is not known whether the repository
	// is private, so while names are hidden its errors do not name it
	// (privacy.Repos.ReplaceMessage).
	resp, err := p.gql.Repository(ctx, login, repo)
	if err != nil {
		return nil, p.private.ReplaceMessage(
			fmt.Errorf("dataprovider: Repository(%s/%s): %w", login, repo, err),
			"dataprovider: looking up the configured repository failed; "+hiddenNameHint,
		)
	}
	if resp == nil || resp.Repository == nil {
		return nil, p.private.ReplaceMessage(
			xerrors.NewInputError("repo", fmt.Errorf("repository %q not found", login+"/"+repo)),
			`invalid input "repo": the configured repository was not found; `+hiddenNameHint,
		)
	}
	r := resp.Repository

	out := &plugins.Repo{
		Owner:         login,
		Name:          r.Name,
		DatabaseID:    derefString(r.FullDatabaseId),
		Description:   derefString(r.Description),
		CreatedAt:     r.CreatedAt,
		DiskUsageKB:   derefInt(r.DiskUsage),
		Stargazers:    r.StargazerCount,
		Forks:         r.ForkCount,
		IsArchived:    r.IsArchived,
		IsPrivate:     r.IsPrivate,
		DefaultBranch: refName(r.DefaultBranchRef),
	}
	if r.Watchers != nil {
		out.Watchers = r.Watchers.TotalCount
	}
	if r.Languages != nil {
		for _, edge := range r.Languages.Edges {
			if edge == nil || edge.Node == nil {
				continue
			}
			color := ""
			if edge.Node.Color != nil {
				color = *edge.Node.Color
			}
			out.Languages = append(out.Languages, plugins.LanguageStat{
				Name:  edge.Node.Name,
				Color: color,
				Size:  edge.Size,
			})
		}
	}
	if r.Deployments != nil {
		out.Deployments = r.Deployments.TotalCount
	}
	if r.Environments != nil {
		out.Environments = r.Environments.TotalCount
	}
	if r.Owner != nil {
		out.Owner = r.Owner.GetLogin()
		out.OwnerAvatar = r.Owner.GetAvatarUrl()
	}
	if r.PrimaryLanguage != nil {
		out.PrimaryLanguage = r.PrimaryLanguage.Name
		if r.PrimaryLanguage.Color != nil {
			out.PrimaryLanguageColor = *r.PrimaryLanguage.Color
		}
	}
	if r.LicenseInfo != nil {
		out.LicenseName = r.LicenseInfo.Name
	}
	if r.Issues != nil {
		out.Activity.OpenIssues = r.Issues.TotalCount
	}
	if r.PullRequests != nil {
		out.Activity.OpenPullRequests = r.PullRequests.TotalCount
	}

	// #464: the repository header mini calendar mirrors upstream's
	// `computed.calendar` (the user's trailing contribution days). Copy
	// it from the commit calendar so the header partial stays a pure read
	// of Data.Repo.
	if cal, cerr := p.CommitCalendar(ctx); cerr == nil && cal != nil {
		out.Calendar = recentDaysFromWeeks(cal.Weeks, recentContributionDays)
	}

	// A private repository is named by its alias (privacy.Alias), with
	// no owner or description, so no plugin sees its name; its REST
	// paths use its ID and its clone URL is recorded.
	if alias := p.private.Name(out.Owner+"/"+r.Name, out.DatabaseID, r.IsPrivate); privacy.IsAlias(alias) {
		p.private.SetCloneURL(alias, "https://github.com/"+out.Owner+"/"+r.Name+".git")
		out.Name, out.Description = alias, ""
		out.Owner, out.OwnerAvatar = "", ""
	}
	plugins.WarnMissingDatabaseID(p.logger, "dataprovider", out.NameWithOwner(), out.DatabaseID)

	// REST fallbacks — best-effort.
	if base := out.RESTPath(); p.rest != nil && base != "" {
		if n, lerr := fetchContributorsCount(ctx, p.rest, base); lerr == nil {
			out.Contributors = n
		} else {
			p.logger.Warn("fetchRepo: contributors REST best-effort failure",
				"repo", out.NameWithOwner(), "err", lerr)
		}
		if n, lerr := fetchRecentCommitCount(ctx, p.rest, base); lerr == nil {
			out.Activity.RecentCommits = n
		} else {
			p.logger.Warn("fetchRepo: commits REST best-effort failure",
				"repo", out.NameWithOwner(), "err", lerr)
		}
	}

	return out, nil
}

// derefInt returns *p or 0 when p is nil. Used for GraphQL nullable Int
// fields (e.g. repository.diskUsage).
func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func refName(ref *githubapi.RepositoryRepositoryDefaultBranchRef) string {
	if ref == nil {
		return ""
	}
	return ref.Name
}

// fetchContributorsCount uses the GitHub REST trick of asking for
// `per_page=1&anon=true` and reading the total page count from the
// `Link: ...; rel="last"` header. Falls back to length of the returned
// JSON array when no Link header is present (single-page repos).
func fetchContributorsCount(ctx context.Context, rest *githubapi.REST, base string) (int, error) {
	path := base + "/contributors?per_page=1&anon=true"
	body, resp, err := rest.Get(ctx, path, nil)
	if err != nil {
		return 0, err
	}
	if resp == nil {
		return 0, fmt.Errorf("nil response")
	}
	if resp.StatusCode == http.StatusNotFound {
		return 0, nil // empty repo / no contributors
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("status %d", resp.StatusCode)
	}
	if link := resp.Header.Get("Link"); link != "" {
		if n := parseLinkLastPage(link); n > 0 {
			return n, nil
		}
	}
	// No Link header → single-page response; count entries.
	var rows []json.RawMessage
	if err := json.Unmarshal(body, &rows); err != nil {
		return 0, err
	}
	return len(rows), nil
}

// fetchRecentCommitCount returns the number of commits on the
// repository's default branch in the last 30 days, capped at 100 (one
// REST page). A 409 means the repo is empty.
func fetchRecentCommitCount(ctx context.Context, rest *githubapi.REST, base string) (int, error) {
	since := time.Now().UTC().AddDate(0, 0, -30).Format(time.RFC3339)
	path := base + "/commits?per_page=100&since=" + since
	body, resp, err := rest.Get(ctx, path, nil)
	if err != nil {
		return 0, err
	}
	if resp == nil {
		return 0, fmt.Errorf("nil response")
	}
	if resp.StatusCode == http.StatusConflict || resp.StatusCode == http.StatusNotFound {
		return 0, nil // empty repo
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("status %d", resp.StatusCode)
	}
	var rows []json.RawMessage
	if err := json.Unmarshal(body, &rows); err != nil {
		return 0, err
	}
	return len(rows), nil
}

// parseLinkLastPage scans a GitHub Link header for `; rel="last"` and
// extracts the `page=N` query value from that URL. Returns 0 when not
// found. The parser only matches `page=` when preceded by `?` or `&`
// (a real query-parameter boundary) so it does NOT mistakenly match
// the `page=` substring inside `per_page=`.
func parseLinkLastPage(link string) int {
	for _, part := range strings.Split(link, ",") {
		part = strings.TrimSpace(part)
		if !strings.Contains(part, `rel="last"`) {
			continue
		}
		openIdx := strings.Index(part, "<")
		closeIdx := strings.Index(part, ">")
		if openIdx < 0 || closeIdx < 0 || closeIdx <= openIdx+1 {
			continue
		}
		u := part[openIdx+1 : closeIdx]
		n := extractPageQueryParam(u)
		if n > 0 {
			return n
		}
	}
	return 0
}

// extractPageQueryParam returns the integer value of the `page` query
// parameter in u, or 0 when absent / malformed. Matches `?page=` or
// `&page=` so the more permissive `per_page=` substring is rejected.
func extractPageQueryParam(u string) int {
	queryStart := strings.Index(u, "?")
	if queryStart < 0 {
		return 0
	}
	query := u[queryStart+1:]
	for _, kv := range strings.Split(query, "&") {
		if !strings.HasPrefix(kv, "page=") {
			continue
		}
		val := strings.TrimPrefix(kv, "page=")
		if hash := strings.Index(val, "#"); hash >= 0 {
			val = val[:hash]
		}
		var n int
		_, _ = fmt.Sscanf(val, "%d", &n)
		return n
	}
	return 0
}
