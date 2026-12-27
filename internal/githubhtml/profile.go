package githubhtml

import (
	"context"
	"net/url"
	"regexp"

	"github.com/PuerkitoBio/goquery"

	"github.com/mjun0812/github-metrics/internal/httpx"
)

const (
	// profileTimezoneSelector finds the UTC offset GitHub shows beside
	// the local time, when the user chose to show it.
	profileTimezoneSelector = `[itemprop="localTime"] profile-timezone[data-hours-ahead-of-utc]`
	// profileORCIDSelector finds the ORCID iD GitHub lists with the
	// social accounts, when the user chose to show it.
	profileORCIDSelector = `[itemprop="social"] a[href^="https://orcid.org/"]`
)

// orcidPattern matches the URL form of an ORCID iD, whose last character
// is a checksum digit or X.
var orcidPattern = regexp.MustCompile(`^https://orcid\.org/\d{4}-\d{4}-\d{4}-\d{3}[\dX]$`)

// ProfilePage is what a user's profile page shows and GitHub's APIs do
// not expose. A field is empty when the user does not show it.
type ProfilePage struct {
	// HoursAheadOfUTC is the UTC offset beside the local time, in hours,
	// such as "5.5".
	HoursAheadOfUTC string
	// ORCID is the user's ORCID iD in its URL form,
	// https://orcid.org/0000-0000-0000-0000.
	ORCID string
}

// ProfilePage reads login's profile page.
func (c *Client) ProfilePage(ctx context.Context, login string) (*ProfilePage, error) {
	pageCtx, cancel := context.WithTimeout(ctx, optionalTimeout)
	defer cancel()
	doc, err := c.get(httpx.WithoutRetryOn(pageCtx, optionalNoRetry...), "/"+url.PathEscape(login))
	if err != nil {
		return nil, timeoutError(ctx, err)
	}
	return parseProfilePage(doc), nil
}

func parseProfilePage(doc *goquery.Document) *ProfilePage {
	page := &ProfilePage{}
	page.HoursAheadOfUTC, _ = doc.Find(profileTimezoneSelector).First().Attr("data-hours-ahead-of-utc")
	doc.Find(profileORCIDSelector).EachWithBreak(func(_ int, link *goquery.Selection) bool {
		if href, _ := link.Attr("href"); orcidPattern.MatchString(href) {
			page.ORCID = href
		}
		return page.ORCID == ""
	})
	return page
}
