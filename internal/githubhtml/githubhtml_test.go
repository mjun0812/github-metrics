package githubhtml_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/mjun0812/github-metrics/internal/githubhtml"
	"github.com/mjun0812/github-metrics/internal/httpx"
)

// fakeSite answers requests with pages in order, then with status 503,
// or every request with err.
type fakeSite struct {
	pages []string
	err   error
	urls  []string
	// logs holds what the client logged.
	logs bytes.Buffer
}

func (site *fakeSite) RoundTrip(req *http.Request) (*http.Response, error) {
	site.urls = append(site.urls, req.URL.String())
	if site.err != nil {
		return nil, site.err
	}
	status, body := http.StatusServiceUnavailable, ""
	if len(site.urls) <= len(site.pages) {
		status, body = http.StatusOK, site.pages[len(site.urls)-1]
	}
	return &http.Response{
		StatusCode: status, Header: http.Header{}, Request: req, Body: io.NopCloser(strings.NewReader(body)),
	}, nil
}

func (site *fakeSite) client() *githubhtml.Client {
	return githubhtml.New(httpx.New(httpx.Options{Transport: site, DisableRetries: true}), slog.New(slog.NewTextHandler(&site.logs, nil)))
}

// TestFetchErrors checks every fetch reports a failed status, a missing
// client, and its own timeout as an error that is not the caller's
// context ending.
func TestFetchErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, fetch := range map[string]func(*githubhtml.Client) error{
		"profile":    func(c *githubhtml.Client) error { _, err := c.ProfilePage(ctx, "octocat"); return err },
		"advisories": func(c *githubhtml.Client) error { _, err := c.AdvisoryCredits(ctx, "octocat"); return err },
		"topics":     func(c *githubhtml.Client) error { _, err := c.StarredTopics(ctx, "octocat", "stars"); return err },
	} {
		if err := fetch((&fakeSite{}).client()); err == nil || !strings.Contains(err.Error(), "503") {
			t.Errorf("%s: status 503 gave %v", name, err)
		}
		if err := fetch(githubhtml.New(nil, slog.New(slog.DiscardHandler))); err == nil {
			t.Errorf("%s: no error without a client", name)
		}
		err := fetch((&fakeSite{err: context.DeadlineExceeded}).client())
		if err == nil || errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: timeout gave %v, want an error that is not DeadlineExceeded", name, err)
		}
	}
}

func TestProfilePage(t *testing.T) {
	t.Parallel()
	const timezone = `<li itemprop="localTime"><profile-timezone data-hours-ahead-of-utc="5.5">(UTC)</profile-timezone></li>`
	const social = `<li itemprop="social"><a href="https://example.invalid/octo">octo</a></li>`
	for name, tc := range map[string]struct {
		page string
		want githubhtml.ProfilePage
	}{
		"timezone and ORCID": {
			timezone + social + `<li itemprop="social"><a href="https://orcid.org/0000-0002-1825-009X">iD</a></li>`,
			githubhtml.ProfilePage{HoursAheadOfUTC: "5.5", ORCID: "https://orcid.org/0000-0002-1825-009X"},
		},
		"nothing shown": {social, githubhtml.ProfilePage{}},
		"ORCID outside the social accounts": {
			`<article><a href="https://orcid.org/0000-0002-1825-009X">coauthor</a></article>`, githubhtml.ProfilePage{},
		},
		"not an iD": {`<li itemprop="social"><a href="https://orcid.org/signin">x</a></li>`, githubhtml.ProfilePage{}},
	} {
		site := &fakeSite{pages: []string{tc.page}}
		page, err := site.client().ProfilePage(context.Background(), "a b/c?d")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if *page != tc.want {
			t.Errorf("%s: page = %+v, want %+v", name, *page, tc.want)
		}
		if want := []string{"https://github.com/a%20b%2Fc%3Fd"}; !slices.Equal(site.urls, want) {
			t.Errorf("%s: requested %v, want %v", name, site.urls, want)
		}
	}
}

// advisoryRow is a trimmed row of the advisory search page.
func advisoryRow(ghsa, id, summary string) string {
	return fmt.Sprintf(`<div class="Box-row js-navigation-item">
<a href="/advisories/%s" class="Link--primary js-navigation-open">
  %s
</a>
<span title="Severity: moderate" class="Label Label--warning">Moderate</span>
<div class="mt-1"><span class="text-bold">
  %s
</span> was published for tonic (Rust)
<relative-time datetime="2024-10-01T22:27:58Z">Oct 1, 2024</relative-time></div>
</div>`, ghsa, summary, id)
}

func advisoryPage(total string, next bool, rows ...string) string {
	page := `<h2 class="Box-title flex-auto"><span >` + total + `</span> advisories</h2>` + strings.Join(rows, "")
	if next {
		page += `<a class="next_page" rel="next" href="/advisories?page=2">Next</a>`
	}
	return page
}

func TestAdvisoryCredits(t *testing.T) {
	t.Parallel()
	site := &fakeSite{pages: []string{
		advisoryPage("2", true, advisoryRow("GHSA-4jwc-w2hc-78qv", "CVE-2024-47609", "Tonic denial of service")),
		advisoryPage("2", false, advisoryRow("GHSA-aaaa-bbbb-cccc", "GHSA-aaaa-bbbb-cccc", "No CVE")),
	}}
	credits, err := site.client().AdvisoryCredits(context.Background(), "octocat")
	if err != nil {
		t.Fatal(err)
	}
	want := []githubhtml.SecurityAdvisory{
		{
			GHSAID: "GHSA-4jwc-w2hc-78qv", CVEID: "CVE-2024-47609", Summary: "Tonic denial of service", Severity: "moderate",
			PublishedAt: "2024-10-01T22:27:58Z", URL: "https://github.com/advisories/GHSA-4jwc-w2hc-78qv",
		},
		{
			GHSAID: "GHSA-aaaa-bbbb-cccc", Summary: "No CVE", Severity: "moderate",
			PublishedAt: "2024-10-01T22:27:58Z", URL: "https://github.com/advisories/GHSA-aaaa-bbbb-cccc",
		},
	}
	if credits.Total != 2 || !slices.Equal(credits.List, want) {
		t.Errorf("credits = %+v, want %+v", credits, want)
	}
	wantURLs := []string{
		"https://github.com/advisories?query=credit%3Aoctocat", "https://github.com/advisories?page=2&query=credit%3Aoctocat",
	}
	if !slices.Equal(site.urls, wantURLs) {
		t.Errorf("requested %v, want %v", site.urls, wantURLs)
	}
}

func TestAdvisoryCredits_Totals(t *testing.T) {
	t.Parallel()
	row := advisoryRow("GHSA-4jwc-w2hc-78qv", "CVE-2024-47609", "Tonic")
	for name, tc := range map[string]struct {
		pages     []string
		wantTotal int // -1 for no credits
		wantErr   bool
	}{
		"no credits":        {[]string{advisoryPage("0", false)}, 0, false},
		"no total shown":    {[]string{row}, -1, true},
		"later page fails":  {[]string{advisoryPage("1,026", true, row)}, 1026, true},
		"rows not readable": {[]string{advisoryPage("3", false)}, 3, true},
	} {
		credits, err := (&fakeSite{pages: tc.pages}).client().AdvisoryCredits(context.Background(), "octocat")
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v", name, err)
		}
		if (credits == nil) != (tc.wantTotal < 0) || (credits != nil && credits.Total != tc.wantTotal) {
			t.Errorf("%s: credits = %+v, want a total of %d", name, credits, tc.wantTotal)
		}
	}
}

func TestStarredTopics_Fixture(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile("../../tests/fixtures/plugins/topics/stars_topics.html")
	if err != nil {
		t.Fatal(err)
	}
	site := &fakeSite{pages: []string{string(body)}}
	list, err := site.client().StarredTopics(context.Background(), "a b/c?d#e", "updated")
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(list))
	for _, topic := range list {
		names = append(names, topic.Name)
	}
	if want := []string{"Go", "Rust", "SVG", "Python", "LLM"}; !slices.Equal(names, want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	want := githubhtml.Topic{
		Name: "Go", Description: "Go is an open source programming language.", URL: "/topics/go",
		Icon: "https://github.githubassets.com/topics/go.png", StarredAt: "2025-12-01T10:00:00Z",
	}
	if list[0] != want {
		t.Errorf("list[0] = %+v, want %+v", list[0], want)
	}
	wantURL := "https://github.com/stars/a%20b%2Fc%3Fd%23e/topics?direction=desc&sort=updated"
	if site.logs.Len() != 0 {
		t.Errorf("logged %s", site.logs.String())
	}
	if !slices.Equal(site.urls, []string{wantURL}) {
		t.Errorf("requested %v, want %s", site.urls, wantURL)
	}
}

// TestStarredTopics_DropsNonDetailLinks ignores the topics index and
// repeated topics.
func TestStarredTopics_DropsNonDetailLinks(t *testing.T) {
	t.Parallel()
	site := &fakeSite{pages: []string{`
<a href="/topics/"><p>Index</p></a>
<a href="/topics/go"><p>Go</p></a>
<a href="/topics/go"><p>Go again</p></a>
<a href="/topics/python?tab=stars"><p>Python</p></a>
<a href="/topics/rust/popular"><p>Rust</p></a>
<a href="/foo/bar"><p>Not a topic</p></a>`}}
	list, err := site.client().StarredTopics(context.Background(), "octocat", "stars")
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(list))
	for _, topic := range list {
		names = append(names, topic.Name)
	}
	if want := []string{"Go", "Python", "Rust"}; !slices.Equal(names, want) {
		t.Errorf("names = %v, want %v", names, want)
	}
}

// TestStarredTopics_NoneIsError checks a page without topics fails
// instead of giving an empty list.
func TestStarredTopics_NoneIsError(t *testing.T) {
	t.Parallel()
	site := &fakeSite{pages: []string{`<a href="/topics/"><p>Index</p></a>`}}
	list, err := site.client().StarredTopics(context.Background(), "octocat", "stars")
	if !errors.Is(err, githubhtml.ErrNoTopics) {
		t.Errorf("StarredTopics = %+v, %v, want ErrNoTopics", list, err)
	}
}

// limitedSite answers the first limited requests with status 429 and a
// Retry-After of a minute, then with a topics page.
type limitedSite struct{ limited, requests int }

func (site *limitedSite) RoundTrip(req *http.Request) (*http.Response, error) {
	site.requests++
	status, header, body := http.StatusOK, http.Header{}, `<a href="/topics/go"><p>Go</p></a>`
	if site.requests <= site.limited {
		status, header, body = http.StatusTooManyRequests, http.Header{"Retry-After": {"60"}}, ""
	}
	return &http.Response{
		StatusCode: status, Header: header, Request: req, Body: io.NopCloser(strings.NewReader(body)),
	}, nil
}

// TestStarredTopics_RateLimited checks the timeout leaves room for the
// waits of the HTTP client before it retries a rate-limited request.
func TestStarredTopics_RateLimited(t *testing.T) {
	t.Parallel()
	for _, limited := range []int{1, 2} {
		synctest.Test(t, func(t *testing.T) {
			site := &limitedSite{limited: limited}
			client := githubhtml.New(httpx.New(httpx.Options{Transport: site}), slog.New(slog.DiscardHandler))
			list, err := client.StarredTopics(t.Context(), "octocat", "stars")
			if err != nil || len(list) != 1 {
				t.Errorf("limited %d times: StarredTopics = %+v, %v, want one topic", limited, list, err)
			}
		})
	}
}

// TestStarredTopics_SlugFallbackWarns checks topics without a name are
// named by their slug, with one warning for the page.
func TestStarredTopics_SlugFallbackWarns(t *testing.T) {
	t.Parallel()
	site := &fakeSite{pages: []string{
		`<a href="/topics/go"><p>Go</p></a><a href="/topics/rust"><b>Rust</b></a><a href="/topics/svg"></a>`,
	}}
	list, err := site.client().StarredTopics(context.Background(), "octocat", "stars")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 || list[0].Name != "Go" || list[1].Name != "rust" || list[2].Name != "svg" {
		t.Errorf("list = %+v", list)
	}
	logs := site.logs.String()
	if strings.Count(logs, "level=WARN") != 1 || !strings.Contains(logs, "unnamed=2 topics=3") {
		t.Errorf("logs = %q, want one warning for 2 of 3 topics", logs)
	}
}
