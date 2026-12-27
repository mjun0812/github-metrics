package githubhtml

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
)

// Topic is one entry of a user's starred topics.
type Topic struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	URL         string `json:"url"`
	// StarredAt is opaque scrape metadata (the <li data-starred-at>
	// attribute when GitHub exposes it). Not part of the public JSON
	// shape; upstream does not expose it. Kept for potential debugging;
	// ordering comes from the page's own sort parameter (#672).
	StarredAt string `json:"-"`
}

// ErrNoTopics reports a topics page without topics. A user who starred
// none has no use for them, so it is not told apart from HTML the parser
// no longer understands. Fetching the page again does not help either.
var ErrNoTopics = errors.New("the starred topics page lists no topics: none are starred, or GitHub changed its HTML")

// StarredTopics reads the first page of login's starred topics in the
// order of the page's sort parameter: stars, updated or created,
// descending. A page without topics is ErrNoTopics. A topic whose name is
// not found is named by its slug, with a warning.
func (c *Client) StarredTopics(ctx context.Context, login, sort string) ([]Topic, error) {
	pageCtx, cancel := context.WithTimeout(ctx, topicsTimeout)
	defer cancel()
	query := url.Values{"direction": {"desc"}, "sort": {sort}}
	doc, err := c.get(pageCtx, "/stars/"+url.PathEscape(login)+"/topics?"+query.Encode())
	if err != nil {
		return nil, timeoutError(ctx, err)
	}
	list, unnamed := extractTopics(doc)
	if len(list) == 0 {
		return nil, ErrNoTopics
	}
	if unnamed > 0 {
		c.logger.Warn("githubhtml: starred topics without a name on the page are named by their slug; GitHub may have changed its HTML",
			"login", login, "unnamed", unnamed, "topics", len(list))
	}
	return list, nil
}

// extractTopics walks the HTML document and returns one Topic per
// distinct "/topics/<slug>" anchor, and how many of them have no name
// and got their slug instead.
func extractTopics(doc *goquery.Document) (list []Topic, unnamed int) {
	seen := map[string]struct{}{}
	out := make([]Topic, 0, 16)
	doc.Find(`a[href^="/topics/"]`).Each(func(_ int, link *goquery.Selection) {
		href, _ := link.Attr("href")
		slug := topicSlugFromHref(href)
		if slug == "" {
			return
		}
		if _, dup := seen[slug]; dup {
			return
		}
		seen[slug] = struct{}{}

		// Display name: prefer a heading inside the anchor (h3 / p / span
		// with one of GitHub's `f3` / `topic-name` shapes), fall back to
		// the slug capitalised lightly. We trim aggressively because
		// GitHub indents the HTML.
		name := firstNonEmptyText(
			link,
			"h3",
			".topic-name",
			"p.f3", "p.f4", "p.lh-condensed",
			"p",
		)
		if name == "" {
			name = slug
			unnamed++
		}

		// Description: a paragraph sibling of the heading inside the
		// anchor. Fall back to empty when GitHub omits it.
		desc := ""
		link.Find("p").Each(func(_ int, p *goquery.Selection) {
			t := strings.TrimSpace(p.Text())
			if t == "" || t == name {
				return
			}
			if desc == "" {
				desc = t
			}
		})

		// Icon: the first <img> inside the anchor.
		icon := ""
		if img := link.Find("img").First(); img.Length() > 0 {
			if src, ok := img.Attr("src"); ok {
				icon = src
			}
		}

		// starred-at metadata may be exposed on an ancestor element
		// (article / li) via a data-starred-at attribute. The current
		// production page does not expose it; tests can still use the
		// attribute to seed a sort order.
		starredAt := ""
		for sel := link; sel.Length() > 0; sel = sel.Parent() {
			if v, ok := sel.Attr("data-starred-at"); ok && v != "" {
				starredAt = v
				break
			}
		}

		out = append(out, Topic{
			Name:        name,
			Description: desc,
			Icon:        icon,
			URL:         href,
			StarredAt:   starredAt,
		})
	})
	return out, unnamed
}

// topicSlugFromHref returns the "<slug>" portion of a "/topics/<slug>"
// URL, ignoring query strings, fragments and the index page
// ("/topics/"). Returns "" when the href is not a topic detail link.
func topicSlugFromHref(href string) string {
	if href == "" {
		return ""
	}
	// Strip query / fragment to keep the slug comparison stable.
	if u, err := url.Parse(href); err == nil {
		href = u.Path
	}
	if !strings.HasPrefix(href, "/topics/") {
		return ""
	}
	rest := strings.TrimPrefix(href, "/topics/")
	// Drop anything after the next `/` so "/topics/go/whatever" still
	// classifies as the "go" topic.
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		rest = rest[:i]
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return ""
	}
	return rest
}

// firstNonEmptyText returns the first non-empty trimmed text from the
// selectors, evaluated against `a` in order.
func firstNonEmptyText(a *goquery.Selection, selectors ...string) string {
	for _, sel := range selectors {
		text := strings.TrimSpace(a.Find(sel).First().Text())
		if text != "" {
			return text
		}
	}
	return ""
}
