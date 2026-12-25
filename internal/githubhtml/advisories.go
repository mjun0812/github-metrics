package githubhtml

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/mjun0812/github-metrics/internal/httpx"
)

// advisoriesMaxPages caps the pages of 25 advisories read.
const advisoriesMaxPages = 20

var cvePattern = regexp.MustCompile(`^CVE-\d{4}-\d{4,}$`)

// SecurityAdvisory is an advisory of the GitHub Advisory Database that
// credits the user.
type SecurityAdvisory struct {
	GHSAID string `json:"ghsaId"`
	// CVEID is empty for an advisory without a CVE.
	CVEID       string `json:"cveId,omitempty"`
	Summary     string `json:"summary"`
	Severity    string `json:"severity"`
	PublishedAt string `json:"publishedAt"`
	URL         string `json:"url"`
}

// AdvisoryCredits is what the advisory search shows for a user.
type AdvisoryCredits struct {
	// Total is GitHub's count. List holds fewer when a page after the
	// first failed or advisoriesMaxPages was reached.
	Total int
	List  []SecurityAdvisory
}

// AdvisoryCredits reads the advisories that credit login from the search
// page the profile's "security advisory credits" highlight links to. When
// a page after the first fails or advisories are missing from the pages,
// it returns the error with the credits read so far.
func (c *Client) AdvisoryCredits(ctx context.Context, login string) (*AdvisoryCredits, error) {
	pageCtx, cancel := context.WithTimeout(ctx, optionalTimeout)
	defer cancel()
	credits, err := c.advisoryCredits(httpx.WithoutRetryOn(pageCtx, optionalNoRetry...), login)
	return credits, timeoutError(ctx, err)
}

func (c *Client) advisoryCredits(ctx context.Context, login string) (*AdvisoryCredits, error) {
	var credits *AdvisoryCredits
	for page := 1; page <= advisoriesMaxPages; page++ {
		query := url.Values{"query": {"credit:" + login}}
		if page > 1 {
			query.Set("page", strconv.Itoa(page))
		}
		doc, err := c.get(ctx, "/advisories?"+query.Encode())
		if err != nil {
			return credits, err
		}
		if credits == nil {
			total, err := advisoryTotal(doc)
			if err != nil {
				return nil, err
			}
			credits = &AdvisoryCredits{Total: total, List: []SecurityAdvisory{}}
		}
		credits.List = append(credits.List, parseAdvisories(doc)...)
		if doc.Find("a.next_page").Length() == 0 {
			break
		}
	}
	if len(credits.List) < credits.Total {
		return credits, errors.New("the pages list fewer advisories than their total")
	}
	return credits, nil
}

// advisoryTotal reads the count in the "N advisories" heading, which the
// page also shows for no results, so a page without it is an error and
// not a user without credits.
func advisoryTotal(doc *goquery.Document) (int, error) {
	text := strings.TrimSpace(doc.Find("h2.Box-title span").First().Text())
	total, err := strconv.Atoi(strings.ReplaceAll(text, ",", ""))
	if err != nil {
		return 0, fmt.Errorf("the advisory page shows no total: %q", text)
	}
	return total, nil
}

// parseAdvisories reads the advisories listed on a search page.
func parseAdvisories(doc *goquery.Document) []SecurityAdvisory {
	var list []SecurityAdvisory
	doc.Find(".js-navigation-item").Each(func(_ int, row *goquery.Selection) {
		link := row.Find(`a[href^="/advisories/GHSA-"]`).First()
		href, ok := link.Attr("href")
		if !ok {
			return
		}
		advisory := SecurityAdvisory{
			GHSAID:  strings.TrimPrefix(href, "/advisories/"),
			Summary: strings.TrimSpace(link.Text()),
			URL:     siteURL + href,
		}
		if severity, ok := row.Find(`[title^="Severity: "]`).First().Attr("title"); ok {
			advisory.Severity = strings.TrimPrefix(severity, "Severity: ")
		}
		if id := strings.TrimSpace(row.Find(".text-bold").First().Text()); cvePattern.MatchString(id) {
			advisory.CVEID = id
		}
		advisory.PublishedAt, _ = row.Find("relative-time").First().Attr("datetime")
		list = append(list, advisory)
	})
	return list
}
