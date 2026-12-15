// Command depsdev is a WASM plugin that shows, for the account's most
// starred public repositories, the packages published from them as
// deps.dev (https://deps.dev) knows them: ecosystem, latest version,
// how many packages depend on it, and the repository's OpenSSF
// Scorecard. It needs no token; its manifest declares api.deps.dev,
// the one host it reaches.
//
// It is a demonstrator of the WASM plugin interface, not a supported
// plugin: to use it, copy it into your own repository and build it
// there. A link back to github.com/mjun0812/github-metrics is
// appreciated.
//
// Build it with
//
//	GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o depsdev.wasm ./wasm/plugins/depsdev
//
// and enable it with plugins_wasm: depsdev.wasm and plugin_depsdev:
// yes. plugin_depsdev_repositories (default 10) is how many
// repositories it looks up, plugin_depsdev_packages (default 3) how
// many packages it shows per repository, and plugin_depsdev_forks
// (default no) includes forks.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/mjun0812/github-metrics/wasm/guest"
)

// apiHost is the host the plugin reaches.
const apiHost = "api.deps.dev"

func init() {
	guest.Register(depsdev{},
		guest.Description("Packages published from your repositories, their dependents and OpenSSF Scorecard, from deps.dev"),
		guest.Hosts(apiHost))
}

// main is never run: a c-shared module only runs init.
func main() {}

// Inputs the plugin reads, and their defaults.
const (
	repositoriesInput   = "plugin_depsdev_repositories"
	packagesInput       = "plugin_depsdev_packages"
	forksInput          = "plugin_depsdev_forks"
	defaultRepositories = 10
	defaultPackages     = 3
	maxRepositories     = 30
	maxPackages         = 10
)

// errStopped is returned when the plugin must stop asking: deps.dev
// answered 429, or the build's request budget ran out. The plugin keeps
// what it has.
var errStopped = errors.New("depsdev: stopped early")

// requestBudget is the requests one build makes at most, below the
// host's limit of 200 so that limit never cuts a lookup short.
const requestBudget = 190

// maxCandidates caps the packages looked up per repository, as each
// costs two requests.
const maxCandidates = 10

// requests counts the requests of the current build.
var requests int

// depsdev implements guest.Plugin and guest.MarkdownRenderer.
type depsdev struct{}

// envelope is the part of the envelope the plugin reads.
type envelope struct {
	Repositories []envelopeRepository `json:"repositories"`
	Repo         *struct {
		NameWithOwner string `json:"name_with_owner"`
	} `json:"repo"`
}

// envelopeRepository is a repository of the envelope.
type envelopeRepository struct {
	NameWithOwner string `json:"nameWithOwner"`
	IsFork        bool   `json:"isFork"`
	Stars         int    `json:"stars"`
}

// result is what the plugin publishes.
type result struct {
	Repositories []repository `json:"repositories"`
	// Partial is set when deps.dev's rate limit or the request budget
	// cut the lookups short.
	Partial bool `json:"partial,omitempty"`
}

// repository is a repository deps.dev knows packages or a scorecard
// for.
type repository struct {
	Name string `json:"name"`
	// Scorecard is the OpenSSF Scorecard score out of 10, or nil when
	// deps.dev has none.
	Scorecard *float64 `json:"scorecard,omitempty"`
	Packages  []pkg    `json:"packages"`
}

// pkg is a package published from a repository.
type pkg struct {
	System     string `json:"system"`
	Name       string `json:"name"`
	Version    string `json:"version"`
	Dependents int    `json:"dependents"`
}

// Build implements guest.Plugin. It looks up the repository of a
// repository card, or the account's most starred repositories, and
// skips the section when deps.dev knows nothing of them. A repository
// whose lookup fails is left out; the error is returned only when no
// repository is left to show.
func (depsdev) Build(raw json.RawMessage, inputs guest.Inputs) (any, error) {
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("depsdev: decode envelope: %w", err)
	}
	candidates := pickRepositories(env, inputs)
	perRepo := clamp(inputs.Int(packagesInput, defaultPackages), 1, maxPackages)
	requests = 0
	var res result
	var lastErr error
	for _, name := range candidates {
		repo, err := lookUp(name, perRepo)
		if errors.Is(err, errStopped) {
			res.Partial = true
			if repo != nil {
				res.Repositories = append(res.Repositories, *repo)
			}
			break
		}
		if err != nil {
			// One repository's failure leaves the others shown.
			lastErr = err
			continue
		}
		if repo != nil {
			res.Repositories = append(res.Repositories, *repo)
		}
	}
	if len(res.Repositories) == 0 {
		return nil, lastErr
	}
	return res, nil
}

// pickRepositories returns the names of the repositories to look up:
// the card's repository, or the most starred ones of the list.
func pickRepositories(env envelope, inputs guest.Inputs) []string {
	if env.Repo != nil && env.Repo.NameWithOwner != "" {
		return []string{env.Repo.NameWithOwner}
	}
	forks := inputs.Bool(forksInput, false)
	repos := make([]envelopeRepository, 0, len(env.Repositories))
	for _, repo := range env.Repositories {
		if repo.NameWithOwner != "" && (forks || !repo.IsFork) {
			repos = append(repos, repo)
		}
	}
	sort.SliceStable(repos, func(left, right int) bool { return repos[left].Stars > repos[right].Stars })
	limit := clamp(inputs.Int(repositoriesInput, defaultRepositories), 1, maxRepositories)
	names := make([]string, 0, min(limit, len(repos)))
	for _, repo := range repos[:min(limit, len(repos))] {
		names = append(names, repo.NameWithOwner)
	}
	return names
}

// clamp bounds value to [low, high].
func clamp(value, low, high int) int {
	return max(low, min(value, high))
}

// lookUp returns what deps.dev knows of the GitHub repository
// nameWithOwner, or nil when it knows nothing.
func lookUp(nameWithOwner string, perRepo int) (*repository, error) {
	projectID := url.PathEscape("github.com/" + nameWithOwner)
	var project struct {
		Scorecard *struct {
			OverallScore float64 `json:"overallScore"`
		} `json:"scorecard"`
	}
	found, err := getJSON("/v3/projects/"+projectID, &project)
	if err != nil || !found {
		return nil, err
	}
	repo := repository{Name: nameWithOwner}
	if project.Scorecard != nil {
		score := project.Scorecard.OverallScore
		repo.Scorecard = &score
	}
	var versions struct {
		Versions []struct {
			VersionKey struct {
				System string `json:"system"`
				Name   string `json:"name"`
			} `json:"versionKey"`
		} `json:"versions"`
	}
	if _, err := getJSON("/v3/projects/"+projectID+":packageversions", &versions); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var stopped error
	for _, version := range versions.Versions {
		key := version.VersionKey
		id := key.System + " " + key.Name
		if seen[id] || !publishedFrom(key.System, key.Name, nameWithOwner) {
			continue
		}
		if len(seen) == maxCandidates {
			break
		}
		seen[id] = true
		published, err := describePackage(key.System, key.Name)
		if errors.Is(err, errStopped) {
			stopped = err
			break
		}
		if err != nil {
			return nil, err
		}
		if published != nil {
			repo.Packages = append(repo.Packages, *published)
		}
	}
	sort.SliceStable(repo.Packages, func(left, right int) bool {
		return repo.Packages[left].Dependents > repo.Packages[right].Dependents
	})
	repo.Packages = repo.Packages[:min(perRepo, len(repo.Packages))]
	if len(repo.Packages) == 0 && repo.Scorecard == nil {
		return nil, stopped
	}
	return &repo, stopped
}

// publishedFrom reports whether the package name of system is one the
// repository nameWithOwner plausibly publishes. deps.dev links a
// project to every package whose metadata names it, republished copies
// and case variants of Go module paths among them, so only names
// matching the repository are kept: the Go module path itself or one
// of its subdirectories, a package named as the repository, or an npm
// package in the owner's scope.
func publishedFrom(system, name, nameWithOwner string) bool {
	owner, repoName, _ := strings.Cut(nameWithOwner, "/")
	switch system {
	case "GO":
		modulePath := "github.com/" + nameWithOwner
		return name == modulePath || strings.HasPrefix(name, modulePath+"/")
	case "NPM":
		return strings.EqualFold(name, repoName) || strings.HasPrefix(strings.ToLower(name), "@"+strings.ToLower(owner)+"/")
	case "PYPI":
		return normalizePyPI(name) == normalizePyPI(repoName)
	case "MAVEN":
		group, artifact, _ := strings.Cut(name, ":")
		return strings.EqualFold(artifact, repoName) && strings.Contains(strings.ToLower(group), strings.ToLower(owner))
	}
	return strings.EqualFold(name, repoName)
}

// pseudoVersion matches a Go pseudo-version's timestamp and commit.
var pseudoVersion = regexp.MustCompile(`\d{14}-[0-9a-f]{12}$`)

// goRelease reports whether version is a tagged Go module release. The
// Go proxy lists every GitHub repository with tags as a module, under a
// pseudo-version or, for tags from v2 on without a go.mod, a
// +incompatible version. Both are left out: most such repositories are
// not Go projects (psf/requests is listed as v2.34.2+incompatible), at
// the cost of hiding the rare Go project that tags v2+ releases without
// a go.mod.
func goRelease(version string) bool {
	return !strings.HasSuffix(version, "+incompatible") && !pseudoVersion.MatchString(version)
}

// pypiSeparators matches a run of the characters PEP 503 treats as one
// separator.
var pypiSeparators = regexp.MustCompile(`[-_.]+`)

// normalizePyPI normalizes a PyPI name as PEP 503 does.
func normalizePyPI(name string) string {
	return pypiSeparators.ReplaceAllString(strings.ToLower(name), "-")
}

// describePackage returns the default version of the package and how
// many packages depend on it, or nil when deps.dev has no default
// version.
func describePackage(system, name string) (*pkg, error) {
	packagePath := "/v3/systems/" + url.PathEscape(strings.ToLower(system)) + "/packages/" + url.PathEscape(name)
	var info struct {
		Versions []struct {
			VersionKey struct {
				Version string `json:"version"`
			} `json:"versionKey"`
			IsDefault bool `json:"isDefault"`
		} `json:"versions"`
	}
	found, err := getJSON(packagePath, &info)
	if err != nil || !found {
		return nil, err
	}
	published := pkg{System: system, Name: name}
	for _, version := range info.Versions {
		if version.IsDefault {
			published.Version = version.VersionKey.Version
		}
	}
	if published.Version == "" || (system == "GO" && !goRelease(published.Version)) {
		return nil, nil
	}
	var dependents struct {
		DependentCount int `json:"dependentCount"`
	}
	dependentsPath := strings.Replace(packagePath, "/v3/", "/v3alpha/", 1) + "/versions/" + url.PathEscape(published.Version) + ":dependents"
	if _, err := getJSON(dependentsPath, &dependents); err != nil {
		return nil, err
	}
	published.Dependents = dependents.DependentCount
	return &published, nil
}

// getJSON decodes the response to a GET of path on deps.dev into out.
// It reports false, and no error, for a 404, and errStopped for a 429
// or once the build has made requestBudget requests.
func getJSON(path string, out any) (bool, error) {
	if requests >= requestBudget {
		return false, errStopped
	}
	requests++
	response, err := guest.HTTPGet("https://"+apiHost+path, "application/json")
	if err != nil {
		return false, fmt.Errorf("depsdev: %w", err)
	}
	switch {
	case response.Status == http.StatusNotFound:
		return false, nil
	case response.Status == http.StatusTooManyRequests:
		return false, errStopped
	case !response.OK():
		return false, fmt.Errorf("depsdev: GET %s: status %d", path, response.Status)
	}
	if err := json.Unmarshal(response.Body, out); err != nil {
		return false, fmt.Errorf("depsdev: decode %s: %w", path, err)
	}
	return true, nil
}
