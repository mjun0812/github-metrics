package action

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// recordingREST answers every request from fixed bodies and records
// each request line as sent: method, escaped path and raw query.
type recordingREST struct {
	mu       sync.Mutex
	requests []string
	putBody  string
}

func (rec *recordingREST) RoundTrip(req *http.Request) (*http.Response, error) {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	line := req.Method + " " + req.URL.EscapedPath()
	if req.URL.RawQuery != "" {
		line += "?" + req.URL.RawQuery
	}
	rec.requests = append(rec.requests, line)
	status, body := http.StatusOK, `{"object":{"sha":"base"}}`
	switch {
	case req.Method == http.MethodGet && strings.Contains(req.URL.Path, "/contents/"):
		status, body = http.StatusNotFound, `{}`
	case req.Method == http.MethodPut:
		status, body = http.StatusCreated, rec.putBody
	}
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

// TestCommitter_EscapesBranchAndFilename verifies a branch and filename
// holding URL metacharacters reach GitHub as part of the name, in the
// ref lookup, the contents reads and the commit.
func TestCommitter_EscapesBranchAndFilename(t *testing.T) {
	t.Parallel()
	rec := &recordingREST{putBody: `{"content":{}}`}
	committer := &Committer{
		REST: newRESTPR(t, rec), Policy: RetryPolicy{Retries: 0, Delay: 0},
		RepoOwner: "o", RepoName: "r",
		Branch:    "team/a&b#c%d+e",
		Filename:  "out/100% #1?.svg",
		Message:   "metrics",
		Author:    CommitterAuthor{Name: "m", Email: "m@x"},
		Action:    "commit",
		Condition: "data-changed",
		Format:    "svg",
		Body:      []byte(sampleSVG),
	}
	if err := committer.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	const file = "/repos/o/r/contents/out/100%25%20%231%3F.svg"
	want := []string{
		"GET /repos/o/r/git/refs/heads/team/a&b%23c%25d+e",
		"GET " + file + "?ref=team%2Fa%26b%23c%25d%2Be",
		"GET " + file + "?ref=team%2Fa%26b%23c%25d%2Be",
		"PUT " + file,
	}
	if fmt.Sprint(rec.requests) != fmt.Sprint(want) {
		t.Errorf("requests =\n%v\nwant\n%v", rec.requests, want)
	}
}

// TestCommitter_MetricsURL verifies metrics_url is GitHub's html_url
// for the committed file, and is left empty, not a link built here,
// when GitHub gives none.
func TestCommitter_MetricsURL(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		branch, putBody, want string
	}{
		"html_url":            {putBody: `{"content":{"html_url":"https://github.com/o/r/blob/main/m.svg"}}`, want: "https://github.com/o/r/blob/main/m.svg"},
		"no html_url":         {branch: "main", putBody: `{"content":{}}`},
		"no branch, no reply": {putBody: `{}`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			committer := &Committer{
				REST: newRESTPR(t, &recordingREST{putBody: tc.putBody}), Policy: RetryPolicy{Retries: 0, Delay: 0},
				RepoOwner: "o", RepoName: "r",
				Branch:   tc.branch,
				Filename: "m.svg",
				Message:  "metrics",
				Action:   "commit",
				Body:     []byte(sampleSVG),
			}
			if err := committer.Run(context.Background()); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if committer.MetricsURL != tc.want {
				t.Errorf("MetricsURL = %q, want %q", committer.MetricsURL, tc.want)
			}
		})
	}
}

// TestCommitter_FailedPullRequestLeavesNoMetricsURL verifies a pull
// request whose creation fails leaves metrics_url empty, though the
// head branch's file was written and GitHub linked it.
func TestCommitter_FailedPullRequestLeavesNoMetricsURL(t *testing.T) {
	t.Parallel()
	rec := &recordingREST{putBody: `{"content":{"html_url":"https://github.com/o/r/blob/metrics-run-7/m.svg"}}`}
	committer := &Committer{
		REST: newRESTPR(t, rec), Policy: RetryPolicy{Retries: 0, Delay: 0},
		RepoOwner: "o", RepoName: "r",
		Branch:   "main",
		RunID:    "7",
		Filename: "m.svg",
		Message:  "metrics",
		Action:   "pull-request",
		Body:     []byte(sampleSVG),
	}
	if err := committer.Run(context.Background()); err == nil || !strings.Contains(err.Error(), "create PR") {
		t.Fatalf("Run err = %v, want the PR creation failure", err)
	}
	if committer.MetricsURL != "" {
		t.Errorf("MetricsURL = %q, want empty with no pull request", committer.MetricsURL)
	}
}
