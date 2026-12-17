package dataprovider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/mjun0812/github-metrics/internal/plugins"
)

const (
	eventsPerPage = 100
	// eventsMax is GitHub's ceiling for the events feed: it serves at most
	// 300 events, and the page after the last answers HTTP 422.
	eventsMax      = 300
	eventsMaxPages = eventsMax / eventsPerPage
)

// Events returns the first limit events of the account's public events
// feed, or all of them when limit <= 0; GitHub serves at most 300. Pages are
// fetched only as far as a request needs and are shared by every
// event-driven plugin, so a later request for more events fetches only
// the pages not yet fetched. Events keep the order GitHub serves them
// in, which is not CreatedAt order: GitHub documents event latency of up
// to six hours, so an event can arrive among newer ones, and the events
// API accepts no sort parameter. Events does not sort them.
//
// When a page fails, the events before it come back with a
// *plugins.EventsPartialError, or with the error itself when there are
// none. A failure is kept for later requests that need that page,
// except a canceled or expired ctx, which a later request retries.
func (p *Provider) Events(ctx context.Context, limit int) ([]plugins.Event, error) {
	feed := &p.events
	feed.mu.Lock()
	defer feed.mu.Unlock()
	want := eventsMaxPages
	if limit > 0 {
		want = (min(limit, eventsMax) + eventsPerPage - 1) / eventsPerPage
	}
	var err error
	for !feed.done && feed.err == nil && feed.pages < want {
		if err = p.fetchEventsPage(ctx, feed); err != nil {
			if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
				feed.err = err
			}
			break
		}
	}
	if err == nil && !feed.done && feed.pages < want {
		err = feed.err
	}
	out := feed.list
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	out = slices.Clip(out)
	if err != nil {
		if len(out) == 0 {
			return nil, err
		}
		return out, &plugins.EventsPartialError{Err: err}
	}
	return out, nil
}

// CachedEvents returns the events fetched so far, in feed order,
// without fetching. It reports false when no page was fetched.
func (p *Provider) CachedEvents() ([]plugins.Event, bool) {
	feed := &p.events
	feed.mu.Lock()
	defer feed.mu.Unlock()
	if feed.pages == 0 {
		return nil, false
	}
	return slices.Clip(feed.list), true
}

// eventsFeed is the part of the events feed fetched so far.
type eventsFeed struct {
	mu   sync.Mutex
	path string
	list []plugins.Event
	// pages counts the pages fetched; done is set once the feed ends.
	pages int
	done  bool
	// err is the failure that stopped the feed, kept for later requests.
	err     error
	unknown map[string]struct{}
}

// eventsPath returns /orgs/{login}/events when the login resolved to an
// organization, whose /users/{login}/events feed is always empty
// because events are attributed to the members who act, and
// /users/{login}/events otherwise. A failed profile lookup falls back
// to the user feed.
func (p *Provider) eventsPath(ctx context.Context) string {
	if prof, err := p.Profile(ctx); err == nil && prof != nil && prof.Kind == plugins.ProfileKindOrganization {
		return "/orgs/" + url.PathEscape(p.login) + "/events"
	}
	return "/users/" + url.PathEscape(p.login) + "/events"
}

// fetchEventsPage fetches the page after those in feed. A short page, or
// the 422 GitHub answers past its 300-event ceiling, ends the feed; any
// other non-2xx is an *plugins.EventsStatusError.
func (p *Provider) fetchEventsPage(ctx context.Context, feed *eventsFeed) error {
	if p.rest == nil {
		return errors.New("dataprovider: nil REST client")
	}
	if p.login == "" {
		return errors.New("dataprovider: empty login")
	}
	if feed.path == "" {
		feedPath := p.eventsPath(ctx)
		if err := ctx.Err(); err != nil {
			return err
		}
		feed.path = feedPath
		feed.unknown = map[string]struct{}{}
	}
	path := fmt.Sprintf("%s?per_page=%d&page=%d", feed.path, eventsPerPage, feed.pages+1)
	body, resp, err := p.rest.Get(ctx, path, nil)
	if err != nil {
		return err
	}
	if resp == nil {
		return errors.New("dataprovider: events: nil response")
	}
	if resp.StatusCode == http.StatusUnprocessableEntity {
		feed.done = true
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &plugins.EventsStatusError{Status: resp.StatusCode}
	}
	var batch []rawEvent
	if err := json.Unmarshal(body, &batch); err != nil {
		return fmt.Errorf("dataprovider: decode events: %w", err)
	}
	for _, raw := range batch {
		ev, known := raw.event()
		if !known {
			if _, seen := feed.unknown[raw.Type]; !seen {
				feed.unknown[raw.Type] = struct{}{}
				p.logger.Warn("dataprovider: undocumented event type; treating it as Other", "type", raw.Type)
			}
		}
		if p.hidePrivate && !ev.Public {
			ev.Repo = plugins.EventRepo{Hidden: p.hidden(raw.Repo.Name, strconv.FormatInt(raw.Repo.ID, 10))}
			ev.Details = plugins.EventDetails{}
		}
		feed.list = append(feed.list, ev)
	}
	feed.pages++
	feed.done = len(batch) < eventsPerPage || feed.pages >= eventsMaxPages
	return nil
}

// rawEvent is the subset of the REST events payload Provider.Events
// exposes.
type rawEvent struct {
	Type      string    `json:"type"`
	CreatedAt time.Time `json:"created_at"`
	Public    bool      `json:"public"`
	Actor     eventUser `json:"actor"`
	Repo      struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"repo"`
	Payload struct {
		Action      string `json:"action"`
		Ref         string `json:"ref"`
		RefType     string `json:"ref_type"`
		PullRequest *struct {
			Number       int       `json:"number"`
			Title        string    `json:"title"`
			Merged       bool      `json:"merged"`
			Additions    int       `json:"additions"`
			Deletions    int       `json:"deletions"`
			ChangedFiles int       `json:"changed_files"`
			User         eventUser `json:"user"`
		} `json:"pull_request"`
		Commits []struct {
			SHA    string `json:"sha"`
			Author struct {
				Email string `json:"email"`
			} `json:"author"`
		} `json:"commits"`
		Issue *struct {
			Number int       `json:"number"`
			Title  string    `json:"title"`
			User   eventUser `json:"user"`
		} `json:"issue"`
		Comment *struct {
			User eventUser `json:"user"`
		} `json:"comment"`
		Review *struct {
			State string `json:"state"`
		} `json:"review"`
		Release *struct {
			Name    string `json:"name"`
			TagName string `json:"tag_name"`
		} `json:"release"`
		Forkee *struct {
			FullName string `json:"full_name"`
		} `json:"forkee"`
		Member *eventUser `json:"member"`
		Before string     `json:"before"`
		Head   string     `json:"head"`
	} `json:"payload"`
}

type eventUser struct {
	Login string `json:"login"`
}

// event converts e, reporting false when its type is not a documented
// event type and so became plugins.EventTypeOther.
func (e rawEvent) event() (plugins.Event, bool) {
	t, known := plugins.ParseEventType(e.Type)
	out := plugins.Event{
		Type:      t,
		Repo:      plugins.EventRepo{Name: e.Repo.Name},
		CreatedAt: e.CreatedAt,
		Public:    e.Public,
		Actor:     e.Actor.Login,
		BeforeSHA: e.Payload.Before,
		HeadSHA:   e.Payload.Head,
		Details:   e.details(),
	}
	if pr := e.Payload.PullRequest; pr != nil {
		out.PullRequest = &plugins.EventPullRequest{
			Number:       pr.Number,
			Title:        pr.Title,
			Merged:       pr.Merged,
			Additions:    pr.Additions,
			Deletions:    pr.Deletions,
			ChangedFiles: pr.ChangedFiles,
			Author:       pr.User.Login,
		}
	}
	for _, c := range e.Payload.Commits {
		if c.SHA != "" {
			out.CommitSHAs = append(out.CommitSHAs, c.SHA)
		}
		out.CommitEmails = append(out.CommitEmails, c.Author.Email)
	}
	if i := e.Payload.Issue; i != nil {
		out.IssueAuthor = i.User.Login
	}
	if c := e.Payload.Comment; c != nil {
		out.CommentAuthor = c.User.Login
	}
	if m := e.Payload.Member; m != nil {
		out.Member = m.Login
	}
	return out, known
}

// details collects the payload fields that name what the event acted on.
func (e rawEvent) details() plugins.EventDetails {
	payload := e.Payload
	out := plugins.EventDetails{
		Action:  payload.Action,
		Ref:     payload.Ref,
		RefType: payload.RefType,
	}
	if issue := payload.Issue; issue != nil {
		out.Issue = &plugins.EventIssue{Number: issue.Number, Title: issue.Title}
	}
	if review := payload.Review; review != nil {
		out.ReviewState = review.State
	}
	if release := payload.Release; release != nil {
		out.ReleaseName = release.Name
		if out.ReleaseName == "" {
			out.ReleaseName = release.TagName
		}
	}
	if forkee := payload.Forkee; forkee != nil {
		out.Forkee = forkee.FullName
	}
	return out
}
