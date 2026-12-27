// Package githubhtml reads the data GitHub shows on github.com pages but
// exposes in neither its REST nor its GraphQL API. Every parser of
// github.com HTML belongs here, with a TestLive test that checks it
// against the real page.
//
// Requests carry no token, so the pages show only public data.
// Plugins reach it through plugins.Provider, which fetches each page once.
package githubhtml

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/mjun0812/github-metrics/internal/httpx"
)

const siteURL = "https://github.com"

const (
	// optionalTimeout bounds the fetch of optional data, every page and
	// retry included.
	optionalTimeout = 15 * time.Second
	// topicsTimeout bounds the fetch of the topics page. It leaves room for
	// two waits of the HTTP client, which last up to 30 seconds each when
	// github.com limits the rate.
	topicsTimeout = 90 * time.Second
)

// optionalNoRetry lists the statuses a fetch of optional data fails at
// once on instead of retrying.
var optionalNoRetry = []int{
	http.StatusTooManyRequests,
	http.StatusInternalServerError,
	http.StatusBadGateway,
	http.StatusServiceUnavailable,
	http.StatusGatewayTimeout,
}

// Client fetches and parses github.com pages.
type Client struct {
	http   *httpx.Client
	logger *slog.Logger
}

// New returns a Client on client that logs to logger what a page no
// longer shows where the parser looks for it. Its fetches fail when
// client is nil.
func New(client *httpx.Client, logger *slog.Logger) *Client {
	return &Client{http: client, logger: logger}
}

// get fetches and parses the page at path, which starts with "/".
func (c *Client) get(ctx context.Context, path string) (*goquery.Document, error) {
	if c.http == nil {
		return nil, errors.New("githubhtml: no HTTP client")
	}
	pageURL := siteURL + path
	body, resp, err := c.http.Get(ctx, pageURL, http.Header{"Accept": {"text/html"}})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GET %s: status %d", pageURL, resp.StatusCode)
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", pageURL, err)
	}
	return doc, nil
}

// timeoutError returns err, or when only the page's own timeout and not
// ctx expired, an error that is no context.DeadlineExceeded: callers take
// that for the end of their own ctx.
func timeoutError(ctx context.Context, err error) error {
	if err != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("github.com took too long to answer: %s", err.Error())
	}
	return err
}
