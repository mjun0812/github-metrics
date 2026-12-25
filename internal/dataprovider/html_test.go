package dataprovider_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/httpx"
)

// htmlSite answers the request number n, from 0, with pages[n], and any
// after the last with status 500.
type htmlSite struct {
	pages []string
	calls int
}

func (site *htmlSite) RoundTrip(req *http.Request) (*http.Response, error) {
	status, body := http.StatusInternalServerError, ""
	if site.calls < len(site.pages) {
		status, body = http.StatusOK, site.pages[site.calls]
	}
	site.calls++
	return &http.Response{
		StatusCode: status, Header: http.Header{}, Request: req, Body: io.NopCloser(strings.NewReader(body)),
	}, nil
}

func newHTMLProvider(site *htmlSite) *dataprovider.Provider {
	return dataprovider.New("octocat", "", nil, nil, nil, dataprovider.Options{
		HTTPClient: httpx.New(httpx.Options{Transport: site, DisableRetries: true}),
	})
}

func TestProfilePage_ReadOnce(t *testing.T) {
	t.Parallel()
	site := &htmlSite{pages: []string{
		`<li itemprop="localTime"><profile-timezone data-hours-ahead-of-utc="5.5"></profile-timezone></li>`,
	}}
	provider := newHTMLProvider(site)
	if _, ok := provider.CachedProfilePage(); ok {
		t.Error("cached before any fetch")
	}
	for range 2 {
		page, err := provider.ProfilePage(context.Background())
		if err != nil || page.HoursAheadOfUTC != "5.5" {
			t.Fatalf("ProfilePage = %+v, %v", page, err)
		}
	}
	if page, ok := provider.CachedProfilePage(); !ok || page.HoursAheadOfUTC != "5.5" || site.calls != 1 {
		t.Errorf("cached = %+v, %t after %d fetches, want the page after one", page, ok, site.calls)
	}
}

func TestProfilePage_FailureKept(t *testing.T) {
	t.Parallel()
	site := &htmlSite{}
	provider := newHTMLProvider(site)
	for range 2 {
		if page, err := provider.ProfilePage(context.Background()); err == nil {
			t.Errorf("ProfilePage = %+v, want an error", page)
		}
	}
	if _, ok := provider.CachedProfilePage(); ok || site.calls != 1 {
		t.Errorf("cached = %t after %d fetches, want no page after one", ok, site.calls)
	}
}

// TestAdvisoryCredits_PartialKept checks credits read before a failure
// come back with its error, without fetching again.
func TestAdvisoryCredits_PartialKept(t *testing.T) {
	t.Parallel()
	site := &htmlSite{pages: []string{`<h2 class="Box-title"><span>30</span> advisories</h2><a class="next_page">Next</a>`}}
	provider := newHTMLProvider(site)
	for range 2 {
		credits, err := provider.AdvisoryCredits(context.Background())
		if err == nil || credits == nil || credits.Total != 30 {
			t.Errorf("AdvisoryCredits = %+v, %v, want a total of 30 with an error", credits, err)
		}
	}
	if site.calls != 2 {
		t.Errorf("fetched %d pages, want 2", site.calls)
	}
}

// TestStarredTopics_PerSort checks each sort order is fetched once.
func TestStarredTopics_PerSort(t *testing.T) {
	t.Parallel()
	site := &htmlSite{pages: []string{`<a href="/topics/go"><p>Go</p></a>`, `<a href="/topics/rust"><p>Rust</p></a>`}}
	provider := newHTMLProvider(site)
	for range 2 {
		for sort, want := range map[string]string{"stars": "Go", "created": "Rust"} {
			if site.calls == 0 && sort != "stars" {
				// Fetch in the order of the pages.
				if _, err := provider.StarredTopics(context.Background(), "stars"); err != nil {
					t.Fatal(err)
				}
			}
			list, err := provider.StarredTopics(context.Background(), sort)
			if err != nil || len(list) != 1 || list[0].Name != want {
				t.Errorf("%s: %+v, %v, want %s", sort, list, err, want)
			}
		}
	}
	if site.calls != 2 {
		t.Errorf("fetched %d pages, want 2", site.calls)
	}
}
