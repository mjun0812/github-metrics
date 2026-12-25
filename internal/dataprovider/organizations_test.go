package dataprovider_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

// orgPages serves pages of organization logins by the page parameter,
// or status when it is set.
type orgPages struct {
	pages  [][]string
	status int
	urls   []string
}

func (transport *orgPages) RoundTrip(req *http.Request) (*http.Response, error) {
	transport.urls = append(transport.urls, req.URL.Path+"?"+req.URL.RawQuery)
	status := http.StatusOK
	if transport.status != 0 {
		status = transport.status
	}
	batch := []map[string]string{}
	page := len(transport.urls)
	if page <= len(transport.pages) {
		for _, login := range transport.pages[page-1] {
			batch = append(batch, map[string]string{"login": login})
		}
	}
	body, err := json.Marshal(batch)
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: status, Header: http.Header{}, Request: req, Body: io.NopCloser(strings.NewReader(string(body))),
	}, nil
}

func newOrgsProvider(t *testing.T, transport http.RoundTripper) *dataprovider.Provider {
	t.Helper()
	rest, err := githubapi.NewREST(config.NewToken("MOCKED_TOKEN"), "http://mock.localhost",
		httpx.Options{Transport: transport, DisableRetries: true})
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	return dataprovider.New("octocat", "", mocks.NewUserGraphQL(t, "octocat"), rest, nil, dataprovider.Options{})
}

// TestPublicOrganizations_SortedAcrossPages checks every page is read
// once and the logins are sorted ignoring case.
func TestPublicOrganizations_SortedAcrossPages(t *testing.T) {
	t.Parallel()
	first := make([]string, 100)
	for i := range first {
		first[i] = fmt.Sprintf("org-%03d", 99-i)
	}
	wantLogins := make([]string, 0, len(first)+4)
	wantLogins = append(wantLogins, "Alpha", "beta")
	for i := range first {
		wantLogins = append(wantLogins, fmt.Sprintf("org-%03d", i))
	}
	wantLogins = append(wantLogins, "PyCQA", "zeta")
	transport := &orgPages{pages: [][]string{first, {"zeta", "Alpha", "PyCQA", "beta"}}}
	provider := newOrgsProvider(t, transport)
	for range 2 {
		logins, err := provider.PublicOrganizations(context.Background())
		if err != nil {
			t.Fatalf("PublicOrganizations: %v", err)
		}
		if !slices.Equal(logins, wantLogins) {
			t.Errorf("logins = %v, want %v", logins, wantLogins)
		}
	}
	want := []string{"/users/octocat/orgs?per_page=100&page=1", "/users/octocat/orgs?per_page=100&page=2"}
	if !slices.Equal(transport.urls, want) {
		t.Errorf("requested %v, want %v", transport.urls, want)
	}
}

func TestPublicOrganizations_Error(t *testing.T) {
	t.Parallel()
	provider := newOrgsProvider(t, &orgPages{status: http.StatusForbidden})
	if logins, err := provider.PublicOrganizations(context.Background()); err == nil {
		t.Errorf("PublicOrganizations = %v, want an error", logins)
	}
}

func TestUser_CompanyAndSocialAccounts(t *testing.T) {
	t.Parallel()
	transport := newCountingTransport()
	transport.setResponse("User", userResponseBody)
	user, err := newProviderWith(t, transport).User(context.Background())
	if err != nil {
		t.Fatalf("User: %v", err)
	}
	if user.Company != "Octo University" {
		t.Errorf("Company = %q", user.Company)
	}
	want := []plugins.SocialAccount{
		{Provider: "GENERIC", DisplayName: "https://example.invalid/octo", URL: "https://example.invalid/octo"},
		{Provider: "MASTODON", DisplayName: "@octo@example.invalid", URL: "https://example.invalid/@octo"},
	}
	if !slices.Equal(user.SocialAccounts, want) {
		t.Errorf("SocialAccounts = %v, want %v", user.SocialAccounts, want)
	}
}
