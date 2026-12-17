package dataprovider_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

// loginsReposBody holds alpha (3 watchers over two pages, 1 stargazer),
// beta (nobody) and the private gamma (2 watchers, 2 stargazers whose
// second page fails).
const loginsReposBody = `{"data":{"user":{"repositories":{"totalCount":3,"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[
	{"id":"R1","name":"alpha","nameWithOwner":"octocat/alpha","url":"https://example.invalid/alpha","isPrivate":false,"isFork":false,"createdAt":"2020-01-01T00:00:00Z","stargazerCount":1,"forkCount":0,"watchers":{"totalCount":3}},
	{"id":"R2","name":"beta","nameWithOwner":"octocat/beta","url":"https://example.invalid/beta","isPrivate":false,"isFork":false,"createdAt":"2020-01-01T00:00:00Z","stargazerCount":0,"forkCount":0,"watchers":{"totalCount":0}},
	{"id":"R3","name":"gamma","nameWithOwner":"octocat/gamma","url":"https://example.invalid/gamma","isPrivate":true,"isFork":false,"createdAt":"2020-01-01T00:00:00Z","stargazerCount":2,"forkCount":0,"watchers":{"totalCount":2}}
]}}}}`

// loginsTransport answers User and UserRepositories, UserWatching and
// UserStarredNames with nothing, and the
// RepositoryWatchers / RepositoryStargazers pages keyed by
// "<operation> <owner>/<name> <after>".
type loginsTransport struct {
	// org answers as the organization octocat in place of the user.
	org      bool
	mu       sync.Mutex
	pages    map[string]string
	requests []string
}

func (l *loginsTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	raw, _ := io.ReadAll(req.Body)
	_ = req.Body.Close()
	var body struct {
		OperationName string `json:"operationName"`
		Variables     struct {
			Owner string  `json:"owner"`
			Name  string  `json:"name"`
			After *string `json:"after"`
		} `json:"variables"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	var resp string
	switch body.OperationName {
	case "User":
		resp = userResponseBody
		if l.org {
			resp = `{"data": {"user": null}}`
		}
	case "Organization":
		resp = orgResponseBody
	case "OrganizationRepositories":
		resp = strings.Replace(loginsReposBody, `"user"`, `"organization"`, 1)
	case "UserRepositories":
		resp = loginsReposBody
	case "UserWatching":
		resp = `{"data":{"user":{"watching":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[]}}}}`
	case "UserStarredNames":
		resp = `{"data":{"user":{"starredRepositories":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[]}}}}`
	default:
		after := ""
		if body.Variables.After != nil {
			after = *body.Variables.After
		}
		key := fmt.Sprintf("%s %s/%s %s", body.OperationName, body.Variables.Owner, body.Variables.Name, after)
		l.mu.Lock()
		l.requests = append(l.requests, key)
		page, ok := l.pages[key]
		l.mu.Unlock()
		if !ok {
			return nil, fmt.Errorf("unexpected request %q", key)
		}
		resp = page
	}
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(resp)),
		Header:     header,
		Request:    req,
	}, nil
}

// loginsPage is a page of logins in the shape of the query of field:
// nodes for watchers, edges for stargazers.
func loginsPage(field string, total int, next string, logins ...string) string {
	items := make([]string, 0, len(logins))
	for _, login := range logins {
		if field == "stargazers" {
			items = append(items, fmt.Sprintf(`{"starredAt":"2020-01-01T00:00:00Z","node":{"login":%q,"location":null}}`, login))
		} else {
			items = append(items, fmt.Sprintf(`{"login":%q}`, login))
		}
	}
	cursor := "null"
	if next != "" {
		cursor = fmt.Sprintf("%q", next)
	}
	list := "nodes"
	if field == "stargazers" {
		list = "edges"
	}
	return fmt.Sprintf(`{"data":{"repository":{%q:{"totalCount":%d,"pageInfo":{"hasNextPage":%t,"endCursor":%s},%q:[%s]}}}}`,
		field, total, next != "", cursor, list, strings.Join(items, ","))
}

func newLoginsProvider(t *testing.T, transport http.RoundTripper, logger *slog.Logger, opts dataprovider.Options) *dataprovider.Provider {
	t.Helper()
	gql, err := githubapi.NewGraphQL(config.NewToken("ghp_test"), "", httpx.Options{
		Transport:      transport,
		DisableRetries: true,
	})
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	return dataprovider.New("octocat", "", gql, mocks.NewEmptyREST(t), logger, opts)
}

// TestProvider_UniqueLogins lists the watchers and stargazers of every
// repository in deferred fixups RefineRepositorySummary queues: until
// they run the lists are nil; then a person watching two repositories
// counts once, the user is left out, a list whose page fails is
// incomplete, and the private repository is keyed by its label, also in
// the log.
func TestProvider_UniqueLogins(t *testing.T) {
	t.Parallel()
	transport := &loginsTransport{pages: map[string]string{
		"RepositoryWatchers octocat/alpha ":     loginsPage("watchers", 3, "c1", "octocat", "ann"),
		"RepositoryWatchers octocat/alpha c1":   loginsPage("watchers", 3, "", "bob"),
		"RepositoryWatchers octocat/gamma ":     loginsPage("watchers", 2, "", "carl", "octocat"),
		"RepositoryStargazers octocat/alpha ":   loginsPage("stargazers", 1, "", "ann"),
		"RepositoryStargazers octocat/gamma ":   loginsPage("stargazers", 2, "c1", "dan"),
		"RepositoryStargazers octocat/gamma c1": `{"errors":[{"message":"Something went wrong reading octocat/gamma"}]}`,
	}}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	prov := newLoginsProvider(t, transport, logger, dataprovider.Options{HidePrivate: true})
	summary, err := prov.RepositorySummary(context.Background())
	if err != nil {
		t.Fatalf("RepositorySummary: %v", err)
	}
	if summary.Watchers != 5 || summary.Stargazers != 3 {
		t.Errorf("Watchers/Stargazers = %d/%d, want the per-repository sums 5/3", summary.Watchers, summary.Stargazers)
	}
	prov.RefineRepositorySummary(context.Background())
	if summary.UniqueWatchers != nil || len(transport.requests) != 0 {
		t.Fatalf("before RunDeferred: UniqueWatchers = %+v, requests %v; want nil, none", summary.UniqueWatchers, transport.requests)
	}
	prov.RunDeferred(context.Background(), "json")

	wantWatchers := &plugins.RepositoryLogins{
		Complete: map[string][]string{
			"octocat/alpha":          {"ann", "bob"},
			"octocat/beta":           {},
			plugins.PrivateRepoLabel: {"carl"},
		},
		Incomplete: map[string]plugins.PartialLogins{},
	}
	if !reflect.DeepEqual(summary.UniqueWatchers, wantWatchers) {
		t.Errorf("UniqueWatchers = %+v, want %+v", summary.UniqueWatchers, wantWatchers)
	}
	if count, complete := summary.UniqueWatchers.Unique(); count != 3 || !complete {
		t.Errorf("UniqueWatchers.Unique() = %d, %t, want 3, true", count, complete)
	}

	wantStargazers := &plugins.RepositoryLogins{
		Complete: map[string][]string{
			"octocat/alpha": {"ann"},
			"octocat/beta":  {},
		},
		Incomplete: map[string]plugins.PartialLogins{
			plugins.PrivateRepoLabel: {TotalCount: 2, Logins: []string{"dan"}},
		},
	}
	if !reflect.DeepEqual(summary.UniqueStargazers, wantStargazers) {
		t.Errorf("UniqueStargazers = %+v, want %+v", summary.UniqueStargazers, wantStargazers)
	}
	if count, complete := summary.UniqueStargazers.Unique(); count != 2 || complete {
		t.Errorf("UniqueStargazers.Unique() = %d, %t, want 2, false", count, complete)
	}

	for _, req := range transport.requests {
		if strings.Contains(req, "octocat/beta") {
			t.Errorf("requested %q for a repository with nobody to list", req)
		}
	}
	if !strings.Contains(logs.String(), "listing repository stargazers failed") {
		t.Errorf("log has no warning for the failed page:\n%s", logs.String())
	}
	if strings.Contains(logs.String(), "gamma") {
		t.Errorf("log names the private repository:\n%s", logs.String())
	}
}

// TestProvider_UniqueLoginsShortList leaves a repository incomplete
// when GitHub lists fewer people than it counts, as it lists no
// stargazers to some tokens.
func TestProvider_UniqueLoginsShortList(t *testing.T) {
	t.Parallel()
	transport := &loginsTransport{pages: map[string]string{
		"RepositoryStargazers octocat/alpha ": loginsPage("stargazers", 0, ""),
		"RepositoryStargazers octocat/gamma ": loginsPage("stargazers", 0, ""),
	}}
	var logs bytes.Buffer
	prov := newLoginsProvider(t, transport, slog.New(slog.NewTextHandler(&logs, nil)), dataprovider.Options{})
	summary, err := prov.RepositorySummary(context.Background())
	if err != nil {
		t.Fatalf("RepositorySummary: %v", err)
	}
	prov.RefineRepositorySummary(context.Background())
	prov.RunDeferred(context.Background(), "json")
	want := &plugins.RepositoryLogins{
		Complete: map[string][]string{"octocat/beta": {}},
		Incomplete: map[string]plugins.PartialLogins{
			"octocat/alpha": {TotalCount: 1, Logins: []string{}},
			"octocat/gamma": {TotalCount: 2, Logins: []string{}},
		},
	}
	if !reflect.DeepEqual(summary.UniqueStargazers, want) {
		t.Errorf("UniqueStargazers = %+v, want %+v", summary.UniqueStargazers, want)
	}
	if !strings.Contains(logs.String(), "GitHub listed fewer repository stargazers than it counts") || !strings.Contains(logs.String(), "repositories=2") {
		t.Errorf("log has no warning for the short lists:\n%s", logs.String())
	}
}

// TestProvider_UniqueLoginsByAccount lists the logins for an
// organization's card in every output that refines the summary, and
// for a user's only in the JSON output.
func TestProvider_UniqueLoginsByAccount(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		org    bool
		format string
		listed bool
	}{
		{"user svg", false, "svg", false},
		{"user json", false, "json", true},
		{"organization svg", true, "svg", true},
	} {
		transport := &loginsTransport{org: tc.org, pages: map[string]string{
			"RepositoryWatchers octocat/alpha ":   loginsPage("watchers", 3, "", "ann", "bob", "octocat"),
			"RepositoryWatchers octocat/gamma ":   loginsPage("watchers", 2, "", "carl", "octocat"),
			"RepositoryStargazers octocat/alpha ": loginsPage("stargazers", 1, "", "ann"),
			"RepositoryStargazers octocat/gamma ": loginsPage("stargazers", 2, "", "dan", "erin"),
		}}
		prov := newLoginsProvider(t, transport, nil, dataprovider.Options{})
		summary, err := prov.RepositorySummary(context.Background())
		if err != nil {
			t.Fatalf("%s: RepositorySummary: %v", tc.name, err)
		}
		prov.RefineRepositorySummary(context.Background())
		prov.RunDeferred(context.Background(), tc.format)
		if listed := summary.UniqueWatchers != nil && summary.UniqueStargazers != nil; listed != tc.listed {
			t.Errorf("%s: listed = %t, want %t (requests %v)", tc.name, listed, tc.listed, transport.requests)
		}
		if !tc.listed && len(transport.requests) != 0 {
			t.Errorf("%s: requests = %v, want none", tc.name, transport.requests)
		}
		// An organization does not watch its own repositories, so its
		// login stays in the lists.
		if count, _ := summary.UniqueWatchers.Unique(); tc.org && count != 4 {
			t.Errorf("%s: distinct watchers = %d, want 4", tc.name, count)
		}
	}
}

// TestProvider_UniqueLoginsNeedRefine lists no logins, and requests
// none, when no output asked for the summary to be refined, for an
// organization as for a user.
func TestProvider_UniqueLoginsNeedRefine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		org  bool
	}{
		{"user", false},
		{"organization", true},
	} {
		transport := &loginsTransport{org: tc.org, pages: map[string]string{}}
		prov := newLoginsProvider(t, transport, nil, dataprovider.Options{})
		summary, err := prov.RepositorySummary(context.Background())
		if err != nil {
			t.Fatalf("%s: RepositorySummary: %v", tc.name, err)
		}
		prov.RunDeferred(context.Background(), "json")
		if summary.UniqueWatchers != nil || summary.UniqueStargazers != nil {
			t.Errorf("%s: UniqueWatchers/UniqueStargazers = %+v/%+v, want nil", tc.name, summary.UniqueWatchers, summary.UniqueStargazers)
		}
		if len(transport.requests) != 0 {
			t.Errorf("%s: requests = %v, want none", tc.name, transport.requests)
		}
	}
}
