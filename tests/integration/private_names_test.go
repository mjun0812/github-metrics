package integration_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	_ "github.com/mjun0812/github-metrics/internal/plugins/languages"
	"github.com/mjun0812/github-metrics/internal/render"
)

// privateMarker is part of the name, owner, description and URL of every
// private repository the private-names fixture serves, so finding it in
// an output, a log record or an error means a private repository leaked.
const privateMarker = "hushhush"

// The commit SHAs the private pushes of privateNamesEvents name, in the
// 40 hex digits GitHub gives. Each starts with seven digits of its own,
// so finding one, or its seven-digit abbreviation, in an output, a log
// record or an error means a private commit leaked.
var (
	privateCommitSHA    = fakeSHA("c0ffee1")
	privateBeforeSHA    = fakeSHA("bad1dea")
	privateHeadSHA      = fakeSHA("decade5")
	privateNewBranchSHA = fakeSHA("facade7")
)

// privateSHAs lists every form of the SHAs above that must not leak: the
// full SHA and its abbreviation.
var privateSHAs = []string{
	privateCommitSHA, privateCommitSHA[:7],
	privateBeforeSHA, privateBeforeSHA[:7],
	privateHeadSHA, privateHeadSHA[:7],
	privateNewBranchSHA, privateNewBranchSHA[:7],
}

// fakeSHA pads prefix with zeros to the 40 digits of a SHA-1.
func fakeSHA(prefix string) string {
	return prefix + strings.Repeat("0", 40-len(prefix))
}

// TestPrivateNames_NotLeaked runs every plugin against a fixture whose
// private repositories are named after privateMarker and whose private
// pushes fail to fetch, with the commit SHAs privateSHAs. While
// repositories_private is hide or exclude, neither the marker nor a SHA
// may appear in any SVG, JSON, log record or error, in combined and
// per-plugin output, and the errors still say which fetch of which
// plugin failed and why. Under show the marker and the SHAs must
// appear, which shows the fixture reaches the paths that could leak
// them.
func TestPrivateNames_NotLeaked(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"hide", "exclude", "show"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			var seen strings.Builder
			check := func(what, text string) {
				t.Helper()
				seen.WriteString(text)
				if mode == "show" {
					return
				}
				if strings.Contains(text, privateMarker) {
					t.Errorf("%s names a private repository:\n%s", what, markerContext(text, privateMarker))
				}
				for _, sha := range privateSHAs {
					if strings.Contains(text, sha) {
						t.Errorf("%s names the private commit %s:\n%s", what, sha, markerContext(text, sha))
					}
				}
			}
			for _, format := range []string{"svg", "json"} {
				var logs bytes.Buffer
				res, err := engine.Compute(context.Background(), engine.Request{
					Login:    "octocat",
					Template: "classic",
					Format:   format,
					Inputs:   privateNamesInputs(mode),
				}, privateNamesDeps(t, &logs))
				if err != nil {
					t.Fatalf("Compute(%s): %v", format, err)
				}
				check("combined "+format, string(res.Output))
				for _, perr := range res.Data.SnapshotErrors() {
					check("combined "+format+" error", perr.Error())
				}
				check("combined "+format+" log", logs.String())
			}

			var logs bytes.Buffer
			results, pluginErrs, err := engine.ComputePerPlugin(context.Background(), engine.Request{
				Login:    "octocat",
				Template: "classic",
				Format:   "svg",
				Inputs:   privateNamesInputs(mode),
			}, privateNamesDeps(t, &logs))
			if err != nil {
				t.Fatalf("ComputePerPlugin: %v", err)
			}
			for _, pr := range results {
				check("per-plugin "+pr.Plugin, string(pr.Output))
				if pr.Error != nil {
					check("per-plugin "+pr.Plugin+" error", pr.Error.Error())
				}
			}
			for _, perr := range pluginErrs {
				check("per-plugin plugin error", perr.Error())
			}
			check("per-plugin log", logs.String())

			if mode == "show" && !strings.Contains(seen.String(), privateMarker) {
				t.Errorf("show mode never names a private repository; the fixture does not reach them")
			}
			if mode == "show" {
				for _, sha := range []string{privateCommitSHA, privateBeforeSHA, privateHeadSHA, privateNewBranchSHA} {
					if !strings.Contains(seen.String(), sha) {
						t.Errorf("show mode never names the private commit %s; the fixture does not reach it", sha)
					}
				}
			}
			for _, want := range []string{
				"habits: commit", "habits: push", "languages.recent: commit", "languages.recent: push",
				"connection reset by peer", "Internal Server Error",
			} {
				if !strings.Contains(seen.String(), want) {
					t.Errorf("no output or error says %q, which the failed private fetches report", want)
				}
			}
		})
	}
}

// markerContext returns the lines of text that contain marker.
func markerContext(text, marker string) string {
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		if strings.Contains(line, marker) {
			if len(line) > 300 {
				i := max(strings.Index(line, marker)-150, 0)
				line = "..." + line[i:min(i+300, len(line))] + "..."
			}
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// privateNamesInputs enables every plugin, with the sections that read
// private repositories turned on and every shuffle turned off.
func privateNamesInputs(mode string) map[string]any {
	inputs := map[string]any{
		"repositories_private":                  mode,
		"plugin_languages_sections":             "most-used,recently-used",
		"plugin_languages_indepth":              true,
		"plugin_languages_skipped":              "quietskip",
		"plugin_languages_details":              "bytes-size,percentage,lines",
		"plugin_traffic_skipped":                "octocat/quietskip",
		"plugin_habits_skipped":                 "quietskip",
		"plugin_habits_charts":                  true,
		"plugin_repositories_pinned":            2,
		"plugin_repositories_starred":           2,
		"plugin_repositories_random":            0,
		"plugin_starlists_languages":            true,
		"plugin_starlists_shuffle_repositories": false,
		"plugin_notable_from":                   "all",
		"plugin_notable_repositories":           true,
		"plugin_notable_indepth":                true,
		"plugin_notable_self":                   true,
		"plugin_activity_visibility":            "all",
		"plugin_activity_days":                  0,
	}
	for _, name := range []string{
		"achievements", "activity", "base", "calendar", "contributors",
		"habits", "header", "isocalendar", "languages", "notable", "people",
		"reactions", "repositories", "sponsors", "sponsorships", "stargazers",
		"starlists", "stars", "topics", "traffic",
	} {
		inputs["plugin_"+name] = true
	}
	return inputs
}

// privateNamesDeps wires the engine to the private-names fixture, with
// logs written to logs.
func privateNamesDeps(t *testing.T, logs *bytes.Buffer) engine.Deps {
	t.Helper()
	gqlFix := newGraphQLFixture()
	for op, body := range map[string]string{
		"User":                        userOctocat,
		"UserRepositories":            privateNamesRepositories,
		"UserStarredRepositories":     privateNamesStarred,
		"UserNotable":                 privateNamesNotable,
		"UserContributedRepositories": privateNamesContributed,
		"UserLists":                   privateNamesLists,
		"UserPinnedItems":             privateNamesPinned,
		"RepositoriesStargazers":      privateNamesFirstStargazers(),
		"RepositoryStargazers":        `{"data":{"repository":{"stargazers":` + privateNamesStargazers + `}}}`,
		"Repository":                  repositorySecret,
	} {
		gqlFix.On(op, body)
	}
	gqlFix.onContributionDefaults()
	gql, err := githubapi.NewGraphQL(config.NewToken("MOCKED_TOKEN"), "http://mock.localhost/graphql",
		httpx.Options{Transport: gqlFix, DisableRetries: true})
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	rest, err := githubapi.NewREST(config.NewToken("MOCKED_TOKEN"), "http://mock.localhost",
		httpx.Options{Transport: privateNamesREST{}, DisableRetries: true})
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	return engine.Deps{
		GraphQL: gql,
		REST:    rest,
		// No plugin reaches the network: pages and images fail.
		HTTPClient:   httpx.New(httpx.Options{Transport: offlineTransport{}, DisableRetries: true}),
		Logger:       slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Now:          time.Now,
		HistoryClone: privateNamesCloner{}.Clone,
		Render:       &render.FakeRenderer{},
	}
}

type offlineTransport struct{}

func (offlineTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return nil, errors.New("offline")
}

// privateNamesRepoIDs maps each repository the events and the
// repository list name to its GitHub ID, which a REST path may give in
// place of the name (/repositories/{id}). The private ones exceed 32
// bits, for which GitHub returns a null databaseId.
var privateNamesRepoIDs = map[string]string{
	"9001":       "octocat/alpha",
	"9002":       "octocat/beta",
	"4294967397": "octocat/hushhush-api",
	"4294967398": "octocat/hushhush-web",
	"4294967399": "octocat/quietskip",
}

// privateNamesREST serves the events feed and the per-repository REST
// endpoints, by name or by ID alike. The requests that name
// privateCommitSHA or privateBeforeSHA fail in transport, and the one
// that names privateNewBranchSHA answers 500, so each error quotes the
// request URL.
type privateNamesREST struct{}

func (privateNamesREST) RoundTrip(req *http.Request) (*http.Response, error) {
	path := req.URL.Path
	if rest, ok := strings.CutPrefix(path, "/repositories/"); ok {
		id, sub, _ := strings.Cut(rest, "/")
		path = "/repos/" + privateNamesRepoIDs[id] + "/" + sub
	}
	switch {
	case path == "/":
		resp := jsonResponse(req, http.StatusOK, `{}`)
		resp.Header.Set("X-OAuth-Scopes", "repo, read:user")
		return resp, nil
	case path == "/users/octocat/events":
		return jsonResponse(req, http.StatusOK, privateNamesEvents()), nil
	case strings.HasSuffix(path, "/commits/"+privateCommitSHA), strings.Contains(path, "/compare/"+privateBeforeSHA+"..."):
		return nil, errors.New("connection reset by peer")
	case strings.HasSuffix(path, "/commits/"+privateNewBranchSHA):
		return jsonResponse(req, http.StatusInternalServerError, `{"message":"boom"}`), nil
	case strings.Contains(path, "/commits/"), strings.Contains(path, "/compare/"):
		return jsonResponse(req, http.StatusOK, privateNamesFiles(path)), nil
	case strings.HasSuffix(path, "/traffic/views"):
		return jsonResponse(req, http.StatusOK, fmt.Sprintf(`{"count":%d,"uniques":%d}`, 10+len(path), len(path)%7)), nil
	case strings.HasSuffix(path, "/stargazers"):
		return jsonResponse(req, http.StatusOK, `[{"starred_at":"2026-01-03T00:00:00Z","user":{"login":"fan1"}}]`), nil
	case strings.HasSuffix(path, "/pulls/7"):
		return jsonResponse(req, http.StatusOK, `{"additions":12,"deletions":3,"changed_files":2}`), nil
	}
	return jsonResponse(req, http.StatusNotFound, `{"message":"Not Found"}`), nil
}

// privateNamesFiles returns a commit or compare payload whose files
// depend on the repository, so each one counts toward the languages.
func privateNamesFiles(path string) string {
	ext := map[string]string{
		"octocat/alpha":        "go",
		"octocat/hushhush-api": "rs",
		"octocat/hushhush-web": "ts",
		"octocat/quietskip":    "py",
	}
	name := "main.txt"
	for repo, e := range ext {
		if strings.HasPrefix(path, "/repos/"+repo+"/") {
			name = "main." + e
		}
	}
	return fmt.Sprintf(`{"total_commits":2,"files":[{"filename":%q,"additions":%d,"deletions":4}]}`, name, 20+len(path)%13)
}

// privateNamesEvents returns the events feed, dated yesterday so every
// window covers it and the same day renders the same card.
func privateNamesEvents() string {
	day := time.Now().UTC().Truncate(24 * time.Hour).Add(-24 * time.Hour)
	at := func(hour int) string { return day.Add(time.Duration(hour) * time.Hour).Format(time.RFC3339) }
	return `[
		{"type":"PushEvent","public":true,"created_at":"` + at(9) + `","repo":{"id":9001,"name":"octocat/alpha","url":"https://api.github.com/repos/octocat/alpha"},"payload":{"before":"a0","head":"a1","commits":[{"sha":"a1","author":{"email":"octocat@example.com"}}]}},
		{"type":"PushEvent","public":false,"created_at":"` + at(10) + `","repo":{"id":4294967397,"name":"octocat/hushhush-api","url":"https://api.github.com/repos/octocat/hushhush-api"},"payload":{"before":"h0","head":"h1","commits":[{"sha":"h1","author":{"email":"octocat@example.com"}},{"sha":"` + privateCommitSHA + `","author":{"email":"octocat@example.com"}}]}},
		{"type":"PushEvent","public":false,"created_at":"` + at(11) + `","repo":{"id":4294967398,"name":"octocat/hushhush-web","url":"https://api.github.com/repos/octocat/hushhush-web"},"payload":{"before":"w0","head":"w1"}},
		{"type":"PushEvent","public":false,"created_at":"` + at(12) + `","repo":{"id":4294967399,"name":"octocat/quietskip","url":"https://api.github.com/repos/octocat/quietskip"},"payload":{"before":"q0","head":"q1","commits":[{"sha":"q1","author":{"email":"octocat@example.com"}}]}},
		{"type":"PullRequestEvent","public":false,"created_at":"` + at(13) + `","repo":{"id":4294967397,"name":"octocat/hushhush-api","url":"https://api.github.com/repos/octocat/hushhush-api"},"payload":{"action":"opened","number":7,"pull_request":{"number":7,"user":{"login":"octocat"}}}},
		{"type":"IssuesEvent","public":false,"created_at":"` + at(14) + `","repo":{"id":4294967398,"name":"octocat/hushhush-web","url":"https://api.github.com/repos/octocat/hushhush-web"},"payload":{"action":"opened","issue":{"number":3,"user":{"login":"octocat"}}}},
		{"type":"CreateEvent","public":true,"created_at":"` + at(15) + `","repo":{"id":9001,"name":"octocat/alpha","url":"https://api.github.com/repos/octocat/alpha"},"payload":{"ref_type":"branch","ref":"main"}},
		{"type":"PushEvent","public":false,"created_at":"` + at(16) + `","repo":{"id":4294967397,"name":"octocat/hushhush-api","url":"https://api.github.com/repos/octocat/hushhush-api"},"payload":{"before":"` + privateBeforeSHA + `","head":"` + privateHeadSHA + `"}},
		{"type":"PushEvent","public":false,"created_at":"` + at(17) + `","repo":{"id":4294967398,"name":"octocat/hushhush-web","url":"https://api.github.com/repos/octocat/hushhush-web"},"payload":{"before":"` + strings.Repeat("0", 40) + `","head":"` + privateNewBranchSHA + `"}}
	]`
}

// privateNamesCloner stands in for git in languages.indepth. A clone of
// hushhush-web or alpha succeeds; any other fails with an error that
// quotes the clone URL, as go-git's does when the server fails.
type privateNamesCloner struct{}

func (privateNamesCloner) Clone(ctx context.Context, dst, url string, _ bool) (string, error) {
	files := map[string]map[string]string{
		"https://github.com/octocat/alpha.git":        {"main.go": "package main\n\nfunc main() {}\n"},
		"https://github.com/octocat/hushhush-web.git": {"app.ts": "export const hushhush = 1;\n"},
	}[url]
	if files == nil {
		return "", fmt.Errorf("unexpected client error: Post %q: connection reset by peer", url+"/git-upload-pack")
	}
	repo, err := gogit.PlainInit(dst, false)
	if err != nil {
		return "", err
	}
	wt, err := repo.Worktree()
	if err != nil {
		return "", err
	}
	for name, content := range files {
		if err = os.WriteFile(filepath.Join(dst, name), []byte(content), 0o600); err != nil {
			return "", err
		}
		if _, err = wt.Add(name); err != nil {
			return "", err
		}
	}
	_, err = wt.Commit("seed", &gogit.CommitOptions{Author: &object.Signature{
		Name: "Test", Email: "test@example.com", When: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}})
	return dst, err
}

const privateNamesRepositories = `{"data":{"user":{"repositories":{
	"totalCount": 5,
	"pageInfo": {"hasNextPage": false, "endCursor": null},
	"nodes": [
		{"fullDatabaseId": "9001", "id": "R_alpha", "name": "alpha", "nameWithOwner": "octocat/alpha", "description": "public alpha", "url": "https://github.com/octocat/alpha", "isPrivate": false, "isFork": false, "createdAt": "2020-01-01T00:00:00Z", "stargazerCount": 120, "forkCount": 10, "watchers": {"totalCount": 5}, "issues": {"totalCount": 2}, "pullRequests": {"totalCount": 1}, "primaryLanguage": {"name": "Go", "color": "#00ADD8"}, "languages": {"totalCount": 1, "totalSize": 5000, "edges": [{"size": 5000, "node": {"name": "Go", "color": "#00ADD8"}}]}, "licenseInfo": {"name": "MIT License", "key": "mit", "nickname": null, "spdxId": "MIT"}},
		{"fullDatabaseId": "9002", "id": "R_beta", "name": "beta", "nameWithOwner": "octocat/beta", "description": "public beta", "url": "https://github.com/octocat/beta", "isPrivate": false, "isFork": false, "createdAt": "2021-01-01T00:00:00Z", "stargazerCount": 40, "forkCount": 2, "watchers": {"totalCount": 2}, "issues": {"totalCount": 0}, "pullRequests": {"totalCount": 0}, "primaryLanguage": {"name": "JavaScript", "color": "#f1e05a"}, "languages": {"totalCount": 1, "totalSize": 3000, "edges": [{"size": 3000, "node": {"name": "JavaScript", "color": "#f1e05a"}}]}, "licenseInfo": null},
		{"databaseId": null, "fullDatabaseId": "4294967397", "id": "R_api", "name": "hushhush-api", "nameWithOwner": "octocat/hushhush-api", "description": "hushhush api service", "url": "https://github.com/octocat/hushhush-api", "isPrivate": true, "isFork": false, "createdAt": "2022-01-01T00:00:00Z", "stargazerCount": 300, "forkCount": 30, "watchers": {"totalCount": 9}, "issues": {"totalCount": 4}, "pullRequests": {"totalCount": 3}, "primaryLanguage": {"name": "Rust", "color": "#dea584"}, "languages": {"totalCount": 1, "totalSize": 8000, "edges": [{"size": 8000, "node": {"name": "Rust", "color": "#dea584"}}]}, "licenseInfo": {"name": "Apache License 2.0", "key": "apache-2.0", "nickname": null, "spdxId": "Apache-2.0"}},
		{"databaseId": null, "fullDatabaseId": "4294967398", "id": "R_web", "name": "hushhush-web", "nameWithOwner": "octocat/hushhush-web", "description": "hushhush web front", "url": "https://github.com/octocat/hushhush-web", "isPrivate": true, "isFork": false, "createdAt": "2023-01-01T00:00:00Z", "stargazerCount": 80, "forkCount": 1, "watchers": {"totalCount": 1}, "issues": {"totalCount": 0}, "pullRequests": {"totalCount": 0}, "primaryLanguage": {"name": "TypeScript", "color": "#3178c6"}, "languages": {"totalCount": 1, "totalSize": 4000, "edges": [{"size": 4000, "node": {"name": "TypeScript", "color": "#3178c6"}}]}, "licenseInfo": null},
		{"databaseId": null, "fullDatabaseId": "4294967399", "id": "R_skip", "name": "quietskip", "nameWithOwner": "octocat/quietskip", "description": "skipped by name", "url": "https://github.com/octocat/quietskip", "isPrivate": true, "isFork": false, "createdAt": "2024-01-01T00:00:00Z", "stargazerCount": 60, "forkCount": 0, "watchers": {"totalCount": 0}, "issues": {"totalCount": 0}, "pullRequests": {"totalCount": 0}, "primaryLanguage": {"name": "Python", "color": "#3572A5"}, "languages": {"totalCount": 1, "totalSize": 6000, "edges": [{"size": 6000, "node": {"name": "Python", "color": "#3572A5"}}]}, "licenseInfo": null}
	]
}}}}`

const privateNamesStarred = `{"data":{"user":{"starredRepositories":{"totalCount": 2, "edges": [
	{"starredAt": "2026-01-02T00:00:00Z", "node": {"nameWithOwner": "hushhush-corp/tools", "description": "hushhush tools", "url": "https://github.com/hushhush-corp/tools", "isPrivate": true, "isFork": false, "stargazerCount": 5, "forkCount": 0, "primaryLanguage": {"name": "Go", "color": "#00ADD8"}, "licenseInfo": null, "issues": {"totalCount": 0}, "pullRequests": {"totalCount": 0}}},
	{"starredAt": "2026-01-01T00:00:00Z", "node": {"nameWithOwner": "golang/go", "description": "The Go language", "url": "https://github.com/golang/go", "isPrivate": false, "isFork": false, "stargazerCount": 120000, "forkCount": 17000, "primaryLanguage": {"name": "Go", "color": "#00ADD8"}, "licenseInfo": {"name": "BSD 3-Clause", "spdxId": "BSD-3-Clause"}, "issues": {"totalCount": 9000}, "pullRequests": {"totalCount": 300}}}
]}}}}`

const privateNamesNotable = `{"data":{"user":{"repositoriesContributedTo":{"totalCount": 2, "pageInfo": {"hasNextPage": false, "endCursor": null}, "nodes": [
	{"nameWithOwner": "hushhush-corp/engine", "description": "hushhush engine", "url": "https://github.com/hushhush-corp/engine", "isInOrganization": true, "owner": {"__typename": "Organization", "login": "hushhush-corp", "avatarUrl": "https://avatars.githubusercontent.com/hushhush-corp"}, "stargazerCount": 900, "forkCount": 20, "watchers": {"totalCount": 4}, "isFork": false, "isPrivate": true, "defaultBranchRef": {"target": {"__typename": "Commit", "history": {"totalCount": 50}}}, "issues": {"totalCount": 3}, "pullRequests": {"totalCount": 2}},
	{"nameWithOwner": "kubernetes/kubernetes", "description": "Production-Grade Container Orchestration", "url": "https://github.com/kubernetes/kubernetes", "isInOrganization": true, "owner": {"__typename": "Organization", "login": "kubernetes", "avatarUrl": "https://avatars.githubusercontent.com/kubernetes"}, "stargazerCount": 100000, "forkCount": 38000, "watchers": {"totalCount": 3000}, "isFork": false, "isPrivate": false, "defaultBranchRef": {"target": {"__typename": "Commit", "history": {"totalCount": 120000}}}, "issues": {"totalCount": 50}, "pullRequests": {"totalCount": 40}}
]}}}}`

// privateNamesContributed is what languages.indepth lists of the
// repositories octocat committed to: a public one and a private one,
// whose clone fails with an error quoting its URL.
const privateNamesContributed = `{"data":{"user":{"repositoriesContributedTo":{"nodes": [
	{"fullDatabaseId": "4294967400", "nameWithOwner": "hushhush-corp/engine", "url": "https://github.com/hushhush-corp/engine", "isPrivate": true, "languages": {"edges": [{"size": 100, "node": {"name": "C", "color": "#555555"}}]}},
	{"fullDatabaseId": "9003", "nameWithOwner": "kubernetes/kubernetes", "url": "https://github.com/kubernetes/kubernetes", "isPrivate": false, "languages": {"edges": [{"size": 100, "node": {"name": "Go", "color": "#00ADD8"}}]}}
]}}}}`

const privateNamesLists = `{"data":{"user":{"lists":{"totalCount": 1, "nodes": [
	{"id": "UL_tools", "name": "Tools", "description": "Useful tools", "isPrivate": false, "items": {"totalCount": 3, "pageInfo": {"hasNextPage": false, "endCursor": null}, "nodes": [
		{"__typename": "Repository", "nameWithOwner": "hushhush-corp/lib", "description": "hushhush library", "isPrivate": true, "stargazerCount": 3, "primaryLanguage": {"name": "Rust", "color": "#dea584"}},
		{"__typename": "Repository", "nameWithOwner": "rust-lang/rust", "description": "Empowering everyone", "isPrivate": false, "stargazerCount": 100000, "primaryLanguage": {"name": "Rust", "color": "#dea584"}},
		{"__typename": "Repository", "nameWithOwner": "golang/go", "description": "The Go language", "isPrivate": false, "stargazerCount": 120000, "primaryLanguage": {"name": "Go", "color": "#00ADD8"}}
	]}}
]}}}}`

const privateNamesPinned = `{"data":{"user":{"pinnedItems":{"nodes": [
	{"__typename": "Repository", "nameWithOwner": "octocat/hushhush-api", "description": "hushhush api service", "url": "https://github.com/octocat/hushhush-api", "isPrivate": true, "isFork": false, "createdAt": "2022-01-01T00:00:00Z", "stargazerCount": 300, "forkCount": 30, "issues": {"totalCount": 4}, "pullRequests": {"totalCount": 3}, "licenseInfo": null, "primaryLanguage": {"name": "Rust", "color": "#dea584"}},
	{"__typename": "Repository", "nameWithOwner": "octocat/beta", "description": "public beta", "url": "https://github.com/octocat/beta", "isPrivate": false, "isFork": false, "createdAt": "2021-01-01T00:00:00Z", "stargazerCount": 40, "forkCount": 2, "issues": {"totalCount": 0}, "pullRequests": {"totalCount": 0}, "licenseInfo": null, "primaryLanguage": {"name": "JavaScript", "color": "#f1e05a"}}
]}}}}`

// privateNamesStargazers is a page of two stargazers.
const privateNamesStargazers = `{"totalCount": 2, "pageInfo": {"hasNextPage": false, "endCursor": null}, "edges": [
	{"starredAt": "2026-01-03T00:00:00Z", "node": {"login": "fan1", "location": "Tokyo"}},
	{"starredAt": "2026-01-04T00:00:00Z", "node": {"login": "fan2", "location": null}}
]}`

// privateNamesFirstStargazers answers privateNamesStargazers for each
// repository.
func privateNamesFirstStargazers() string {
	nodes := []string{"R_alpha", "R_beta", "R_api", "R_web", "R_skip", "R_secret"}
	for idx, id := range nodes {
		nodes[idx] = `{"__typename": "Repository", "id": "` + id + `", "stargazers": ` + privateNamesStargazers + `}`
	}
	return `{"data":{"nodes":[` + strings.Join(nodes, ",") + `]}}`
}
